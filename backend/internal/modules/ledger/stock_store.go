package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

const maxStockEntries = 10000
const maxStockOpenings = 200

type StockInput struct {
	InstrumentID string       `json:"instrument_id"`
	Channel      string       `json:"channel,omitempty"`
	Kind         string       `json:"kind"`
	Date         string       `json:"date"`
	Quantity     Quantity     `json:"quantity"`
	Price        Price        `json:"price"`
	Fee          Money        `json:"fee"`
	Amount       Money        `json:"amount"`
	FX           Rate         `json:"fx"`
	Note         string       `json:"note"`
	Closed       *StockClosed `json:"closed,omitempty"`
	Subscription bool         `json:"subscription,omitempty"`
}
type StockOpening struct {
	Instrument instrumentJSON `json:"instrument"`
	Channel    string         `json:"channel,omitempty"`
	Quantity   Quantity       `json:"quantity"`
}
type StockCommand struct {
	entryNote       *string            // MCP-only metadata operation; never decode a replacement trade for it.
	statementProof  *statementRow      // Original broker row for the creation audit, not the visible note.
	BrokerChannel   string             `json:"broker_channel,omitempty"`
	Action          string             `json:"action"`
	ExpectedVersion string             `json:"expected_version"`
	ID              string             `json:"id,omitempty"`
	Entry           *StockInput        `json:"entry,omitempty"`
	Security        *instrumentJSON    `json:"security,omitempty"`
	Cash            *Money             `json:"cash,omitempty"`
	CashBalances    []CashBalanceInput `json:"cash_balances,omitempty"`
	HKLocalChannels []string           `json:"hk_local_channels,omitempty"`
	Openings        []StockOpening     `json:"openings,omitempty"`
	ReplaceOpening  bool               `json:"replace_opening,omitempty"`
}
type StockWriteResult struct {
	AccountID string `json:"account_id"`
	Version   string `json:"version"`
	ID        string `json:"id"`
	Action    string `json:"action"`
}
type stockState struct {
	account     AccountInfo
	current     CurrentHoldings
	journal     StockJournal
	journalRaw  string
	entries     []StockEntry
	instruments map[string]Instrument
}

func (st stockState) version() string {
	if st.current.Snapshot == nil {
		return "0"
	}
	return st.current.Snapshot.Version
}

func readStockState(ctx context.Context, tx *sql.Tx, id string) (stockState, error) {
	st := stockState{entries: []StockEntry{}, instruments: map[string]Instrument{}}
	var err error
	st.account, err = readAccountInfo(ctx, tx, id)
	if err != nil {
		return st, err
	}
	history, err := loadDenominations(ctx, tx, id)
	if err != nil {
		return st, err
	}
	st.current, err = readCurrentHoldingsRaw(ctx, tx, id)
	if err != nil {
		return st, err
	}
	var audited string
	var version, journalAudit int64
	var journalKey string
	err = tx.QueryRowContext(ctx, `SELECT j.version,j.payload,coalesce(a.after_json,''),j.audit_id,coalesce(a.correlation_id,'') FROM stock_journals j LEFT JOIN audit_log a ON a.id=j.audit_id AND a.entity_type='stock_journal' AND a.entity_id=j.account_id AND a.account_id=j.account_id AND a.version=j.version WHERE j.account_id=?`, id).Scan(&version, &st.journalRaw, &audited, &journalAudit, &journalKey)
	if errors.Is(err, sql.ErrNoRows) {
		st.journal = StockJournal{Version: "0", Openings: []OpeningPosition{}}
		if s := st.current.Snapshot; s != nil {
			st.journal.Openings = make([]OpeningPosition, 0, len(s.Positions))
			for _, p := range s.Positions {
				st.journal.Openings = append(st.journal.Openings, OpeningPosition{InstrumentID: p.InstrumentID, Quantity: p.Quantity})
			}
			if s.Cash > 0 {
				saved, err := time.Parse(time.RFC3339Nano, s.SavedAt)
				if err != nil {
					return st, ErrCorrupt
				}
				id, e := positiveInteger(st.current.AuditID)
				if e != nil {
					return st, e
				}
				st.journal.Cash = &CashAnchor{Currency: history.at(id, "", st.account.Currency), Amount: s.Cash, Date: saved.In(fxBeijing).Format(time.DateOnly)}
			}
		}
	} else if err != nil {
		return st, err
	} else if st.journalRaw != audited || decodeReceipt(st.journalRaw, &st.journal) != nil || st.journal.Version != strconv.FormatInt(version, 10) || st.journal.Openings == nil {
		return st, ErrCorrupt
	}
	if a := st.journal.Cash; a != nil && (a.Amount < 0 || !validDate(a.Date) || a.Sequence < 0) {
		return st, ErrCorrupt
	}
	if a := st.journal.Cash; a != nil {
		if a.Currency == "" {
			a.Currency = history.at(journalAudit, journalKey, st.account.Currency)
		}
		if !a.Currency.valid() {
			return st, ErrCorrupt
		}
	}
	if st.current.Snapshot != nil {
		aid, e := positiveInteger(st.current.AuditID)
		if e != nil {
			return st, e
		}
		st.current, e = holdingsAtCurrency(st.current, history.at(aid, journalKey, st.account.Currency), st.account.Currency)
		if e != nil {
			return st, e
		}
	}
	if rows := st.journal.CashBalances; len(rows) > 0 {
		if len(rows) > maxCashBalances || st.journal.Cash != nil {
			return st, ErrCorrupt
		}
		for n, p := range rows {
			if !validDate(p.Date) || p.Sequence < 0 || !validChannelName(p.Channel) || !p.Currency.valid() || p.Amount < 0 || n > 0 && compareCash(rows[n-1].CashBalance, p.CashBalance) >= 0 {
				return st, ErrCorrupt
			}
		}
	}
	if !st.journal.validHKLocalChannels() || st.journal.DefaultChannel != "" && !validChannelName(st.journal.DefaultChannel) || st.journal.StatementThrough != "" && !validDate(st.journal.StatementThrough) {
		return st, ErrCorrupt
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.sequence,e.version,e.payload,coalesce(a.after_json,''),e.audit_id,coalesce(a.correlation_id,'') FROM stock_entries e LEFT JOIN audit_log a ON a.id=e.audit_id AND a.entity_type='stock_entry' AND a.account_id=e.account_id AND a.entity_id=e.id AND a.version=e.version WHERE e.account_id=? ORDER BY e.sequence LIMIT ?`, id, maxStockEntries+1)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var e StockEntry
		var eid, payload, proof string
		var seq, v int64
		var aid int64
		var key string
		if err = rows.Scan(&eid, &seq, &v, &payload, &proof, &aid, &key); err != nil {
			break
		}
		if payload != proof || decodeReceipt(payload, &e) != nil || e.ID != eid || e.Sequence != seq || e.Version != strconv.FormatInt(v, 10) || !validStockEntry(e) {
			err = ErrCorrupt
			break
		}
		if e.Kind != "closed" && e.FXCurrency == "" {
			e.FXCurrency = history.at(aid, key, st.account.Currency)
			if e.SettlementFX != nil {
				e.FXCurrency = e.SettlementFX.Quote
			}
		}
		if e.Closed != nil && e.Closed.Currency == "" {
			e.Closed.Currency = history.at(aid, key, st.account.Currency)
		}
		st.entries = append(st.entries, e)
	}
	rowErr := rows.Err()
	rows.Close()
	if err != nil {
		return st, err
	}
	if rowErr != nil {
		return st, rowErr
	}
	if len(st.entries) > maxStockEntries {
		return st, ErrOperation
	}
	ids := map[string]bool{}
	openings := map[string]bool{}
	for _, p := range st.journal.Openings {
		key := p.InstrumentID + "\x00" + p.Channel
		if p.Quantity <= 0 || !validID(p.InstrumentID) || openings[key] || p.Channel != "" && !validChannelName(p.Channel) || p.ConfirmedOn != "" && !validDate(p.ConfirmedOn) {
			return st, ErrCorrupt
		}
		openings[key] = true
		ids[p.InstrumentID] = true
	}
	for _, e := range st.entries {
		ids[e.InstrumentID] = true
	}
	for id := range ids {
		i, err := holdingInstrument(ctx, tx, id)
		if err != nil {
			return st, err
		}
		st.instruments[id] = i
	}
	return st, nil
}

func validStockEntry(e StockEntry) bool {
	if e.FXCurrency != "" && (!e.FXCurrency.valid() || e.SettlementFX != nil && e.SettlementFX.Quote != e.FXCurrency) {
		return false
	}
	if !validID(e.ID) || !validID(e.InstrumentID) || !validDate(e.Date) || e.Sequence <= 0 || e.Fee < 0 || e.Amount < 0 || e.FX < 0 || len(e.Note) > 2000 {
		return false
	}
	if _, err := positiveInteger(e.Version); err != nil {
		return false
	}
	if e.Event != nil && (e.Kind != "dividend" || !e.Event.valid() || e.Date != e.Event.ExDate || !validID(e.Cycle)) {
		return false
	}
	if e.Subscription {
		return e.Kind == "buy" && validSubscription(e.Quantity, e.Price, e.Fee, e.Amount)
	}
	if e.Kind == "closed" {
		return e.Closed != nil && e.Closed.valid() && e.Event == nil && e.Quantity == 0 && e.Price == 0 && e.Fee == 0 && e.Amount == 0
	}
	if e.Kind == "dividend" || e.Kind == "tax" {
		return e.Quantity >= 0 && e.Price >= 0 && e.Fee == 0
	}
	if e.Kind != "buy" && e.Kind != "sell" || e.Quantity <= 0 || e.Price <= 0 {
		return false
	}
	amount, err := TradeAmount(e.Quantity, e.Price)
	if err != nil {
		return false
	}
	if e.Kind == "buy" {
		amount, err = AddMoney(amount, e.Fee)
	} else {
		amount, err = SubMoney(amount, e.Fee)
	}
	return err == nil && amount >= 0 && amount == e.Amount
}

func (c StockClosed) valid() bool {
	if !validDate(c.OpenedOn) || !validDate(c.ClosedOn) || c.OpenedOn > c.ClosedOn || c.Quantity < 0 || c.Income < 0 || c.Expense < 0 || c.Fees < 0 || c.HoldingDays < 0 {
		return false
	}
	if c.Currency != "" && !c.Currency.valid() {
		return false
	}
	if c.ProfitRate == "" || len(c.ProfitRate) > 24 {
		return false
	}
	if _, err := strconv.ParseFloat(c.ProfitRate, 64); err != nil {
		return false
	}
	if len(c.Flows) > 1000 || c.Source != "" && len(c.Source) > 200 {
		return false
	}
	for _, f := range c.Flows {
		if !validDate(f.Date) || f.Date < c.OpenedOn || f.Date > c.ClosedOn || f.Price < 0 || f.Quantity < 0 || f.Fee < 0 || f.Amount < 0 || f.FX < 0 || len(f.Note) > 500 {
			return false
		}
		switch f.Kind {
		case "buy", "sell":
			if f.Quantity <= 0 || f.Price <= 0 {
				return false
			}
		case "dividend":
			if f.Quantity != 0 {
				return false
			}
		case "tax":
			if f.Quantity != 0 || f.Price != 0 || f.Fee != 0 || f.Amount <= 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func putStockEntry(ctx context.Context, tx *sql.Tx, account, key, source, stamp string, next *StockEntry, previous *StockEntry) error {
	return putStockEntryWithProof(ctx, tx, account, key, source, stamp, next, previous, nil)
}

func putStockEntryWithProof(ctx context.Context, tx *sql.Tx, account, key, source, stamp string, next, previous *StockEntry, proof *statementRow) error {
	var before any
	version := int64(1)
	if previous != nil {
		var raw string
		if err := tx.QueryRowContext(ctx, `SELECT payload FROM stock_entries WHERE account_id=? AND id=?`, account, next.ID).Scan(&raw); err != nil {
			return err
		}
		before = json.RawMessage(raw)
		v, err := positiveInteger(previous.Version)
		if err != nil || v == 9223372036854775807 {
			return ErrPrecision
		}
		version = v + 1
		next.Sequence = previous.Sequence
		next.CreatedAt = previous.CreatedAt
	} else {
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM stock_entries`).Scan(&next.Sequence); err != nil {
			return err
		}
		next.CreatedAt = stamp
	}
	next.Version = strconv.FormatInt(version, 10)
	next.UpdatedAt = stamp
	if !validStockEntry(*next) {
		return ErrOperation
	}
	action := "create"
	if previous != nil {
		action = "replace"
	}
	if next.Voided {
		action = "void"
	}
	audit, err := appendAudit(ctx, tx, key, action, "stock_entry", next.ID, account, version, stamp, source, before, next, proof)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if previous == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO stock_entries(sequence,account_id,id,version,audit_id,payload) VALUES(?,?,?,?,?,?)`, next.Sequence, account, next.ID, version, audit, string(raw))
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE stock_entries SET version=?,audit_id=?,payload=? WHERE account_id=? AND id=?`, version, audit, string(raw), account, next.ID)
	}
	return constraintError(err)
}

func saveStockProjection(ctx context.Context, tx *sql.Tx, st *stockState, key, source, today, stamp string) (int64, error) {
	positions, err := replayStocks(st.journal, st.entries, today)
	if err != nil {
		return 0, err
	}
	if len(positions) > 200 {
		return 0, ErrOperation
	}
	cash, balances, err := st.projectCash(today)
	if err != nil {
		return 0, err
	}
	v, err := stockVersion(st.version())
	if err != nil {
		return 0, err
	}
	next := HoldingsSnapshot{Version: strconv.FormatInt(v+1, 10), SavedAt: stamp, Cash: cash, CashBalances: balances, Positions: []CurrentPosition{}}
	for id, p := range positions {
		if p.quantity > 0 {
			next.Positions = append(next.Positions, CurrentPosition{id, p.quantity})
		}
	}
	slices.SortFunc(next.Positions, func(a, b CurrentPosition) int { return strings.Compare(a.InstrumentID, b.InstrumentID) })
	if !next.valid() {
		return 0, ErrCorrupt
	}
	var before any
	action := "create"
	if st.current.Snapshot != nil {
		raw, e := readCurrentHoldingsRaw(ctx, tx, st.account.ID)
		if e != nil {
			return 0, e
		}
		before = raw.Snapshot
		action = "replace"
	}
	audit, err := appendAudit(ctx, tx, key, action, "current_holdings", st.account.ID, st.account.ID, v+1, stamp, source, before, next, nil)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return 0, err
	}
	if st.current.Snapshot == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO current_holdings(account_id,version,audit_id,payload) VALUES(?,?,?,?)`, st.account.ID, v+1, audit, string(raw))
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE current_holdings SET version=?,audit_id=?,payload=? WHERE account_id=?`, v+1, audit, string(raw), st.account.ID)
	}
	if err != nil {
		return 0, err
	}
	st.current.Snapshot = &next
	jv, err := stockVersion(st.journal.Version)
	if err != nil {
		return 0, err
	}
	st.journal.Version = strconv.FormatInt(jv+1, 10)
	before = nil
	action = "create"
	if st.journalRaw != "" {
		before = json.RawMessage(st.journalRaw)
		action = "replace"
	}
	ja, err := appendAudit(ctx, tx, key, action, "stock_journal", st.account.ID, st.account.ID, jv+1, stamp, source, before, st.journal, nil)
	if err != nil {
		return 0, err
	}
	jraw, err := json.Marshal(st.journal)
	if err != nil {
		return 0, err
	}
	if st.journalRaw == "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO stock_journals(account_id,version,audit_id,payload) VALUES(?,?,?,?)`, st.account.ID, jv+1, ja, string(jraw))
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE stock_journals SET version=?,audit_id=?,payload=? WHERE account_id=?`, jv+1, ja, string(jraw), st.account.ID)
	}
	return audit, err
}

func (s *Store) WriteStock(ctx context.Context, account, key string, c StockCommand) (json.RawMessage, error) {
	if c.CashBalances != nil && (len(c.CashBalances) == 0 || c.Cash != nil || c.Action != "cash") {
		return nil, ErrOperation
	}
	if !validID(account) || !validID(key) {
		return nil, ErrOperation
	}
	if _, err := stockVersion(c.ExpectedVersion); err != nil {
		return nil, err
	}
	intent, err := json.Marshal(struct {
		Account string
		Command StockCommand
	}{account, c})
	if err != nil {
		return nil, err
	}
	// Freeze the caller's draft before acquiring the transaction.
	var frozen struct {
		Account string
		Command StockCommand
	}
	if json.Unmarshal(intent, &frozen) != nil {
		return nil, ErrOperation
	}
	c = frozen.Command
	var result json.RawMessage
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		receipt, found, err := loadReceipt(ctx, tx, key, "stock_command", string(intent))
		if err != nil {
			return err
		}
		if found {
			var saved StockWriteResult
			var proof string
			if decodeReceipt(receipt.Response, &saved) != nil || saved.AccountID != account || saved.ID != c.ID || saved.Action != c.Action {
				return ErrCorrupt
			}
			if err := tx.QueryRowContext(ctx, `SELECT after_json FROM audit_log WHERE id=? AND entity_type='stock_command' AND account_id=? AND correlation_id=?`, receipt.AuditID, account, key).Scan(&proof); err != nil || proof != receipt.Response {
				return ErrCorrupt
			}
			result = json.RawMessage(receipt.Response)
			return nil
		}
		change, err := s.applyStockCommandTx(ctx, tx, account, key, c)
		if err != nil {
			return err
		}
		out := StockWriteResult{account, change.After.version(), c.ID, c.Action}
		audit, err := appendAudit(ctx, tx, key, c.Action, "stock_command", key, account, 1, change.Stamp, "human", nil, out, nil)
		if err != nil {
			return err
		}
		result, err = json.Marshal(out)
		if err != nil {
			return err
		}
		return saveReceipt(ctx, tx, key, "stock_command", string(intent), string(result), audit)
	})
	return result, err
}

// Both transports own their receipt format; all financial mutations share this
// transaction kernel. It never opens another transaction or calls a provider.
type stockMutation struct {
	Before, After stockState
	Date, Stamp   string
}

// ensureStockInstrument mirrors the immutable catalog rules for securities first
// seen by a command. Callers already validated the instrument shape.
func ensureStockInstrument(ctx context.Context, tx *sql.Tx, key string, st *stockState, account, stamp string, in instrumentJSON) error {
	i := Instrument{ID: in.ID, Market: in.Market, Code: in.Code, Name: in.Name, Currency: in.Currency}
	if _, code := quoteSymbol(i); code != "" || !validID(i.ID) || !validText(i.Name) {
		return ErrOperation
	}
	for _, existing := range st.instruments {
		if existing.Market == i.Market && existing.Code == i.Code && existing.ID != i.ID {
			return ErrConflict
		}
	}
	stored, err := holdingInstrument(ctx, tx, i.ID)
	if errors.Is(err, ErrNotFound) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO instruments(id,market,code,name,currency) VALUES(?,?,?,?,?)`, i.ID, i.Market, i.Code, i.Name, i.Currency); err != nil {
			return err
		}
		if _, err := appendAudit(ctx, tx, key, "create", "instrument", i.ID, account, 1, stamp, "human", nil, in, nil); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if stored != i {
		return ErrConflict
	}
	st.instruments[i.ID] = i
	return nil
}

func (s *Store) applyStockCommandTx(ctx context.Context, tx *sql.Tx, account, key string, c StockCommand) (stockMutation, error) {
	var change stockMutation
	err := func() error {
		st, err := readStockState(ctx, tx, account)
		if err != nil {
			return err
		}
		if st.version() != c.ExpectedVersion {
			return ErrVersion
		}
		today, stamp, err := s.cutoff()
		if err != nil {
			return err
		}
		change.Before = st
		change.Before.entries = slices.Clone(st.entries)
		change.Before.journal.Openings = slices.Clone(st.journal.Openings)
		change.Date, change.Stamp = today, stamp
		if c.Security != nil {
			if c.Action != "create" || c.Entry == nil || c.Entry.InstrumentID != c.Security.ID {
				return ErrOperation
			}
			if err := ensureStockInstrument(ctx, tx, key, &st, account, stamp, *c.Security); err != nil {
				return err
			}
		}
		if c.CashBalances != nil && c.Action != "cash" || len(c.HKLocalChannels) > 0 && c.CashBalances == nil {
			return ErrOperation
		}
		if c.BrokerChannel != "" && c.Action != brokerChannelAction {
			return ErrOperation
		}
		if (c.entryNote != nil) != (c.Action == setNoteAction) || c.statementProof != nil && c.Action != "create" {
			return ErrOperation
		}
		switch c.Action {
		case brokerChannelAction:
			if c.ID != "" || c.Entry != nil || c.Cash != nil || c.Openings != nil || c.ReplaceOpening {
				return ErrOperation
			}
			if err := assignBrokerChannel(ctx, tx, &st, key, stamp, c.BrokerChannel); err != nil {
				return err
			}
		case "cash":
			if (c.Cash == nil) == (c.CashBalances == nil) || c.Entry != nil || c.ID != "" || c.ReplaceOpening || len(c.Openings) > 0 {
				return ErrOperation
			}
			var sequence int64
			for _, e := range st.entries {
				sequence = max(sequence, e.Sequence)
			}
			if c.CashBalances != nil {
				rows, err := checkedCashInput(c.CashBalances)
				if err != nil {
					return err
				}
				if err := st.registerHKLocalChannels(c.HKLocalChannels, rows); err != nil {
					return err
				}
				if err := st.journal.observeCash(rows, today, sequence); err != nil {
					return err
				}
			} else {
				if *c.Cash < 0 || len(st.journal.CashBalances) > 0 {
					return ErrOperation
				}
				st.journal.Cash = &CashAnchor{Currency: st.account.Currency, Amount: *c.Cash, Date: today, Sequence: sequence}
			}
		case "openings":
			if c.Entry != nil || c.Cash != nil || c.ID != "" || c.ReplaceOpening || len(c.Openings) == 0 || len(c.Openings) > maxStockOpenings {
				return ErrOperation
			}
			next := make([]OpeningPosition, 0, len(c.Openings))
			seen := map[string]bool{}
			existing := map[string]OpeningPosition{}
			for _, p := range st.journal.Openings {
				existing[p.InstrumentID+"\x00"+p.Channel] = p
			}
			for _, o := range c.Openings {
				o.Channel = st.journal.brokerChannel(o.Channel)
				key := o.Instrument.ID + "\x00" + o.Channel
				if !validID(o.Instrument.ID) || o.Quantity <= 0 || seen[key] || o.Channel != "" && !validChannelName(o.Channel) {
					return ErrOperation
				}
				// A security with recorded trades already carries its own quantity;
				// a new opening for it would be counted twice. Re-submitting the
				// opening it already had is how the rest of the list survives.
				kept, ok := existing[key]
				if (!ok || kept.Quantity != o.Quantity) && slices.ContainsFunc(st.entries, func(e StockEntry) bool { return !e.Voided && e.InstrumentID == o.Instrument.ID }) {
					return ErrOperation
				}
				if err := ensureStockInstrument(ctx, tx, key, &st, account, stamp, o.Instrument); err != nil {
					return err
				}
				seen[key] = true
				if !ok || kept.Quantity != o.Quantity || kept.ConfirmedOn == "" {
					kept = OpeningPosition{InstrumentID: o.Instrument.ID, Channel: o.Channel, Quantity: o.Quantity, ConfirmedOn: today}
				}
				next = append(next, kept)
			}
			slices.SortFunc(next, func(a, b OpeningPosition) int {
				if a.InstrumentID != b.InstrumentID {
					return strings.Compare(a.InstrumentID, b.InstrumentID)
				}
				return strings.Compare(a.Channel, b.Channel)
			})
			st.journal.Openings = next
		case "clear_opening":
			if !validID(c.ID) || c.Entry != nil || c.Cash != nil {
				return ErrOperation
			}
			oldLen := len(st.journal.Openings)
			st.journal.Openings = slices.DeleteFunc(st.journal.Openings, func(p OpeningPosition) bool { return p.InstrumentID == c.ID })
			if len(st.journal.Openings) == oldLen {
				return ErrNotFound
			}
		case "create", "replace", "void", setNoteAction:
			if !validID(c.ID) || c.Cash != nil {
				return ErrOperation
			}
			index := slices.IndexFunc(st.entries, func(e StockEntry) bool { return e.ID == c.ID })
			var previous *StockEntry
			next := StockEntry{ID: c.ID}
			if c.Action == "create" {
				if index >= 0 {
					return ErrConflict
				}
				if len(st.entries) >= maxStockEntries {
					return ErrOperation
				}
			} else {
				if index < 0 {
					return ErrNotFound
				}
				old := st.entries[index]
				previous = &old
				next = old
				if old.Voided {
					return ErrVoided
				}
				if c.ReplaceOpening {
					return ErrOperation
				}
			}
			if c.Action == setNoteAction {
				if c.Entry != nil || c.Openings != nil || !mcpText(*c.entryNote, 2000, false) {
					return ErrOperation
				}
				next.Note = *c.entryNote
			} else if c.Action == "void" {
				if c.Entry != nil {
					return ErrOperation
				}
				next.Voided = true
				next.Override = true
			} else {
				if c.Entry == nil {
					return ErrOperation
				}
				in := *c.Entry
				in.Channel = st.journal.brokerChannel(in.Channel)
				i, ok := st.instruments[in.InstrumentID]
				if !ok {
					return ErrOperation
				}
				target := st.channelSettlement(i, in.Channel, previous)
				if !validDate(in.Date) || in.Date > today || in.Fee < 0 || len(in.Note) > 2000 || in.FX < 0 || in.Kind != "closed" && i.Currency == target && in.FX != 100000000 {
					return ErrOperation
				}
				covered := st.journal.Cash == nil || c.ReplaceOpening || next.Opening
				if a := st.journal.Cash; a != nil {
					covered = covered || in.Date < a.Date || in.Date == a.Date && previous != nil && previous.Sequence <= a.Sequence
				}
				if !covered && in.FX == 0 && in.Kind != "closed" {
					return ErrOperation
				}
				if previous != nil && in.InstrumentID != previous.InstrumentID {
					return ErrOperation
				}
				if next.Event != nil && (in.Kind != "dividend" || in.Date != next.Event.ExDate) {
					return ErrOperation
				}
				if next.Event != nil && in.FX == 0 && !(len(st.journal.CashBalances) > 0 && nativeBShare(i)) {
					return ErrOperation
				}
				if in.Channel != "" && !validChannelName(in.Channel) {
					return ErrOperation
				}
				next.InstrumentID = in.InstrumentID
				next.Channel = in.Channel
				next.Kind = in.Kind
				next.Date = in.Date
				next.Quantity = in.Quantity
				next.Price = in.Price
				next.Fee = in.Fee
				next.FX = in.FX
				if in.Kind != "closed" {
					next.FXCurrency = target
				}
				next.Note = strings.TrimSpace(in.Note)
				next.Closed = in.Closed
				if previous != nil && previous.Subscription && !in.Subscription {
					// Never turn a rounded NAV and actual debit into an ordinary computed buy on edit.
					return ErrOperation
				}
				next.Subscription = in.Subscription
				if in.Subscription && (in.Kind != "buy" || !isSubscriptionFund(i.Market, i.Code) || !validSubscription(in.Quantity, in.Price, in.Fee, in.Amount)) {
					return ErrOperation
				}
				if in.Kind == "dividend" {
					if in.Amount <= 0 || in.Fee != 0 || in.Price != 0 || in.Quantity != 0 && (previous == nil || !previous.Override) {
						return ErrOperation
					}
					next.Amount = in.Amount
					if next.Event == nil {
						for _, e := range st.entries {
							if !e.Voided && e.ID != next.ID && e.InstrumentID == in.InstrumentID && e.Event != nil && sameDividendChannel(e.Channel, in.Channel) && e.Event.matchesPaymentDate(in.Date) {
								return ErrConflict
							}
						}
					}
				} else if in.Kind == "tax" {
					if in.Amount <= 0 || in.Fee != 0 || in.Quantity != 0 || in.Price != 0 {
						return ErrOperation
					}
					next.Amount = in.Amount
				} else if in.Kind == "closed" {
					if in.Closed == nil || in.Quantity != 0 || in.Price != 0 || in.Fee != 0 || in.Amount != 0 {
						return ErrOperation
					}
					next.Amount = 0
				} else if in.Subscription {
					next.Amount = in.Amount
				} else {
					if in.Kind != "buy" && in.Kind != "sell" || in.Quantity <= 0 || in.Price <= 0 || in.Amount != 0 {
						return ErrOperation
					}
					next.Amount, err = TradeAmount(in.Quantity, in.Price)
					if err != nil {
						return err
					}
					if in.Kind == "buy" {
						next.Amount, err = AddMoney(next.Amount, in.Fee)
					} else {
						next.Amount, err = SubMoney(next.Amount, in.Fee)
					}
					if err != nil {
						return err
					}
					if next.Amount < 0 {
						return ErrOperation
					}
				}
				if next.Event != nil {
					next.Override = true
					next.SettlementFX = nil
					if in.Quantity == 0 {
						next.Quantity = previous.Quantity
					}
					next.Price = previous.Price
				}
				if c.ReplaceOpening {
					if in.Kind != "buy" {
						return ErrOperation
					}
					n := slices.IndexFunc(st.journal.Openings, func(p OpeningPosition) bool {
						return p.InstrumentID == in.InstrumentID && p.Channel == in.Channel && p.Quantity == in.Quantity
					})
					if n < 0 {
						return ErrOperation
					}
					st.journal.Openings = slices.Delete(st.journal.Openings, n, n+1)
					// Existing quantities were already included in the user's cash snapshot.
					next.Opening = true
				}
			}
			if err := putStockEntryWithProof(ctx, tx, account, key, "human", stamp, &next, previous, c.statementProof); err != nil {
				return err
			}
			if index < 0 {
				st.entries = append(st.entries, next)
			} else {
				st.entries[index] = next
			}
		default:
			return ErrOperation
		}
		metadataOnly := c.Action == brokerChannelAction || c.Action == setNoteAction
		// Neither an annotation nor counting broker cash settles a pending dividend.
		if !metadataOnly && c.CashBalances == nil {
			if err := reconcileStockDividends(ctx, tx, &st, today, stamp, key); err != nil {
				return err
			}
		}
		if _, err := saveStockProjection(ctx, tx, &st, key, "human", today, stamp); err != nil {
			return err
		}
		if metadataOnly && change.Before.current.Snapshot != nil {
			a, b := change.Before.current.Snapshot, st.current.Snapshot
			if a.Cash != b.Cash || !slices.Equal(a.CashBalances, b.CashBalances) || !slices.Equal(a.Positions, b.Positions) {
				return ErrConflict
			}
		}
		change.After = st
		return nil
	}()
	return change, err
}

// Providers never run inside a transaction. Readers and the settlement worker
// share this exact projection, including archived securities and unknown openings.
type StockItem struct {
	HoldingItem
	Metrics  StockMetrics      `json:"metrics"`
	Opening  bool              `json:"opening"`
	Channels []ChannelQuantity `json:"channels"`
}

// ClosedItem is a historical closed round that does not participate in the
// current position, cost, cycle or cash calculations.
type ClosedItem struct {
	Instrument instrumentJSON `json:"instrument"`
	StockEntry
}

// autoRound accumulates the open round of recorded trades so that a round the
// user closed by selling everything can be projected without storing anything.
type autoRound struct {
	opened     string
	quantity   Quantity
	bought     Quantity
	sells      Money
	expenses   Money
	fees       Money
	dividends  Money
	taxes      Money
	flows      []StockClosedFlow
	lastSeq    int64
	channels   map[string]bool
	hasOpening bool
}

func (r *autoRound) flow(e StockEntry) {
	kind := e.Kind
	if e.Subscription {
		kind = "subscribe"
	}
	r.flows = append(r.flows, StockClosedFlow{Kind: kind, Date: e.Date, Price: e.Price, Quantity: e.Quantity, Fee: e.Fee, Amount: e.Amount, FX: e.FX, Note: e.Note})
	r.lastSeq = e.Sequence
	if e.Channel != "" {
		r.channels[e.Channel] = true
	}
}

// derivedClosedRounds projects rounds that recorded trades already closed. The
// projection is recomputed on every read, so correcting or voiding an entry
// changes or removes it immediately. Rounds that start from an opening
// quantity are skipped: their cost is unknown, so their profit cannot be
// stated without inventing it.
func derivedClosedRounds(j StockJournal, entries []StockEntry, today string, instruments map[string]Instrument) ([]ClosedItem, error) {
	out := []ClosedItem{}
	opening := map[string]Quantity{}
	for _, o := range j.Openings {
		opening[o.InstrumentID] += o.Quantity
	}
	rounds := map[string]*autoRound{}
	for id, quantity := range opening {
		if quantity > 0 {
			rounds[id] = &autoRound{quantity: quantity, hasOpening: true, channels: map[string]bool{}}
		}
	}
	ordered := slices.Clone(entries)
	slices.SortFunc(ordered, entryLess)
	for _, e := range ordered {
		if e.Voided || e.Date > today || e.Kind == "closed" {
			continue
		}
		r := rounds[e.InstrumentID]
		if r == nil {
			r = &autoRound{channels: map[string]bool{}}
			rounds[e.InstrumentID] = r
		}
		var err error
		switch e.Kind {
		case "buy":
			if r.quantity == 0 {
				*r = autoRound{opened: e.Date, channels: map[string]bool{}}
			}
			if r.quantity, err = addQuantity(r.quantity, e.Quantity); err != nil {
				return nil, err
			}
			if r.bought, err = addQuantity(r.bought, e.Quantity); err != nil {
				return nil, err
			}
			if r.expenses, err = AddMoney(r.expenses, e.Amount); err != nil {
				return nil, err
			}
			if r.fees, err = AddMoney(r.fees, e.Fee); err != nil {
				return nil, err
			}
			r.flow(e)
		case "sell":
			if e.Quantity > r.quantity {
				return nil, ErrCorrupt
			}
			r.quantity -= e.Quantity
			if r.sells, err = AddMoney(r.sells, e.Amount); err != nil {
				return nil, err
			}
			if r.fees, err = AddMoney(r.fees, e.Fee); err != nil {
				return nil, err
			}
			r.flow(e)
			if r.quantity > 0 {
				continue
			}
			item, ok, err := r.closedItem(e, instruments[e.InstrumentID])
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, item)
			}
			*r = autoRound{channels: map[string]bool{}}
		case "dividend":
			if r.quantity == 0 {
				continue
			}
			if r.dividends, err = AddMoney(r.dividends, e.Amount); err != nil {
				return nil, err
			}
			r.flow(e)
		case "tax":
			if r.quantity == 0 {
				continue
			}
			if r.taxes, err = AddMoney(r.taxes, e.Amount); err != nil {
				return nil, err
			}
			r.flow(e)
		}
	}
	return out, nil
}

func (r *autoRound) closedItem(last StockEntry, inst Instrument) (ClosedItem, bool, error) {
	if r.opened == "" || r.hasOpening || r.bought <= 0 {
		return ClosedItem{}, false, nil
	}
	income, err := AddMoney(r.sells, r.dividends)
	if err != nil {
		return ClosedItem{}, false, err
	}
	profit, err := SubMoney(income, r.expenses)
	if err != nil {
		return ClosedItem{}, false, err
	}
	if profit, err = SubMoney(profit, r.taxes); err != nil {
		return ClosedItem{}, false, err
	}
	closed := &StockClosed{
		OpenedOn: r.opened, ClosedOn: last.Date, Quantity: r.bought,
		Income: income, Expense: r.expenses, Fees: r.fees, Profit: profit,
		HoldingDays: stockDays(r.opened, last.Date), Currency: inst.Currency,
		Flows: r.flows, Source: "交易流水自动汇总",
	}
	if rate := stockPercent(profit, r.expenses); rate != nil {
		closed.ProfitRate = *rate
	}
	channel := ""
	if len(r.channels) == 1 {
		for name := range r.channels {
			channel = name
		}
	}
	entry := StockEntry{
		ID:      "auto-" + last.InstrumentID + "-" + last.Date + "-" + strconv.FormatInt(last.Sequence, 10),
		Version: "1", Sequence: last.Sequence, InstrumentID: last.InstrumentID,
		Kind: "closed", Date: last.Date, Channel: channel, Closed: closed,
	}
	return ClosedItem{instrumentJSON{inst.ID, inst.Market, inst.Code, inst.Name, inst.Currency}, entry}, true, nil
}

func stockDays(from, to string) int {
	start, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return 0
	}
	end, err := time.Parse(time.DateOnly, to)
	if err != nil || end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Hours() / 24)
}

type StockBook struct {
	SettlementCurrency Currency              `json:"settlement_currency,omitempty"` // only for an actual unsplit cash anchor
	RefreshMisses      int                   `json:"refresh_misses,omitempty"`
	AccountID          string                `json:"account_id"`
	Currency           Currency              `json:"currency"`
	Version            string                `json:"version"`
	Cash               Money                 `json:"cash"`
	CashBalances       []CashBalance         `json:"cash_balances,omitempty"`
	HKLocalChannels    []string              `json:"hk_local_channels,omitempty"`
	CashDate           string                `json:"cash_date"`
	AsOf               string                `json:"as_of"`
	PositionsValue     *Money                `json:"positions_value"`
	TotalAssets        *Money                `json:"total_assets"`
	AccountProfit      *Money                `json:"account_profit"`
	RecordSummary      *EffectiveSummary     `json:"record_summary,omitempty"`
	Complete           bool                  `json:"complete"`
	Items              []StockItem           `json:"items"`
	Entries            []StockEntry          `json:"entries"`
	DividendChannels   map[string][]cashPart `json:"dividend_channels,omitempty"`
	Closed             []ClosedItem          `json:"closed"`
	ChannelSummaries   []StockChannelSummary `json:"channel_summaries,omitempty"`
	SyncCheckedAt      string                `json:"sync_checked_at"`
	SyncMessage        string                `json:"sync_message"`
}

type StockItemQuote struct {
	InstrumentID       string       `json:"instrument_id"`
	Quantity           Quantity     `json:"quantity"`
	Price              *Price       `json:"price"`
	MarketValue        *Money       `json:"market_value"`
	AccountMarketValue *Money       `json:"account_market_value"`
	Weight             *string      `json:"weight"`
	QuoteStatus        string       `json:"quote_status"`
	Quote              *Quote       `json:"quote"`
	FX                 *FXQuote     `json:"fx"`
	Metrics            StockMetrics `json:"metrics"`
}

type StockBookQuotes struct {
	AccountID        string                `json:"account_id"`
	Currency         Currency              `json:"currency"`
	Version          string                `json:"version"`
	AsOf             string                `json:"as_of"`
	Cash             Money                 `json:"cash"`
	CashDate         string                `json:"cash_date"`
	PositionsValue   *Money                `json:"positions_value"`
	TotalAssets      *Money                `json:"total_assets"`
	AccountProfit    *Money                `json:"account_profit"`
	RecordSummary    *EffectiveSummary     `json:"record_summary,omitempty"`
	Complete         bool                  `json:"complete"`
	Items            []StockItemQuote      `json:"items"`
	ChannelSummaries []StockChannelSummary `json:"channel_summaries,omitempty"`
	SyncCheckedAt    string                `json:"sync_checked_at"`
	SyncMessage      string                `json:"sync_message"`
}

func (h Handler) stockBookView(ctx context.Context, id string) (StockBook, error) {
	return h.pricedStockBook(ctx, id, false)
}

func (h Handler) pricedStockBookQuotes(ctx context.Context, id string) (StockBookQuotes, error) {
	book, err := h.pricedStockBook(ctx, id, false)
	if err != nil {
		return StockBookQuotes{}, err
	}
	items := make([]StockItemQuote, 0, len(book.Items))
	for _, row := range book.Items {
		items = append(items, StockItemQuote{
			InstrumentID:       row.Instrument.ID,
			Quantity:           row.Quantity,
			Price:              row.Price,
			MarketValue:        row.MarketValue,
			AccountMarketValue: row.AccountMarketValue,
			Weight:             row.Weight,
			QuoteStatus:        row.QuoteStatus,
			Quote:              row.Quote,
			FX:                 row.FX,
			Metrics:            row.Metrics,
		})
	}
	return StockBookQuotes{
		AccountID:        book.AccountID,
		Currency:         book.Currency,
		Version:          book.Version,
		AsOf:             book.AsOf,
		Cash:             book.Cash,
		CashDate:         book.CashDate,
		PositionsValue:   book.PositionsValue,
		TotalAssets:      book.TotalAssets,
		AccountProfit:    book.AccountProfit,
		RecordSummary:    book.RecordSummary,
		Complete:         book.Complete,
		Items:            items,
		ChannelSummaries: book.ChannelSummaries,
		SyncCheckedAt:    book.SyncCheckedAt,
		SyncMessage:      book.SyncMessage,
	}, nil
}

func (s *Store) stockBookBase(ctx context.Context, id, today string) (cachedStockBase, error) {
	return s.cachedStockBookBase(ctx, id, today, func(fctx context.Context) (cachedStockBase, error) {
		var base cachedStockBase
		base.closed = []ClosedItem{}
		err := s.db.WithReadTx(fctx, func(tx *sql.Tx) error {
			var err error
			base.state, err = readStockState(fctx, tx, id)
			if err != nil {
				return err
			}
			err = tx.QueryRowContext(fctx, `SELECT checked_at,message FROM stock_dividend_status WHERE account_id=?`, id).Scan(&base.syncCheckedAt, &base.syncMessage)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		})
		if err != nil {
			return base, err
		}
		positions, err := replayStocks(base.state.journal, base.state.entries, today)
		if err != nil {
			return base, err
		}
		base.positions = positions
		base.dividendChannels = base.state.dividendChannels(today)
		for _, e := range base.state.entries {
			if e.Voided || e.Kind != "closed" || e.Closed == nil {
				continue
			}
			i, ok := base.state.instruments[e.InstrumentID]
			if !ok {
				continue
			}
			base.closed = append(base.closed, ClosedItem{instrumentJSON{i.ID, i.Market, i.Code, i.Name, i.Currency}, e})
		}
		auto, err := derivedClosedRounds(base.state.journal, base.state.entries, today, base.state.instruments)
		if err != nil {
			return base, err
		}
		for _, item := range auto {
			if slices.ContainsFunc(base.closed, func(c ClosedItem) bool {
				return c.Instrument.ID == item.Instrument.ID && c.Closed.ClosedOn == item.Closed.ClosedOn
			}) {
				continue
			}
			base.closed = append(base.closed, item)
		}
		slices.SortFunc(base.closed, func(a, b ClosedItem) int {
			if a.Closed.ClosedOn != b.Closed.ClosedOn {
				return strings.Compare(b.Closed.ClosedOn, a.Closed.ClosedOn)
			}
			return int(b.Sequence - a.Sequence)
		})
		base.ids = make([]string, 0, len(positions))
		for iid := range positions {
			base.ids = append(base.ids, iid)
		}
		slices.Sort(base.ids)
		base.instruments = make([]Instrument, 0, len(base.ids))
		for _, iid := range base.ids {
			i := base.state.instruments[iid]
			base.instruments = append(base.instruments, i)
			if positions[iid].quantity > 0 {
				base.held = append(base.held, i)
			}
		}
		return base, nil
	})
}

func (h Handler) pricedStockBook(ctx context.Context, id string, refresh bool) (StockBook, error) {
	out := StockBook{AccountID: id, Items: []StockItem{}, Entries: []StockEntry{}, Closed: []ClosedItem{}}
	today, _, err := h.Store.cutoff()
	if err != nil {
		return out, err
	}
	base, err := h.Store.stockBookBase(ctx, id, today)
	if err != nil {
		return out, err
	}
	st := base.state
	positions := base.positions
	out.SyncCheckedAt = base.syncCheckedAt
	out.SyncMessage = base.syncMessage
	out.Currency = st.account.Currency
	if st.journal.Cash != nil {
		out.SettlementCurrency = st.journal.Cash.Currency
	}
	out.Version = st.version()
	out.AsOf = today
	out.Entries = st.entries
	out.HKLocalChannels = st.journal.HKLocalChannels
	out.DividendChannels = base.dividendChannels
	out.Closed = base.closed
	if st.current.Snapshot != nil {
		out.Cash = st.current.Snapshot.Cash
		out.CashBalances = st.current.Snapshot.CashBalances
	}
	if st.journal.Cash != nil {
		out.CashDate = st.journal.Cash.Date
	} else if len(st.journal.CashBalances) > 0 {
		out.CashDate = st.journal.earliestCash().Date
	}
	ids := base.ids
	view := HoldingsView{Configured: true, Currency: out.Currency, AsOf: today, Cash: &out.Cash, CashBalances: out.CashBalances, Items: make([]HoldingItem, 0, len(ids))}
	for _, iid := range ids {
		i := st.instruments[iid]
		view.Items = append(view.Items, HoldingItem{Instrument: instrumentJSON{i.ID, i.Market, i.Code, i.Name, i.Currency}, Quantity: positions[iid].quantity})
	}
	instruments := base.instruments
	held := base.held
	var quotes savedStockQuotes
	var rates savedStockFX
	if refresh {
		out.RefreshMisses, err = h.refreshHeldQuotes(ctx, held, out.Currency)
		if err != nil {
			return out, err
		}
		quotes, rates, err = h.Store.readStockPrices(ctx, held, out.Currency)
	} else {
		quotes, rates, err = h.stockBookPrices(ctx, held, out.Currency)
	}
	if err != nil {
		return out, err
	}
	// A currency can remain as cash after its last security was sold.
	for _, base := range foreignCashCurrencies(out.CashBalances, out.Currency) {
		r := FXRequest{Base: base, Quote: out.Currency, Mode: "latest"}
		if _, ok := rates[r]; !ok && h.FX != nil && !slices.ContainsFunc(held, func(i Instrument) bool { return i.Currency == base }) {
			fc, cancel := context.WithTimeout(ctx, quoteNetworkTimeout)
			q, e := h.FX.Fetch(fc, r)
			cancel()
			if e == nil && validPositionFX(q, base, out.Currency, today, h.Store.now()) {
				rates[r] = q
			}
		}
	}
	if err = valueHoldings(ctx, &view, instruments, quotes, rates, h.Store.now); err != nil {
		return out, err
	}
	out.Complete, out.TotalAssets = view.Complete, copyMoney(view.TotalAssets)
	known := Money(0)
	hasValuedPosition := false
	for n, item := range view.Items {
		if item.Quantity == 0 {
			z := Money(0)
			item.MarketValue = &z
		}
		if item.AccountMarketValue != nil {
			if item.Quantity > 0 {
				hasValuedPosition = true
			}
			if known, err = AddMoney(known, *item.AccountMarketValue); err != nil {
				return out, err
			}
		}
		m, err := metricsFor(positions[ids[n]], item.MarketValue)
		if err != nil {
			return out, err
		}
		opening := slices.ContainsFunc(st.journal.Openings, func(p OpeningPosition) bool { return p.InstrumentID == ids[n] })
		out.Items = append(out.Items, StockItem{item, m, opening, channelBreakdown(positions[ids[n]])})
	}
	if out.Complete || hasValuedPosition {
		out.PositionsValue = &known
	}
	out.ChannelSummaries, err = stockChannelSummaries(&out, st.journal, view.cashFX)
	if err != nil {
		return out, err
	}
	// Record-only accounts have no securities valuation. Keep their latest
	// observation separate from the zero-valued empty stock projection.
	if out.Version == "0" {
		summary, err := h.Store.EffectiveSummary(ctx, id)
		if err != nil {
			return out, err
		}
		out.RecordSummary = &summary
	}
	out.AccountProfit, err = h.Store.accountCumulativeProfit(ctx, id, today, out.Version != "0", out.TotalAssets)
	return out, err
}

// accountCumulativeProfit computes the full-account cumulative absolute return
// (ending total assets minus opening baseline and subsequent net external
// cash flows, matching returns.go). Stock-book accounts use live total_assets;
// accounts without a stock book fall back to their latest recorded assets.
func (s *Store) accountCumulativeProfit(ctx context.Context, id, today string, stockActive bool, liveTotalAssets *Money) (*Money, error) {
	basis, err := s.AnalysisBasis(ctx, id, "", today, 0)
	if err != nil {
		return nil, err
	}
	var opening *BasisPoint
	for i := range basis.Points {
		p := &basis.Points[i]
		if p.Selected && p.Assets != nil {
			opening = p
			break
		}
	}
	if opening == nil || opening.Assets == nil {
		return nil, nil
	}
	var ending *Money
	if stockActive {
		ending = liveTotalAssets
	} else if basis.Closing != nil {
		ending = basis.Closing.Assets
	}
	if ending == nil {
		return nil, nil
	}
	principal := big.NewInt(int64(*opening.Assets))
	for _, p := range basis.Points {
		if p.Flow != nil && p.Date > opening.Date {
			principal.Add(principal, big.NewInt(int64(*p.Flow)))
		}
	}
	profit := new(big.Int).Sub(big.NewInt(int64(*ending)), principal)
	if !profit.IsInt64() {
		return nil, ErrPrecision
	}
	v := Money(profit.Int64())
	return &v, nil
}

func stockStateChanged(st stockState, original []StockEntry, today string) bool {
	if !reflect.DeepEqual(st.entries, original) {
		return true
	}
	cash, rows, err := st.projectCash(today)
	return err == nil && st.current.Snapshot != nil && (cash != st.current.Snapshot.Cash || !slices.Equal(rows, st.current.Snapshot.CashBalances))
}
