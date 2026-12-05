package ledger

import (
	"context"
	"database/sql"
	"errors"
)

const assetWriteTool = "ledger_record_asset_snapshot"
const assetReadTool = "ledger_get_asset_snapshot"

// A saved valuation is an observation, with no cash movement. Keep the scope
// visible even in clients which only understand the original account timeline.
type MCPAssetInput struct {
	AccountID string   `json:"account_id"`
	RequestID string   `json:"request_id"`
	Date      string   `json:"date"`
	Amount    string   `json:"amount"`
	Currency  Currency `json:"currency,omitempty"`
	Scope     string   `json:"scope"`
	Note      string   `json:"note,omitempty"`
	SourceRef string   `json:"source_ref,omitempty"`
}

func (in MCPAssetInput) mcpWriteIdentity() MCPWriteFields {
	return MCPWriteFields{AccountID: in.AccountID, RequestID: in.RequestID, SourceRef: in.SourceRef}
}

type mcpAssetIntent struct {
	Tool  string        `json:"tool"`
	Input MCPAssetInput `json:"input"`
}

func (i mcpAssetIntent) command(key string) (AccountRecordCommand, error) {
	return i.buildCommand(key, false)
}

func (i mcpAssetIntent) legacyCommand(key string) (AccountRecordCommand, error) {
	return i.buildCommand(key, true)
}

func (i mcpAssetIntent) buildCommand(key string, includeScopePrefix bool) (AccountRecordCommand, error) {
	in := i.Input
	var c AccountRecordCommand
	if i.Tool != assetWriteTool || !validID(in.AccountID) || !validID(in.RequestID) || !validDate(in.Date) || (in.Currency != "" && !in.Currency.valid()) || !mcpText(in.Note, 2000, false) || !mcpText(in.SourceRef, 256, false) {
		return c, mcpInvalid("account_id", "request_id", "date", "currency", "note", "source_ref")
	}
	amount, err := ParseMoney(in.Amount)
	if err != nil || amount < 0 {
		return c, mcpInvalid("amount")
	}
	var prefix string
	switch in.Scope {
	case "positions_only":
		prefix = "股票池：仅持仓市值，不含券商现金"
	case "positions_and_cash":
		prefix = "全账户：持仓市值及券商现金"
	default:
		return c, mcpInvalid("scope")
	}
	note := in.Note
	if includeScopePrefix {
		note = prefix
		if in.Note != "" {
			note += "；" + in.Note
		}
	}
	return AccountRecordCommand{Action: CreateOperation, AccountID: in.AccountID, ID: "manual-" + receiptDigest(key), Currency: in.Currency, Entry: &AccountEntry{Kind: "asset", Date: in.Date, TotalAssets: &amount, Note: note}}, nil
}

type MCPAssetQuery struct {
	AccountID string `json:"account_id"`
	Date      string `json:"date"`
}

type MCPAssetDay struct {
	Account MCPAccount     `json:"account"`
	Date    string         `json:"date"`
	Count   int            `json:"observation_count"`
	Latest  *AccountRecord `json:"latest"`
}

// Use the same last-explicit-amount rule as the returns ledger, including
// snapshots attached to a cash flow. A weekly carry is not a new observation.
func assetDayTx(ctx context.Context, tx *sql.Tx, q MCPAssetQuery) (MCPAssetDay, error) {
	out := MCPAssetDay{Date: q.Date}
	info, err := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE id=?`, q.AccountID))
	if err != nil {
		return out, err
	}
	out.Account = mcpAccount(info)
	const where = ` WHERE account_id=? AND business_date=? AND voided=0 AND total_assets_minor IS NOT NULL AND (origin!='weekly_carry' OR manual_assertion=1)`
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM account_records`+where, q.AccountID, q.Date).Scan(&out.Count); err != nil || out.Count == 0 {
		return out, err
	}
	r, err := scanAccountRecord(tx.QueryRowContext(ctx, accountRecordSelect+where+` ORDER BY sequence DESC LIMIT 1`, q.AccountID, q.Date))
	if err == nil {
		r, err = reportingRecord(ctx, tx, r, info.Currency)
		out.Latest = &r
	}
	return out, err
}

func (s MCPService) AssetDay(ctx context.Context, q MCPAssetQuery) (out MCPAssetDay, err error) {
	if !validID(q.AccountID) || !validDate(q.Date) {
		return out, mcpInvalid("account_id", "date")
	}
	err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = assetDayTx(ctx, tx, q)
		return e
	})
	return
}

type MCPAssetResult struct {
	RequestID string        `json:"request_id"`
	ReceiptID string        `json:"receipt_id"`
	Scope     string        `json:"scope"`
	Record    AccountRecord `json:"record"`
}

func (i mcpAssetIntent) result(key, raw string) (MCPAssetResult, error) {
	out := MCPAssetResult{RequestID: i.Input.RequestID, ReceiptID: key, Scope: i.Input.Scope}
	err := decodeReceipt(raw, &out.Record)
	return out, err
}

func (s MCPService) RecordAsset(ctx context.Context, in MCPAssetInput) (MCPAssetResult, error) {
	var out MCPAssetResult
	i := mcpAssetIntent{assetWriteTool, in}
	key := mcpWriteKey(in.AccountID, in.RequestID)
	c, err := i.command(key)
	if err != nil {
		return out, err
	}
	marks, err := s.Store.prepareWriteMark(ctx, key, i, in.AccountID, "", in.Currency, in.Date, s.FX)
	if err != nil {
		return out, err
	}
	raw, err := s.Store.accountReceipt(ctx, key, "account_record", i, func(tx *sql.Tx) (any, int64, error) {
		today, _, err := s.Store.cutoff()
		if err != nil {
			return nil, 0, err
		}
		day, err := assetDayTx(ctx, tx, MCPAssetQuery{in.AccountID, in.Date})
		if err != nil {
			return nil, 0, err
		}
		if in.Date < day.Account.OpeningDate || in.Date > today {
			return nil, 0, mcpInvalid("date")
		}
		if day.Count > 0 {
			e := mcpIssue("asset_already_recorded", "该日已有资产观察值，请核对原记录", "read_asset_snapshot", "date")
			e.Details["record_id"] = day.Latest.ID
			return nil, 0, e
		}
		return s.Store.applyAccountRecordTx(ctx, tx, key, c, &mcpAuditMetadata{SchemaVersion: 1, Transport: "mcp", Tool: assetWriteTool, RequestID: in.RequestID, SourceRef: in.SourceRef}, marks)
	})
	if err != nil {
		return out, err
	}
	return i.result(key, string(raw))
}

func validateMCPAssetReceipt(ctx context.Context, tx *sql.Tx, i mcpAssetIntent, raw, key string, auditID int64) error {
	c, err := i.command(key)
	if err != nil || key != mcpWriteKey(i.Input.AccountID, i.Input.RequestID) {
		return ErrCorrupt
	}
	if err = validateAccountReceipt(ctx, tx, c, raw, key, auditID); err != nil {
		legacy, lerr := i.legacyCommand(key)
		if lerr != nil || validateAccountReceipt(ctx, tx, legacy, raw, key, auditID) != nil {
			return err
		}
	}
	out, err := i.result(key, raw)
	if err != nil || (i.Input.Currency != "" && out.Record.Currency != i.Input.Currency) {
		return ErrCorrupt
	}
	var rawMeta string
	err = tx.QueryRowContext(ctx, `SELECT metadata_json FROM audit_log WHERE id=?`, auditID).Scan(&rawMeta)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var meta recordAuditMetadata
	if err != nil || decodeReceipt(rawMeta, &meta) != nil || meta.Transport != "mcp" || meta.Tool != assetWriteTool || meta.RequestID != i.Input.RequestID || meta.SourceRef != i.Input.SourceRef {
		return ErrCorrupt
	}
	return nil
}
