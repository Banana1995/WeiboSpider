package ledger

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBShareCashRequiresNativeQuoteAndImplementedDates(t *testing.T) {
	for _, tc := range []struct {
		i      Instrument
		perTen string
		price  Price
	}{
		{Instrument{"i", "SZ", "200001", "Synthetic", HKD}, "11.2345", 1123450},
		{Instrument{"i", "SH", "900901", "Synthetic", USD}, "1.42321", 142321},
	} {
		i := tc.i
		symbol := strings.ToLower(i.Market) + i.Code
		plan := `{"fhyx":[{"SECURITY_CODE":"` + i.Code + `","IMPL_PLAN_PROFILE":"10派10元","ASSIGN_PROGRESS":"实施方案","EQUITY_RECORD_DATE":"2026-09-08","EX_DIVIDEND_DATE":"2026-09-04","PAY_CASH_DATE":"2026-09-09"}]}`
		q := make([]string, 83)
		q[2], q[82] = i.Code, string(i.Currency)
		quote, err := json.Marshal(q)
		require.NoError(t, err)
		data := `{"code":0,"data":{"` + symbol + `":{"qt":{"` + symbol + `":` + string(quote) + `},"day":[["2026-09-04","1","1","1","1","1",{"cqr":"2026-09-04","djr":"2026-09-08","fh_sh":"` + tc.perTen + `","FHcontent":"10派` + tc.perTen + `元"}]]}}}`
		p := NewPublicDividends()
		feed := data
		p.client.Transport = stockTransport(func(req *http.Request) (*http.Response, error) {
			body := plan
			if req.URL.Host == "web.ifzq.gtimg.cn" {
				require.Equal(t, symbol+",day,,,640,", req.URL.Query().Get("param"))
				body = feed
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		cache, err := p.FetchDividends(t.Context(), i)
		require.NoError(t, err)
		require.Len(t, cache.Events, 1)
		e := cache.Events[0]
		require.Equal(t, tc.price, e.PerShare)
		require.Equal(t, i.Currency, e.Currency)
		require.Equal(t, "2026-09-08", e.RecordDate)
		require.Equal(t, "2026-09-09", e.PayDate)
		for _, bad := range []string{
			strings.Replace(data, string(i.Currency), "CNY", 1),
			strings.Replace(data, `"`+i.Code+`"`, `"000001"`, 1),
			strings.Replace(data, "2026-09-08", "2026-09-04", 1),
			strings.Replace(data, tc.perTen, "12", 1),
			strings.ReplaceAll(data, tc.perTen, "10.000"),
			strings.Replace(data, "元", "元转1股", 1),
			strings.Replace(data, `"day"`, `"qfqday"`, 1),
		} {
			feed = bad
			_, err = p.FetchDividends(t.Context(), i)
			require.Error(t, err)
		}
		feed = data
		plan = strings.Replace(plan, "实施方案", "股东大会预案", 1)
		cache, err = p.FetchDividends(t.Context(), i)
		require.NoError(t, err)
		require.Empty(t, cache.Events)
	}
}

func TestBShareEntitlementAndBrokerCashFollowDifferentDates(t *testing.T) {
	s, now := stockFixture(t)
	day := func(d int) { *now = time.Date(2026, 9, d, 4, 0, 0, 0, time.UTC) }
	day(8)
	for n, r := range []struct {
		id, version, channel, date string
		qty                        int64
	}{
		{"alpha", "0", "A", "2026-09-02", 100},
		{"beta", "1", "B", "2026-09-03", 200},
		{"late", "2", "A", "2026-09-04", 400},
		{"post", "3", "B", "2026-09-07", 300},
	} {
		buy := buyCommand(r.id, r.version, r.date, r.qty, 5)
		buy.Entry.Channel = r.channel
		buy.Entry.FX = 0
		if n == 0 {
			buy.Security = &instrumentJSON{"i", "SZ", "200001", "Synthetic", HKD}
		}
		stockWrite(t, s, r.id, buy)
	}
	stockWrite(t, s, "cash", StockCommand{Action: "cash", ExpectedVersion: "4", CashBalances: []CashBalanceInput{cashInput("A", HKD, 1000), cashInput("B", HKD, 1000), cashInput("A", CNY, 1000)}})
	e := DividendEvent{dividendID("SZ", "200001", "2026-09-04"), "SZ", "200001", HKD, 500000, "2026-09-08", "2026-09-04", "2026-09-09", "Tencent", "Synthetic"}
	w := NewDividendWorker(s, &stockDivFixture{events: []DividendEvent{e}}, nil, nil)
	require.NoError(t, w.Tick(t.Context()))
	b := readBook(t, s)
	require.Len(t, b.Entries, 5)
	require.Equal(t, Money(15000), b.Items[0].Metrics.Dividends)
	require.ElementsMatch(t, []CashBalance{{"A", HKD, 1000}, {"B", HKD, 1000}, {"A", CNY, 1000}}, b.CashBalances)
	day(9)
	require.NoError(t, w.Tick(t.Context()))
	require.NoError(t, w.Tick(t.Context()))
	b = readBook(t, s)
	require.Len(t, b.Entries, 5)
	require.ElementsMatch(t, []CashBalance{{"A", HKD, 6000}, {"B", HKD, 11000}, {"A", CNY, 1000}}, b.CashBalances)
}

func TestBShareManualReceiptSurvivesSync(t *testing.T) {
	s, now := stockFixture(t)
	*now = time.Date(2026, 9, 10, 4, 0, 0, 0, time.UTC)
	buy := buyCommand("initial", "0", "2026-09-03", 100, 5)
	buy.Security = &instrumentJSON{"i", "SZ", "200001", "Synthetic", HKD}
	buy.Entry.Channel = "A"
	buy.Entry.FX = 0
	stockWrite(t, s, "buy", buy)
	stockWrite(t, s, "manual", StockCommand{Action: "create", ID: "payout", ExpectedVersion: "1", Entry: &StockInput{InstrumentID: "i", Kind: "dividend", Date: "2026-09-08", Channel: "A", Amount: 4999}})
	stockWrite(t, s, "observed", StockCommand{Action: "cash", ExpectedVersion: "2", CashBalances: []CashBalanceInput{cashInput("A", HKD, 23456)}})
	e := DividendEvent{dividendID("SZ", "200001", "2026-09-04"), "SZ", "200001", HKD, 500000, "2026-09-08", "2026-09-04", "2026-09-08", "Tencent", "Synthetic"}
	w := NewDividendWorker(s, &stockDivFixture{events: []DividendEvent{e}}, nil, nil)
	require.NoError(t, w.Tick(t.Context()))
	require.NoError(t, w.Tick(t.Context()))
	b := readBook(t, s)
	require.Len(t, b.Entries, 2)
	require.Equal(t, "3", b.Version)
	require.Equal(t, Money(4999), b.Items[0].Metrics.Dividends)
	require.Equal(t, Money(23456), b.CashBalances[0].Amount)
}
