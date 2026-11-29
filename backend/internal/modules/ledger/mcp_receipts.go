package ledger

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"time"
)

// An empty expected request means a read-only lookup; it never claims that a
// missing receipt proves the original operation cannot still commit.
func readMCPReceipt(ctx context.Context, tx *sql.Tx, account, requestID, expected string) (MCPStockWriteResult, bool, error) {
	var out MCPStockWriteResult
	key := mcpWriteKey(account, requestID)
	var request string
	err := tx.QueryRowContext(ctx, `SELECT request_json FROM idempotency_receipts WHERE key=?`, key).Scan(&request)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if expected != "" {
		request = expected
	}
	saved, found, err := loadReceipt(ctx, tx, key, mcpReceiptKind, request)
	if err != nil || !found {
		return out, found, err
	}
	var in mcpStockIntent
	if decodeReceipt(request, &in) != nil || decodeReceipt(saved.Response, &out) != nil || in.SchemaVersion != 1 || out.SchemaVersion != 1 ||
		in.Write.AccountID != account || in.Write.RequestID != requestID || out.AccountID != account || out.RequestID != requestID ||
		out.ReceiptID != key || out.AuditID != strconv.FormatInt(saved.AuditID, 10) || out.Tool != in.Tool || out.Action != in.Action || out.VersionBefore != in.Write.ExpectedVersion {
		return out, true, ErrCorrupt
	}
	if !validMCPIntent(in) {
		return out, true, ErrCorrupt
	}
	before, err := stockVersion(out.VersionBefore)
	after, parseErr := positiveInteger(out.VersionAfter)
	if err != nil || parseErr != nil || after != before+1 || !validDate(out.BusinessDate) || !out.Cash.Currency.valid() || out.Cash.Before < 0 || out.Cash.After < 0 || out.Cash.Delta != out.Cash.After-out.Cash.Before || out.PositionsChanged == nil || out.Notices == nil || out.RelatedChanges.EntryIDs == nil {
		return out, true, ErrCorrupt
	}
	if _, err := time.Parse(time.RFC3339Nano, out.RecordedAt); err != nil {
		return out, true, ErrCorrupt
	}
	if in.Closed != nil {
		if out.Entry == nil || out.Entry.Kind != "closed" || !validStockEntry(*out.Entry) || out.Entry.Closed == nil || !reflect.DeepEqual(*out.Entry.Closed, *in.Closed) {
			return out, true, ErrCorrupt
		}
		return out, true, nil
	}
	if !validCashRows(out.CashBalancesAfter) || !validCashRows(out.CashBalancesBefore) {
		return out, true, ErrCorrupt
	}
	if len(out.CashBalancesAfter) > 0 {
		sum, err := cashInCurrency(out.CashBalancesAfter, out.Cash.Currency)
		if err != nil || sum != out.Cash.After {
			return out, true, ErrCorrupt
		}
	}
	if len(in.Balances) > 0 {
		if out.Entry != nil || out.CashAnchorAfter != nil || out.BusinessDate != in.ObservedDate {
			return out, true, ErrCorrupt
		}
		for _, r := range in.Balances {
			if !slices.Contains(out.CashBalancesAfter, CashBalance{r.Channel, r.Currency, *r.Amount}) {
				return out, true, ErrCorrupt
			}
		}
	} else if out.Action == "cash" {
		if out.Entry != nil || out.CashAnchorAfter == nil || out.Cash.After.String() != in.Value.Amount || out.BusinessDate != in.ObservedDate || out.Cash.Currency != in.Value.Currency || out.CashAnchorAfter.Amount != out.Cash.After || out.CashAnchorAfter.Date != out.BusinessDate {
			return out, true, ErrCorrupt
		}
	} else if in.Action == brokerChannelAction {
		if out.Entry != nil || len(out.PositionsChanged) != 0 || out.CashEffectReason != "channel_only" || out.Cash.Delta != 0 || !slices.Equal(out.CashBalancesBefore, out.CashBalancesAfter) || !reflect.DeepEqual(out.CashAnchorBefore, out.CashAnchorAfter) {
			return out, true, ErrCorrupt
		}
	} else if in.Action == "openings" {
		if out.Entry != nil || len(in.Openings) == 0 || len(out.PositionsChanged) == 0 {
			return out, true, ErrCorrupt
		}
		quantities := map[string]string{}
		for _, o := range in.Openings {
			quantities[o.Instrument.Market+"/"+o.Instrument.Code] = o.Quantity
		}
		for _, p := range out.PositionsChanged {
			want, ok := quantities[p.Instrument.Market+"/"+p.Instrument.Code]
			if !ok || !p.OpeningAfter || p.QuantityAfter.String() != want || p.CostAfter != nil {
				return out, true, ErrCorrupt
			}
		}
	} else {
		id := in.EntryID
		if in.Action == "create" {
			id = "mcp-entry-" + receiptDigest(key)
		}
		if out.Entry == nil || out.Entry.ID != id || !validStockEntry(*out.Entry) || out.Entry.Voided != (in.Action == "void") {
			return out, true, ErrCorrupt
		}
		if out.Entry.UpdatedAt != out.RecordedAt {
			return out, true, ErrCorrupt
		}
		if in.Action == setNoteAction {
			if out.Entry.Note != in.Value.Note || out.CashEffectReason != "note_only" || out.RelatedChanges.Count != 0 || len(out.PositionsChanged) != 0 || out.Cash.Delta != 0 || !slices.Equal(out.CashBalancesBefore, out.CashBalancesAfter) || !reflect.DeepEqual(out.CashAnchorBefore, out.CashAnchorAfter) {
				return out, true, ErrCorrupt
			}
		} else if in.Action != "void" {
			e, v := out.Entry, in.Value
			if e.Kind != v.Kind || e.Date != v.Date || e.Date > out.BusinessDate || e.Note != v.Note {
				return out, true, ErrCorrupt
			}
			if v.Kind == "dividend" || v.Kind == "tax" {
				if e.Amount.String() != v.Amount || e.Fee != 0 {
					return out, true, ErrCorrupt
				}
			} else if e.Quantity.String() != v.Quantity || e.Price.String() != v.Price || e.Fee.String() != v.Fee {
				return out, true, ErrCorrupt
			}
			rate := Rate(0)
			if v.FX != "" {
				rate, err = ParseRate(v.FX)
				if err != nil {
					return out, true, ErrCorrupt
				}
			} else if v.Currency == e.FXCurrency || e.FXCurrency == "" && v.Currency == out.Cash.Currency {
				rate = 100000000
			}
			if rate != e.FX {
				return out, true, ErrCorrupt
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range out.PositionsChanged {
		i := p.Instrument
		_, code := quoteSymbol(Instrument{i.ID, i.Market, i.Code, i.Name, i.Currency})
		if !validID(i.ID) || seen[i.ID] || code != "" || !validText(i.Name) || p.QuantityBefore < 0 || p.QuantityAfter < 0 || p.Delta != p.QuantityAfter-p.QuantityBefore || p.CostBefore != nil && *p.CostBefore < 0 || p.CostAfter != nil && *p.CostAfter < 0 {
			return out, true, ErrCorrupt
		}
		seen[i.ID] = true
	}
	for _, anchor := range []*CashAnchor{out.CashAnchorBefore, out.CashAnchorAfter} {
		if anchor != nil && (anchor.Amount < 0 || anchor.Sequence < 0 || !validDate(anchor.Date)) {
			return out, true, ErrCorrupt
		}
	}
	if out.RelatedChanges.Count < len(out.RelatedChanges.EntryIDs) || len(out.RelatedChanges.EntryIDs) > 100 || out.RelatedChanges.Truncated != (out.RelatedChanges.Count > len(out.RelatedChanges.EntryIDs)) ||
		!slices.Contains([]string{"no_anchor", "covered_by_anchor", "settled", "opening_completion", "balance_reset", "recalculated", "opening_basis", "channel_only", "note_only"}, out.CashEffectReason) || (out.CashEffectReason == "note_only") != (in.Action == setNoteAction) {
		return out, true, ErrCorrupt
	}
	var proof, stamp, action, metadata string
	err = tx.QueryRowContext(ctx, `SELECT after_json,recorded_at,action,metadata_json FROM audit_log WHERE id=? AND entity_type=? AND entity_id=? AND correlation_id=? AND account_id=? AND version=1`, saved.AuditID, mcpReceiptKind, key, key, account).Scan(&proof, &stamp, &action, &metadata)
	if err != nil || proof != saved.Response || stamp != out.RecordedAt || action != out.Action {
		return out, true, ErrCorrupt
	}
	var origin mcpAuditMetadata
	if decodeReceipt(metadata, &origin) != nil || origin != (mcpAuditMetadata{1, "mcp", in.Tool, requestID, in.Write.SourceRef, in.Reason}) {
		return out, true, ErrCorrupt
	}
	return out, true, nil
}

type mcpAuditMetadata struct {
	SchemaVersion int    `json:"schema_version"`
	Transport     string `json:"transport"`
	Tool          string `json:"tool"`
	RequestID     string `json:"request_id"`
	SourceRef     string `json:"source_ref"`
	Reason        string `json:"reason"`
}

func validMCPIntent(in mcpStockIntent) bool {
	v := in.Value
	var args any
	switch in.Tool {
	case brokerChannelTool:
		args = MCPBrokerChannelInput{in.Write, v.Channel, in.Reason}
	case "ledger_record_trade":
		args = MCPTradeInput{MCPWriteFields: in.Write, Instrument: in.Instrument, Channel: v.Channel, Side: v.Kind, Mode: in.Mode,
			Date: v.Date, Quantity: v.Quantity, Price: v.Price, Fee: v.Fee, Currency: v.Currency, FX: v.FX, Note: v.Note}
	case "ledger_record_dividend":
		args = MCPDividendInput{MCPWriteFields: in.Write, Instrument: in.Instrument, Channel: v.Channel,
			Date: v.Date, Amount: v.Amount, Currency: v.Currency, FX: v.FX, Note: v.Note}
	case "ledger_record_dividend_tax":
		args = MCPTaxInput{MCPWriteFields: in.Write, Instrument: in.Instrument, Channel: v.Channel,
			Date: v.Date, Amount: v.Amount, Currency: v.Currency, FX: v.FX, Note: v.Note}
	case "ledger_set_cash_balance":
		args = MCPCashInput{MCPWriteFields: in.Write, ObservedDate: in.ObservedDate, Amount: v.Amount, Currency: v.Currency, Balances: in.Balances}
	case "ledger_set_opening_positions":
		args = MCPOpeningsInput{in.Write, in.Openings}
	case "ledger_record_closed":
		return in.Closed != nil && in.Action == "create" && in.Closed.valid()
	case "ledger_edit_entry":
		edit := MCPEditInput{MCPWriteFields: in.Write, EntryID: in.EntryID, Action: in.Action, Reason: in.Reason}
		if in.Action == "replace" {
			edit.Replacement = &v
		} else if in.Action == setNoteAction {
			edit.Note = &v.Note
		}
		args = edit
	default:
		return false
	}
	normalized, err := normalizeMCPWrite(in.Tool, args)
	return err == nil && reflect.DeepEqual(in, normalized)
}

type MCPReceiptQuery struct {
	AccountID string `json:"account_id"`
	RequestID string `json:"request_id"`
}

type MCPReceiptResult struct {
	Status           string               `json:"status"`
	Definitive       bool                 `json:"definitive"`
	Result           *MCPStockWriteResult `json:"result"`
	NextAction       string               `json:"next_action"`
	AccountFlow      *MCPFlowWriteResult  `json:"account_flow,omitempty"`
	AssetSnapshot    *MCPAssetResult      `json:"asset_snapshot,omitempty"`
	SettlementRepair *MCPRepairResult     `json:"settlement_repair,omitempty"`
	CurrencyProfile  *accountJSON         `json:"currency_profile,omitempty"`
}

func (s MCPService) WriteResult(ctx context.Context, q MCPReceiptQuery) (MCPReceiptResult, error) {
	out := MCPReceiptResult{Status: "not_found", NextAction: "retry_same_request_or_query_again"}
	if !validID(q.AccountID) || !validID(q.RequestID) {
		return out, mcpInvalid("account_id", "request_id")
	}
	err := s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE id=?`, q.AccountID)); err != nil {
			return err
		}
		key := mcpWriteKey(q.AccountID, q.RequestID)
		var kind, raw string
		err := tx.QueryRowContext(ctx, `SELECT kind,request_json FROM idempotency_receipts WHERE key=?`, key).Scan(&kind, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if kind == "account_profile" || kind == "stock_command" {
			saved, _, e := loadReceipt(ctx, tx, key, kind, raw)
			if e != nil {
				return e
			}
			if kind == "account_profile" {
				var i accountCurrencyIntent
				var profile accountJSON
				if decodeReceipt(raw, &i) != nil || i.AccountID != q.AccountID {
					return ErrCorrupt
				}
				if e := validateAccountReceipt(ctx, tx, i, saved.Response, key, saved.AuditID); e != nil {
					return e
				}
				if e := decodeReceipt(saved.Response, &profile); e != nil {
					return e
				}
				out = MCPReceiptResult{Status: "committed", Definitive: true, CurrencyProfile: &profile, NextAction: "read_account_profile"}
				return nil
			}
			var i settlementRepairIntent
			var result MCPRepairResult
			if decodeReceipt(raw, &i) != nil || i.Input.AccountID != q.AccountID || i.Input.RequestID != q.RequestID {
				return ErrCorrupt
			}
			if e := validateRepairReceipt(ctx, tx, i, saved.Response, key, saved.AuditID); e != nil {
				return e
			}
			if e := decodeReceipt(saved.Response, &result); e != nil {
				return e
			}
			out = MCPReceiptResult{Status: "committed", Definitive: true, SettlementRepair: &result, NextAction: "read_stock_book_for_current_state"}
			return nil
		}
		if kind == "account_record" {
			var asset mcpAssetIntent
			if decodeReceipt(raw, &asset) == nil && asset.Tool == assetWriteTool {
				if asset.Input.AccountID != q.AccountID || asset.Input.RequestID != q.RequestID {
					return ErrCorrupt
				}
				saved, _, e := loadReceipt(ctx, tx, key, kind, raw)
				if e != nil {
					return e
				}
				if e := validateMCPAssetReceipt(ctx, tx, asset, saved.Response, key, saved.AuditID); e != nil {
					return e
				}
				r, e := asset.result(key, saved.Response)
				if e != nil {
					return e
				}
				out = MCPReceiptResult{Status: "committed", Definitive: true, AssetSnapshot: &r, NextAction: "read_asset_snapshot"}
				return nil
			}
			var i mcpFlowIntent
			if decodeReceipt(raw, &i) != nil || i.Input.AccountID != q.AccountID || i.Input.RequestID != q.RequestID {
				return ErrCorrupt
			}
			saved, _, err := loadReceipt(ctx, tx, key, kind, raw)
			if err != nil {
				return err
			}
			if err := validateMCPFlowReceipt(ctx, tx, i, saved.Response, key, saved.AuditID); err != nil {
				return err
			}
			r, err := i.result(key, saved.Response)
			if err != nil {
				return err
			}
			out = MCPReceiptResult{Status: "committed", Definitive: true, AccountFlow: &r, NextAction: "read_account_cash_flows_for_current_state"}
			return nil
		}
		result, found, err := readMCPReceipt(ctx, tx, q.AccountID, q.RequestID, "")
		if err != nil {
			return err
		}
		if found {
			out = MCPReceiptResult{Status: "committed", Definitive: true, Result: &result, NextAction: "read_stock_book_for_current_state"}
		}
		return nil
	})
	return out, err
}
