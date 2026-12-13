package ledger

import (
	"context"
	"database/sql"
	"errors"
)

// Keep the same endpoints and metrics as the web view without embedding its
// entire curve, records and investor cash flows in every MCP response.
type MCPAnalysisSummary struct {
	Currency      Currency     `json:"currency"`
	Revision      string       `json:"revision"`
	Status        string       `json:"status"`
	EffectiveFrom string       `json:"effective_from"`
	EffectiveTo   string       `json:"effective_to"`
	OpeningAssets *Money       `json:"opening_assets"`
	TotalAssets   *Money       `json:"total_assets"`
	AssetDate     string       `json:"asset_date"`
	SourceDate    string       `json:"source_date"`
	AssetStatus   string       `json:"asset_status"`
	NetFlow       string       `json:"net_flow"`
	Profit        ReturnMetric `json:"profit"`
	Dietz         ReturnMetric `json:"modified_dietz"`
	XIRR          ReturnMetric `json:"xirr"`
	TWR           ReturnMetric `json:"twr"`
	TWRAnnualized ReturnMetric `json:"twr_annualized"`
	Warnings      []string     `json:"warnings"`
}

func mcpAnalysisSummary(b AnalysisBasis) MCPAnalysisSummary {
	r := b.Returns
	out := MCPAnalysisSummary{
		Currency: b.Currency, Revision: b.Revision, Status: b.Status,
		EffectiveFrom: r.EffectiveFrom, EffectiveTo: r.EffectiveTo, AssetStatus: "unavailable",
		NetFlow: r.NetFlow, Profit: r.Profit, Dietz: r.Dietz, XIRR: r.XIRR,
		TWR: r.TWR, TWRAnnualized: r.TWRAnnualized, Warnings: r.Warnings,
	}
	if r.Opening != nil {
		out.OpeningAssets = r.Opening.Assets
	}
	if p := b.Closing; p != nil {
		out.TotalAssets, out.AssetDate, out.SourceDate, out.AssetStatus = p.Assets, p.Date, p.SourceDate, p.Status
	}
	return out
}

type MCPAccountDetailQuery struct {
	AccountID string `json:"account_id"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
}

type MCPAccountDetail struct {
	Account     MCPAccount         `json:"account"`
	OpeningCash Money              `json:"opening_cash"`
	Summary     MCPAnalysisSummary `json:"summary"`
}

func (s MCPService) AccountDetail(ctx context.Context, q MCPAccountDetailQuery) (MCPAccountDetail, error) {
	var out MCPAccountDetail
	if !validID(q.AccountID) {
		return out, mcpInvalid("account_id")
	}
	var b AnalysisBasis
	err := s.Store.db.WithReadTx(ctx, func(tx *sql.Tx) error {
		info, err := readAccountInfo(ctx, tx, q.AccountID)
		if err != nil {
			return err
		}
		out.Account, out.OpeningCash = mcpAccount(info), info.OpeningCash
		b, err = s.Store.analysisBasis(ctx, tx, q.AccountID, q.From, q.To, 0)
		return err
	})
	if err != nil {
		return out, err
	}
	b.Returns, err = calculateReturns(ctx, b, q.From, q.To)
	if err != nil {
		return out, err
	}
	out.Summary = mcpAnalysisSummary(b)
	return out, nil
}

type MCPPortfolios struct {
	Items      []Portfolio `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

func (s MCPService) Portfolios(ctx context.Context, q MCPAccountQuery) (MCPPortfolios, error) {
	out := MCPPortfolios{Items: []Portfolio{}}
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 100 || !mcpText(q.Query, 512, false) || q.Cursor != "" && !validID(q.Cursor) {
		return out, mcpInvalid("query", "limit", "cursor")
	}
	rows, err := s.Store.db.QueryContext(ctx, portfolioSelect+` WHERE id>? AND instr(lower(json_extract(payload,'$.name')),lower(?))>0 ORDER BY id LIMIT ?`, q.Cursor, q.Query, q.Limit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Items) == q.Limit {
			out.NextCursor = &out.Items[q.Limit-1].ID
			break
		}
		p, err := scanPortfolio(rows)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, p)
	}
	return out, rows.Err()
}

type MCPPortfolioQuery struct {
	PortfolioID string `json:"portfolio_id"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
}

type MCPPortfolioDetail struct {
	Portfolio Portfolio               `json:"portfolio"`
	Summary   MCPAnalysisSummary      `json:"summary"`
	Members   []PortfolioContribution `json:"members"`
	Carried   bool                    `json:"carried"`
	FX        []FXQuote               `json:"fx"`
	FXMode    string                  `json:"fx_mode"`
}

func (s MCPService) PortfolioDetail(ctx context.Context, q MCPPortfolioQuery) (MCPPortfolioDetail, error) {
	var out MCPPortfolioDetail
	b, err := s.Store.PortfolioAnalysis(ctx, q.PortfolioID, q.From, q.To, s.FX)
	switch {
	case errors.Is(err, ErrNotFound):
		return out, mcpIssue("portfolio_not_found", "组合不存在，请重新查询组合列表", "select_existing", "portfolio_id")
	case errors.Is(err, ErrPortfolioMember), errors.Is(err, ErrPortfolioBasis):
		return out, mcpIssue("portfolio_basis_unavailable", "请核对组合成员及资产记录", "reload_state", "portfolio_id")
	case errors.Is(err, ErrFXUnavailable), errors.Is(err, ErrFXTimeout):
		return out, mcpIssue("fx_unavailable", "暂时无法取得组合折算汇率，请稍后重查", "retry_same_request")
	case err != nil:
		return out, err
	}
	out = MCPPortfolioDetail{Portfolio: b.Portfolio, Summary: mcpAnalysisSummary(b.AnalysisBasis),
		Members: b.Members, Carried: b.Carried, FX: b.FX, FXMode: "latest"}
	return out, nil
}
