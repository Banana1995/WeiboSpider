package ledger

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestETFDividendPlanAndSourceValidation(t *testing.T) {
	const page = `<title>示例(510300)基金分红送配</title>
<table><thead><tr><th>年份</th><th>权益登记日</th><th>除息日</th><th>每10份分红</th><th>分红发放日</th></tr></thead>
<tbody><tr><td>2025年</td><td>2025-02-03</td><td>2025-02-04</td><td>每10份派现金0.3700元</td><td>2025-02-07</td></tr></tbody></table>
<table><thead><tr><th>年份</th><th>拆分折算日</th><th>拆分类型</th><th>拆分折算比例</th></tr></thead>
<tbody><tr><td>2024年</td><td>2024-11-20</td><td>份额分拆</td><td>1:2.0000</td></tr></tbody></table>`
	body := page
	p := NewPublicDividends()
	p.client.Transport = stockTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://fundf10.eastmoney.com/fhsp_510300.html", r.URL.String())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	i := Instrument{"i", "SH", "510300", "示例", CNY}
	c, err := p.FetchDividends(t.Context(), i)
	require.NoError(t, err)
	require.Len(t, c.Events, 1)
	require.Equal(t, Price(37000), c.Events[0].PerShare)
	require.Equal(t, []string{"2024-11-20"}, c.Blocks)
	require.True(t, c.Events[0].matchesPaymentDate("2025-02-06"))
	require.False(t, c.Events[0].matchesPaymentDate("2025-02-10"))
	for from, to := range map[string]string{"510300": "510500", "每10份派现金": "每100份派现金", "2025-02-07": "2025-01-07", "拆分折算日": "未知列"} {
		body = strings.Replace(page, from, to, 1)
		_, err = p.FetchDividends(t.Context(), i)
		require.Error(t, err)
	}
}

func TestOpeningDividendStartsAtEvidenceNotAccountStart(t *testing.T) {
	s, now := stockFixture(t)
	*now = time.Date(2026, 9, 3, 5, 0, 0, 0, time.UTC)
	stockWrite(t, s, "open", StockCommand{Action: "openings", ExpectedVersion: "0", Openings: []StockOpening{{Instrument: *stockSecurity(CNY), Channel: "A", Quantity: 100_000_000}}})
	*now = time.Date(2026, 9, 10, 5, 0, 0, 0, time.UTC)
	before := testDividend("SH", "600036", "2026-09-01", "2026-09-02", "2026-09-02", 500000)
	after := testDividend("SH", "600036", "2026-09-04", "2026-09-05", "2026-09-05", 500000)
	w := NewDividendWorker(s, &stockDivFixture{events: []DividendEvent{before, after}}, nil, nil)
	require.NoError(t, w.Tick(t.Context()))
	b := readBook(t, s)
	require.Len(t, b.Entries, 1)
	require.Equal(t, after.ID, b.Entries[0].Event.ID)
	require.Equal(t, Money(5000), b.Entries[0].Amount)
	// An earlier actual purchase also proves the opening shares were present then.
	buy := buyCommand("trade", b.Version, "2026-09-01", 10, 10)
	buy.Entry.Channel = "A"
	stockWrite(t, s, "earlier", buy)
	b = readBook(t, s)
	require.Len(t, b.Entries, 3)
	require.Equal(t, Money(11000), b.Items[0].Metrics.Dividends)
}

func TestBrokerCreditOnRecordDatePreventsDuplicate(t *testing.T) {
	s, now := stockFixture(t)
	*now = time.Date(2026, 9, 10, 5, 0, 0, 0, time.UTC)
	buy := buyCommand("initial", "0", "2026-09-01", 100, 10)
	buy.Security = stockSecurity(CNY)
	stockWrite(t, s, "trade", buy)
	stockWrite(t, s, "broker", StockCommand{Action: "create", ID: "cash-dividend", ExpectedVersion: "1", Entry: &StockInput{InstrumentID: "i", Kind: "dividend", Date: "2026-09-03", Amount: 5000, FX: 100000000}})
	e := testDividend("SH", "600036", "2026-09-03", "2026-09-04", "2026-09-04", 500000)
	w := NewDividendWorker(s, &stockDivFixture{events: []DividendEvent{e}}, nil, nil)
	require.NoError(t, w.Tick(t.Context()))
	require.NoError(t, w.Tick(t.Context()))
	b := readBook(t, s)
	require.Len(t, b.Entries, 2)
	require.Equal(t, Money(5000), b.Items[0].Metrics.Dividends)
}
