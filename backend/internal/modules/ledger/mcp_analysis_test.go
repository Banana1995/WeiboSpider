package ledger

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestMCPAccountAnalysisAndHistory(t *testing.T) {
	f := newHTTPFixture(t)
	portfolioAccounts(t, f, "a", "empty")
	portfolioRecord(t, f, "a", "start", "2024-02-10", "100.00", "")
	portfolioRecord(t, f, "a", "in", "2024-02-11", "", "10.00")
	portfolioRecord(t, f, "a", "end", "2024-02-12", "120.00", "")
	_, err := f.store.SetAccountArchived(t.Context(), "archive-a", "a", true, "1")
	require.NoError(t, err)
	c, _ := mcpClient(t, MCPService{Store: f.store})
	accounts := mcpCall[MCPAccounts](t, c, "ledger_list_accounts", map[string]any{"include_summary": true})
	require.Len(t, accounts.Summaries, 2)
	require.Equal(t, "120.00", accounts.Summaries["a"].LatestAssets.String())
	require.Nil(t, accounts.Summaries["empty"].LatestAssets)
	info := mcpCall[MCPAccountDetail](t, c, "ledger_get_account", map[string]string{"account_id": "a"})
	require.True(t, info.Account.Archived)
	require.Equal(t, "120.00", info.Summary.TotalAssets.String())
	require.Equal(t, "10.00", *info.Summary.Profit.Value)
	require.Equal(t, "2024-02-12", info.Summary.AssetDate)
	before := mcpCall[MCPAccountDetail](t, c, "ledger_get_account", map[string]string{"account_id": "a", "to": "2024-02-10"})
	require.Equal(t, "100.00", before.Summary.TotalAssets.String())
	empty := mcpCall[MCPAccountDetail](t, c, "ledger_get_account", map[string]string{"account_id": "empty"})
	require.Nil(t, empty.Summary.TotalAssets)
	page := mcpCall[MCPFlowPage](t, c, "ledger_list_account_records", map[string]any{"account_id": "a", "limit": 1, "kind": "asset"})
	require.NotNil(t, page.NextCursor)
	require.Equal(t, "manual-end", page.Items[0].ID)
	next := mcpCall[MCPFlowPage](t, c, "ledger_list_account_records", map[string]any{"account_id": "a", "kind": "asset", "cursor": *page.NextCursor})
	require.Len(t, next.Items, 1)
	require.Equal(t, "manual-start", next.Items[0].ID)
	_, err = (MCPService{Store: f.store}).AccountFlows(t.Context(), MCPFlowQuery{AccountID: "a", Cursor: *page.NextCursor})
	require.Equal(t, "stale_cursor", mcpToolFailure(err).Code)
	all := mcpCall[MCPFlowPage](t, c, "ledger_list_account_records", map[string]string{"account_id": "a"})
	require.Len(t, all.Items, 3)
	flows := mcpCall[MCPFlowPage](t, c, flowListTool, map[string]string{"account_id": "a"})
	require.Len(t, flows.Items, 1)
}

func TestMCPPortfolioMatchesWebAndPreservesNativeAmount(t *testing.T) {
	f := newHTTPFixture(t)
	portfolioAccounts(t, f, "a", "empty")
	_, err := f.store.CreateReportedAccount(t.Context(), "create-hkd", ReportedAccountInput{ID: "hkd", Name: "HKD", Currency: HKD, OpeningDate: "2020-01-01"})
	require.NoError(t, err)
	portfolioRecord(t, f, "a", "opening", "2024-01-01", "100.00", "")
	portfolioRecord(t, f, "a", "closing", "2024-06-01", "110.00", "")
	portfolioRecord(t, f, "hkd", "opening", "2024-01-01", "50.01", "")
	portfolioRecord(t, f, "hkd", "in", "2024-02-01", "", "0.02")
	createPortfolio(t, f, "first", "a")
	_, err = f.store.WritePortfolio(t.Context(), "portfolio-mixed", PortfolioCommand{Action: "create", ID: "mixed", Name: "Mixed", Currency: CNY, AccountIDs: []string{"a", "empty", "hkd"}})
	require.NoError(t, err)
	_, err = f.store.SetAccountArchived(t.Context(), "archive-hkd", "hkd", true, "1")
	require.NoError(t, err)
	fx := fxStub(func(ctx context.Context, req FXRequest) (FXQuote, error) {
		return FXQuote{Base: HKD, Quote: CNY, Mode: "latest", Rate: 80000000, Date: httpTestStamp[:10], Source: "Synthetic", QuotedAt: httpTestStamp, FetchedAt: httpTestStamp}, nil
	})
	s := MCPService{Store: f.store, FX: fx}
	c, _ := mcpClient(t, s)
	list, err := c.ListTools(t.Context(), nil)
	require.NoError(t, err)
	for _, tool := range list.Tools {
		switch tool.Name {
		case "ledger_get_account", "ledger_list_account_records", "ledger_list_portfolios", "ledger_get_portfolio":
			require.True(t, tool.Annotations.ReadOnlyHint)
			require.False(t, *tool.Annotations.DestructiveHint)
		}
	}
	page := mcpCall[MCPPortfolios](t, c, "ledger_list_portfolios", map[string]any{"limit": 1})
	require.NotNil(t, page.NextCursor)
	more := mcpCall[MCPPortfolios](t, c, "ledger_list_portfolios", map[string]string{"cursor": *page.NextCursor})
	require.Nil(t, more.NextCursor)
	require.Equal(t, "mixed", more.Items[0].ID)
	find := mcpCall[MCPPortfolios](t, c, "ledger_list_portfolios", map[string]string{"query": "MIX"})
	require.Equal(t, more.Items, find.Items)
	got := mcpCall[MCPPortfolioDetail](t, c, "ledger_get_portfolio", map[string]string{"portfolio_id": "mixed"})
	web, err := f.store.PortfolioAnalysis(t.Context(), "mixed", "", "", fx)
	require.NoError(t, err)
	require.Equal(t, web.Closing.Assets, got.Summary.TotalAssets)
	require.Equal(t, web.Returns.Profit, got.Summary.Profit)
	require.Equal(t, "150.03", got.Summary.TotalAssets.String())
	require.Equal(t, web.FX, got.FX)
	require.Len(t, got.Members, 3)
	require.Nil(t, got.Members[1].NativeAssets)
	hkd := got.Members[2]
	require.True(t, hkd.Archived && hkd.Carried && got.Carried)
	require.Equal(t, "50.03", hkd.NativeAssets.String())
	require.Equal(t, "40.03", hkd.Assets.String())
	require.Equal(t, "2024-01-01", hkd.SourceDate)
	prior := mcpCall[MCPPortfolioDetail](t, c, "ledger_get_portfolio", map[string]string{"portfolio_id": "mixed", "to": "2024-01-01"})
	require.Equal(t, "50.01", prior.Members[2].NativeAssets.String())
	bad, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "ledger_get_portfolio", Arguments: map[string]string{"portfolio_id": "missing"}})
	require.NoError(t, err)
	require.True(t, bad.IsError)
	require.Contains(t, bad.Content[1].(*mcp.TextContent).Text, "portfolio_not_found")
	_, err = (MCPService{Store: f.store}).PortfolioDetail(t.Context(), MCPPortfolioQuery{PortfolioID: "mixed"})
	require.Equal(t, "fx_unavailable", mcpToolFailure(err).Code)
}
