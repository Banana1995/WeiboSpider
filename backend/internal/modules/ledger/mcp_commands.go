package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
)

type MCPService struct {
	Store       *Store
	Instruments InstrumentSearchProvider
	Dividends   *DividendWorker
	FX          FXProvider
}

func (s MCPService) Write(ctx context.Context, tool string, args any) (MCPStockWriteResult, error) {
	var result MCPStockWriteResult
	in, err := normalizeMCPWrite(tool, args)
	if err != nil {
		return result, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return result, err
	}
	key := mcpWriteKey(in.Write.AccountID, in.Write.RequestID)
	var found bool
	err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		result, found, err = readMCPReceipt(ctx, tx, in.Write.AccountID, in.Write.RequestID, string(raw))
		return err
	})
	if err != nil || found {
		return result, err
	}
	// Resolve identities outside the transaction and only after receipt lookup.
	var identity *Instrument
	var openings []Instrument
	if in.Action == "openings" {
		for _, p := range in.Openings {
			resolved, err := s.resolveInstrument(ctx, in.Write.AccountID, p.Instrument, true)
			if err != nil {
				return result, err
			}
			openings = append(openings, *resolved)
		}
	} else if in.Action == "create" {
		identity, err = s.resolveInstrument(ctx, in.Write.AccountID, in.Instrument, in.Value.Kind == "buy" || in.Value.Kind == "sell" || in.Closed != nil)
		if err != nil {
			return result, err
		}
	}
	committed := false
	err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		result, found, err = readMCPReceipt(ctx, tx, in.Write.AccountID, in.Write.RequestID, string(raw))
		if err != nil || found {
			return err
		}
		command, err := s.prepareCommand(ctx, tx, in, identity, openings)
		if err != nil {
			return err
		}
		change, err := s.Store.applyStockCommandTx(ctx, tx, in.Write.AccountID, key, command)
		if err != nil {
			return err
		}
		if in.Action == "cash" && change.Date != in.ObservedDate {
			return mcpIssue("invalid_observed_date", "请提供当前业务日的实际现金余额", "obtain_current_balance", "observed_date")
		}
		result, err = mcpMutationResult(in, key, command, change)
		if err != nil {
			return err
		}
		// Audit rows are immutable: reserve the next AUTOINCREMENT value under the
		// same immediate transaction, so the frozen result can contain its proof id.
		var auditID int64
		if err := tx.QueryRowContext(ctx, `SELECT max(coalesce((SELECT seq FROM sqlite_sequence WHERE name='audit_log'),0),coalesce((SELECT max(id) FROM audit_log),0))+1`).Scan(&auditID); err != nil || auditID <= 0 {
			return ErrCorrupt
		}
		result.AuditID = strconv.FormatInt(auditID, 10)
		metadata := mcpAuditMetadata{1, "mcp", in.Tool, in.Write.RequestID, in.Write.SourceRef, in.Reason}
		actual, err := appendAudit(ctx, tx, key, command.Action, mcpReceiptKind, key, in.Write.AccountID, 1, change.Stamp, "human", nil, result, metadata)
		if err != nil {
			return err
		}
		if actual != auditID {
			return ErrCorrupt
		}
		response, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if err := saveReceipt(ctx, tx, key, mcpReceiptKind, string(raw), string(response), auditID); err != nil {
			return err
		}
		committed = true
		return nil
	})
	if err != nil {
		return MCPStockWriteResult{}, err
	}
	if committed && s.Dividends != nil && in.Action != setNoteAction {
		s.Dividends.Trigger()
	}
	return result, nil
}

func (s MCPService) prepareCommand(ctx context.Context, tx *sql.Tx, in mcpStockIntent, identity *Instrument, openings []Instrument) (StockCommand, error) {
	c := StockCommand{Action: in.Action, ExpectedVersion: in.Write.ExpectedVersion, ID: in.EntryID, ReplaceOpening: in.Mode == "complete_opening"}
	st, err := readStockState(ctx, tx, in.Write.AccountID)
	if err != nil {
		return c, err
	}
	if st.version() != c.ExpectedVersion {
		e := mcpToolFailure(ErrVersion)
		e.Details["observed_version"] = st.version()
		return c, e
	}
	if in.Action == brokerChannelAction {
		c.BrokerChannel = in.Value.Channel
		return c, nil
	}
	if in.Closed != nil {
		if in.Value.Currency != st.account.Currency && in.Value.Currency != identity.Currency {
			return c, mcpIssue("currency_mismatch", "历史已清仓汇总金额必须使用账户币种或证券币种", "fix_input", "currency")
		}
		if identity == nil {
			return c, ErrCorrupt
		}
		if _, code := quoteSymbol(*identity); code != "" {
			return c, mcpIssue(code, "现有证券身份不符合当前支持的市场和币种规则", "fix_input", "instrument")
		}
		today, _, err := s.Store.cutoff()
		if err != nil {
			return c, err
		}
		if in.Closed.ClosedOn > today {
			return c, mcpInvalid("closed_on")
		}
		c.ID = "mcp-entry-" + receiptDigest(mcpWriteKey(in.Write.AccountID, in.Write.RequestID))
		c.Entry = &StockInput{InstrumentID: identity.ID, Channel: in.Value.Channel, Kind: "closed", Date: in.Closed.ClosedOn, Closed: in.Closed, Note: in.Value.Note}
		if _, exists := st.instruments[identity.ID]; !exists {
			c.Security = &instrumentJSON{identity.ID, identity.Market, identity.Code, identity.Name, identity.Currency}
		}
		return c, nil
	}
	today, _, err := s.Store.cutoff()
	if err != nil {
		return c, err
	}
	if in.Action == "openings" {
		if len(openings) != len(in.Openings) {
			return c, ErrCorrupt
		}
		c.Openings = []StockOpening{}
		for n, p := range in.Openings {
			p.Channel = st.journal.brokerChannel(p.Channel)
			i := openings[n]
			if _, code := quoteSymbol(i); code != "" {
				return c, mcpIssue(code, "现有证券身份不符合当前支持的市场和币种规则", "fix_input", "positions")
			}
			kept := slices.ContainsFunc(st.journal.Openings, func(op OpeningPosition) bool {
				return op.InstrumentID == i.ID && op.Channel == p.Channel && op.Quantity.String() == p.Quantity
			})
			if !kept && slices.ContainsFunc(st.entries, func(e StockEntry) bool { return !e.Voided && e.InstrumentID == i.ID }) {
				problem := mcpIssue("opening_conflict", "该证券已有买卖流水，期初持仓会与流水重复；请更正或作废原流水", "edit_existing_entry", "positions")
				problem.Details = map[string]string{"instrument_id": i.ID, "code": i.Code, "market": i.Market}
				return c, problem
			}
			quantity, err := ParseQuantity(p.Quantity)
			if err != nil {
				return c, err
			}
			c.Openings = append(c.Openings, StockOpening{instrumentJSON{i.ID, i.Market, i.Code, i.Name, i.Currency}, p.Channel, quantity})
		}
		return c, nil
	}
	if in.Action == "cash" {
		if in.ObservedDate != today {
			return c, mcpIssue("invalid_observed_date", "余额日期必须为当前业务日", "obtain_current_balance", "observed_date")
		}
		if in.Balances != nil {
			c.CashBalances = in.Balances
			c.HKLocalChannels = in.HKLocalChannels
			return c, nil
		}
		if in.Value.Currency != st.account.Currency {
			return c, mcpIssue("currency_mismatch", "余额币种必须与账户一致", "fix_input", "currency")
		}
		amount, err := ParseMoney(in.Value.Amount)
		c.Cash = &amount
		return c, err
	}
	var previous *StockEntry
	if in.Action != "create" {
		n := slices.IndexFunc(st.entries, func(e StockEntry) bool { return e.ID == in.EntryID })
		if n < 0 {
			return c, mcpIssue("entry_not_found", "该账户中不存在此流水", "select_existing", "entry_id")
		}
		previous = &st.entries[n]
		if previous.Voided {
			return c, ErrVoided
		}
		if in.Action == setNoteAction {
			c.entryNote = &in.Value.Note
			return c, nil
		}
		i := st.instruments[previous.InstrumentID]
		identity = &i
		if in.Action != "void" && !mcpKindCompatible(previous.Kind, in.Value.Kind) {
			return c, mcpInvalid("replacement.kind")
		}
	} else {
		c.ID = "mcp-entry-" + receiptDigest(mcpWriteKey(in.Write.AccountID, in.Write.RequestID))
	}
	if identity == nil {
		return c, ErrCorrupt
	}
	if _, code := quoteSymbol(*identity); code != "" {
		return c, mcpIssue(code, "现有证券身份不符合当前支持的市场和币种规则", "fix_input", "instrument")
	}
	if in.Action == "void" {
		return c, nil
	}
	if in.Value.Currency != identity.Currency {
		return c, mcpIssue("currency_mismatch", "成交币种必须与证券一致", "fix_input", "currency")
	}
	if in.Value.Date > today {
		return c, mcpInvalid("date")
	}
	v := in.Value
	e := &StockInput{InstrumentID: identity.ID, Channel: v.Channel, Kind: v.Kind, Date: v.Date, Note: v.Note}
	if v.Kind == "dividend" || v.Kind == "tax" {
		e.Amount, err = ParseMoney(v.Amount)
		if err == nil && v.Kind == "dividend" && v.DividendQuantity != "" {
			e.Quantity, err = ParseQuantity(v.DividendQuantity)
		}
	} else {
		var qErr, pErr, fErr error
		e.Quantity, qErr = ParseQuantity(v.Quantity)
		e.Price, pErr = ParsePrice(v.Price)
		e.Fee, fErr = ParseMoney(v.Fee)
		err = errors.Join(qErr, pErr, fErr)
	}
	if err != nil {
		return c, err
	}
	if v.FX != "" {
		e.FX, err = ParseRate(v.FX)
		if err != nil {
			return c, err
		}
	}
	e.Channel = st.journal.brokerChannel(e.Channel)
	if identity.Currency == st.channelSettlement(*identity, e.Channel, previous) {
		if e.FX != 0 && e.FX != 100000000 {
			return c, mcpInvalid("fx")
		}
		e.FX = 100000000
	}
	needsFX, _ := mcpNeedsFX(st, *identity, e.Channel, e.Date, c.ReplaceOpening, previous)
	if e.FX == 0 && needsFX {
		return c, mcpIssue("fx_required", "请提供每单位证券币种对应账户币种的结算汇率", "supply_fx", "fx")
	}
	if previous != nil && previous.Event != nil && e.Date != previous.Event.ExDate {
		return c, mcpInvalid("replacement.date")
	}
	if e.Kind == "dividend" && (previous == nil || previous.Event == nil) {
		for _, existing := range st.entries {
			if !existing.Voided && existing.ID != c.ID && existing.InstrumentID == e.InstrumentID && existing.Event != nil && sameDividendChannel(existing.Channel, e.Channel) && existing.Event.matchesPaymentDate(e.Date) {
				problem := mcpIssue("dividend_conflict", "已有自动分红，请更正现有流水的实际金额", "edit_existing_entry")
				problem.Details = map[string]string{"entry_id": existing.ID, "date": existing.Date, "pay_date": existing.Event.PayDate}
				return c, problem
			}
		}
	}
	c.Entry = e
	if c.Action == "create" {
		if _, exists := st.instruments[identity.ID]; !exists {
			c.Security = &instrumentJSON{identity.ID, identity.Market, identity.Code, identity.Name, identity.Currency}
		}
	}
	return c, nil
}

// mcpKindCompatible keeps a correction inside its own entry family: trades may
// swap buy/sell, but dividend and withholding tax can only stay themselves.
func mcpKindCompatible(old, next string) bool {
	cashAmount := func(kind string) bool { return kind == "dividend" || kind == "tax" }
	if cashAmount(old) || cashAmount(next) {
		return old == next
	}
	trade := func(kind string) bool { return kind == "buy" || kind == "sell" }
	return trade(old) && trade(next)
}

func mcpMutationResult(in mcpStockIntent, key string, command StockCommand, change stockMutation) (MCPStockWriteResult, error) {
	before, after := change.Before, change.After
	out := MCPStockWriteResult{SchemaVersion: 1, RequestID: in.Write.RequestID, AccountID: in.Write.AccountID, Tool: in.Tool, Action: in.Action,
		ReceiptID: key, RecordedAt: change.Stamp, BusinessDate: change.Date, VersionBefore: before.version(), VersionAfter: after.version(),
		CashAnchorBefore: before.journal.Cash, CashAnchorAfter: after.journal.Cash, PositionsChanged: []MCPPositionChange{}, Notices: []string{},
		RelatedChanges: MCPRelatedChanges{EntryIDs: []string{}}}
	out.Cash.Currency = after.account.Currency
	if before.current.Snapshot != nil {
		out.Cash.Before = before.current.Snapshot.Cash
		out.CashBalancesBefore = before.current.Snapshot.CashBalances
	}
	out.Cash.After = after.current.Snapshot.Cash
	out.CashBalancesAfter = after.current.Snapshot.CashBalances
	var err error
	out.Cash.Delta, err = SubMoney(out.Cash.After, out.Cash.Before)
	if err != nil {
		return out, err
	}
	left, err := replayStocks(before.journal, before.entries, change.Date)
	if err != nil {
		return out, err
	}
	right, err := replayStocks(after.journal, after.entries, change.Date)
	if err != nil {
		return out, err
	}
	ids := []string{}
	for id := range after.instruments {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		l, r := left[id], right[id]
		if l == nil {
			l = &stockPosition{}
		}
		if r == nil {
			r = &stockPosition{}
		}
		lm, err := metricsFor(l, nil)
		if err != nil {
			return out, err
		}
		rm, err := metricsFor(r, nil)
		if err != nil {
			return out, err
		}
		lo := slices.ContainsFunc(before.journal.Openings, func(p OpeningPosition) bool { return p.InstrumentID == id })
		ro := slices.ContainsFunc(after.journal.Openings, func(p OpeningPosition) bool { return p.InstrumentID == id })
		if l.quantity == r.quantity && reflect.DeepEqual(lm, rm) && lo == ro {
			continue
		}
		i := after.instruments[id]
		out.PositionsChanged = append(out.PositionsChanged, MCPPositionChange{instrumentJSON{i.ID, i.Market, i.Code, i.Name, i.Currency}, l.quantity, r.quantity, r.quantity - l.quantity, lm.Cost, rm.Cost, lo, ro})
	}
	old := map[string]StockEntry{}
	for _, e := range before.entries {
		old[e.ID] = e
	}
	for _, e := range after.entries {
		if e.ID == command.ID {
			saved := e
			out.Entry = &saved
			continue
		}
		if previous, ok := old[e.ID]; !ok || !reflect.DeepEqual(previous, e) {
			out.RelatedChanges.Count++
			if len(out.RelatedChanges.EntryIDs) < 100 {
				out.RelatedChanges.EntryIDs = append(out.RelatedChanges.EntryIDs, e.ID)
			}
		}
	}
	out.RelatedChanges.Truncated = out.RelatedChanges.Count > len(out.RelatedChanges.EntryIDs)
	switch {
	case in.Action == setNoteAction:
		original := old[in.EntryID]
		if out.Entry == nil || out.RelatedChanges.Count != 0 || len(out.PositionsChanged) != 0 || out.Cash.Delta != 0 || !slices.Equal(out.CashBalancesBefore, out.CashBalancesAfter) || !reflect.DeepEqual(out.CashAnchorBefore, out.CashAnchorAfter) {
			return out, ErrConflict
		}
		original.Note, original.UpdatedAt, original.Version = in.Value.Note, out.RecordedAt, out.Entry.Version
		if !reflect.DeepEqual(original, *out.Entry) {
			return out, ErrConflict
		}
		out.CashEffectReason = "note_only"
	case in.Action == brokerChannelAction:
		if out.Entry != nil || len(out.PositionsChanged) != 0 || out.Cash.Delta != 0 || !slices.Equal(out.CashBalancesBefore, out.CashBalancesAfter) {
			return out, ErrConflict
		}
		out.CashEffectReason = "channel_only"
	case in.Action == "cash":
		out.CashEffectReason = "balance_reset"
	case in.Action == "openings":
		out.CashEffectReason = "opening_basis"
	case command.ReplaceOpening:
		out.CashEffectReason = "opening_completion"
	case before.journal.Cash == nil && len(before.journal.CashBalances) == 0:
		out.CashEffectReason = "no_anchor"
	case in.Action == "replace" || in.Action == "void":
		out.CashEffectReason = "recalculated"
	case out.Entry != nil && (before.journal.Cash != nil && out.Entry.Date < before.journal.Cash.Date || len(before.journal.CashBalances) > 0 && before.cashCovered(*out.Entry)):
		out.CashEffectReason = "covered_by_anchor"
	default:
		out.CashEffectReason = "settled"
	}
	if len(after.journal.Openings) > 0 {
		out.Notices = append(out.Notices, "unknown_opening_cost")
	}
	if out.Entry != nil && out.Entry.FX == 0 && !(len(after.journal.CashBalances) > 0 && nativeBShare(after.instruments[out.Entry.InstrumentID])) {
		out.Notices = append(out.Notices, "fx_unsettled")
	}
	if out.CashEffectReason == "covered_by_anchor" {
		out.Notices = append(out.Notices, "covered_by_cash_anchor")
	}
	return out, nil
}
