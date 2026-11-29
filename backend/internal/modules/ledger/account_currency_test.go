package ledger

import (
	"context"
	"database/sql"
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
	before := readRecords(t, s, "a")
	rates := valuationFX(func(_ context.Context, r FXRequest) (FXQuote, error) {
		return FXQuote{Base: r.Base, Quote: r.Quote, RequestedDate: r.Date, Date: r.Date, Mode: "historical", Source: "fixture", Rate: map[string]Rate{"2026-01-02": 120000000, "2026-01-03": 150000000}[r.Date]}, nil
	})
	raw, used, err := s.ChangeCurrency(t.Context(), "cur-key", "a", HKD, strconv.FormatInt(info.Version, 10), "统一到港币", rates)
	require.NoError(t, err)
	require.Equal(t, 2, used)
	var out accountJSON
	require.NoError(t, decodeReceipt(string(raw), &out))
	require.Equal(t, HKD, out.Currency)
	require.Equal(t, HKD, readBook(t, s).Currency)
	// 100.00 CNY at 1.20 = 120.00 HKD; 250.00 at 1.50 = 375.00 HKD.
	summary, err := s.EffectiveSummary(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, "120.00", summary.TotalIn)
	require.Equal(t, Money(37500), *summary.LatestAssets)
	require.Equal(t, before, readRecords(t, s, "a"))
	_, _, err = s.ChangeCurrency(t.Context(), "cur-back", "a", CNY, "2", "切回", nil)
	require.NoError(t, err)
	again, replayed, err := s.ChangeCurrency(t.Context(), "cur-key", "a", HKD, strconv.FormatInt(info.Version, 10), "统一到港币", nil)
	require.NoError(t, err)
	require.Equal(t, used, replayed)
	require.JSONEq(t, string(raw), string(again))
	require.Equal(t, before, readRecords(t, s, "a"))
	summary, err = s.EffectiveSummary(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, "100.00", summary.TotalIn)
	require.Equal(t, Money(25000), *summary.LatestAssets)
}

func TestCurrencySwitchRequiresEveryRate(t *testing.T) {
	s, _ := stockFixture(t)
	flow := Money(100)
	_, err := s.WriteAccountRecord(t.Context(), "f", AccountRecordCommand{Action: CreateOperation, AccountID: "a", ID: "manual-f", Entry: &AccountEntry{Kind: "cash_flow", Date: "2026-02-02", Flow: &flow}})
	require.NoError(t, err)
	info, _, err := s.Account(t.Context(), "a")
	require.NoError(t, err)
	_, _, err = s.ChangeCurrency(t.Context(), "c", "a", HKD, strconv.FormatInt(info.Version, 10), "缺汇率", nil)
	require.ErrorIs(t, err, ErrFXUnavailable)
	after, _, err := s.Account(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, CNY, after.Currency)
}

func TestMixedNativeFlowsAndAssetsAreProjectedDirectlyAndRecoverOffline(t *testing.T) {
	s, _ := mcpFixture(t)
	ctx := t.Context()
	date := "2026-09-04"
	calls := map[FXRequest]int{}
	s.FX = valuationFX(func(_ context.Context, r FXRequest) (FXQuote, error) {
		calls[r]++
		rate := map[[2]Currency]Rate{{HKD, CNY}: 85432109, {HKD, USD}: 12800000, {CNY, USD}: 14300000}[[2]Currency{r.Base, r.Quote}]
		if rate == 0 {
			return FXQuote{}, ErrFXUnavailable
		}
		return FXQuote{Base: r.Base, Quote: r.Quote, RequestedDate: r.Date, Date: date, Source: "test-close", Mode: "historical", Rate: rate}, nil
	})
	c, _ := mcpClient(t, s)
	flow := MCPFlowInput{AccountID: "a", RequestID: "native", Date: date, Amount: "123.45", Direction: "out", Currency: HKD}
	hk := mcpCall[MCPFlowWriteResult](t, c, flowCreateTool, flow)
	require.Equal(t, HKD, hk.Record.Currency)
	require.Equal(t, Money(-12345), *hk.Record.Flow)
	asset := MCPAssetInput{AccountID: "a", RequestID: "mixed-asset", Date: "2026-09-06", Currency: HKD, Amount: "457.67", Scope: "positions_and_cash"}
	mcpCall[MCPAssetResult](t, c, assetWriteTool, asset)
	cn := flow
	cn.RequestID, cn.Currency, cn.Amount, cn.Direction = "default-currency", "", "200.00", "in"
	cnres := mcpCall[MCPFlowWriteResult](t, c, flowCreateTool, cn)
	require.Equal(t, CNY, cnres.Record.Currency)
	raw := readRecords(t, s.Store, "a")
	req := MCPCurrencyInput{"into-usd", "a", USD, "1", "合成测试"}
	change := mcpCall[MCPCurrencyResult](t, c, currencyTool, req)
	require.Equal(t, 3, change.Rates)
	items := mcpCall[MCPFlowPage](t, c, flowListTool, MCPFlowQuery{AccountID: "a"})
	var total Money
	for _, r := range items.Items {
		require.Equal(t, USD, r.Reporting.Currency)
		total += *r.Reporting.Flow
		if r.Currency == HKD {
			require.Equal(t, Money(-1580), *r.Reporting.Flow)
		}
	}
	require.Equal(t, Money(1280), total)
	day := mcpCall[MCPAssetDay](t, c, assetReadTool, MCPAssetQuery{"a", asset.Date})
	require.Equal(t, Money(5858), *day.Latest.Reporting.TotalAssets)
	require.Equal(t, date, day.Latest.Reporting.Reference.Date)
	require.Equal(t, asset.Date, day.Latest.Reporting.Reference.RequestedDate)
	require.Equal(t, raw, readRecords(t, s.Store, "a"))
	require.Equal(t, 1, calls[markRequest(HKD, USD, date)])
	require.Equal(t, 1, calls[markRequest(CNY, USD, date)])
	s.FX = nil
	_, _, err := s.Store.ChangeCurrency(ctx, "back-to-original", "a", CNY, "2", "切回", nil)
	require.NoError(t, err)
	saved, err := s.ChangeCurrency(ctx, req)
	require.NoError(t, err)
	require.Equal(t, change, saved)
	flowReplay, err := s.writeFlow(ctx, flowCreateTool, flow)
	require.NoError(t, err)
	require.Equal(t, hk, flowReplay)
	got, err := s.WriteResult(ctx, MCPReceiptQuery{"a", cn.RequestID})
	require.NoError(t, err)
	require.Equal(t, cnres, *got.AccountFlow)
	got, err = s.WriteResult(ctx, MCPReceiptQuery{"a", req.RequestID})
	require.NoError(t, err)
	require.Equal(t, USD, got.CurrencyProfile.Currency)
	require.Equal(t, raw, readRecords(t, s.Store, "a"))
}

func TestUntaggedLegacyRecordUsesEntryTimeAndScalarCashKeepsItsCurrency(t *testing.T) {
	s, _ := mcpFixture(t)
	ctx := t.Context()
	date := "2026-09-05"
	v := Money(800)
	_, stamp, err := s.Store.cutoff()
	require.NoError(t, err)
	// Simulate an authentic old writer's row and corresponding byte-identical
	// audit without mutating an existing row (both are immutable evidence).
	err = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		r := AccountRecord{ID: "manual-legacy", AccountID: "a", Sequence: "1", Origin: "manual", Version: "1", CreatedAt: stamp, UpdatedAt: stamp, AccountEntry: AccountEntry{Kind: "asset", Date: date, TotalAssets: &v}}
		id, e := appendAudit(ctx, tx, "legacy-record", "create", "account_record", r.ID, "a", 1, stamp, "human", nil, r, recordAuditMetadata{FromDate: date})
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO account_records(sequence,account_id,id,business_date,kind,total_assets_minor,note,origin,manual_assertion,voided,version,created_at,updated_at,payload) SELECT 1,'a',? ,?,'asset',?,'','manual',0,0,1,?,?,after_json FROM audit_log WHERE id=?`, r.ID, date, v, stamp, stamp, id)
		return e
	})
	require.NoError(t, err)
	actual := mcpTrade("historical-hk", "0")
	actual.Instrument, actual.Currency, actual.FX = MCPInstrumentSelector{"HK", "00700"}, HKD, "0.91234567"
	_, err = s.Write(ctx, "ledger_record_trade", actual)
	require.NoError(t, err)
	_, err = s.Write(ctx, "ledger_set_cash_balance", MCPCashInput{MCPWriteFields: MCPWriteFields{RequestID: "cash", AccountID: "a", ExpectedVersion: "1"}, ObservedDate: "2026-09-06", Amount: "1000", Currency: CNY})
	require.NoError(t, err)
	q := MCPBookQuery{AccountID: "a", IncludeEntries: true}
	before, err := s.StockBook(ctx, q)
	require.NoError(t, err)
	var old string
	require.NoError(t, s.Store.db.QueryRowContext(ctx, `SELECT payload FROM stock_entries WHERE account_id='a'`).Scan(&old))
	s.FX = valuationFX(func(_ context.Context, r FXRequest) (FXQuote, error) {
		require.Equal(t, markRequest(CNY, HKD, date), r)
		return FXQuote{Base: CNY, Quote: HKD, Mode: "historical", RequestedDate: date, Date: date, Source: "fixture", Rate: 110000000}, nil
	})
	_, err = s.ChangeCurrency(ctx, MCPCurrencyInput{"switch", "a", HKD, "1", "测试"})
	require.NoError(t, err)
	after, err := s.StockBook(ctx, q)
	require.NoError(t, err)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Entries, after.Entries)
	require.Equal(t, Rate(91234567), after.Entries[0].FX)
	require.Equal(t, CNY, after.Entries[0].FXCurrency)
	require.Equal(t, before.CashAnchor, after.CashAnchor)
	require.Zero(t, after.Cash)
	require.Equal(t, Money(100000), after.CashBalances[0].Amount)
	require.Equal(t, CNY, after.CashBalances[0].Currency)
	var now string
	require.NoError(t, s.Store.db.QueryRowContext(ctx, `SELECT payload FROM stock_entries WHERE account_id='a'`).Scan(&now))
	require.Equal(t, old, now)
	a, e := s.AssetDay(ctx, MCPAssetQuery{"a", date})
	require.NoError(t, e)
	require.Equal(t, CNY, a.Latest.Currency)
	require.Equal(t, v, *a.Latest.TotalAssets)
	require.Equal(t, Money(880), *a.Latest.Reporting.TotalAssets)
}
