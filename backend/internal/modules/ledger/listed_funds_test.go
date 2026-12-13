package ledger

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestShanghaiETFStatementAliases(t *testing.T) {
	s, _ := mcpFixture(t)
	for alias, code := range map[string]string{
		"300ETF": "510300", "500ETF": "510500", "中概互联": "513050",
		"标普ETF": "513650", "中证红利": "515080",
	} {
		for _, query := range []string{alias, code, "sh" + code} {
			result, err := s.SearchInstruments(t.Context(), MCPInstrumentQuery{Query: query})
			require.NoError(t, err)
			require.Equal(t, "listed_fund_catalog", result.Source)
			require.Len(t, result.Items, 1)
			require.Equal(t, code, result.Items[0].Code)
			require.Equal(t, CNY, result.Items[0].Currency)
		}
		require.True(t, (MCPInstrumentSelector{"SH", code}).valid())
		require.False(t, (MCPInstrumentSelector{"SZ", code}).valid())
		require.False(t, isSubscriptionFund("SH", code))
	}
}

func TestGridEquipmentETFSearchQuoteAndHistoricalTrade(t *testing.T) {
	s, _ := mcpFixture(t)
	want := InstrumentSearchItem{"电网设备ETF华夏", "SZ", "159326", CNY}
	i := Instrument{ID: "fund", Market: want.Market, Code: want.Code, Name: want.Name, Currency: CNY}
	quoteRequests := 0
	provider := newTencentQuotes(stockTransport(func(req *http.Request) (*http.Response, error) {
		quoteRequests++
		require.Equal(t, "https://qt.gtimg.cn/?q=sz159326", req.URL.String())
		row := stockRow(i, func(f []string) { f[3], f[61] = "1.234", "ETF" })
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(row))}, nil
	}), func() time.Time { return stockNow })
	s.Instruments = provider
	for _, query := range []string{"159326", "sz159326", "电网设备", "电网设备ETF", want.Name} {
		result, err := s.SearchInstruments(t.Context(), MCPInstrumentQuery{Query: query, Market: "SZ"})
		require.NoError(t, err)
		require.Equal(t, "listed_fund_catalog", result.Source)
		require.Equal(t, []InstrumentSearchItem{want}, result.Items)
	}
	_, ok := findListedFund("电网设备", "SH")
	require.False(t, ok)
	require.False(t, (MCPInstrumentSelector{"SH", "159326"}).valid())
	require.False(t, (MCPInstrumentSelector{"SZ", "159001"}).valid())
	require.False(t, isSubscriptionFund("SZ", "159326"))

	// An earlier execution belongs in the position but was already included in the
	// broker cash balance observed afterwards. Replaying the receipt must not duplicate it.
	balance := Money(40_000)
	cash, err := s.Write(t.Context(), "ledger_set_cash_balance", MCPCashInput{
		MCPWriteFields: MCPWriteFields{RequestID: "balance", AccountID: "a", ExpectedVersion: "0"},
		ObservedDate:   "2026-09-06",
		Balances:       []CashBalanceInput{{Channel: "测试", Currency: CNY, Amount: &balance}},
	})
	require.NoError(t, err)
	in := mcpTrade("historical-etf-buy", cash.VersionAfter)
	in.Instrument = MCPInstrumentSelector{"SZ", "159326"}
	in.Date, in.Channel, in.Quantity, in.Price, in.Fee = "2026-09-02", "测试", "100", "1.234", "0.20"
	written, err := s.Write(t.Context(), "ledger_record_trade", in)
	require.NoError(t, err)
	require.Equal(t, Money(12360), written.Entry.Amount)
	require.Equal(t, Quantity(100_000_000), written.PositionsChanged[0].QuantityAfter)
	require.Equal(t, cash.CashBalancesAfter, written.CashBalancesAfter)
	again, err := s.Write(t.Context(), "ledger_record_trade", in)
	require.NoError(t, err)
	require.Equal(t, written.ReceiptID, again.ReceiptID)
	require.Zero(t, quoteRequests)

	result := provider.Fetch(t.Context(), []Instrument{i})[i.ID]
	require.Empty(t, result.ErrorCode)
	require.NotNil(t, result.Quote)
	require.Equal(t, Price(1_234_000), result.Quote.Price)
	require.Equal(t, CNY, result.Quote.Currency)
	require.Equal(t, 1, quoteRequests)
}
