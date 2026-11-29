package ledger

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
)

const repairPreviewTool = "ledger_preview_settlement_repair"
const repairApplyTool = "ledger_restore_settlement_evidence"

// This operation accepts no replacement rates. Only stock entries changed by
// one proven legacy currency switch are eligible. An intervening edit, a cash
// anchor or a restated account observation needs a separate reconciliation.
type MCPRepairQuery struct {
	AccountID       string `json:"account_id"`
	SwitchRequestID string `json:"switch_request_id"`
}
type MCPRepairRow struct {
	Instrument     instrumentJSON `json:"instrument"`
	Entry          StockEntry     `json:"entry_before_switch"`
	CurrentVersion string         `json:"current_version"`
	CurrentFX      Rate           `json:"current_fx"`
}
type MCPRepairPreview struct {
	AccountID       string         `json:"account_id"`
	SwitchRequestID string         `json:"switch_request_id"`
	SwitchAuditID   string         `json:"switch_audit_id"`
	StockVersion    string         `json:"stock_version"`
	FromCurrency    Currency       `json:"from_currency"`
	ToCurrency      Currency       `json:"to_currency"`
	Rows            []MCPRepairRow `json:"rows"`
	Digest          string         `json:"plan_digest"`
}

func repairReview() error {
	return mcpIssue("repair_requires_review", "切换影响范围或当前版本与原审计不一致，未恢复任何记录", "reload_state")
}

func inspectRepair(ctx context.Context, tx *sql.Tx, q MCPRepairQuery, st stockState) (out MCPRepairPreview, err error) {
	key := mcpWriteKey(q.AccountID, q.SwitchRequestID)
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT request_json FROM idempotency_receipts WHERE key=? AND kind='account_profile'`, key).Scan(&raw); errors.Is(err, sql.ErrNoRows) {
		return out, mcpIssue("switch_not_found", "未找到该账户原币种切换回执", "select_existing", "switch_request_id")
	} else if err != nil {
		return out, err
	}
	var intent accountCurrencyIntent
	if decodeReceipt(raw, &intent) != nil || intent.AccountID != q.AccountID {
		return out, ErrCorrupt
	}
	saved, ok, err := loadReceipt(ctx, tx, key, "account_profile", raw)
	if err != nil {
		return out, err
	}
	if !ok {
		return out, ErrCorrupt
	}
	if err = validateAccountReceipt(ctx, tx, intent, saved.Response, key, saved.AuditID); err != nil {
		return out, err
	}
	var modern bool
	if err = tx.QueryRowContext(ctx, `SELECT json_extract(metadata_json,'$.from_currency'),json_extract(metadata_json,'$.to_currency'),coalesce(json_extract(metadata_json,'$.reporting_only'),0) FROM audit_log WHERE id=?`, saved.AuditID).Scan(&out.FromCurrency, &out.ToCurrency, &modern); err != nil {
		return out, err
	}
	if modern || !out.FromCurrency.valid() || out.FromCurrency == out.ToCurrency || out.ToCurrency != intent.Currency {
		return out, repairReview()
	}
	var otherEffects bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE account_id=? AND ((correlation_id=? AND entity_type='account_record') OR (entity_type='account' AND json_type(metadata_json,'$.from_currency')='text' AND id<? AND coalesce(json_extract(metadata_json,'$.reporting_only'),0)=0) OR (correlation_id=? AND entity_type='stock_journal' AND (json_type(before_json,'$.cash')='object' OR json_type(after_json,'$.cash')='object'))))`, q.AccountID, key, saved.AuditID, key).Scan(&otherEffects); err != nil {
		return out, err
	}
	if otherEffects || st.account.OpeningCash != 0 {
		return out, repairReview()
	}
	out.AccountID, out.SwitchRequestID, out.SwitchAuditID, out.StockVersion = q.AccountID, q.SwitchRequestID, strconv.FormatInt(saved.AuditID, 10), st.version()
	rows, err := tx.QueryContext(ctx, `SELECT a.entity_id,a.before_json,a.after_json,coalesce(p.after_json,''),coalesce(e.payload,''),a.id,coalesce(e.audit_id,0),coalesce(p.id,0),coalesce(p.correlation_id,'') FROM audit_log a LEFT JOIN audit_log p ON p.account_id=a.account_id AND p.entity_type=a.entity_type AND p.entity_id=a.entity_id AND p.version=a.version-1 LEFT JOIN stock_entries e ON e.account_id=a.account_id AND e.id=a.entity_id WHERE a.account_id=? AND a.entity_type='stock_entry' AND a.correlation_id=? AND a.action='replace' ORDER BY a.id LIMIT 501`, q.AccountID, key)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	history, err := loadDenominations(ctx, tx, q.AccountID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id, b, a, prev, current, prevKey string
		var changedID, currentID, prevID int64
		if err := rows.Scan(&id, &b, &a, &prev, &current, &changedID, &currentID, &prevID, &prevKey); err != nil {
			return out, err
		}
		if b != prev || prevID <= 0 {
			return out, ErrCorrupt
		}
		if a != current || changedID != currentID || len(out.Rows) >= 500 {
			return out, repairReview()
		}
		var before, after StockEntry
		if decodeReceipt(b, &before) != nil || decodeReceipt(a, &after) != nil || !validStockEntry(before) || !validStockEntry(after) || id != before.ID || before.Voided || before.Kind == "closed" {
			return out, ErrCorrupt
		}
		v, e := positiveInteger(before.Version)
		if e != nil || after.Version != strconv.FormatInt(v+1, 10) {
			return out, ErrCorrupt
		}
		i, ok := st.instruments[before.InstrumentID]
		if !ok {
			return out, ErrCorrupt
		}
		wantFX := Rate(0)
		if i.Currency == out.ToCurrency {
			wantFX = 100000000
		}
		// Match precisely the transformation made by v1.9, including its
		// restriction to the identity and unknown markers. Nothing else is undone.
		cmp := before
		cmp.Version, cmp.UpdatedAt, cmp.FX, cmp.SettlementFX = after.Version, after.UpdatedAt, wantFX, nil
		if !reflect.DeepEqual(cmp, after) || before.FX == after.FX || (before.FX != 0 && before.FX != 100000000) {
			return out, repairReview()
		}
		if before.FXCurrency == "" {
			before.FXCurrency = history.at(prevID, prevKey, st.account.Currency)
			if before.SettlementFX != nil {
				before.FXCurrency = before.SettlementFX.Quote
			}
		}
		if !before.FXCurrency.valid() {
			return out, ErrCorrupt
		}
		out.Rows = append(out.Rows, MCPRepairRow{instrumentJSON{i.ID, i.Market, i.Code, i.Name, i.Currency}, before, after.Version, after.FX})
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(out.Rows) == 0 {
		return out, mcpIssue("no_affected_entries", "原切换没有可恢复的证券汇率记录", "inspect_receipt")
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	out.Digest = receiptDigest(string(encoded))
	return out, nil
}

func (s MCPService) PreviewSettlementRepair(ctx context.Context, q MCPRepairQuery) (out MCPRepairPreview, err error) {
	if !validID(q.AccountID) || !validID(q.SwitchRequestID) {
		return out, mcpInvalid("account_id", "switch_request_id")
	}
	err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		st, e := readStockState(ctx, tx, q.AccountID)
		if e != nil {
			return e
		}
		out, e = inspectRepair(ctx, tx, q, st)
		return e
	})
	return
}

type MCPRepairInput struct {
	MCPRepairQuery
	RequestID       string `json:"request_id"`
	ExpectedVersion string `json:"expected_version"`
	PlanDigest      string `json:"plan_digest"`
	Reason          string `json:"reason"`
}

func (in MCPRepairInput) mcpWriteIdentity() MCPWriteFields {
	return MCPWriteFields{RequestID: in.RequestID, AccountID: in.AccountID, ExpectedVersion: in.ExpectedVersion}
}
func (in MCPRepairInput) valid() bool {
	v, e := positiveInteger(in.ExpectedVersion)
	h, err := hex.DecodeString(in.PlanDigest)
	return validID(in.AccountID) && validID(in.RequestID) && validID(in.SwitchRequestID) && in.RequestID != in.SwitchRequestID && v > 0 && e == nil && err == nil && len(h) == 32 && hex.EncodeToString(h) == in.PlanDigest && mcpText(in.Reason, 512, true)
}

type settlementRepairIntent struct {
	Tool  string         `json:"tool"`
	Input MCPRepairInput `json:"input"`
}
type MCPRepairResult struct {
	AccountID     string `json:"account_id"`
	RequestID     string `json:"request_id"`
	ReceiptID     string `json:"receipt_id"`
	SwitchAuditID string `json:"switch_audit_id"`
	Digest        string `json:"plan_digest"`
	Restored      int    `json:"restored_count"`
	StockVersion  string `json:"stock_version"`
}

func (s MCPService) RestoreSettlementEvidence(ctx context.Context, in MCPRepairInput) (out MCPRepairResult, err error) {
	if !in.valid() {
		return out, mcpInvalid("account_id", "switch_request_id", "request_id", "expected_version", "plan_digest", "reason")
	}
	key := mcpWriteKey(in.AccountID, in.RequestID)
	intent := settlementRepairIntent{repairApplyTool, in}
	raw, err := s.Store.accountReceipt(ctx, key, "stock_command", intent, func(tx *sql.Tx) (any, int64, error) {
		st, e := readStockState(ctx, tx, in.AccountID)
		if e != nil {
			return nil, 0, e
		}
		if st.version() != in.ExpectedVersion {
			return nil, 0, ErrVersion
		}
		p, e := inspectRepair(ctx, tx, in.MCPRepairQuery, st)
		if e != nil {
			return nil, 0, e
		}
		if p.Digest != in.PlanDigest {
			return nil, 0, repairReview()
		}
		today, stamp, e := s.Store.cutoff()
		if e != nil {
			return nil, 0, e
		}
		cash, balances, e := st.projectCash(today)
		if e != nil {
			return nil, 0, e
		}
		if st.current.Snapshot == nil {
			return nil, 0, repairReview()
		}
		snapshot := *st.current.Snapshot
		indices := map[string]int{}
		for n, entry := range st.entries {
			indices[entry.ID] = n
		}
		for _, r := range p.Rows {
			n, ok := indices[r.Entry.ID]
			if !ok {
				return nil, 0, ErrCorrupt
			}
			old := st.entries[n]
			next := old
			next.FX, next.FXCurrency, next.SettlementFX = r.Entry.FX, r.Entry.FXCurrency, r.Entry.SettlementFX
			if e := putStockEntry(ctx, tx, in.AccountID, key, "human", stamp, &next, &old); e != nil {
				return nil, 0, e
			}
			st.entries[n] = next
		}
		n, b, e := st.projectCash(today)
		if e != nil || n != cash || !slices.Equal(b, balances) {
			return nil, 0, repairReview()
		}
		if _, e = saveStockProjection(ctx, tx, &st, key, "human", today, stamp); e != nil {
			return nil, 0, e
		}
		if st.current.Snapshot.Cash != snapshot.Cash || !slices.Equal(st.current.Snapshot.CashBalances, snapshot.CashBalances) || !slices.Equal(st.current.Snapshot.Positions, snapshot.Positions) {
			return nil, 0, repairReview()
		}
		result := MCPRepairResult{in.AccountID, in.RequestID, key, p.SwitchAuditID, p.Digest, len(p.Rows), st.version()}
		audit, e := appendAudit(ctx, tx, key, "restore", "settlement_repair", key, in.AccountID, 1, stamp, "human", nil, result, mcpAuditMetadata{1, "mcp", repairApplyTool, in.RequestID, in.SwitchRequestID, in.Reason})
		return result, audit, e
	})
	if err == nil {
		err = decodeReceipt(string(raw), &out)
	}
	return
}

func validateRepairReceipt(ctx context.Context, tx *sql.Tx, i settlementRepairIntent, raw, key string, auditID int64) error {
	in := i.Input
	var result MCPRepairResult
	if !in.valid() || i.Tool != repairApplyTool || key != mcpWriteKey(in.AccountID, in.RequestID) || decodeReceipt(raw, &result) != nil || result.AccountID != in.AccountID || result.ReceiptID != key || result.RequestID != in.RequestID || result.Digest != in.PlanDigest || result.Restored <= 0 || result.Restored > 500 {
		return ErrCorrupt
	}
	v, _ := positiveInteger(in.ExpectedVersion)
	if result.StockVersion != strconv.FormatInt(v+1, 10) {
		return ErrCorrupt
	}
	var committed, metadata string
	if err := tx.QueryRowContext(ctx, `SELECT after_json,metadata_json FROM audit_log WHERE id=? AND account_id=? AND entity_type='settlement_repair' AND entity_id=? AND correlation_id=? AND action='restore' AND version=1 AND source='human'`, auditID, in.AccountID, key, key).Scan(&committed, &metadata); err != nil || committed != raw {
		return ErrCorrupt
	}
	var proof mcpAuditMetadata
	if decodeReceipt(metadata, &proof) != nil || proof != (mcpAuditMetadata{1, "mcp", repairApplyTool, in.RequestID, in.SwitchRequestID, in.Reason}) {
		return ErrCorrupt
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log a JOIN audit_log original ON original.account_id=a.account_id AND original.entity_type=a.entity_type AND original.entity_id=a.entity_id AND original.correlation_id=? WHERE a.account_id=? AND a.correlation_id=? AND a.entity_type='stock_entry' AND a.action='replace' AND a.version=original.version+1 AND a.before_json=original.after_json AND json_extract(a.after_json,'$.fx')=json_extract(original.before_json,'$.fx') AND json_extract(a.after_json,'$.settlement_fx') IS json_extract(original.before_json,'$.settlement_fx')`, mcpWriteKey(in.AccountID, in.SwitchRequestID), in.AccountID, key).Scan(&n); err != nil || n != result.Restored {
		return ErrCorrupt
	}
	return nil
}
