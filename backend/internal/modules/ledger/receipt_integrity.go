package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
)

// Frozen Go-writer JSON must have its exact shape: no missing/unknown fields,
// alternate numeric representations or identity substitutions.
func decodeReceipt[T any](payload string, out *T) error {
	raw := []byte(payload)
	if json.Unmarshal(raw, out) != nil {
		return ErrCorrupt
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return ErrCorrupt
	}
	// Fast path: Go's canonical encoding contains no duplicate keys, no unknown
	// fields, and canonical formatting. Byte-for-byte equality proves integrity
	// without re-decoding into generic maps or running reflect.DeepEqual.
	if bytes.Equal(bytes.TrimSpace(raw), encoded) {
		return nil
	}
	shape := json.NewDecoder(bytes.NewReader(raw))
	shape.UseNumber()
	if uniqueJSON(shape, 0, true) != nil {
		return ErrCorrupt
	}
	// SQLite's JSON writer and Go's writer escape HTML differently. Compare
	// exact JSON shapes/values with json.Number, never float64, without rewriting
	// either frozen byte string. Missing and unknown fields remain distinguishable.
	var original, canonical any
	a := json.NewDecoder(bytes.NewReader(raw))
	a.UseNumber()
	b := json.NewDecoder(bytes.NewReader(encoded))
	b.UseNumber()
	if a.Decode(&original) != nil || b.Decode(&canonical) != nil || !reflect.DeepEqual(original, canonical) {
		return ErrCorrupt
	}
	return nil
}

type reportedAccountIntent struct {
	Action string
	Input  ReportedAccountInput
}

type storedReceipt struct {
	Response string
	AuditID  int64
}

func receiptDigest(request string) string {
	digest := sha256.Sum256([]byte(request))
	return hex.EncodeToString(digest[:])
}

func loadReceipt(ctx context.Context, tx *sql.Tx, key, kind, request string) (storedReceipt, bool, error) {
	var result storedReceipt
	var storedKind, storedHash, storedRequest string
	err := tx.QueryRowContext(ctx, `SELECT kind,request_hash,request_json,response_json,audit_id
		FROM idempotency_receipts WHERE key=?`, key).
		Scan(&storedKind, &storedHash, &storedRequest, &result.Response, &result.AuditID)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, nil
	}
	if err != nil {
		return result, false, err
	}
	if storedHash != receiptDigest(storedRequest) || !json.Valid([]byte(storedRequest)) || !json.Valid([]byte(result.Response)) {
		return result, true, ErrCorrupt
	}
	if storedKind != kind || storedRequest != request {
		return result, true, ErrIdempotency
	}
	var auditExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE id=?)`, result.AuditID).Scan(&auditExists); err != nil {
		return result, true, err
	}
	if !auditExists {
		return result, true, ErrCorrupt
	}
	if kind != "account_delete" {
		var deleted bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log a JOIN audit_log d
			ON d.account_id=a.account_id AND d.entity_type='account_delete' WHERE a.id=?)`, result.AuditID).Scan(&deleted); err != nil {
			return result, true, err
		}
		if deleted {
			return result, true, ErrNotFound
		}
	}
	return result, true, nil
}

func saveReceipt(ctx context.Context, tx *sql.Tx, key, kind, request, response string, auditID int64) error {
	var stamp string
	if err := tx.QueryRowContext(ctx, `SELECT recorded_at FROM audit_log WHERE id=?`, auditID).Scan(&stamp); err != nil {
		return ErrCorrupt
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO idempotency_receipts
		(key,kind,request_hash,request_json,response_json,audit_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		key, kind, receiptDigest(request), request, response, auditID, stamp)
	return constraintError(err)
}

func validateAccountReceipt(ctx context.Context, tx *sql.Tx, intent any, payload, key string, auditID int64) error {
	switch c := intent.(type) {
	case settlementRepairIntent:
		return validateRepairReceipt(ctx, tx, c, payload, key, auditID)
	case mcpAssetIntent:
		return validateMCPAssetReceipt(ctx, tx, c, payload, key, auditID)
	case mcpFlowIntent:
		return validateMCPFlowReceipt(ctx, tx, c, payload, key, auditID)
	case accountProfileIntent:
		expected, err := positiveInteger(c.ExpectedVersion)
		if err != nil || expected == 9223372036854775807 {
			return ErrCorrupt
		}
		version := expected + 1
		var result accountJSON
		if decodeReceipt(payload, &result) != nil || result.ID != c.AccountID || result.Name != c.Name || result.Version != strconv.FormatInt(version, 10) {
			return ErrCorrupt
		}
		var current int64
		if err := tx.QueryRowContext(ctx, `SELECT version FROM accounts WHERE id=?`, c.AccountID).Scan(&current); err != nil {
			return ErrCorrupt
		}
		if current != version {
			return ErrCorrupt
		}
		var matches bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE id=?
			AND entity_type='account' AND entity_id=? AND account_id=? AND action='replace'
			AND version=? AND source='human' AND correlation_id=? AND after_json=?)`,
			auditID, c.AccountID, c.AccountID, version, key, payload).Scan(&matches); err != nil {
			return err
		}
		if !matches {
			return ErrCorrupt
		}
		info, err := readAccountInfo(ctx, tx, c.AccountID)
		if err != nil || !reflect.DeepEqual(publicAccount(info), result) {
			return ErrCorrupt
		}
		return nil
	case accountArchiveIntent:
		expected, err := positiveInteger(c.ExpectedVersion)
		if err != nil || expected == 9223372036854775807 {
			return ErrCorrupt
		}
		version := expected + 1
		var result accountJSON
		if decodeReceipt(payload, &result) != nil || result.ID != c.AccountID || result.Archived != c.Archived || result.Version != strconv.FormatInt(version, 10) {
			return ErrCorrupt
		}
		if (c.Archived && result.ArchivedAt == "") || (!c.Archived && result.ArchivedAt != "") {
			return ErrCorrupt
		}
		var matches bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE id=?
			AND entity_type='account' AND entity_id=? AND account_id=? AND action='replace'
			AND version=? AND source='human' AND correlation_id=? AND after_json=?)`,
			auditID, c.AccountID, c.AccountID, version, key, payload).Scan(&matches); err != nil {
			return err
		}
		if !matches {
			return ErrCorrupt
		}
		info, err := readAccountInfo(ctx, tx, c.AccountID)
		if err != nil || info.Version < version || (info.Version == version && info.Archived != c.Archived) {
			return ErrCorrupt
		}
		return nil
	case accountDeleteIntent:
		var result AccountDeletion
		if decodeReceipt(payload, &result) != nil || result.AccountID != c.AccountID || !result.Deleted {
			return ErrCorrupt
		}
		var valid bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE id=?
			AND entity_type='account_delete' AND entity_id=? AND account_id=? AND action='delete'
			AND version=1 AND source='human' AND correlation_id=? AND after_json=?)
			AND NOT EXISTS(SELECT 1 FROM accounts WHERE id=?)`, auditID, c.AccountID, c.AccountID, key, payload, c.AccountID).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return ErrCorrupt
		}
		return nil
	case AccountRecordCommand:
		var r AccountRecord
		if err := decodeReceipt(payload, &r); err != nil {
			return err
		}
		version := int64(1)
		if c.Action != CreateOperation {
			v, err := positiveInteger(c.ExpectedVersion)
			if err != nil || v == 9223372036854775807 {
				return ErrCorrupt
			}
			version = v + 1
		}
		if r.ID != c.ID || r.AccountID != c.AccountID || r.Version != strconv.FormatInt(version, 10) || !r.AccountEntry.valid() || r.Voided != (c.Action == VoidOperation) {
			return ErrCorrupt
		}
		if c.Entry != nil && !reflect.DeepEqual(r.AccountEntry, *c.Entry) {
			return ErrCorrupt
		}
		var committed, metadata string
		if err := tx.QueryRowContext(ctx, `SELECT after_json,metadata_json FROM audit_log
			WHERE id=? AND entity_type='account_record' AND entity_id=? AND account_id=?
			AND version=? AND action=? AND recorded_at=? AND correlation_id=? AND source='human'`,
			auditID, r.ID, r.AccountID, version, string(c.Action), r.UpdatedAt, key).Scan(&committed, &metadata); err != nil || committed != payload {
			return ErrCorrupt
		}
		var reason recordAuditMetadata
		if decodeReceipt(metadata, &reason) != nil || reason.Reason != c.Reason || !validDate(reason.FromDate) {
			return ErrCorrupt
		}
		current, err := scanAccountRecord(tx.QueryRowContext(ctx, accountRecordSelect+` WHERE account_id=? AND id=?`, r.AccountID, r.ID))
		if errors.Is(err, ErrNotFound) {
			var retired bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE entity_type='account_record' AND action IN ('remove_duplicate','remove_misimport') AND account_id=? AND entity_id=? AND version>?)`, r.AccountID, r.ID, version).Scan(&retired); err != nil {
				return err
			}
			if retired {
				return nil
			}
		}
		currentVersion, versionErr := positiveInteger(current.Version)
		if err != nil || versionErr != nil || currentVersion < version {
			return ErrCorrupt
		}
		return nil
	case accountCurrencyIntent:
		var result accountJSON
		if decodeReceipt(payload, &result) != nil || result.ID != c.AccountID || result.Currency != c.Currency {
			return ErrCorrupt
		}
		expected, err := positiveInteger(c.ExpectedVersion)
		if err != nil || result.Version != strconv.FormatInt(expected+1, 10) {
			return ErrCorrupt
		}
		var action, raw, correlation string
		var version int64
		if err := tx.QueryRowContext(ctx, `SELECT action,after_json,correlation_id,version FROM audit_log
			WHERE id=? AND entity_type='account' AND entity_id=? AND account_id=? AND source='human'`,
			auditID, c.AccountID, c.AccountID).Scan(&action, &raw, &correlation, &version); err != nil {
			return ErrCorrupt
		}
		var audited accountJSON
		if action != "replace" || correlation != key || version != expected+1 || decodeReceipt(raw, &audited) != nil || !reflect.DeepEqual(audited, result) {
			return ErrCorrupt
		}
		info, err := readAccountInfo(ctx, tx, c.AccountID)
		if err != nil || info.Version < expected+1 || (info.Version == expected+1 && info.Currency != c.Currency) {
			return ErrCorrupt
		}
		return nil
	case reportedAccountIntent:
		var result accountJSON
		if err := decodeReceipt(payload, &result); err != nil {
			return err
		}
		want := accountJSON{ID: c.Input.ID, Name: c.Input.Name, Currency: c.Input.Currency, OpeningDate: c.Input.OpeningDate, Version: "1"}
		if !reflect.DeepEqual(result, want) {
			return ErrCorrupt
		}
		var action, raw, correlation string
		if err := tx.QueryRowContext(ctx, `SELECT action,after_json,correlation_id FROM audit_log
			WHERE id=? AND entity_type='account' AND entity_id=? AND account_id=? AND version=1 AND source='human'`,
			auditID, want.ID, want.ID).Scan(&action, &raw, &correlation); err != nil {
			return ErrCorrupt
		}
		var audited accountJSON
		if action != "create" || correlation != key || decodeReceipt(raw, &audited) != nil || !reflect.DeepEqual(audited, want) {
			return ErrCorrupt
		}
		info, err := readAccountInfo(ctx, tx, want.ID)
		if err != nil || !reflect.DeepEqual(publicAccount(info), want) {
			return ErrCorrupt
		}
		return nil
	default:
		return ErrCorrupt
	}
}

func validateImportReceipt(batch *storedImport, result importReceipt, key string, auditID int64) error {
	if batch == nil || batch.AuditID != auditID {
		return ErrCorrupt
	}
	want := batch.result(key)
	// Pre-incremental duplicate receipts reported the original file size. Return
	// those frozen receipts verbatim, including after subsequent appends.
	if want.Duplicate && key != batch.Correlation && batch.Metadata.SkippedCount == 0 && result.SkippedCount == 0 {
		want.ImportedCount, want.SkippedCount = want.SkippedCount, 0
	}
	if result != want {
		return ErrCorrupt
	}
	return nil
}
