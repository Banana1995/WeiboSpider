package ledger

import (
	"database/sql"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// Only fixtures can create the old carry and cash-only jobs. Keep coverage of
// their immutable history, reports, migrations and account deletion on upgrade.
func seedLegacyWeekly(t *testing.T, w *WeeklyWorker, account, source string) {
	t.Helper()
	ctx, s := t.Context(), w.store
	date, stamp, err := s.cutoff()
	require.NoError(t, err)
	result, err := s.db.ExecContext(ctx, `INSERT INTO weekly_jobs(account_id,scheduled_business_date,source,status,attempts,created_at,started_at,lease_until)
		VALUES(?,?,?,'running',1,?,?,?)`, account, date, source, stamp, stamp, stamp)
	require.NoError(t, err)
	job, err := result.LastInsertId()
	require.NoError(t, err)
	key := "weekly-" + strconv.FormatInt(job, 10)
	var history string
	if source == "holdings_current" {
		v, instruments, err := s.valuationInputs(ctx, account)
		require.NoError(t, err)
		require.Empty(t, instruments)
		require.NoError(t, valuePositions(ctx, &v, instruments, nil, nil, s.now))
		v.weekly, v.correlation = true, key
		history, err = s.RecordValuation(ctx, v, instruments)
		require.NoError(t, err)
	} else {
		require.Equal(t, "account_record_carry", source)
		require.NoError(t, s.db.WithTx(ctx, func(tx *sql.Tx) error {
			info, err := readAccountInfo(ctx, tx, account)
			if err != nil {
				return err
			}
			r, err := scanAccountRecord(tx.QueryRowContext(ctx, accountRecordSelect+` WHERE account_id=? AND total_assets_minor IS NOT NULL AND voided=0 AND business_date<=? AND origin!='weekly_carry' ORDER BY business_date DESC,CAST(stable_sequence AS INTEGER) DESC LIMIT 1`, account, date))
			if err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, nextAccountSequence).Scan(&history); err != nil {
				return err
			}
			ref := AccountRecordSource{ID: r.ID, AccountID: account, Sequence: r.Sequence, Version: r.Version, Date: r.Date, Origin: r.Origin, TotalAssets: *r.TotalAssets, ManualAssertion: r.ManualAssertion}
			id := "weekly-carry-" + strconv.FormatInt(job, 10)
			frozen := weeklyCarrySnapshot{SchemaVersion: 1, AccountName: info.Name, RecordID: id, AccountID: account, Currency: info.Currency, AsOf: date, TotalAssets: *r.TotalAssets, SourceRecord: ref}
			audit, err := appendAudit(ctx, tx, key, "carry_forward", "weekly_carry", history, account, 1, stamp, "system", nil, frozen,
				map[string]string{"source_record_id": r.ID, "source_record_version": r.Version, "source_record_date": r.Date})
			if err != nil {
				return err
			}
			next := AccountRecord{ID: id, AccountID: account, Currency: info.Currency, AccountEntry: AccountEntry{Kind: "asset", Date: date, TotalAssets: r.TotalAssets}, Sequence: history, Origin: "weekly_carry", QuoteAuditID: strconv.FormatInt(audit, 10), CarriedFrom: &ref, Version: "1", CreatedAt: stamp, UpdatedAt: stamp}
			_, err = putAccountRecord(ctx, tx, &next, nil, key, "weekly carry-forward", "system")
			return err
		}))
	}
	_, err = s.db.ExecContext(ctx, `UPDATE weekly_jobs SET status='succeeded',history_id=?,finished_at=?,lease_until=NULL WHERE id=?`, history, stamp, job)
	require.NoError(t, err)
}
