package ledger

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAssetSnapshotIsAnObservationWithRecoverableReceipt(t *testing.T) {
	s, _ := mcpFixture(t)
	c, _ := mcpClient(t, s)
	in := MCPAssetInput{AccountID: "a", RequestID: "observation", Date: "2026-09-05", Currency: CNY, Amount: "1234.56", Scope: "positions_only", Note: "按2026-09-04收盘价计算", SourceRef: "synthetic"}
	q := MCPAssetQuery{in.AccountID, in.Date}
	before := mcpCall[MCPBook](t, c, "ledger_get_stock_book", MCPBookQuery{AccountID: "a"})
	empty := mcpCall[MCPAssetDay](t, c, assetReadTool, q)
	require.Zero(t, empty.Count)
	require.Nil(t, empty.Latest)
	saved := mcpCall[MCPAssetResult](t, c, assetWriteTool, in)
	require.Equal(t, Money(123456), *saved.Record.TotalAssets)
	require.Nil(t, saved.Record.Flow)
	require.Equal(t, "按2026-09-04收盘价计算", saved.Record.Note)
	require.Equal(t, "positions_only", saved.Scope)
	require.Equal(t, saved, mcpCall[MCPAssetResult](t, c, assetWriteTool, in))
	receipt := mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{in.AccountID, in.RequestID})
	require.Equal(t, saved, *receipt.AssetSnapshot)
	require.True(t, receipt.Definitive)
	require.Nil(t, receipt.AccountFlow)
	require.Nil(t, receipt.Result)
	updatedNote := "精简备注"
	noteEdit := MCPFlowInput{AccountID: "a", RequestID: "asset-note", RecordID: saved.Record.ID, ExpectedVersion: saved.Record.Version, Action: setNoteAction, Reason: "精简估值备注", Note: &updatedNote}
	renamed := mcpCall[MCPFlowWriteResult](t, c, flowEditTool, noteEdit)
	require.Equal(t, updatedNote, renamed.Record.Note)
	require.Equal(t, "asset", renamed.Record.Kind)
	require.Equal(t, Money(123456), *renamed.Record.TotalAssets)
	require.Nil(t, renamed.Record.Flow)
	require.Equal(t, renamed, *mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{"a", noteEdit.RequestID}).AccountFlow)
	voidAttempt := MCPFlowInput{AccountID: "a", RequestID: "asset-void", RecordID: saved.Record.ID, ExpectedVersion: renamed.Record.Version, Action: "void", Reason: "should reject"}
	require.Equal(t, "record_not_found", mcpReject(t, c, flowEditTool, voidAttempt).Error.Code)
	in.RequestID = "another-request"
	duplicate := mcpReject(t, c, assetWriteTool, in)
	require.Equal(t, "asset_already_recorded", duplicate.Error.Code)
	require.Equal(t, saved.Record.ID, duplicate.Error.Details["record_id"])
	in.Amount = "2345.67"
	mcpReject(t, c, assetWriteTool, in)
	day := mcpCall[MCPAssetDay](t, c, assetReadTool, q)
	require.Equal(t, 1, day.Count)
	require.Equal(t, renamed.Record, *day.Latest)
	flows := mcpCall[MCPFlowPage](t, c, flowListTool, MCPFlowQuery{AccountID: "a"})
	require.Empty(t, flows.Items)
	require.Equal(t, before, mcpCall[MCPBook](t, c, "ledger_get_stock_book", MCPBookQuery{AccountID: "a"}))
}

func TestAssetSnapshotRecognizesWebObservationOnAFlow(t *testing.T) {
	s, _ := mcpFixture(t)
	amount, flow := Money(900), Money(100)
	in := MCPAssetInput{AccountID: "a", RequestID: "day-asset", Date: "2026-09-06", Currency: CNY, Amount: "9.00", Scope: "positions_and_cash"}
	_, err := s.Store.WriteAccountRecord(t.Context(), "web-record", AccountRecordCommand{Action: CreateOperation, AccountID: "a", ID: "manual-web", Entry: &AccountEntry{Kind: "cash_flow", Date: in.Date, Flow: &flow, TotalAssets: &amount}})
	require.NoError(t, err)
	_, err = s.RecordAsset(t.Context(), in)
	var issue *MCPToolError
	require.ErrorAs(t, err, &issue)
	require.Equal(t, "asset_already_recorded", issue.Code)
	in.Date, in.Amount = "2026-09-05", "0.00"
	zero, err := s.RecordAsset(t.Context(), in)
	require.NoError(t, err)
	require.NotNil(t, zero.Record.TotalAssets)
	require.Zero(t, *zero.Record.TotalAssets)
	in.Scope = "positions_only"
	_, err = s.RecordAsset(t.Context(), in)
	require.ErrorIs(t, err, ErrIdempotency)
}
