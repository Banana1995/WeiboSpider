package ledger

import (
	"context"
	"database/sql"
	"strconv"
)

// A statement's settlement denomination and a book's reporting currency can
// differ. For older payloads, audit IDs locate the profile in force when the
// amount was written (even when a backfill shares a timestamp with a switch).
type denominationEvent struct {
	id            int64
	key           string
	from, to      Currency
	reportingOnly bool
}
type denominationHistory []denominationEvent

func loadDenominations(ctx context.Context, tx *sql.Tx, account string) (denominationHistory, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,correlation_id,json_extract(metadata_json,'$.from_currency'),json_extract(metadata_json,'$.to_currency'),coalesce(json_extract(metadata_json,'$.reporting_only'),0) FROM audit_log WHERE account_id=? AND entity_type='account' AND json_type(metadata_json,'$.from_currency')='text' ORDER BY id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var h denominationHistory
	for rows.Next() {
		var e denominationEvent
		if err := rows.Scan(&e.id, &e.key, &e.from, &e.to, &e.reportingOnly); err != nil {
			return nil, err
		}
		if !e.from.valid() || !e.to.valid() || e.from == e.to {
			return nil, ErrCorrupt
		}
		h = append(h, e)
	}
	return h, rows.Err()
}

func (h denominationHistory) at(id int64, key string, current Currency) Currency {
	for _, e := range h {
		if id < e.id {
			if !e.reportingOnly && key != "" && e.key == key {
				return e.to
			}
			return e.from
		}
	}
	return current
}

func (st stockState) settlementTarget(old *StockEntry) Currency {
	if old != nil && old.FXCurrency.valid() {
		return old.FXCurrency
	}
	if a := st.journal.Cash; a != nil && a.Currency.valid() {
		return a.Currency
	}
	return st.account.Currency
}

// CashBalances here is a read projection. An unsplit foreign scalar is shown
// as unsplit; never create a broker-channel observation or transfer for it.
func reportingCash(cash Money, balances []CashBalance, native, target Currency) (Money, []CashBalance, error) {
	if len(balances) > 0 {
		n, e := cashInCurrency(balances, target)
		return n, balances, e
	}
	if cash > 0 && native.valid() && native != target {
		return 0, []CashBalance{{Channel: "未分渠道（现金合计）", Currency: native, Amount: cash}}, nil
	}
	return cash, nil, nil
}

func holdingsAtCurrency(raw CurrentHoldings, native, target Currency) (CurrentHoldings, error) {
	if raw.Snapshot != nil {
		p := *raw.Snapshot
		var e error
		p.Cash, p.CashBalances, e = reportingCash(p.Cash, p.CashBalances, native, target)
		if e != nil {
			return raw, e
		}
		raw.Snapshot = &p
	}
	return raw, nil
}

func readCurrentHoldings(ctx context.Context, tx *sql.Tx, id string) (CurrentHoldings, error) {
	raw, e := readCurrentHoldingsRaw(ctx, tx, id)
	if e != nil || raw.Snapshot == nil {
		return raw, e
	}
	var target Currency
	if e = tx.QueryRowContext(ctx, `SELECT currency FROM accounts WHERE id=?`, id).Scan(&target); e != nil {
		return raw, e
	}
	audit, e := strconv.ParseInt(raw.AuditID, 10, 64)
	if e != nil {
		return raw, ErrCorrupt
	}
	native := target
	if len(raw.Snapshot.CashBalances) == 0 && raw.Snapshot.Cash != 0 {
		var key string
		if e = tx.QueryRowContext(ctx, `SELECT correlation_id FROM audit_log WHERE id=?`, audit).Scan(&key); e != nil {
			return raw, e
		}
		h, e := loadDenominations(ctx, tx, id)
		if e != nil {
			return raw, e
		}
		native = h.at(audit, key, target)
	}
	return holdingsAtCurrency(raw, native, target)
}
