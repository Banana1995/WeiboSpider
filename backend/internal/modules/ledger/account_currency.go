package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// A currency switch restates account-level amounts only. Each record keeps its
// own date and its own historical rate; stored trades, prices and settlement
// rates are never rewritten. A record with an empty currency was written in the
// account's currency at that time.
type accountCurrencyIntent struct {
	AccountID       string   `json:"account_id"`
	Currency        Currency `json:"currency"`
	ExpectedVersion string   `json:"expected_version"`
}

// RecordDates lists every date whose rate the switch needs, before any write.
func (s *Store) RecordDates(ctx context.Context, id string) ([]string, error) {
	out := []string{}
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		info, err := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE id=?`, id))
		if err != nil {
			return err
		}
		out = append(out, info.OpeningDate)
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT business_date FROM account_records WHERE account_id=? ORDER BY business_date`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				return err
			}
			out = append(out, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		var anchor sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT json_extract(payload,'$.cash.date') FROM stock_journals WHERE account_id=?`, id).Scan(&anchor); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if anchor.Valid && validDate(anchor.String) {
			out = append(out, anchor.String)
		}
		return nil
	})
	slices.Sort(out)
	return slices.Compact(out), err
}

// The caller resolves every date's rate first: providers never run inside the
// writing transaction. A missing rate aborts the whole switch.
func (s *Store) ChangeCurrency(ctx context.Context, key, id string, target Currency, expected, reason string, rates map[string]Rate) (json.RawMessage, error) {
	if !validID(id) || !target.valid() || strings.TrimSpace(reason) == "" || len(reason) > 512 {
		return nil, ErrOperation
	}
	want, err := positiveInteger(expected)
	if err != nil {
		return nil, ErrOperation
	}
	intent := accountCurrencyIntent{id, target, expected}
	return s.accountReceipt(ctx, key, "account_profile", intent, func(tx *sql.Tx) (any, int64, error) {
		info, err := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE id=?`, id))
		if err != nil {
			return nil, 0, err
		}
		if info.Version != want {
			return nil, 0, ErrVersion
		}
		if info.Currency == target {
			return nil, 0, ErrOperation
		}
		today, stamp, err := s.cutoff()
		if err != nil {
			return nil, 0, err
		}
		rateFor := func(date string) (Rate, error) {
			r, ok := rates[date]
			if !ok || r <= 0 {
				return 0, ErrConflict
			}
			return r, nil
		}
		rows, err := tx.QueryContext(ctx, accountRecordSelect+` WHERE account_id=?`, id)
		if err != nil {
			return nil, 0, err
		}
		records := []AccountRecord{}
		for rows.Next() {
			r, err := scanAccountRecord(rows)
			if err != nil {
				rows.Close()
				return nil, 0, err
			}
			records = append(records, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, 0, err
		}
		for _, old := range records {
			upd := old
			rate, err := rateFor(old.Date)
			if err != nil {
				return nil, 0, err
			}
			if upd.Flow != nil {
				v, err := ConvertMoney(*upd.Flow, rate)
				if err != nil {
					return nil, 0, err
				}
				upd.Flow = &v
			}
			if len(upd.ChannelAssets) > 0 {
				sum := Money(0)
				for n := range upd.ChannelAssets {
					p := upd.ChannelAssets[n].Amount
					if p == nil {
						continue
					}
					v, err := ConvertMoney(*p, rate)
					if err != nil {
						return nil, 0, err
					}
					upd.ChannelAssets[n].Amount = &v
					if sum, err = AddMoney(sum, v); err != nil {
						return nil, 0, err
					}
				}
				upd.TotalAssets = &sum
			} else if upd.TotalAssets != nil {
				v, err := ConvertMoney(*upd.TotalAssets, rate)
				if err != nil {
					return nil, 0, err
				}
				upd.TotalAssets = &v
			}
			if !upd.validProvenance() {
				return nil, 0, ErrCorrupt
			}
			v, err := positiveInteger(old.Version)
			if err != nil {
				return nil, 0, ErrCorrupt
			}
			upd.Currency = target
			upd.Version = strconv.FormatInt(v+1, 10)
			upd.UpdatedAt = stamp
			if _, err := putAccountRecordVia(ctx, tx, &upd, &old, key, reason, "human", nil); err != nil {
				return nil, 0, err
			}
		}
		// Opening cash is a single account-currency amount at the opening date.
		// It moves together with the currency in one guarded update.
		openingCash := info.OpeningCash
		if openingCash != 0 {
			rate, err := rateFor(info.OpeningDate)
			if err != nil {
				return nil, 0, err
			}
			if openingCash, err = ConvertMoney(openingCash, rate); err != nil {
				return nil, 0, err
			}
		}
		st, err := readStockState(ctx, tx, id)
		if err != nil {
			return nil, 0, err
		}
		if st.journal.Cash != nil {
			rate, err := rateFor(st.journal.Cash.Date)
			if err != nil {
				return nil, 0, err
			}
			v, err := ConvertMoney(st.journal.Cash.Amount, rate)
			if err != nil {
				return nil, 0, err
			}
			st.journal.Cash.Amount = v
		}
		// A same-currency settlement rate of 1 stops meaning anything once the
		// account changes currency; the amount stays, the claim is dropped.
		changed := false
		for n, e := range st.entries {
			i := st.instruments[e.InstrumentID]
			if e.Kind == "closed" || e.Voided || (e.FX != 100000000 && e.FX != 0) {
				continue
			}
			want := Rate(0)
			if i.Currency == target {
				want = 100000000
			}
			if e.FX == want {
				continue
			}
			upd := e
			upd.FX, upd.SettlementFX = want, nil
			if err := putStockEntry(ctx, tx, id, key, "human", stamp, &upd, &e); err != nil {
				return nil, 0, err
			}
			st.entries[n] = upd
			changed = true
		}
		if changed || st.journal.Cash != nil {
			if _, err := saveStockProjection(ctx, tx, &st, key, "human", today, stamp); err != nil {
				return nil, 0, err
			}
		}
		out := publicAccount(info)
		out.Currency, out.Version = target, strconv.FormatInt(info.Version+1, 10)
		// The audit row must exist before the guarded update names the swap.
		audit, err := appendAudit(ctx, tx, key, "replace", "account", id, id, info.Version+1, stamp, "human", publicAccount(info), out, map[string]string{"reason": reason, "from_currency": string(info.Currency), "to_currency": string(target)})
		if err != nil {
			return nil, 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET currency=?,version=?,opening_cash_minor=? WHERE id=? AND version=?`, target, info.Version+1, openingCash, id, info.Version); err != nil {
			return nil, 0, constraintError(err)
		}
		return out, audit, nil
	})
}
