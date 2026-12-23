package ledger

import (
	"context"
	"database/sql"
)

// AccountListSummary is a lightweight, zero-quote-fetch overview per account
// used by the mobile switcher drawer and account directory.
type AccountListSummary struct {
	RowCount        int     `json:"row_count"`
	TotalIn         string  `json:"total_in"`
	TotalOut        string  `json:"total_out"`
	LatestAssets    *Money  `json:"latest_assets"`
	LatestAssetDate *string `json:"latest_asset_date"`
	Profit          *string `json:"profit"`
	ReturnRate      *string `json:"return_rate"`
	HasStockBook    bool    `json:"has_stock_book"`
}

// ListAccountSummaries computes cached summaries and stock-book flags for the
// given account IDs without contacting any external market quote source.
func (s *Store) ListAccountSummaries(ctx context.Context, ids []string) (map[string]AccountListSummary, error) {
	out := make(map[string]AccountListSummary, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	stockBooks := make(map[string]bool, len(ids))
	if err := s.db.WithReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT account_id FROM stock_journals`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var accountID string
			if err := rows.Scan(&accountID); err != nil {
				return err
			}
			stockBooks[accountID] = true
		}
		return rows.Err()
	}); err != nil {
		return nil, err
	}

	for _, id := range ids {
		summary, err := s.EffectiveSummary(ctx, id)
		if err != nil {
			return nil, err
		}
		basis, err := s.AnalysisBasis(ctx, id, "", "", 0)
		if err != nil {
			return nil, err
		}
		out[id] = AccountListSummary{
			RowCount:        summary.RowCount,
			TotalIn:         summary.TotalIn,
			TotalOut:        summary.TotalOut,
			LatestAssets:    summary.LatestAssets,
			LatestAssetDate: summary.LatestAssetDate,
			Profit:          basis.Returns.Profit.Value,
			ReturnRate:      basis.Returns.Dietz.Percentage,
			HasStockBook:    stockBooks[id],
		}
	}
	return out, nil
}
