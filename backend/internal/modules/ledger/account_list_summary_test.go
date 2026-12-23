package ledger

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountsIncludeSummaryAndConditionalCaching(t *testing.T) {
	f := newHTTPFixture(t)

	// 1. Stock-book account with records and a cash journal entry.
	f.request(t, "POST", "/accounts", "create-stock", httpPayload(t, map[string]any{
		"id": "a-stock", "name": "股票主户", "currency": "CNY", "opening_date": "2025-01-02",
	}), 201)
	f.request(t, "POST", "/accounts/a-stock/records", "rec-s1", httpPayload(t, map[string]any{
		"id": "manual-s-1",
		"entry": map[string]any{
			"date": "2025-01-02", "kind": "cash_flow",
			"flow": "100000.00", "total_assets": "100000.00", "note": "期初",
		},
		"reason": "seed",
	}), 201)
	f.request(t, "POST", "/accounts/a-stock/records", "rec-s2", httpPayload(t, map[string]any{
		"id": "manual-s-2",
		"entry": map[string]any{
			"date": "2025-12-31", "kind": "asset",
			"total_assets": "120000.00", "note": "年末",
		},
		"reason": "seed",
	}), 201)
	f.request(t, "POST", "/accounts/a-stock/stock-book", "cash-s", httpPayload(t, map[string]any{
		"action":           "cash",
		"expected_version": "0",
		"cash":             "10000.00",
	}), 200)

	// 2. Snapshot-only account (no stock journal).
	f.request(t, "POST", "/accounts", "create-snap", httpPayload(t, map[string]any{
		"id": "b-snap", "name": "基金组合", "currency": "CNY", "opening_date": "2025-01-02",
	}), 201)
	f.request(t, "POST", "/accounts/b-snap/records", "rec-b1", httpPayload(t, map[string]any{
		"id": "manual-b-1",
		"entry": map[string]any{
			"date": "2025-01-02", "kind": "cash_flow",
			"flow": "50000.00", "total_assets": "50000.00", "note": "期初",
		},
		"reason": "seed",
	}), 201)
	f.request(t, "POST", "/accounts/b-snap/records", "rec-b2", httpPayload(t, map[string]any{
		"id": "manual-b-2",
		"entry": map[string]any{
			"date": "2025-06-30", "kind": "asset",
			"total_assets": "45000.00", "note": "年中",
		},
		"reason": "seed",
	}), 201)

	// 3. Empty account without records.
	f.request(t, "POST", "/accounts", "create-empty", httpPayload(t, map[string]any{
		"id": "c-empty", "name": "空白户", "currency": "USD", "opening_date": "2026-01-02",
	}), 201)

	// 4. Archived account with historical profit.
	f.request(t, "POST", "/accounts", "create-arch", httpPayload(t, map[string]any{
		"id": "d-arch", "name": "已归档旧户", "currency": "HKD", "opening_date": "2025-01-02",
	}), 201)
	f.request(t, "POST", "/accounts/d-arch/records", "rec-d1", httpPayload(t, map[string]any{
		"id": "manual-d-1",
		"entry": map[string]any{
			"date": "2025-01-02", "kind": "cash_flow",
			"flow": "10000.00", "total_assets": "10000.00", "note": "期初",
		},
		"reason": "seed",
	}), 201)
	f.request(t, "POST", "/accounts/d-arch/records", "rec-d2", httpPayload(t, map[string]any{
		"id": "manual-d-2",
		"entry": map[string]any{
			"date": "2025-06-30", "kind": "cash_flow",
			"flow": "-12500.00", "total_assets": "0.00", "note": "清仓",
		},
		"reason": "seed",
	}), 201)
	f.request(t, "PATCH", "/accounts/d-arch", "arch-d", httpPayload(t, map[string]any{
		"archived": true, "expected_version": "1",
	}), 200)

	// Legacy GET /accounts must omit summaries field completely.
	legacy := f.get(t, "/accounts")
	_, hasLegacySummaries := legacy["summaries"]
	require.False(t, hasLegacySummaries)

	// Invalid include_summary query value must be rejected.
	f.request(t, "GET", "/accounts?include_summary=yes", "", "", http.StatusBadRequest)

	// GET /accounts?include_summary=1 returns summaries + strong ETag.
	w := f.request(t, "GET", "/accounts?include_summary=1", "", "", http.StatusOK)
	etag := w.Header().Get("ETag")
	require.NotEmpty(t, etag)

	var body struct {
		Items     []accountView                 `json:"items"`
		Summaries map[string]AccountListSummary `json:"summaries"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Items, 4)
	require.Len(t, body.Summaries, 4)

	stockSum := body.Summaries["a-stock"]
	require.True(t, stockSum.HasStockBook)
	require.Equal(t, 2, stockSum.RowCount)
	require.NotNil(t, stockSum.LatestAssets)
	require.Equal(t, "120000.00", stockSum.LatestAssets.String())
	require.NotNil(t, stockSum.LatestAssetDate)
	require.Equal(t, "2025-12-31", *stockSum.LatestAssetDate)
	require.NotNil(t, stockSum.Profit)
	require.Equal(t, "20000.00", *stockSum.Profit)
	require.NotNil(t, stockSum.ReturnRate)
	require.Equal(t, "20.00", *stockSum.ReturnRate)

	snapSum := body.Summaries["b-snap"]
	require.False(t, snapSum.HasStockBook)
	require.NotNil(t, snapSum.LatestAssets)
	require.Equal(t, "45000.00", snapSum.LatestAssets.String())
	require.NotNil(t, snapSum.Profit)
	require.Equal(t, "-5000.00", *snapSum.Profit)
	require.NotNil(t, snapSum.ReturnRate)
	require.Equal(t, "-10.00", *snapSum.ReturnRate)

	emptySum := body.Summaries["c-empty"]
	require.False(t, emptySum.HasStockBook)
	require.Equal(t, 0, emptySum.RowCount)
	require.Nil(t, emptySum.LatestAssets)
	require.Nil(t, emptySum.Profit)
	require.Nil(t, emptySum.ReturnRate)

	archSum := body.Summaries["d-arch"]
	require.False(t, archSum.HasStockBook)
	require.NotNil(t, archSum.Profit)
	require.Equal(t, "2500.00", *archSum.Profit)

	// Conditional GET with matching ETag returns 304 Not Modified.
	req304 := httptest.NewRequest("GET", httpTestPrefix+"/accounts?include_summary=1", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	f.mux.ServeHTTP(rec304, req304)
	require.Equal(t, http.StatusNotModified, rec304.Code)

	// Recording a new asset snapshot invalidates ETag and reflects updated summary.
	f.request(t, "POST", "/accounts/b-snap/records", "rec-b3", httpPayload(t, map[string]any{
		"id": "manual-b-3",
		"entry": map[string]any{
			"date": "2025-12-31", "kind": "asset",
			"total_assets": "55000.00", "note": "回升",
		},
		"reason": "seed",
	}), 201)

	reqUpdated := httptest.NewRequest("GET", httpTestPrefix+"/accounts?include_summary=1", nil)
	reqUpdated.Header.Set("If-None-Match", etag)
	recUpdated := httptest.NewRecorder()
	f.mux.ServeHTTP(recUpdated, reqUpdated)
	require.Equal(t, http.StatusOK, recUpdated.Code)
	require.NotEqual(t, etag, recUpdated.Header().Get("ETag"))

	var updated struct {
		Summaries map[string]AccountListSummary `json:"summaries"`
	}
	require.NoError(t, json.Unmarshal(recUpdated.Body.Bytes(), &updated))
	require.NotNil(t, updated.Summaries["b-snap"].LatestAssets)
	require.Equal(t, "55000.00", updated.Summaries["b-snap"].LatestAssets.String())
	require.NotNil(t, updated.Summaries["b-snap"].Profit)
	require.Equal(t, "5000.00", *updated.Summaries["b-snap"].Profit)
}
