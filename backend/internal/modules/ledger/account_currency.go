package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Keep this intent wire-compatible with the original account_profile receipts.
// The audited reason is also checked on replay, including for old receipts.
type accountCurrencyIntent struct {
	AccountID       string   `json:"account_id"`
	Currency        Currency `json:"currency"`
	ExpectedVersion string   `json:"expected_version"`
}

// ChangeCurrency changes the reporting profile, never a fact in either journal.
// The read phase resolves only missing (native, target, record date) marks. The
// commit phase rechecks the actual records, profile and receipt atomically.
func (s *Store) ChangeCurrency(ctx context.Context, key, id string, target Currency, expected, reason string, fx FXProvider) (json.RawMessage, int, error) {
	if !validID(key) || !validID(id) || !target.valid() || strings.TrimSpace(reason) == "" || len(reason) > 512 {
		return nil, 0, ErrOperation
	}
	want, err := positiveInteger(expected)
	if err != nil || want == math.MaxInt64 {
		return nil, 0, ErrOperation
	}
	intent := accountCurrencyIntent{id, target, expected}
	encoded, err := json.Marshal(intent)
	if err != nil {
		return nil, 0, err
	}
	var result json.RawMessage
	var count int
	needed := map[FXRequest]bool{}
	var prepared map[FXRequest]FXQuote
	phase := func(tx *sql.Tx, commit bool) error {
		receipt, found, e := loadReceipt(ctx, tx, key, "account_profile", string(encoded))
		if e != nil {
			return e
		}
		if found {
			if e := validateAccountReceipt(ctx, tx, intent, receipt.Response, key, receipt.AuditID); e != nil {
				return e
			}
			var oldReason string
			if e := tx.QueryRowContext(ctx, `SELECT json_extract(metadata_json,'$.reason'),coalesce(json_extract(metadata_json,'$.rates_used'),0) FROM audit_log WHERE id=?`, receipt.AuditID).Scan(&oldReason, &count); e != nil {
				return e
			}
			if oldReason != reason {
				return ErrIdempotency
			}
			result = json.RawMessage(receipt.Response)
			return nil
		}
		info, err := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE id=?`, id))
		if err != nil {
			return err
		}
		if info.Version != want {
			return ErrVersion
		}
		if info.Currency == target {
			return ErrOperation
		}
		rows, err := tx.QueryContext(ctx, accountRecordSelect+` WHERE account_id=? AND (flow_minor IS NOT NULL OR total_assets_minor IS NOT NULL) ORDER BY sequence`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		used := map[FXRequest]FXQuote{}
		for rows.Next() {
			r, err := scanAccountRecord(rows)
			if err != nil {
				return err
			}
			base, e := recordCurrency(ctx, tx, r, info.Currency)
			if e != nil {
				return e
			}
			if base == target {
				continue
			}
			req := markRequest(base, target, reportingDate(r))
			q, ok := used[req]
			if !ok {
				if commit {
					q, e = ensureMark(ctx, tx, id, req, prepared)
				} else {
					q, ok, e = readMark(ctx, tx, id, req)
					if !ok {
						needed[req] = true
					}
				}
				if e != nil {
					return e
				}
				used[req] = q
			}
			if commit {
				if _, e = convertRecord(withRecordChannels(r), q); e != nil {
					return e
				}
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = rows.Close(); err != nil || !commit {
			return err
		}
		_, stamp, err := s.cutoff()
		if err != nil {
			return err
		}
		count = len(used)
		out := publicAccount(info)
		out.Currency, out.Version = target, strconv.FormatInt(info.Version+1, 10)
		// The audit row must exist before the guarded update names the swap.
		audit, err := appendAudit(ctx, tx, key, "replace", "account", id, id, info.Version+1, stamp, "human", publicAccount(info), out, map[string]any{"reason": reason, "from_date": info.OpeningDate, "from_currency": info.Currency, "to_currency": target, "reporting_only": true, "rates_used": count})
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE accounts SET currency=?,version=? WHERE id=? AND version=?`, target, info.Version+1, id, info.Version)
		if err != nil {
			return constraintError(err)
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return ErrVersion
		}
		result, err = json.Marshal(out)
		if err != nil {
			return err
		}
		return saveReceipt(ctx, tx, key, "account_profile", string(encoded), string(result), audit)
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error { return phase(tx, false) })
	if err != nil {
		return nil, 0, err
	}
	if result != nil {
		return result, count, nil
	}
	prepared, err = fetchReportingMarks(ctx, needed, fx)
	if err != nil {
		return nil, 0, err
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error { return phase(tx, true) })
	if err != nil {
		return nil, 0, err
	}
	return result, count, nil
}
