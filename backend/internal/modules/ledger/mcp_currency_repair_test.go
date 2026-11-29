package ledger

import (
	"database/sql"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// Build v1.9-shaped frozen evidence in an isolated fixture, not by calling a
// production repair helper. The old writer did not serialize FXCurrency.
func legacyMarkerFixture(t *testing.T) (MCPService, MCPRepairQuery) {
	t.Helper()
	s, _ := mcpFixture(t)
	ctx := t.Context()
	const id = "a"
	cn := Instrument{"native", "SH", "600036", "合成甲", CNY}
	hk := Instrument{"foreign", "HK", "00700", "合成乙", HKD}
	for _, i := range []Instrument{cn, hk} {
		require.NoError(t, s.Store.AddInstrument(ctx, i))
	}
	day, stamp, e := s.Store.cutoff()
	require.NoError(t, e)
	e = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		st, e := readStockState(ctx, tx, id)
		if e != nil {
			return e
		}
		st.instruments[cn.ID] = cn
		st.instruments[hk.ID] = hk
		for _, row := range []StockEntry{
			{ID: "old-one", InstrumentID: cn.ID, Channel: "示例券商", Kind: "buy", Date: day, Quantity: 1_000_000, Price: 10_000_000, Amount: 1000, FX: 100000000, Note: "示例成交1"},
			{ID: "old-unknown", InstrumentID: hk.ID, Channel: "示例券商", Kind: "buy", Date: day, Quantity: 1_000_000, Price: 20_000_000, Amount: 2000, FX: 0, Note: "示例成交2"},
			{ID: "unaffected", InstrumentID: hk.ID, Channel: "示例券商", Kind: "buy", Date: day, Quantity: 1_000_000, Price: 21_000_000, Amount: 2100, FX: 85123456, Note: "券商结算"},
		} {
			if e := putStockEntry(ctx, tx, id, "legacy-import", "human", stamp, &row, nil); e != nil {
				return e
			}
			st.entries = append(st.entries, row)
		}
		_, e = saveStockProjection(ctx, tx, &st, "legacy-import", "human", day, stamp)
		return e
	})
	require.NoError(t, e)
	q := MCPRepairQuery{id, "legacy-switch"}
	key := mcpWriteKey(id, q.SwitchRequestID)
	_, e = s.Store.accountReceipt(ctx, key, "account_profile", accountCurrencyIntent{id, HKD, "1"}, func(tx *sql.Tx) (any, int64, error) {
		st, e := readStockState(ctx, tx, id)
		if e != nil {
			return nil, 0, e
		}
		for n, old := range st.entries {
			if old.FX != 0 && old.FX != 100000000 {
				continue
			}
			next := old
			next.FXCurrency = ""
			next.FX = 0
			if st.instruments[next.InstrumentID].Currency == HKD {
				next.FX = 100000000
			}
			next.SettlementFX = nil
			if e := putStockEntry(ctx, tx, id, key, "human", stamp, &next, &old); e != nil {
				return nil, 0, e
			}
			st.entries[n] = next
		}
		if _, e = saveStockProjection(ctx, tx, &st, key, "human", day, stamp); e != nil {
			return nil, 0, e
		}
		before := publicAccount(st.account)
		after := before
		after.Currency, after.Version = HKD, "2"
		audit, e := appendAudit(ctx, tx, key, "replace", "account", id, id, 2, stamp, "human", before, after, map[string]string{"reason": "fixture", "from_currency": "CNY", "to_currency": "HKD"})
		if e != nil {
			return nil, 0, e
		}
		_, e = tx.ExecContext(ctx, `UPDATE accounts SET currency='HKD',version=2 WHERE id=? AND version=1`, id)
		return after, audit, e
	})
	require.NoError(t, e)
	return s, q
}

func TestLegacySettlementRepairChecksProofAndLeavesBalancesAlone(t *testing.T) {
	s, q := legacyMarkerFixture(t)
	c, _ := mcpClient(t, s)
	ctx := t.Context()
	bookQ := MCPBookQuery{AccountID: q.AccountID, IncludeEntries: true, Limit: 100}
	before, e := s.StockBook(ctx, bookQ)
	require.NoError(t, e)
	count := auditCount(t, s.Store)
	p := mcpCall[MCPRepairPreview](t, c, repairPreviewTool, q)
	require.Len(t, p.Rows, 2)
	require.Equal(t, count, auditCount(t, s.Store))
	in := MCPRepairInput{MCPRepairQuery: q, RequestID: "restore-1", ExpectedVersion: p.StockVersion, PlanDigest: receiptDigest("another-plan"), Reason: "核准原始交割凭证"}
	mcpReject(t, c, repairApplyTool, in)
	require.Equal(t, count, auditCount(t, s.Store))
	in.PlanDigest = p.Digest
	r := mcpCall[MCPRepairResult](t, c, repairApplyTool, in)
	require.Equal(t, 2, r.Restored)
	require.Equal(t, p.SwitchAuditID, r.SwitchAuditID)
	after, e := s.StockBook(ctx, bookQ)
	require.NoError(t, e)
	require.Equal(t, before.Account, after.Account)
	require.Equal(t, before.Positions, after.Positions)
	require.Equal(t, before.CashAnchor, after.CashAnchor)
	require.Equal(t, before.CashBalances, after.CashBalances)
	require.Equal(t, before.Cash, after.Cash)
	require.Len(t, after.Entries, len(before.Entries))
	for n, old := range before.Entries {
		next := after.Entries[n]
		if old.ID == "unaffected" {
			require.Equal(t, old, next)
			continue
		}
		expected := old
		expected.FXCurrency = CNY
		expected.FX = 0
		if old.InstrumentID == "native" {
			expected.FX = 100000000
		}
		v, _ := positiveInteger(old.Version)
		expected.Version = strconv.FormatInt(v+1, 10)
		expected.UpdatedAt = next.UpdatedAt
		require.Equal(t, expected, next)
	}
	count = auditCount(t, s.Store)
	require.Equal(t, r, mcpCall[MCPRepairResult](t, c, repairApplyTool, in))
	got := mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{q.AccountID, in.RequestID})
	require.True(t, got.Definitive)
	require.Equal(t, r, *got.SettlementRepair)
	require.Equal(t, count, auditCount(t, s.Store))
	mcpReject(t, c, repairPreviewTool, q)
}

func TestLegacySettlementRepairRefusesEditedEvidence(t *testing.T) {
	s, q := legacyMarkerFixture(t)
	ctx := t.Context()
	p, e := s.PreviewSettlementRepair(ctx, q)
	require.NoError(t, e)
	day, stamp, e := s.Store.cutoff()
	require.NoError(t, e)
	e = s.Store.db.WithTx(ctx, func(tx *sql.Tx) error {
		st, e := readStockState(ctx, tx, q.AccountID)
		if e != nil {
			return e
		}
		old := st.entries[0]
		next := old
		next.Note = "用户后续更正"
		if e := putStockEntry(ctx, tx, q.AccountID, "later-edit", "human", stamp, &next, &old); e != nil {
			return e
		}
		st.entries[0] = next
		_, e = saveStockProjection(ctx, tx, &st, "later-edit", "human", day, stamp)
		return e
	})
	require.NoError(t, e)
	count := auditCount(t, s.Store)
	_, e = s.RestoreSettlementEvidence(ctx, MCPRepairInput{q, "restore-after-edit", p.StockVersion, p.Digest, "合成测试"})
	require.ErrorIs(t, e, ErrVersion)
	_, e = s.PreviewSettlementRepair(ctx, q)
	var issue *MCPToolError
	require.ErrorAs(t, e, &issue)
	require.Equal(t, "repair_requires_review", issue.Code)
	require.Equal(t, count, auditCount(t, s.Store))
}
