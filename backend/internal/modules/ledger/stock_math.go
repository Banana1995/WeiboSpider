package ledger

import (
	"errors"
	"math/big"
	"slices"
	"strconv"
)

var (
	ErrStockQuantity = errors.New("sell exceeds historical holdings")
	ErrStockCash     = errors.New("insufficient stock cash")
	ErrStockManaged  = errors.New("positions are managed by the stock journal")
)

type StockEntry struct {
	ID           string         `json:"id"`
	Channel      string         `json:"channel,omitempty"`
	Version      string         `json:"version"`
	Sequence     int64          `json:"sequence,string"`
	InstrumentID string         `json:"instrument_id"`
	Kind         string         `json:"kind"`
	Date         string         `json:"date"`
	Quantity     Quantity       `json:"quantity"`
	Price        Price          `json:"price"`
	Fee          Money          `json:"fee"`
	Amount       Money          `json:"amount"`
	FX           Rate           `json:"fx"`
	FXCurrency   Currency       `json:"fx_currency,omitempty"` // units received per unit of the trading currency
	Note         string         `json:"note"`
	Voided       bool           `json:"voided"`
	Event        *DividendEvent `json:"event,omitempty"`
	Closed       *StockClosed   `json:"closed,omitempty"`
	Override     bool           `json:"override,omitempty"`
	Opening      bool           `json:"opening,omitempty"`
	Subscription bool           `json:"subscription,omitempty"` // LOF buy at the broker's rounded NAV and actual debit.
	SettlementFX *FXQuote       `json:"settlement_fx,omitempty"`
	Cycle        string         `json:"cycle,omitempty"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

// A closed round is an immutable historical snapshot recorded from a broker
// statement. It is stored in stock_entries with kind="closed" but is not a
// trade: replay and cash calculations skip it, so it can coexist with a live
// position in the same instrument (for example another broker channel).
type StockClosedFlow struct {
	Kind     string   `json:"kind"`
	Date     string   `json:"date"`
	Price    Price    `json:"price"`
	Quantity Quantity `json:"quantity"`
	Fee      Money    `json:"fee"`
	Amount   Money    `json:"amount"`
	FX       Rate     `json:"fx"`
	Note     string   `json:"note,omitempty"`
}

type StockClosed struct {
	OpenedOn    string            `json:"opened_on"`
	ClosedOn    string            `json:"closed_on"`
	Quantity    Quantity          `json:"quantity"`
	Income      Money             `json:"income"`
	Expense     Money             `json:"expense"`
	Fees        Money             `json:"fees"`
	Profit      Money             `json:"profit"`
	ProfitRate  string            `json:"profit_rate"`
	HoldingDays int               `json:"holding_days,omitempty"`
	NewStock    bool              `json:"new_stock,omitempty"`
	Currency    Currency          `json:"currency,omitempty"`
	Flows       []StockClosedFlow `json:"flows"`
	Source      string            `json:"source,omitempty"`
}

type CashAnchor struct {
	Currency Currency `json:"currency,omitempty"`
	Amount   Money    `json:"amount"`
	Date     string   `json:"date"`
	Sequence int64    `json:"sequence,string"`
}

// OpeningPosition is a starting quantity per broker channel. Channel is empty
// for holdings imported before channels existed.
type OpeningPosition struct {
	InstrumentID string   `json:"instrument_id"`
	Channel      string   `json:"channel,omitempty"`
	Quantity     Quantity `json:"quantity"`
	ConfirmedOn  string   `json:"confirmed_on,omitempty"` // observed balance, not a purchase date
}

type StockJournal struct {
	HKLocalChannels  []string          `json:"hk_local_channels,omitempty"`
	DefaultChannel   string            `json:"default_channel,omitempty"`
	Version          string            `json:"version"`
	Openings         []OpeningPosition `json:"openings"`
	Cash             *CashAnchor       `json:"cash,omitempty"`
	CashBalances     []CashObservation `json:"cash_balances,omitempty"`
	StatementThrough string            `json:"statement_through,omitempty"` // Paid dividends through this date came from a complete broker statement.
}

// ChannelQuantity splits a holding by the broker account it is held in.
type ChannelQuantity struct {
	Channel  string   `json:"channel"`
	Quantity Quantity `json:"quantity"`
}
type StockMetrics struct {
	Cost            *Price  `json:"cost"`
	DilutedCost     *Price  `json:"diluted_cost"`
	Profit          *Money  `json:"profit"`
	ProfitRate      *string `json:"profit_rate"`
	TotalProfit     *Money  `json:"total_profit"`
	TotalRate       *string `json:"total_rate"`
	Dividends       Money   `json:"dividends"`
	Fees            Money   `json:"fees"`
	Tax             Money   `json:"tax"`
	PendingDividend Money   `json:"pending_dividend"`
}
type stockPosition struct {
	id                                    string
	quantity                              Quantity
	cycle                                 string
	known, allKnown                       bool
	buys, sells, dividends, taxes, fees   Money
	cycleBuys, cycleSells, cycleDividends Money
	cycleTaxes                            Money
	bought                                Quantity
	pending                               Money
	channels                              map[string]Quantity
}

// channel attributes quantity to a broker account; an empty name means the
// position was recorded without a channel.
func (p *stockPosition) channel(name string, delta Quantity) {
	if p.channels == nil {
		p.channels = map[string]Quantity{}
	}
	p.channels[name] += delta
}

func channelBreakdown(p *stockPosition) []ChannelQuantity {
	out := []ChannelQuantity{}
	if p == nil || len(p.channels) == 0 {
		return out
	}
	names := make([]string, 0, len(p.channels))
	for name := range p.channels {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if q := p.channels[name]; q != 0 {
			out = append(out, ChannelQuantity{name, q})
		}
	}
	return out
}

func addQuantity(a, b Quantity) (Quantity, error) {
	v, err := AddMoney(Money(a), Money(b))
	return Quantity(v), err
}

// Preserve the existing errors.Is contract while identifying the historical
// entry whose replay violates a quantity or cash invariant.
type stockRuleError struct {
	Cause                       error
	EntryID, InstrumentID, Date string
}

func (e *stockRuleError) Error() string { return e.Cause.Error() }
func (e *stockRuleError) Unwrap() error { return e.Cause }

func entryLess(a, b StockEntry) int {
	if a.Date != b.Date {
		if a.Date < b.Date {
			return -1
		}
		return 1
	}
	// Entitlements are fixed before trading on the ex-dividend date.
	if (a.Event != nil) != (b.Event != nil) {
		if a.Event != nil {
			return -1
		}
		return 1
	}
	if a.Sequence < b.Sequence {
		return -1
	}
	if a.Sequence > b.Sequence {
		return 1
	}
	return 0
}
func replayStocks(j StockJournal, entries []StockEntry, today string) (map[string]*stockPosition, error) {
	positions := map[string]*stockPosition{}
	for _, o := range j.Openings {
		p := positions[o.InstrumentID]
		if p == nil {
			p = &stockPosition{id: o.InstrumentID, cycle: "opening-" + o.InstrumentID}
			positions[o.InstrumentID] = p
		}
		p.quantity += o.Quantity
		p.channel(o.Channel, o.Quantity)
	}
	ordered := slices.Clone(entries)
	slices.SortFunc(ordered, entryLess)
	for _, e := range ordered {
		if e.Kind == "closed" {
			continue
		}
		p := positions[e.InstrumentID]
		if p == nil {
			p = &stockPosition{id: e.InstrumentID, known: true, allKnown: true}
			positions[e.InstrumentID] = p
		}
		if e.Voided || e.Date > today {
			continue
		}
		var err error
		switch e.Kind {
		case "buy":
			if p.quantity == 0 {
				p.cycle = e.ID
				p.known = true
				p.cycleBuys = 0
				p.cycleSells = 0
				p.cycleDividends = 0
				p.bought = 0
			}
			p.quantity, err = addQuantity(p.quantity, e.Quantity)
			if err != nil {
				return nil, err
			}
			p.bought, err = addQuantity(p.bought, e.Quantity)
			if err != nil {
				return nil, err
			}
			p.channel(e.Channel, e.Quantity)
			p.buys, err = AddMoney(p.buys, e.Amount)
			if err != nil {
				return nil, err
			}
			p.cycleBuys, err = AddMoney(p.cycleBuys, e.Amount)
		case "sell":
			if e.Channel != "" && p.channels[e.Channel] < e.Quantity {
				return nil, &stockRuleError{ErrStockQuantity, e.ID, e.InstrumentID, e.Date}
			}
			if e.Quantity > p.quantity {
				return nil, &stockRuleError{ErrStockQuantity, e.ID, e.InstrumentID, e.Date}
			}
			p.quantity -= e.Quantity
			p.channel(e.Channel, -e.Quantity)
			p.sells, err = AddMoney(p.sells, e.Amount)
			if err != nil {
				return nil, err
			}
			p.cycleSells, err = AddMoney(p.cycleSells, e.Amount)
		case "dividend":
			p.dividends, err = AddMoney(p.dividends, e.Amount)
			if err != nil {
				return nil, err
			}
			if e.Event == nil || e.Cycle == p.cycle {
				p.cycleDividends, err = AddMoney(p.cycleDividends, e.Amount)
				if err != nil {
					return nil, err
				}
			}
			if e.Event != nil && (e.Event.PayDate > today || e.FX == 0 && (j.Cash != nil && e.Event.PayDate > j.Cash.Date || len(j.CashBalances) > 0 && !nativeBShare(Instrument{Market: e.Event.Market, Code: e.Event.Code}) && e.Event.PayDate > j.earliestCash().Date)) {
				p.pending, err = AddMoney(p.pending, e.Amount)
			}
		case "tax":
			// Withholding tax is a cash outflow on top of the gross dividend; it
			// stays a separate figure so the dividend total can never go negative.
			p.taxes, err = AddMoney(p.taxes, e.Amount)
			if err != nil {
				return nil, err
			}
			if e.Cycle == p.cycle {
				p.cycleTaxes, err = AddMoney(p.cycleTaxes, e.Amount)
			}
		default:
			return nil, ErrCorrupt
		}
		// Trade amounts already include the fee. Track its lifetime total for
		// display without deducting it again from cash or profit.
		if err == nil && (e.Kind == "buy" || e.Kind == "sell") {
			p.fees, err = AddMoney(p.fees, e.Fee)
		}
		if err != nil {
			return nil, err
		}
	}
	return positions, nil
}

// The user's last explicit cash amount is the anchor, never inferred from a zero.
// Trades already covered by that dated balance do not get charged a second time.
func stockCash(j StockJournal, entries []StockEntry, today string) (Money, error) {
	if j.Cash == nil {
		return 0, nil
	}
	type flow struct {
		date                  string
		sequence              int64
		amount                Money
		entryID, instrumentID string
	}
	flows := []flow{}
	for _, e := range entries {
		if e.Voided || e.Opening || e.Kind == "closed" {
			continue
		}
		date := e.Date
		if e.Event != nil {
			date = e.Event.PayDate
		}
		if date > today || date < j.Cash.Date || date == j.Cash.Date && (e.Event != nil || e.Sequence <= j.Cash.Sequence) {
			continue
		}
		if e.FX == 0 {
			if e.Event != nil {
				continue
			}
			return 0, ErrFXUnavailable
		}
		if e.FXCurrency != "" && j.Cash.Currency != "" && e.FXCurrency != j.Cash.Currency {
			return 0, ErrFXUnavailable
		}
		amount, err := ConvertMoney(e.Amount, e.FX)
		if err != nil {
			return 0, err
		}
		if e.Kind == "buy" || e.Kind == "tax" {
			amount = -amount
		}
		flows = append(flows, flow{date, e.Sequence, amount, e.ID, e.InstrumentID})
	}
	slices.SortFunc(flows, func(a, b flow) int {
		if a.date < b.date {
			return -1
		}
		if a.date > b.date {
			return 1
		}
		if a.sequence < b.sequence {
			return -1
		}
		if a.sequence > b.sequence {
			return 1
		}
		return 0
	})
	cash := j.Cash.Amount
	for _, f := range flows {
		var err error
		cash, err = AddMoney(cash, f.amount)
		if err != nil {
			return 0, err
		}
		if cash < 0 {
			return 0, &stockRuleError{ErrStockCash, f.entryID, f.instrumentID, f.date}
		}
	}
	return cash, nil
}

func stockPercent(n, d Money) *string {
	if d <= 0 {
		return nil
	}
	s := new(big.Rat).Mul(new(big.Rat).SetFrac(big.NewInt(int64(n)), big.NewInt(int64(d))), big.NewRat(100, 1)).FloatString(2)
	if s == "-0.00" {
		s = "0.00"
	}
	return &s
}
func metricsFor(p *stockPosition, market *Money) (StockMetrics, error) {
	m := StockMetrics{Dividends: p.dividends, Fees: p.fees, Tax: p.taxes, PendingDividend: p.pending}
	if p.known && p.quantity > 0 && p.bought > 0 {
		cost, err := UnitCost(p.cycleBuys, p.bought)
		if err != nil {
			return m, err
		}
		m.Cost = &cost
		net, err := SubMoney(p.cycleBuys, p.cycleSells)
		if err != nil {
			return m, err
		}
		net, err = SubMoney(net, p.cycleDividends)
		if err != nil {
			return m, err
		}
		net, err = AddMoney(net, p.cycleTaxes)
		if err != nil {
			return m, err
		}
		diluted, err := UnitCost(net, p.quantity)
		if err != nil {
			return m, err
		}
		m.DilutedCost = &diluted
		if market != nil {
			// Round the amount once, not the displayed unit cost times the quantity.
			basis, err := roundedProduct(int64(p.cycleBuys), int64(p.quantity), int64(p.bought))
			if err != nil {
				return m, err
			}
			profit, err := SubMoney(*market, Money(basis))
			if err != nil {
				return m, err
			}
			m.Profit = &profit
			m.ProfitRate = stockPercent(profit, Money(basis))
		}
	}
	if p.quantity == 0 {
		zero := Money(0)
		market = &zero
	}
	if p.allKnown && market != nil {
		profit, err := SubMoney(*market, p.buys)
		if err != nil {
			return m, err
		}
		profit, err = AddMoney(profit, p.sells)
		if err != nil {
			return m, err
		}
		profit, err = AddMoney(profit, p.dividends)
		if err != nil {
			return m, err
		}
		profit, err = SubMoney(profit, p.taxes)
		if err != nil {
			return m, err
		}
		m.TotalProfit = &profit
		m.TotalRate = stockPercent(profit, p.buys)
	}
	return m, nil
}
func stockVersion(v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 || n == 9223372036854775807 || strconv.FormatInt(n, 10) != v {
		return 0, ErrOperation
	}
	return n, nil
}
