package ledger

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoveVoidedMisimport(t *testing.T) {
	ctx := t.Context()
	s := importStoreFixture(t)
	keep := [7]string{"转入转出", "2020-01-01", "100"}
	asset := [7]string{"记总资产", "2020-01-02", "", "125"}
	flow := [7]string{"转入转出", "2020-01-03", "25"}
	first := confirmWorkbook(t, s, "a", "initial", true, workbook(t, keep))
	file := workbook(t, keep, asset, flow)
	batch := confirmWorkbook(t, s, "a", "append", false, file)
	require.Equal(t, 2, batch.ImportedCount)
	const retire = `INSERT INTO audit_log(correlation_id,action,entity_type,entity_id,account_id,version,recorded_at,source,before_json,after_json,metadata_json)
 SELECT 'maintenance','remove_misimport','account_record',id,account_id,version+1,'2020-01-05T00:00:00Z','human',payload,'null',
 json_object('from_date',business_date,'reason','wrong book','batch_id',CAST(? AS INTEGER)) FROM account_records WHERE account_id='a' AND id IN ('import-2','import-3')`
	void := AccountRecordCommand{Action: VoidOperation, AccountID: "a", ID: "import-2", ExpectedVersion: "1", Reason: "wrong book"}
	before, err := s.WriteAccountRecord(ctx, "void-asset", void)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, retire, batch.BatchID)
	require.Error(t, err, "an active row must abort the entire statement")
	other := void
	other.ID = "import-3"
	_, err = s.WriteAccountRecord(ctx, "void-flow", other)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, retire, first.BatchID)
	require.Error(t, err, "wrong batch")
	_, err = s.db.ExecContext(ctx, `DELETE FROM account_records WHERE id='import-2'`)
	require.Error(t, err, "void alone is not a removal audit")
	res, err := s.db.ExecContext(ctx, retire, batch.BatchID)
	require.NoError(t, err)
	n, err := res.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	summary, err := s.EffectiveSummary(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, 1, summary.RowCount)
	require.Zero(t, summary.VoidedCount)
	src, err := s.ImportedRecords(ctx, "a", OperationQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, src, 3)
	replay, err := s.WriteAccountRecord(ctx, "void-asset", void)
	require.NoError(t, err)
	require.Equal(t, before, replay)
	require.Equal(t, batch, confirmWorkbook(t, s, "a", "append", false, file))
	require.Zero(t, confirmWorkbook(t, s, "a", "retry", false, file).ImportedCount)
	require.Equal(t, 3, confirmWorkbook(t, s, "b", "new-book", true, file).ImportedCount)
}

func TestImportedSourceSurvivesControlledRemoval(t *testing.T) {
	ctx := t.Context()
	s := importStoreFixture(t)
	f := [7]string{"转入转出", "2020-01-02", "10", "", "original", "", ""}
	other := f
	other[4] = "corrected"
	file := workbook(t, f, other)
	first := confirmWorkbook(t, s, "a", "first", true, file)
	_, err := s.db.ExecContext(ctx, `DELETE FROM account_records WHERE id='import-2'`)
	require.Error(t, err)
	const retire = `INSERT INTO audit_log(correlation_id,action,entity_type,entity_id,account_id,version,recorded_at,source,before_json,after_json,metadata_json)
 SELECT 'maintenance','remove_duplicate','account_record',id,account_id,version+1,'2020-01-03T00:00:00Z','human',payload,'null',json_object('from_date',business_date,'reason','confirmed','kept_id','import-1','kept_version',?) FROM account_records WHERE id='import-2'`
	_, err = s.db.ExecContext(ctx, retire, 2)
	require.Error(t, err)
	_, err = s.db.ExecContext(ctx, retire, 1)
	require.NoError(t, err)
	summary, err := s.EffectiveSummary(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, 1, summary.RowCount)
	require.Zero(t, summary.VoidedCount)
	src, err := s.ImportedRecords(ctx, "a", OperationQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, src, 2)
	require.Equal(t, "corrected", src[0].Note)
	original, err := s.ImportSummary(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, 2, original.Summary.RowCount)
	dup := confirmWorkbook(t, s, "a", "again", false, file)
	require.Zero(t, dup.ImportedCount)
	require.Equal(t, 2, dup.SkippedCount)
	require.Equal(t, first, confirmWorkbook(t, s, "a", "first", true, file))
	third := f
	third[4] = "additional"
	addition := confirmWorkbook(t, s, "a", "append", false, workbook(t, f, third, other))
	require.Equal(t, []int{6}, addition.AddedSourceRows)
	var count int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM account_records WHERE id='import-3'`).Scan(&count))
	require.Equal(t, 1, count)
	_, err = s.db.ExecContext(ctx, `DROP TRIGGER account_records_no_delete; DELETE FROM account_records WHERE id='import-1'`)
	require.NoError(t, err)
	_, err = s.ImportSummary(ctx, "a")
	require.ErrorIs(t, err, ErrCorrupt)
	_, err = s.ConfirmAccountImport(ctx, "a", "broken", parseSynthetic(t, file).Digest, false, file)
	require.ErrorIs(t, err, ErrCorrupt)
}
