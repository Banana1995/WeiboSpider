package ledger

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func readRecords(t *testing.T, s *Store, id string) map[string]AccountRecord {
	t.Helper()
	out := map[string]AccountRecord{}
	rows, err := s.db.QueryContext(t.Context(), accountRecordSelect+` WHERE account_id=?`, id)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		r, err := scanAccountRecord(rows)
		require.NoError(t, err)
		out[r.ID] = r
	}
	require.NoError(t, rows.Err())
	return out
}

func TestCurrencySwitchRestatesRecordsAtTheirOwnDate(t *testing.T) {
	s, _ := stockFixture(t)
	flow := Money(10000)
	_, err := s.WriteAccountRecord(t.Context(), "flow-key", AccountRecordCommand{Action: CreateOperation, AccountID: "a", ID: "manual-flow", Entry: &AccountEntry{Kind: "cash_flow", Date: "2026-01-02", Flow: &flow}})
	require.NoError(t, err)
	assets := Money(25000)
	_, err = s.WriteAccountRecord(t.Context(), "asset-key", AccountRecordCommand{Action: CreateOperation, AccountID: "a", ID: "manual-asset", Entry: &AccountEntry{Kind: "asset", Date: "2026-01-03", TotalAssets: &assets}})
	require.NoError(t, err)
	info, _, err := s.Account(t.Context(), "a")
	require.NoError(t, err)
	rates := map[string]Rate{"2026-01-01": 100000000, "2026-01-02": 120000000, "2026-01-03": 150000000}
	raw, err := s.ChangeCurrency(t.Context(), "cur-key", "a", HKD, strconv.FormatInt(info.Version, 10), "统一到港币", rates)
	require.NoError(t, err)
	var out accountJSON
	require.NoError(t, decodeReceipt(string(raw), &out))
	require.Equal(t, HKD, out.Currency)
	require.Equal(t, HKD, readBook(t, s).Currency)
	// 100.00 CNY at 1.20 = 120.00 HKD; 250.00 at 1.50 = 375.00 HKD.
	records := readRecords(t, s, "a")
	require.Equal(t, Money(12000), *records["manual-flow"].Flow)
	require.Equal(t, Money(37500), *records["manual-asset"].TotalAssets)
	require.Equal(t, HKD, records["manual-flow"].Currency)
	again, err := s.ChangeCurrency(t.Context(), "cur-key", "a", HKD, strconv.FormatInt(info.Version, 10), "统一到港币", rates)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), string(again))
	require.Equal(t, Money(12000), *readRecords(t, s, "a")["manual-flow"].Flow)
}

func TestCurrencySwitchRequiresEveryRate(t *testing.T) {
	s, _ := stockFixture(t)
	flow := Money(100)
	_, err := s.WriteAccountRecord(t.Context(), "f", AccountRecordCommand{Action: CreateOperation, AccountID: "a", ID: "manual-f", Entry: &AccountEntry{Kind: "cash_flow", Date: "2026-02-02", Flow: &flow}})
	require.NoError(t, err)
	info, _, err := s.Account(t.Context(), "a")
	require.NoError(t, err)
	_, err = s.ChangeCurrency(t.Context(), "c", "a", HKD, strconv.FormatInt(info.Version, 10), "缺汇率", map[string]Rate{"2026-01-01": 100000000})
	require.ErrorIs(t, err, ErrConflict)
	after, _, err := s.Account(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, CNY, after.Currency)
}
