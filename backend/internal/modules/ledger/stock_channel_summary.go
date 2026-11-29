package ledger

import (
	"cmp"
	"maps"
	"slices"
)

// Summary amounts are in the account currency. A missing leg is unknown, not
// a zero or a partial total. Detail cost, market value and P&L are native.
type StockChannelSummary struct {
	Channel        string                `json:"channel"`
	CashValue      *Money                `json:"cash_value"`
	PositionsValue *Money                `json:"positions_value"`
	TotalAssets    *Money                `json:"total_assets"`
	Profit         *Money                `json:"profit"`
	Holdings       []StockChannelHolding `json:"holdings"`
}

type StockChannelHolding struct {
	InstrumentID       string    `json:"instrument_id"`
	Quantity           *Quantity `json:"quantity"`
	Cost               *Price    `json:"cost"`
	MarketValue        *Money    `json:"market_value"`
	AccountMarketValue *Money    `json:"account_market_value"`
	Profit             *Money    `json:"profit"`
	AccountProfit      *Money    `json:"account_profit"`
}

func addKnown(a, b *Money) (*Money, error) {
	if a == nil || b == nil {
		return nil, nil
	}
	v, err := AddMoney(*a, *b)
	return &v, err
}

// Descending by value, with unavailable amounts after every known value.
func compareChannelValue(a, b *Money) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return 1
	}
	if b == nil {
		return -1
	}
	return cmp.Compare(*b, *a)
}

// Split the book's already-rounded value; the final share consumes any cents
// left over. Channel market values then add up to the book in both currencies.
func takeChannelShare(left *Money, quantity, remaining Quantity) (*Money, error) {
	if left == nil {
		return nil, nil
	}
	v, err := AllocateCost(*left, quantity, remaining)
	if err != nil {
		return nil, err
	}
	*left -= v
	return &v, nil
}

type brokerTrades struct {
	journal  StockJournal
	entries  []StockEntry
	quantity Quantity
}
type brokerCycle struct {
	quantity  Quantity
	ambiguous bool
	lots      map[string]*brokerTrades
}

// Use the existing cost rules independently for each broker's trades. A sale
// and re-entry can start a new local cycle while the account still holds stock.
func brokerTradeBooks(j StockJournal, entries []StockEntry, today string) map[string]*brokerCycle {
	books := map[string]*brokerCycle{}
	get := func(id, channel string) (*brokerCycle, *brokerTrades) {
		if books[id] == nil {
			books[id] = &brokerCycle{lots: map[string]*brokerTrades{}}
		}
		cycle := books[id]
		if cycle.lots[channel] == nil {
			cycle.lots[channel] = &brokerTrades{}
		}
		return cycle, cycle.lots[channel]
	}
	for _, o := range j.Openings {
		cycle, b := get(o.InstrumentID, o.Channel)
		cycle.quantity += o.Quantity
		b.quantity += o.Quantity
		b.journal.Openings = append(b.journal.Openings, o)
	}
	trades := make([]StockEntry, 0, len(entries))
	for _, e := range entries {
		if !e.Voided && e.Date <= today && (e.Kind == "buy" || e.Kind == "sell") {
			trades = append(trades, e)
		}
	}
	slices.SortFunc(trades, entryLess)
	for _, e := range trades {
		cycle, b := get(e.InstrumentID, e.Channel)
		delta := e.Quantity
		if e.Kind == "sell" {
			delta = -delta
		}
		cycle.quantity += delta // aggregate book already checked by replayStocks
		b.quantity += delta
		cycle.ambiguous = cycle.ambiguous || b.quantity < 0
		b.entries = append(b.entries, e)
		if cycle.quantity == 0 {
			// At a full exit no channel can still hold shares. Old unlabelled
			// sells must not leak balances or cost into a subsequent round.
			delete(books, e.InstrumentID)
		}
	}
	return books
}

func stockChannelSummaries(book *StockBook, j StockJournal, cashFX map[Currency]FXQuote) ([]StockChannelSummary, error) {
	// With only legacy, unlabelled data this would just repeat the whole account.
	if len(book.CashBalances) == 0 && !slices.ContainsFunc(book.Items, func(i StockItem) bool {
		return i.Quantity > 0 && slices.ContainsFunc(i.Channels, func(c ChannelQuantity) bool { return c.Channel != "" && c.Quantity > 0 })
	}) {
		return nil, nil
	}
	groups := map[string]*StockChannelSummary{}
	get := func(channel string) *StockChannelSummary {
		if groups[channel] == nil {
			groups[channel] = &StockChannelSummary{Channel: channel, PositionsValue: new(Money), Profit: new(Money), Holdings: []StockChannelHolding{}}
		}
		return groups[channel]
	}
	// Currency marks are exactly the ones accepted for the account valuation,
	// including currencies held only in cash. Round cumulative native balances
	// so splitting one currency across brokers does not create or lose cents.
	type runningCash struct{ native, converted Money }
	running := map[Currency]runningCash{}
	for _, r := range book.CashBalances { // snapshot order: channel, currency
		g := groups[r.Channel]
		if g == nil {
			g = get(r.Channel)
			g.CashValue = new(Money)
		}
		value := r.Amount
		if r.Currency != book.Currency && value != 0 {
			fx, ok := cashFX[r.Currency]
			if !ok {
				g.CashValue = nil
				continue
			}
			prior := running[r.Currency]
			native, err := AddMoney(prior.native, value)
			if err != nil {
				return nil, err
			}
			converted, err := ConvertMoney(native, fx.Rate)
			if err != nil {
				return nil, err
			}
			value = converted - prior.converted
			running[r.Currency] = runningCash{native, converted}
		}
		var err error
		if g.CashValue, err = addKnown(g.CashValue, &value); err != nil {
			return nil, err
		}
	}
	if len(book.CashBalances) == 0 && j.Cash != nil {
		// An account-wide anchor has no broker evidence, even if trades are named.
		get("").CashValue = copyMoney(&book.Cash)
	}
	books := brokerTradeBooks(j, book.Entries, book.AsOf)
	for _, item := range book.Items {
		if item.Quantity <= 0 {
			continue
		}
		// Some legacy unlabelled sells consumed named shares. Do not assign the
		// original (too large) named quantities or their values to any broker.
		cycle := books[item.Instrument.ID]
		if cycle == nil || cycle.quantity != item.Quantity {
			return nil, ErrCorrupt
		}
		native, base, remaining := copyMoney(item.MarketValue), copyMoney(item.AccountMarketValue), item.Quantity
		for _, channel := range slices.Sorted(maps.Keys(cycle.lots)) {
			b := cycle.lots[channel]
			if b.quantity <= 0 {
				continue
			}
			g := get(channel)
			h := StockChannelHolding{InstrumentID: item.Instrument.ID}
			if cycle.ambiguous {
				g.PositionsValue, g.Profit = nil, nil
				g.Holdings = append(g.Holdings, h)
				continue
			}
			quantity := b.quantity
			h.Quantity = &quantity
			var err error
			if h.MarketValue, err = takeChannelShare(native, b.quantity, remaining); err != nil {
				return nil, err
			}
			if h.AccountMarketValue, err = takeChannelShare(base, b.quantity, remaining); err != nil {
				return nil, err
			}
			remaining -= b.quantity
			positions, err := replayStocks(b.journal, b.entries, book.AsOf)
			if err != nil {
				return nil, err
			}
			m, err := metricsFor(positions[h.InstrumentID], h.MarketValue)
			if err != nil {
				return nil, err
			}
			h.Cost, h.Profit = m.Cost, m.Profit
			// The channel total is in the account currency, so each holding also
			// carries its converted profit and the two always agree.
			h.AccountProfit = h.Profit
			if h.AccountProfit != nil && item.Instrument.Currency != book.Currency {
				h.AccountProfit = nil
				if item.FX != nil {
					v, err := ConvertMoney(*h.Profit, item.FX.Rate)
					if err != nil {
						return nil, err
					}
					h.AccountProfit = &v
				}
			}
			if g.Profit, err = addKnown(g.Profit, h.AccountProfit); err != nil {
				return nil, err
			}
			if g.PositionsValue, err = addKnown(g.PositionsValue, h.AccountMarketValue); err != nil {
				return nil, err
			}
			g.Holdings = append(g.Holdings, h)
		}
	}
	out := make([]StockChannelSummary, 0, len(groups))
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		g := groups[name]
		v, err := addKnown(g.CashValue, g.PositionsValue)
		if err != nil {
			return nil, err
		}
		g.TotalAssets = v
		slices.SortStableFunc(g.Holdings, func(a, b StockChannelHolding) int {
			return compareChannelValue(a.AccountMarketValue, b.AccountMarketValue)
		})
		out = append(out, *g)
	}
	// Compare actual amounts, putting channels without a total after known ones.
	slices.SortStableFunc(out, func(a, b StockChannelSummary) int {
		return compareChannelValue(a.TotalAssets, b.TotalAssets)
	})
	return out, nil
}
