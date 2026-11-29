package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// ReportingAmounts is a derived view, never part of a stored fact or a receipt.
// Flow and total_assets on AccountRecord itself always mean native amounts.
type ReportingAmounts struct {
	Currency      Currency       `json:"currency"`
	Flow          *Money         `json:"flow"`
	TotalAssets   *Money         `json:"total_assets"`
	ChannelAssets []ChannelAsset `json:"channel_assets,omitempty"`
	Reference     FXQuote        `json:"reference_fx"`
}

// A business date can precede the date of entry by years. Resolve an untagged
// legacy amount against the profile AT THE AUDIT EVENT, not its business date
// and not the account's present currency. Audit IDs order same-instant writes.
func currencyAtAudit(ctx context.Context, tx *sql.Tx, id string, auditID int64, fallback Currency) (Currency, error) {
	var code sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT json_extract(metadata_json,'$.from_currency') FROM audit_log WHERE account_id=? AND entity_type='account' AND id>? AND json_type(metadata_json,'$.from_currency')='text' ORDER BY id LIMIT 1`, id, auditID).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return "", err
	}
	c := Currency(code.String)
	if !c.valid() {
		return "", ErrCorrupt
	}
	return c, nil
}

func recordCurrency(ctx context.Context, tx *sql.Tx, r AccountRecord, fallback Currency) (Currency, error) {
	if r.Currency.valid() {
		return r.Currency, nil
	}
	if r.Currency != "" {
		return "", ErrCorrupt
	}
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM audit_log WHERE entity_type='account_record' AND account_id=? AND entity_id=? AND version=1`, r.AccountID, r.ID).Scan(&n); err != nil {
		return "", err
	}
	return currencyAtAudit(ctx, tx, r.AccountID, n, fallback)
}

func markRequest(base, target Currency, date string) FXRequest {
	return FXRequest{Base: base, Quote: target, Mode: "historical", Date: date}
}

func validReportingMark(q FXQuote, req FXRequest) bool {
	return req.Base.valid() && req.Quote.valid() && req.Base != req.Quote && validDate(req.Date) && q.Base == req.Base && q.Quote == req.Quote && q.Mode == "historical" && q.RequestedDate == req.Date && validDate(q.Date) && q.Date <= req.Date && q.Rate > 0 && q.Source != ""
}

func readMark(ctx context.Context, tx *sql.Tx, id string, req FXRequest) (q FXQuote, found bool, err error) {
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT payload FROM account_reporting_fx WHERE account_id=? AND business_date=? AND base=? AND quote=?`, id, req.Date, req.Base, req.Quote).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return q, false, nil
	}
	if err != nil {
		return q, false, err
	}
	if decodeReceipt(raw, &q) != nil || !validReportingMark(q, req) {
		return q, false, ErrCorrupt
	}
	return q, true, nil
}

func ensureMark(ctx context.Context, tx *sql.Tx, id string, req FXRequest, prepared map[FXRequest]FXQuote) (FXQuote, error) {
	q, ok, err := readMark(ctx, tx, id, req)
	if err != nil || ok {
		return q, err
	}
	q = prepared[req]
	if !validReportingMark(q, req) {
		return FXQuote{}, ErrFXUnavailable
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return FXQuote{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO account_reporting_fx(account_id,business_date,base,quote,payload) VALUES(?,?,?,?,?)`, id, req.Date, req.Base, req.Quote, string(raw))
	return q, err
}

func reportingDate(r AccountRecord) string {
	// A mechanical weekly carry is not another observation. Retain the date of
	// the underlying source; an explicit assertion uses the record's own date.
	if r.CarriedFrom != nil && !r.ManualAssertion {
		return r.CarriedFrom.Date
	}
	return r.Date
}

func convertRecord(r AccountRecord, q FXQuote) (*ReportingAmounts, error) {
	out := &ReportingAmounts{Currency: q.Quote, Reference: q}
	convert := func(p *Money) (*Money, error) {
		if p == nil {
			return nil, nil
		}
		n, e := ConvertMoney(*p, q.Rate)
		return &n, e
	}
	var err error
	if out.Flow, err = convert(r.Flow); err != nil {
		return nil, err
	}
	if out.TotalAssets, err = convert(r.TotalAssets); err != nil {
		return nil, err
	}
	// The confirmed total is the primary observation. Allocate the cent rounding
	// remainder by cumulative totals so displayed channels add up to that total.
	var sum, prev Money
	for _, ch := range r.ChannelAssets {
		if ch.Amount == nil {
			return nil, ErrCorrupt
		}
		if sum, err = AddMoney(sum, *ch.Amount); err != nil {
			return nil, err
		}
		rounded, e := ConvertMoney(sum, q.Rate)
		if e != nil {
			return nil, e
		}
		v := rounded - prev
		prev = rounded
		out.ChannelAssets = append(out.ChannelAssets, ChannelAsset{Name: ch.Name, Amount: &v})
	}
	return out, nil
}

func reportingRecord(ctx context.Context, tx *sql.Tx, r AccountRecord, target Currency) (AccountRecord, error) {
	r = withRecordChannels(r)
	if r.Flow == nil && r.TotalAssets == nil {
		return r, nil
	}
	c, err := recordCurrency(ctx, tx, r, target)
	if err != nil {
		return r, err
	}
	r.Currency = c
	if c != target {
		q, ok, e := readMark(ctx, tx, r.AccountID, markRequest(c, target, reportingDate(r)))
		if e != nil {
			return r, e
		}
		if !ok {
			return r, ErrFXUnavailable
		}
		r.Reporting, err = convertRecord(r, q)
	}
	return r, err
}

func (r AccountRecord) baseEntry() AccountEntry {
	e := r.AccountEntry
	if r.Reporting != nil {
		e.Flow, e.TotalAssets, e.ChannelAssets = r.Reporting.Flow, r.Reporting.TotalAssets, r.Reporting.ChannelAssets
	}
	return e
}

// The commit transaction revalidates the exact (native currency, reporting
// currency, business date) triple. Provider I/O is outside the transaction.
func fetchReportingMarks(ctx context.Context, requests map[FXRequest]bool, fx FXProvider) (map[FXRequest]FXQuote, error) {
	marks := make(map[FXRequest]FXQuote, len(requests))
	for req := range requests {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if fx == nil {
			return nil, ErrFXUnavailable
		}
		q, err := fx.Fetch(ctx, req)
		if err != nil {
			return nil, err
		}
		if !validReportingMark(q, req) {
			return nil, ErrFXUnavailable
		}
		marks[req] = q
	}
	return marks, nil
}

func (s *Store) prepareWriteMark(ctx context.Context, key string, intent any, account, id string, native Currency, date string, fx FXProvider) (map[FXRequest]FXQuote, error) {
	requests := map[FXRequest]bool{}
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		raw, e := json.Marshal(intent)
		if e != nil {
			return e
		}
		if _, found, e := loadReceipt(ctx, tx, key, "account_record", string(raw)); e != nil || found {
			return e
		}
		info, e := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE id=?`, account))
		if e != nil {
			return e
		}
		if id != "" && (date == "" || native == "") {
			r, e := scanAccountRecord(tx.QueryRowContext(ctx, accountRecordSelect+` WHERE account_id=? AND id=?`, account, id))
			if e != nil && !errors.Is(e, ErrNotFound) {
				return e
			}
			if e == nil {
				if date == "" {
					date = r.Date
				}
				if native == "" {
					native, e = recordCurrency(ctx, tx, r, info.Currency)
					if e != nil {
						return e
					}
				}
			}
		}
		if native == "" || native == info.Currency || date == "" {
			return nil
		}
		if !native.valid() || !validDate(date) {
			return ErrOperation
		}
		req := markRequest(native, info.Currency, date)
		_, found, e := readMark(ctx, tx, account, req)
		if e == nil && !found {
			requests[req] = true
		}
		return e
	})
	if err != nil {
		return nil, err
	}
	return fetchReportingMarks(ctx, requests, fx)
}
