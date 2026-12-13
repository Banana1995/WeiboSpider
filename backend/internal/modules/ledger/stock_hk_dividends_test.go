package ledger

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHKDividendComponentsAndConflicts(t *testing.T) {
	price, ok := dividendPrice("每股派人民币0.12元(相当于港币0.135元)", true, HKD)
	require.True(t, ok)
	require.Equal(t, Price(135000), price)
	_, ok = dividendPrice("每股派人民币0.12元", true, HKD)
	require.False(t, ok)
	const regular = `{"SECURITY_CODE":"00700","EX_DIVIDEND_DATE":"2026/03/16","DIVIDEND_DATE":"2026/03/31","REPORT_TYPE":"年度分配","PLAN_EXPLAIN":"每股派港币0.2元"}`
	special := strings.Replace(regular, "年度分配", "特别分配", 1)
	p := NewPublicDividends()
	var rows []string
	p.client.Transport = stockTransport(func(*http.Request) (*http.Response, error) {
		body := `{"success":true,"result":{"pages":1,"data":[` + strings.Join(rows, ",") + `]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, tc := range []struct {
		rows []string
		want Price
	}{
		{[]string{regular, regular}, 200000},
		{[]string{special, regular, special}, 400000}, // equal amounts can be two distinct dividends
		{[]string{regular, strings.Replace(special, "0.2元", "0.135元", 1)}, 335000},
		{[]string{regular, strings.Replace(regular, "0.2元", "0.1元", 1)}, 0},
		{[]string{regular, strings.Replace(special, "03/31", "04/01", 1)}, 0},
	} {
		rows = tc.rows
		c, err := p.FetchDividends(t.Context(), Instrument{"i", "HK", "00700", "Synthetic", HKD})
		if tc.want == 0 {
			require.ErrorIs(t, err, ErrConflict)
			continue
		}
		require.NoError(t, err)
		require.Len(t, c.Events, 1)
		require.Equal(t, tc.want, c.Events[0].PerShare)
		require.Equal(t, dividendID("HK", "00700", "2026-03-16"), c.Events[0].ID)
	}
}

func TestHKLocalAndConnectSameSecuritySettleIndependently(t *testing.T) {
	for _, manual := range []bool{false, true} {
		s, now := stockFixture(t)
		*now = time.Date(2026, 9, 1, 4, 0, 0, 0, time.UTC)
		stockWrite(t, s, "cash", StockCommand{Action: "cash", ExpectedVersion: "0", HKLocalChannels: []string{"Local"}, CashBalances: []CashBalanceInput{cashInput("Connect", CNY, 500000), cashInput("Connect", HKD, 5000), cashInput("Local", HKD, 500000)}})
		*now = now.Add(24 * time.Hour)
		a := buyCommand("one", "1", "2026-09-02", 100, 10)
		a.Entry.Channel = "Connect"
		a.Security = stockSecurity(HKD)
		a.Entry.FX = 90000000
		stockWrite(t, s, "one", a)
		b := buyCommand("two", "2", "2026-09-02", 200, 10)
		b.Entry.Channel = "Local"
		stockWrite(t, s, "two", b)
		*now = time.Date(2026, 9, 10, 4, 0, 0, 0, time.UTC)
		if manual {
			stockWrite(t, s, "receipt", StockCommand{Action: "create", ExpectedVersion: "3", ID: "actual", Entry: &StockInput{InstrumentID: "i", Channel: "Connect", Kind: "dividend", Date: "2026-09-09", Amount: 4000, FX: 90000000}})
		}
		f := &stockFXFixture{}
		e := testDividend("HK", "00700", "", "2026-09-03", "2026-09-08", 500000)
		w := NewDividendWorker(s, &stockDivFixture{events: []DividendEvent{e}}, f, nil)
		require.NoError(t, w.Tick(t.Context()))
		require.NoError(t, w.Tick(t.Context()))
		book := readBook(t, s)
		require.NotContains(t, book.SyncMessage, "未完成")
		require.Equal(t, []string{"Local"}, book.HKLocalChannels)
		require.Len(t, book.Entries, 4)
		connect := Money(414500)
		if manual {
			connect = 413600
		}
		require.ElementsMatch(t, []CashBalance{{"Connect", CNY, connect}, {"Connect", HKD, 5000}, {"Local", HKD, 310000}}, book.CashBalances)
		for _, row := range book.Entries {
			if row.Channel == "Local" {
				require.Equal(t, HKD, row.FXCurrency)
				require.Equal(t, Rate(100000000), row.FX)
				require.Nil(t, row.SettlementFX)
			} else {
				require.Equal(t, CNY, row.FXCurrency)
			}
		}
		_, err := s.WriteStock(t.Context(), "a", "invalid", StockCommand{Action: "cash", ExpectedVersion: book.Version, HKLocalChannels: []string{"Connect"}, CashBalances: []CashBalanceInput{cashInput("Connect", HKD, 5000)}})
		require.Error(t, err)
	}
}

func TestLocalHKRegistrationInMCP(t *testing.T) {
	s, _ := mcpFixture(t)
	c, _ := mcpClient(t, s)
	in := MCPCashInput{MCPWriteFields: MCPWriteFields{RequestID: "local-cash", AccountID: "a", ExpectedVersion: "0"}, ObservedDate: "2026-09-06", HKLocalChannels: []string{"Local"}, Balances: []CashBalanceInput{cashInput("Local", HKD, 100000)}}
	first := mcpCall[MCPStockWriteResult](t, c, "ledger_set_cash_balance", in)
	require.Equal(t, "1", first.VersionAfter)
	require.Equal(t, first, mcpCall[MCPStockWriteResult](t, c, "ledger_set_cash_balance", in))
	require.Equal(t, []string{"Local"}, readBook(t, s.Store).HKLocalChannels)
}

func TestHKBrokerReceiptsAndFallbackKeepOnePayout(t *testing.T) {
	s, now := stockFixture(t)
	*now = time.Date(2026, 9, 11, 4, 0, 0, 0, time.UTC)
	buy := buyCommand("seed", "0", "2026-09-01", 100, 5)
	buy.Entry.FX = 0
	buy.Entry.Channel = "A"
	buy.Security = stockSecurity(HKD)
	stockWrite(t, s, "seed", buy)
	second := buyCommand("second", "1", "2026-09-01", 50, 5)
	second.Entry.FX = 0
	second.Entry.Channel = "B"
	stockWrite(t, s, "second", second)
	// Broker credits arrive the following Tuesday after a Friday pay date.
	for _, r := range []struct {
		key, channel, ver string
		amount            Money
	}{{"regular", "A", "2", 800}, {"special", "A", "3", 400}, {"other", "B", "4", 600}} {
		stockWrite(t, s, r.key, StockCommand{Action: "create", ID: r.key, ExpectedVersion: r.ver, Entry: &StockInput{InstrumentID: "i", Channel: r.channel, Kind: "dividend", Date: "2026-09-08", Amount: r.amount}})
	}
	e := testDividend("HK", "00700", "", "2026-09-02", "2026-09-04", 150000)
	require.False(t, e.matchesPaymentDate("2026-09-03"))
	require.False(t, e.matchesPaymentDate("2026-09-10"))
	provider := &stockDivFixture{events: []DividendEvent{e}}
	w := NewDividendWorker(s, provider, nil, nil)
	require.NoError(t, w.Tick(t.Context()))
	require.NoError(t, w.Tick(t.Context()))
	b := readBook(t, s)
	require.Equal(t, "5", b.Version)
	require.Len(t, b.Entries, 5)
	require.Equal(t, Money(1800), b.Items[0].Metrics.Dividends)
	*now = now.Add(7 * time.Hour)
	provider.events[0].Source = "Tencent"
	provider.events[0].PerShare = 50000
	require.NoError(t, w.Tick(t.Context()))
	var raw string
	require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT payload FROM stock_dividend_cache WHERE market='HK' AND code='00700'`).Scan(&raw))
	var cache DividendCache
	require.NoError(t, decodeReceipt(raw, &cache))
	require.Equal(t, []DividendEvent{e}, cache.Events)
	provider.err = ErrOperation
	*now = now.Add(7 * time.Hour)
	require.NoError(t, w.Tick(t.Context()))
	require.Contains(t, readBook(t, s).SyncMessage, "HK00700")
}
