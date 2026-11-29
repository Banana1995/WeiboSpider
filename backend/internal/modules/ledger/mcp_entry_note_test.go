package ledger

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPSetEntryNotePreservesOriginalFillAndRecoversReceipt(t *testing.T) {
	s, _ := mcpFixture(t)
	c, _ := mcpClient(t, s)
	ctx := t.Context()
	in := exampleStatement() // Two identical subscriptions, with a real debit different from quantity × NAV + fee.
	for i := range in.Statement.Rows {
		in.Statement.Rows[i].Channel = "示例券商"
	}
	account := mcpCall[brokerAccountResult](t, c, brokerAccountTool, in).AccountID
	q := MCPBookQuery{AccountID: account, IncludeEntries: true, IncludeClosed: true}
	book, err := s.StockBook(ctx, q)
	require.NoError(t, err)
	mcpCall[MCPStockWriteResult](t, c, "ledger_set_cash_balance", map[string]any{
		"account_id": account, "request_id": "independent-balances", "expected_version": book.Version, "observed_date": "2026-09-06",
		"balances": []CashBalance{{"示例券商", CNY, 10000}, {"示例券商", HKD, 7500}},
	})
	book, err = s.StockBook(ctx, q)
	require.NoError(t, err)
	old := book.Entries[4]
	require.True(t, old.Subscription)
	require.Equal(t, Money(10716), old.Amount)
	note := "申购示例基金 50 份"
	edit := MCPEditInput{MCPWriteFields: MCPWriteFields{RequestID: "annotation", AccountID: account, ExpectedVersion: book.Version}, EntryID: old.ID, Action: setNoteAction, Reason: "更正备注", Note: &note}
	contract := mcpCall[MCPWriteContract](t, c, "ledger_get_write_contract", MCPContractQuery{ToolName: "ledger_edit_entry", AccountID: account, EntryID: old.ID, Action: setNoteAction})
	require.Equal(t, "forbidden", contractRequirement(t, contract, "replacement").Status)
	require.Equal(t, "required", contractRequirement(t, contract, "note").Status)
	require.NoError(t, mcpResolveSchema(contract.InputSchema).Validate(contract.Examples[0]))
	count := auditCount(t, s.Store)
	invalid := edit
	invalid.Note = nil
	mcpReject(t, c, "ledger_edit_entry", invalid)
	invalid = edit
	invalid.Replacement = &MCPReplacement{Kind: "buy", Currency: CNY, Date: old.Date, Quantity: "50", Price: "2.123", Fee: "1"}
	mcpReject(t, c, "ledger_edit_entry", invalid)
	invalid = edit
	invalid.Action = "void"
	mcpReject(t, c, "ledger_edit_entry", invalid)
	invalid = edit
	invalid.AccountID, invalid.ExpectedVersion = "a", "0"
	require.Equal(t, "entry_not_found", mcpReject(t, c, "ledger_edit_entry", invalid).Error.Code)
	invalid = edit
	invalid.ExpectedVersion = "0"
	require.Equal(t, "version_conflict", mcpReject(t, c, "ledger_edit_entry", invalid).Error.Code)
	require.Equal(t, count, auditCount(t, s.Store))
	saved := mcpCall[MCPStockWriteResult](t, c, "ledger_edit_entry", edit)
	require.Equal(t, "note_only", saved.CashEffectReason)
	require.Empty(t, saved.PositionsChanged)
	require.Zero(t, saved.RelatedChanges.Count)
	require.Equal(t, saved.CashBalancesBefore, saved.CashBalancesAfter)
	after, err := s.StockBook(ctx, q)
	require.NoError(t, err)
	require.Equal(t, book.Positions, after.Positions)
	require.Equal(t, book.CashBalances, after.CashBalances)
	require.Equal(t, book.Entries[:4], after.Entries[:4]) // The other identical fill is untouched.
	require.NotEqual(t, old.Version, saved.Entry.Version)
	old.Note, old.Version, old.UpdatedAt = note, saved.Entry.Version, saved.RecordedAt
	require.Equal(t, old, *saved.Entry)
	require.Equal(t, old, after.Entries[4])
	clear := edit
	empty := ""
	clear.Note, clear.RequestID, clear.ExpectedVersion = &empty, "clear-annotation", after.Version
	require.Empty(t, mcpCall[MCPStockWriteResult](t, c, "ledger_edit_entry", clear).Entry.Note)
	count = auditCount(t, s.Store)
	receipt := mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{account, edit.RequestID})
	require.Equal(t, saved, *receipt.Result)
	require.Equal(t, saved, mcpCall[MCPStockWriteResult](t, c, "ledger_edit_entry", edit))
	edit.Note = &empty
	require.Equal(t, "idempotency_conflict", mcpReject(t, c, "ledger_edit_entry", edit).Error.Code)
	require.Equal(t, count, auditCount(t, s.Store))
}
