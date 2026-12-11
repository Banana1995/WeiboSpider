package ledger

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type stubArchiveQuotes map[string]QuoteResult

func (q stubArchiveQuotes) Fetch(_ context.Context, _ []Instrument) map[string]QuoteResult {
	return q
}

func TestAccountArchiveLifecyclePortfolioInclusionAndMCP(t *testing.T) {
	f := newHTTPFixture(t)

	// Create two CNY accounts with funding records so portfolio analysis is active.
	for _, tc := range []struct {
		id     string
		name   string
		open   string
		flow   string
		closed string
	}{
		{"a-active", "活跃主账户", "2025-01-02", "100000.00", "130000.00"},
		{"b-closed", "清仓历史账户", "2025-01-02", "100000.00", "0.00"},
	} {
		f.request(t, "POST", "/accounts", "create-"+tc.id, httpPayload(t, map[string]any{
			"id": tc.id, "name": tc.name, "currency": "CNY", "opening_date": tc.open,
		}), 201)
		f.request(t, "POST", "/accounts/"+tc.id+"/records", "rec-open-"+tc.id, httpPayload(t, map[string]any{
			"id": "manual-open-" + tc.id,
			"entry": map[string]any{
				"date": tc.open, "kind": "cash_flow",
				"flow": tc.flow, "total_assets": tc.flow, "note": "期初转入",
			},
			"reason": "test seed",
		}), 201)
	}
	// b-closed withdraws 125,000 leaving 0 assets (+25,000 realized profit).
	f.request(t, "POST", "/accounts/b-closed/records", "rec-out-b", httpPayload(t, map[string]any{
		"id": "manual-out-b",
		"entry": map[string]any{
			"date": "2025-06-30", "kind": "cash_flow",
			"flow": "-125000.00", "total_assets": "0.00", "note": "清仓转出",
		},
		"reason": "test seed",
	}), 201)
	f.request(t, "POST", "/accounts/a-active/records", "rec-end-a", httpPayload(t, map[string]any{
		"id": "manual-end-a",
		"entry": map[string]any{
			"date": "2025-12-31", "kind": "asset",
			"total_assets": "130000.00", "note": "年末资产",
		},
		"reason": "test seed",
	}), 201)

	// Create a combined portfolio including both accounts.
	f.request(t, "POST", "/portfolios", "create-pf", httpPayload(t, map[string]any{
		"id": "pf-all", "name": "总组合", "currency": "CNY", "account_ids": []string{"a-active", "b-closed"},
	}), 201)

	// Snapshot portfolio returns BEFORE archiving b-closed.
	beforeBasis := f.get(t, "/portfolios/pf-all/analysis-basis?to=2025-12-31")
	beforeReturns := beforeBasis["returns"].(map[string]any)

	// Reject mixed payload (name + archived).
	f.request(t, "PATCH", "/accounts/b-closed", "bad-mix", httpPayload(t, map[string]any{
		"name": "改名", "archived": true, "expected_version": "1",
	}), 400)

	// Archive b-closed.
	archBody := f.request(t, "PATCH", "/accounts/b-closed", "archive-b", httpPayload(t, map[string]any{
		"archived": true, "expected_version": "1",
	}), 200).Body.String()
	arch := httpObject(t, archBody)
	require.Equal(t, true, arch["archived"])
	require.NotEmpty(t, arch["archived_at"])
	require.Equal(t, "2", arch["version"])

	// Idempotent replay returns exact same response.
	replay := f.request(t, "PATCH", "/accounts/b-closed", "archive-b", httpPayload(t, map[string]any{
		"archived": true, "expected_version": "1",
	}), 200).Body.String()
	require.JSONEq(t, archBody, replay)

	// Redundant archive with current version is rejected.
	f.request(t, "PATCH", "/accounts/b-closed", "archive-b-again", httpPayload(t, map[string]any{
		"archived": true, "expected_version": "2",
	}), 400)

	// Stale expected_version returns 409 conflict.
	f.request(t, "PATCH", "/accounts/b-closed", "archive-b-stale", httpPayload(t, map[string]any{
		"archived": false, "expected_version": "1",
	}), 409)

	// GET /accounts includes both accounts, with archived flag on b-closed only.
	list := httpItems(t, f.get(t, "/accounts?limit=100"))
	require.Len(t, list, 2)
	require.Nil(t, list[0]["archived"])
	require.Equal(t, true, list[1]["archived"])
	require.NotEmpty(t, list[1]["archived_at"])

	// Portfolio analysis AFTER archiving preserves IDENTICAL returns and exposes member.archived=true.
	afterBasis := f.get(t, "/portfolios/pf-all/analysis-basis?to=2025-12-31")
	require.Equal(t, beforeReturns, afterBasis["returns"])
	members := afterBasis["members"].([]any)
	require.Len(t, members, 2)
	mA := members[0].(map[string]any)
	mB := members[1].(map[string]any)
	require.Equal(t, "a-active", mA["account_id"])
	require.Nil(t, mA["archived"])
	require.Equal(t, "b-closed", mB["account_id"])
	require.Equal(t, true, mB["archived"])
	require.Equal(t, "0.00", mB["assets"])
	require.Equal(t, "25000.00", mB["profit"].(map[string]any)["value"])

	// MCP list_accounts surfaces archived metadata.
	mcp := MCPService{Store: f.store}
	mcpAccounts, err := mcp.Accounts(t.Context(), MCPAccountQuery{})
	require.NoError(t, err)
	require.Len(t, mcpAccounts.Items, 2)
	require.False(t, mcpAccounts.Items[0].Archived)
	require.True(t, mcpAccounts.Items[1].Archived)
	require.NotEmpty(t, mcpAccounts.Items[1].ArchivedAt)

	// Unarchive b-closed restores archived=false, empty archived_at, version=3.
	unarchBody := f.request(t, "PATCH", "/accounts/b-closed", "unarchive-b", httpPayload(t, map[string]any{
		"archived": false, "expected_version": "2",
	}), 200).Body.String()
	unarch := httpObject(t, unarchBody)
	require.Nil(t, unarch["archived"])
	require.Nil(t, unarch["archived_at"])
	require.Equal(t, "3", unarch["version"])

	// Direct tampered SQL updating account_archives timestamp is rejected by trigger.
	_, err = f.store.db.ExecContext(t.Context(), `INSERT INTO account_archives(account_id,archived_at) VALUES('b-closed','2026-09-06T00:00:00Z')`)
	require.NoError(t, err)
	_, err = f.store.db.ExecContext(t.Context(), `UPDATE account_archives SET archived_at='2026-09-07T00:00:00Z' WHERE account_id='b-closed'`)
	require.Error(t, err)
}

func TestStockBookAndQuotesAccountProfit(t *testing.T) {
	f := newHTTPFixture(t)
	// Attach stub quotes provider so live stock book valuation is complete.
	mux := http.NewServeMux()
	h := Handler{
		Store: f.store,
		Quotes: stubArchiveQuotes{
			"sh600519": {Quote: &Quote{
				Symbol: "sh600519", Currency: CNY, Price: 120_000_000, Date: "2026-09-06",
				QuotedAt: "2026-09-06T07:00:00Z", FetchedAt: "2026-09-06T07:00:00Z", Source: "Tencent",
			}},
		},
	}
	h.Register(mux)
	f.mux = mux

	f.request(t, "POST", "/instruments", "", httpPayload(t, map[string]any{
		"id": "i1", "market": "SH", "code": "600519", "name": "测试股", "currency": "CNY",
	}), 201)

	// 1. Live stock-book account: opening 100,000 + subsequent deposit 20,000 = 120,000 principal.
	// Holdings: 1,000 shares @ 120 = 120,000 + cash 15,000 = 135,000 live total_assets => +15,000 profit.
	f.request(t, "POST", "/accounts", "a1", httpPayload(t, map[string]any{
		"id": "a1", "name": "股票户", "currency": "CNY", "opening_date": "2025-01-02",
	}), 201)
	f.request(t, "POST", "/accounts/a1/records", "r1", httpPayload(t, map[string]any{
		"id": "manual-r1",
		"entry": map[string]any{
			"date": "2025-01-02", "kind": "cash_flow",
			"flow": "100000.00", "total_assets": "100000.00", "note": "期初",
		},
		"reason": "test seed",
	}), 201)
	f.request(t, "POST", "/accounts/a1/records", "r2", httpPayload(t, map[string]any{
		"id": "manual-r2",
		"entry": map[string]any{
			"date": "2025-06-01", "kind": "cash_flow",
			"flow": "20000.00", "total_assets": "125000.00", "note": "追加",
		},
		"reason": "test seed",
	}), 201)
	f.request(t, "POST", "/accounts/a1/stock-book", "sb-buy", httpPayload(t, map[string]any{
		"action": "create", "id": "sb-buy-1", "expected_version": "0",
		"security": map[string]any{
			"id": "i1", "market": "SH", "code": "600519", "name": "测试股", "currency": "CNY",
		},
		"entry": map[string]any{
			"instrument_id": "i1", "kind": "buy", "date": "2025-02-01",
			"quantity": "1000.000000", "price": "100.000000", "fee": "0.00",
			"amount": "0", "fx": "1.00000000", "note": "买入",
		},
	}), 200)
	f.request(t, "POST", "/accounts/a1/stock-book", "sb-cash", httpPayload(t, map[string]any{
		"action": "cash", "expected_version": "1", "cash": "15000.00",
	}), 200)

	rawBook := f.request(t, "GET", "/accounts/a1/stock-book", "", "", 200).Body.Bytes()
	var book StockBook
	require.NoError(t, json.Unmarshal(rawBook, &book))
	require.NotNil(t, book.TotalAssets, "raw book: %s", string(rawBook))
	require.Equal(t, Money(13500000), *book.TotalAssets)
	require.NotNil(t, book.AccountProfit)
	require.Equal(t, Money(1500000), *book.AccountProfit)

	var quotes StockBookQuotes
	require.NoError(t, json.Unmarshal(f.request(t, "GET", "/accounts/a1/stock-book/quotes", "", "", 200).Body.Bytes(), &quotes))
	require.NotNil(t, quotes.AccountProfit)
	require.Equal(t, Money(1500000), *quotes.AccountProfit)

	// 2. Non-stock-book account (version=0): falls back to recorded closing assets - principal.
	f.request(t, "POST", "/accounts", "a2", httpPayload(t, map[string]any{
		"id": "a2", "name": "定投户", "currency": "CNY", "opening_date": "2025-01-02",
	}), 201)
	f.request(t, "POST", "/accounts/a2/records", "a2-r1", httpPayload(t, map[string]any{
		"id": "manual-a2-r1",
		"entry": map[string]any{
			"date": "2025-01-02", "kind": "cash_flow",
			"flow": "100000.00", "total_assets": "100000.00", "note": "期初",
		},
		"reason": "test seed",
	}), 201)
	f.request(t, "POST", "/accounts/a2/records", "a2-r2", httpPayload(t, map[string]any{
		"id": "manual-a2-r2",
		"entry": map[string]any{
			"date": "2025-12-31", "kind": "asset",
			"total_assets": "132000.00", "note": "年末",
		},
		"reason": "test seed",
	}), 201)
	var fundBook StockBook
	require.NoError(t, json.Unmarshal(f.request(t, "GET", "/accounts/a2/stock-book", "", "", 200).Body.Bytes(), &fundBook))
	require.Equal(t, "0", fundBook.Version)
	require.NotNil(t, fundBook.AccountProfit)
	require.Equal(t, Money(3200000), *fundBook.AccountProfit)

	// 3. Empty account without baseline records returns nil account_profit.
	f.request(t, "POST", "/accounts", "a3", httpPayload(t, map[string]any{
		"id": "a3", "name": "空账户", "currency": "CNY", "opening_date": "2025-01-02",
	}), 201)
	var emptyBook StockBook
	require.NoError(t, json.Unmarshal(f.request(t, "GET", "/accounts/a3/stock-book", "", "", 200).Body.Bytes(), &emptyBook))
	require.Nil(t, emptyBook.AccountProfit)
}
