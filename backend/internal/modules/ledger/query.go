package ledger

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

var ErrQuery = errors.New("invalid ledger query")

type PageQuery struct {
	Limit int
	After string
}
type OperationQuery struct {
	AccountID       string
	From            string
	To              string
	Status          string
	Limit           int
	BeforeDate      string
	BeforeSourceRow int
	BeforeSequence  int64
}
type AccountInfo struct {
	ID          string
	Name        string
	Currency    Currency
	OpeningDate string
	OpeningCash Money
	Version     int64
	Archived    bool
	ArchivedAt  string
}

const accountInfoSelect = `SELECT accounts.id,accounts.name,accounts.currency,accounts.opening_date,accounts.opening_cash_minor,accounts.version,CASE WHEN ar.account_id IS NULL THEN 0 ELSE 1 END,coalesce(ar.archived_at,'') FROM accounts LEFT JOIN account_archives ar ON ar.account_id=accounts.id`
const accountInfoLegacySelect = `SELECT id,name,currency,opening_date,opening_cash_minor,version FROM accounts`

func missingArchiveTable(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table: account_archives")
}

func scanAccountInfo(ctx context.Context, row interface{ Scan(...any) error }) (AccountInfo, error) {
	var a AccountInfo
	var archived int
	err := row.Scan(&a.ID, &a.Name, &a.Currency, &a.OpeningDate, &a.OpeningCash, &a.Version, &archived, &a.ArchivedAt)
	if ctx.Err() != nil {
		return AccountInfo{}, ctx.Err()
	}
	if errors.Is(err, sql.ErrNoRows) {
		return AccountInfo{}, ErrNotFound
	}
	if err != nil {
		if missingArchiveTable(err) {
			return AccountInfo{}, err
		}
		return AccountInfo{}, ErrCorrupt
	}
	if archived != 0 && archived != 1 {
		return AccountInfo{}, ErrCorrupt
	}
	a.Archived = archived == 1
	validArchive := (!a.Archived && a.ArchivedAt == "") || (a.Archived && strings.TrimSpace(a.ArchivedAt) != "")
	if !validID(a.ID) || !validText(a.Name) || !a.Currency.valid() || !validDate(a.OpeningDate) || a.OpeningCash < 0 || a.Version <= 0 || !validArchive {
		return AccountInfo{}, ErrCorrupt
	}
	return a, nil
}

func scanAccountInfoLegacy(ctx context.Context, row interface{ Scan(...any) error }) (AccountInfo, error) {
	var a AccountInfo
	err := row.Scan(&a.ID, &a.Name, &a.Currency, &a.OpeningDate, &a.OpeningCash, &a.Version)
	if ctx.Err() != nil {
		return AccountInfo{}, ctx.Err()
	}
	if errors.Is(err, sql.ErrNoRows) {
		return AccountInfo{}, ErrNotFound
	}
	if err != nil || !validID(a.ID) || !validText(a.Name) || !a.Currency.valid() || !validDate(a.OpeningDate) || a.OpeningCash < 0 || a.Version <= 0 {
		return AccountInfo{}, ErrCorrupt
	}
	return a, nil
}

func readAccountInfo(ctx context.Context, tx *sql.Tx, id string) (AccountInfo, error) {
	a, err := scanAccountInfo(ctx, tx.QueryRowContext(ctx, accountInfoSelect+` WHERE accounts.id=?`, id))
	if missingArchiveTable(err) {
		return scanAccountInfoLegacy(ctx, tx.QueryRowContext(ctx, accountInfoLegacySelect+` WHERE id=?`, id))
	}
	return a, err
}

func queryAccountInfos(ctx context.Context, tx *sql.Tx, suffix string, args ...any) ([]AccountInfo, error) {
	legacy := false
	rows, err := tx.QueryContext(ctx, accountInfoSelect+suffix, args...)
	if missingArchiveTable(err) {
		legacy = true
		rows, err = tx.QueryContext(ctx, accountInfoLegacySelect+suffix, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AccountInfo, 0)
	for rows.Next() {
		var a AccountInfo
		if legacy {
			a, err = scanAccountInfoLegacy(ctx, rows)
		} else {
			a, err = scanAccountInfo(ctx, rows)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := errors.Join(rows.Err(), rows.Close(), ctx.Err()); err != nil {
		return nil, err
	}
	return out, nil
}
func (s *Store) ListAccounts(ctx context.Context, q PageQuery) ([]AccountInfo, error) {
	if q.Limit < 1 || q.Limit > 100 || q.After != "" && !validID(q.After) {
		return nil, ErrQuery
	}
	var out []AccountInfo
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = queryAccountInfos(ctx, tx, ` WHERE id>? ORDER BY id LIMIT ?`, q.After, q.Limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
func (s *Store) ListInstruments(ctx context.Context, q PageQuery) ([]Instrument, error) {
	if q.Limit < 1 || q.Limit > 100 || q.After != "" && !validID(q.After) {
		return nil, ErrQuery
	}
	out := make([]Instrument, 0)
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,market,code,name,currency FROM instruments WHERE id>? ORDER BY id LIMIT ?`, q.After, q.Limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i Instrument
			if err := rows.Scan(&i.ID, &i.Market, &i.Code, &i.Name, &i.Currency); err != nil {
				return errors.Join(ErrCorrupt, ctx.Err())
			}
			if !validID(i.ID) || !validText(i.Market) || !validText(i.Code) || !validText(i.Name) || !i.Currency.valid() {
				return ErrCorrupt
			}
			out = append(out, i)
		}
		return errors.Join(rows.Err(), rows.Close(), ctx.Err())
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Metadata and current input are captured in the same account-local snapshot.
func (s *Store) Account(ctx context.Context, id string) (AccountInfo, *AccountState, error) {
	if !validID(id) {
		return AccountInfo{}, nil, ErrQuery
	}
	var info AccountInfo
	var state *AccountState
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		info, err = readAccountInfo(ctx, tx, id)
		if err != nil {
			return err
		}
		current, err := readCurrentHoldings(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.Snapshot != nil {
			state = &AccountState{Currency: info.Currency, Cash: current.Snapshot.Cash, CashBalances: current.Snapshot.CashBalances}
		}
		return nil
	})
	if err != nil {
		return AccountInfo{}, nil, err
	}
	return info, state, nil
}
