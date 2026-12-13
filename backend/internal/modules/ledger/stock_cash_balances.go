package ledger

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

// CashBalance is a broker's native currency amount, never an FX estimate.
type CashBalance struct {
	Channel  string   `json:"channel"`
	Currency Currency `json:"currency"`
	Amount   Money    `json:"amount"`
}

type CashBalanceInput struct {
	Channel  string   `json:"channel"`
	Currency Currency `json:"currency"`
	Amount   *Money   `json:"amount"` // missing is not zero
}

type CashObservation struct {
	CashBalance
	Date     string `json:"date"`
	Sequence int64  `json:"sequence,string"`
}

const maxCashBalances = 96

var errCashChannel = errors.New("missing channel cash balance")

type cashKey struct {
	channel  string
	currency Currency
}

func (b CashBalance) key() cashKey { return cashKey{b.Channel, b.Currency} }
func compareCash(a, b CashBalance) int {
	return cmp.Or(strings.Compare(a.Channel, b.Channel), cmp.Compare(a.Currency, b.Currency))
}

func validCashRows(rows []CashBalance) bool {
	if len(rows) > maxCashBalances {
		return false
	}
	for n, r := range rows {
		if !validChannelName(r.Channel) || !r.Currency.valid() || r.Amount < 0 || n > 0 && compareCash(rows[n-1], r) >= 0 {
			return false
		}
	}
	return true
}

func checkedCashInput(in []CashBalanceInput) ([]CashBalance, error) {
	if len(in) == 0 || len(in) > maxCashBalances {
		return nil, ErrOperation
	}
	rows := make([]CashBalance, len(in))
	for n, r := range in {
		if r.Amount == nil {
			return nil, ErrOperation
		}
		rows[n] = CashBalance{r.Channel, r.Currency, *r.Amount}
	}
	slices.SortFunc(rows, compareCash)
	if !validCashRows(rows) {
		return nil, ErrOperation
	}
	return rows, nil
}

// Only the supplied channel/currency pairs are observed again. In particular,
// changing one row must not mask a later correction to another row's trades.
func (j *StockJournal) observeCash(rows []CashBalance, date string, seq int64) error {
	points := make(map[cashKey]CashObservation, len(j.CashBalances)+len(rows))
	for _, p := range j.CashBalances {
		points[p.key()] = p
	}
	for _, r := range rows {
		points[r.key()] = CashObservation{r, date, seq}
	}
	if len(points) > maxCashBalances {
		return ErrOperation
	}
	j.CashBalances = make([]CashObservation, 0, len(points))
	for _, p := range points {
		j.CashBalances = append(j.CashBalances, p)
	}
	slices.SortFunc(j.CashBalances, func(a, b CashObservation) int { return compareCash(a.CashBalance, b.CashBalance) })
	j.Cash = nil // the first breakdown supersedes the old unsplit balance
	return nil
}

func (p CashObservation) covers(date string, seq int64, event bool) bool {
	return date < p.Date || date == p.Date && (event || seq <= p.Sequence)
}

func (j StockJournal) earliestCash() (p CashObservation) {
	for _, r := range j.CashBalances {
		if p.Date == "" || r.Date < p.Date || r.Date == p.Date && r.Sequence < p.Sequence {
			p = r
		}
	}
	return
}

// Mainland B shares settle in their trading currency. Hong Kong Connect uses
// the actual settlement FX already recorded on the trade. A market mark is
// never a substitute for a settlement instruction.
func nativeBShare(i Instrument) bool {
	return i.Market == "SZ" && strings.HasPrefix(i.Code, "200") || i.Market == "SH" && strings.HasPrefix(i.Code, "900")
}

func cashInCurrency(rows []CashBalance, currency Currency) (sum Money, err error) {
	for _, r := range rows {
		if r.Currency == currency {
			sum, err = AddMoney(sum, r.Amount)
			if err != nil {
				return
			}
		}
	}
	return
}

func foreignCashCurrencies(rows []CashBalance, base Currency) []Currency {
	var out []Currency
	for _, r := range rows {
		if r.Currency != base && r.Amount != 0 && !slices.Contains(out, r.Currency) {
			out = append(out, r.Currency)
		}
	}
	slices.Sort(out)
	return out
}

// Round once per currency, after adding all its channels. No write needs FX.
func cashValue(rows []CashBalance, base Currency, marks map[Currency]FXQuote) (Money, bool, error) {
	m, err := cashInCurrency(rows, base)
	if err != nil {
		return 0, false, err
	}
	for _, c := range foreignCashCurrencies(rows, base) {
		q, ok := marks[c]
		if !ok {
			return 0, false, nil
		}
		v, err := cashInCurrency(rows, c)
		if err == nil {
			v, err = ConvertMoney(v, q.Rate)
		}
		if err == nil {
			m, err = AddMoney(m, v)
		}
		if err != nil {
			return 0, false, err
		}
	}
	return m, true, nil
}

// For original scalar books keep the old rules exactly. For channel books the
// compatibility scalar is only the account-currency subtotal. Valuation adds
// the foreign currencies with its own timestamped FX evidence, outside writes.
func (st stockState) projectCash(today string) (Money, []CashBalance, error) {
	points := st.journal.CashBalances
	if len(points) == 0 {
		m, e := stockCash(st.journal, st.entries, today)
		if e != nil {
			return 0, nil, e
		}
		return reportingCash(m, nil, st.settlementTarget(nil), st.account.Currency)
	}
	rows := make([]CashBalance, len(points))
	indices := make(map[cashKey]int, len(points))
	first := st.journal.earliestCash()
	for n, p := range points {
		rows[n] = p.CashBalance
		indices[p.key()] = n
	}
	type movement struct {
		date           string
		seq            int64
		index          int
		amount         Money
		id, instrument string
	}
	var moves []movement
	for _, e := range st.entries {
		if e.Voided || e.Opening || e.Kind == "closed" {
			continue
		}
		date := e.Date
		if e.Event != nil {
			date = e.Event.PayDate
		}
		if date > today || first.covers(date, e.Sequence, e.Event != nil) {
			continue
		}
		i := st.instruments[e.InstrumentID]
		currency := st.settlementTarget(&e)
		if nativeBShare(i) {
			currency = i.Currency
		}
		if idx, ok := indices[cashKey{e.Channel, currency}]; ok && points[idx].covers(date, e.Sequence, e.Event != nil) {
			continue
		}
		amount := e.Amount
		if i.Currency != currency {
			if e.FX == 0 && e.Event != nil {
				continue
			} else if e.FX == 0 {
				return 0, nil, ErrFXUnavailable
			} else {
				var err error
				amount, err = ConvertMoney(amount, e.FX)
				if err != nil {
					return 0, nil, err
				}
			}
		}
		if e.Kind == "buy" || e.Kind == "tax" {
			amount = -amount
		}
		parts := []cashPart{{Channel: e.Channel, Amount: amount}}
		if e.Event != nil && e.Channel == "" && !e.Override {
			var err error
			parts, err = st.dividendCashParts(e, amount, today)
			if err != nil {
				return 0, nil, err
			}
		}
		for _, part := range parts {
			idx, ok := indices[cashKey{part.Channel, currency}]
			if !ok {
				return 0, nil, &stockRuleError{errCashChannel, e.ID, e.InstrumentID, date}
			}
			if !points[idx].covers(date, e.Sequence, e.Event != nil) {
				moves = append(moves, movement{date, e.Sequence, idx, part.Amount, e.ID, e.InstrumentID})
			}
		}
	}
	slices.SortStableFunc(moves, func(a, b movement) int { return cmp.Or(strings.Compare(a.date, b.date), cmp.Compare(a.seq, b.seq)) })
	for _, f := range moves {
		r := &rows[f.index]
		var err error
		r.Amount, err = AddMoney(r.Amount, f.amount)
		if err != nil {
			return 0, nil, err
		}
		if r.Amount < 0 {
			return 0, nil, &stockRuleError{ErrStockCash, f.id, f.instrument, f.date}
		}
	}
	sum, err := cashInCurrency(rows, st.account.Currency)
	return sum, rows, err
}

type cashPart struct {
	Channel  string   `json:"channel"`
	Quantity Quantity `json:"quantity"`
	Amount   Money    `json:"amount"`
}

func (st stockState) cashCovered(e StockEntry) bool {
	c := st.settlementTarget(&e)
	i := st.instruments[e.InstrumentID]
	if nativeBShare(i) {
		c = i.Currency
	}
	p := st.journal.earliestCash()
	for _, row := range st.journal.CashBalances {
		if row.Channel == e.Channel && row.Currency == c {
			p = row
			break
		}
	}
	date := e.Date
	if e.Event != nil {
		date = e.Event.PayDate
	}
	return p.covers(date, e.Sequence, e.Event != nil)
}

// Automatic dividends use the entitled shares on the record date, not today's
// channel weights. Allocate in cents with a final remainder to conserve cash.
func (st stockState) dividendCashParts(e StockEntry, amount Money, today string) ([]cashPart, error) {
	cut := e.Event.RecordDate
	if e.Event.Market == "HK" {
		cut = e.Event.ExDate
	}
	var trades []StockEntry
	for _, t := range st.entries {
		if t.InstrumentID == e.InstrumentID && (t.Kind == "buy" || t.Kind == "sell") && (t.Date < cut || e.Event.Market != "HK" && t.Date == cut) {
			trades = append(trades, t)
		}
	}
	positions, err := replayStocks(st.journal, trades, today)
	if err != nil {
		return nil, err
	}
	p := positions[e.InstrumentID]
	if p == nil || p.quantity != e.Quantity || p.quantity <= 0 {
		return nil, errCashChannel
	}
	var out []cashPart
	left, qty := amount, p.quantity
	for _, c := range channelBreakdown(p) {
		if c.Quantity <= 0 || c.Quantity > qty {
			return nil, errCashChannel
		}
		a, err := AllocateCost(left, c.Quantity, qty)
		if err != nil {
			return nil, err
		}
		out = append(out, cashPart{Channel: c.Channel, Quantity: c.Quantity, Amount: a})
		left -= a
		qty -= c.Quantity
	}
	if qty != 0 {
		return nil, errCashChannel
	}
	return out, nil
}

// Use the same entitlement and rounding as cash settlement, but split the
// displayed security-currency amount. No cash anchor is needed for this view.
func (st stockState) dividendChannels(today string) map[string][]cashPart {
	var byEntry map[string][]cashPart
	for _, e := range st.entries {
		if e.Voided || e.Event == nil || e.Override || e.Channel != "" {
			continue
		}
		parts, err := st.dividendCashParts(e, e.Amount, today)
		if err != nil || len(parts) == 0 || len(parts) == 1 && parts[0].Channel == "" {
			continue // Don't guess a split when historical shares cannot be verified.
		}
		if byEntry == nil {
			byEntry = make(map[string][]cashPart)
		}
		byEntry[e.ID] = parts
	}
	return byEntry
}
