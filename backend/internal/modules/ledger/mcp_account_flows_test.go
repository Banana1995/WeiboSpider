package ledger

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPPostFlowAssetsAttachToOriginalSequenceAndNativeCurrency(t *testing.T) {
	s, _ := mcpFixture(t)
	s.FX = valuationFX(func(_ context.Context, r FXRequest) (FXQuote, error) {
		return FXQuote{Base: r.Base, Quote: r.Quote, Date: r.Date, RequestedDate: r.Date, Mode: "historical", Rate: 90000000, Source: "fixture", FetchedAt: "2026-09-06T00:00:00Z"}, nil
	})
	c, _ := mcpClient(t, s)
	ctx := t.Context()
	book, err := s.StockBook(ctx, MCPBookQuery{AccountID: "a"})
	require.NoError(t, err)
	create := MCPFlowInput{AccountID: "a", RequestID: "first-original", Currency: HKD, Date: "2026-09-05", Direction: "out", Amount: "20.21"}
	a := mcpCall[MCPFlowWriteResult](t, c, flowCreateTool, create).Record
	create.RequestID, create.Currency = "second-original", CNY
	b := mcpCall[MCPFlowWriteResult](t, c, flowCreateTool, create).Record
	edit := MCPFlowInput{AccountID: "a", RequestID: "first-value", RecordID: a.ID, ExpectedVersion: a.Version, Reason: "历史收盘估值", PostFlowAssets: &MCPPostFlowAssets{Amount: "222.22", Currency: HKD, Scope: "positions_only"}}
	bad := edit
	wrongUnit := *edit.PostFlowAssets
	wrongUnit.Currency = CNY
	bad.PostFlowAssets = &wrongUnit
	require.Equal(t, "currency_mismatch", mcpReject(t, c, flowEditTool, bad).Error.Code)
	bad = edit
	bad.Action = "void"
	mcpReject(t, c, flowEditTool, bad)
	bad.Action, bad.Amount, bad.Direction = "replace", "1", "in"
	mcpReject(t, c, flowEditTool, bad)
	u := mcpCall[MCPFlowWriteResult](t, c, flowEditTool, edit)
	require.Equal(t, a.ID, u.Record.ID)
	require.Equal(t, a.Flow, u.Record.Flow)
	require.Equal(t, a.Sequence, u.Record.Sequence)
	require.Equal(t, a.Note, u.Record.Note)
	require.Equal(t, HKD, u.Record.Currency)
	require.Equal(t, Money(22222), *u.Record.TotalAssets)
	p := mcpCall[MCPFlowPage](t, c, flowListTool, MCPFlowQuery{AccountID: "a", RecordID: a.ID})
	require.Equal(t, Money(20000), *p.Items[0].Reporting.TotalAssets)
	require.Equal(t, Money(-1819), *p.Items[0].Reporting.Flow)
	second := edit
	second.RequestID, second.RecordID, second.ExpectedVersion, second.PostFlowAssets = "second-value", b.ID, b.Version, &MCPPostFlowAssets{Amount: "0.00", Currency: CNY, Scope: "positions_only"}
	mcpCall[MCPFlowWriteResult](t, c, flowEditTool, second)
	observation := mcpCall[MCPAssetDay](t, c, assetReadTool, MCPAssetQuery{"a", create.Date})
	require.Equal(t, 2, observation.Count)
	require.Equal(t, b.ID, observation.Latest.ID)
	require.Zero(t, *observation.Latest.TotalAssets)
	require.Equal(t, u, mcpCall[MCPFlowWriteResult](t, c, flowEditTool, edit))
	require.Equal(t, u, *mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{"a", edit.RequestID}).AccountFlow)
	// A label edit must not need, repeat, or alter the observed amount.
	label := "买入示例证券 100 股"
	noteEdit := MCPFlowInput{AccountID: "a", RequestID: "label-only", RecordID: a.ID, ExpectedVersion: u.Record.Version, Action: setNoteAction, Reason: "补交易说明", Note: &label}
	unchanged := mcpCall[MCPFlowWriteResult](t, c, flowEditTool, noteEdit)
	require.Equal(t, label, unchanged.Record.Note)
	require.Equal(t, *u.Record.Flow, *unchanged.Record.Flow)
	require.Equal(t, *u.Record.TotalAssets, *unchanged.Record.TotalAssets)
	require.Equal(t, u.Record.Date, unchanged.Record.Date)
	require.Equal(t, u.Record.Currency, unchanged.Record.Currency)
	invalidLabel := noteEdit
	invalidLabel.Note = nil
	mcpReject(t, c, flowEditTool, invalidLabel)
	invalidLabel = noteEdit
	invalidLabel.PostFlowAssets = &MCPPostFlowAssets{Amount: "1.00", Currency: HKD, Scope: "positions_only"}
	mcpReject(t, c, flowEditTool, invalidLabel)
	require.Equal(t, unchanged, mcpCall[MCPFlowWriteResult](t, c, flowEditTool, noteEdit))
	require.Equal(t, unchanged, *mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{"a", noteEdit.RequestID}).AccountFlow)
	edit.ExpectedVersion, edit.RequestID = u.Record.Version, "overwrite"
	require.Equal(t, "version_conflict", mcpReject(t, c, flowEditTool, edit).Error.Code)
	after, err := s.StockBook(ctx, MCPBookQuery{AccountID: "a"})
	require.NoError(t, err)
	require.Equal(t, book, after)
}

func TestMCPCorrectExistingPostFlowAssets(t *testing.T) {
	s, _ := mcpFixture(t)
	s.FX = valuationFX(func(_ context.Context, r FXRequest) (FXQuote, error) {
		return FXQuote{Base: r.Base, Quote: r.Quote, Date: r.Date, RequestedDate: r.Date, Mode: "historical", Rate: 90000000, Source: "fixture", FetchedAt: "2026-09-06T00:00:00Z"}, nil
	})
	c, _ := mcpClient(t, s)
	channel, note, zero, wrong := "示例渠道", "保留原转入说明", "0.00", "100.00"
	create := MCPFlowInput{AccountID: "a", RequestID: "original-flow", Date: "2026-09-05", Currency: HKD, Direction: "in", Amount: "15.20", Channel: &channel, Note: &note}
	original := mcpCall[MCPFlowWriteResult](t, c, flowCreateTool, create).Record
	correct := MCPFlowInput{AccountID: "a", RequestID: "correct-value", RecordID: original.ID, ExpectedVersion: original.Version, Reason: "核对历史市值", Action: "replace", PostFlowAssets: &MCPPostFlowAssets{Amount: "134.56", Currency: HKD, Scope: "positions_and_cash", ExpectedAmount: &zero}}
	// A blank is not a zero valuation. A failed comparison does not consume the request.
	require.Equal(t, "conflict", mcpReject(t, c, flowEditTool, correct).Error.Code)
	fill := correct
	fill.RequestID, fill.Action, fill.PostFlowAssets = "fill-zero", "", &MCPPostFlowAssets{Amount: zero, Currency: HKD, Scope: "positions_and_cash"}
	filled := mcpCall[MCPFlowWriteResult](t, c, flowEditTool, fill)
	correct.ExpectedVersion = filled.Record.Version
	check := func(mutate func(*MCPFlowInput), code string) {
		t.Helper()
		v, p := correct, *correct.PostFlowAssets
		v.PostFlowAssets = &p
		mutate(&v)
		require.Equal(t, code, mcpReject(t, c, flowEditTool, v).Error.Code)
	}
	check(func(v *MCPFlowInput) { v.PostFlowAssets.ExpectedAmount = nil }, "conflict")
	check(func(v *MCPFlowInput) { v.PostFlowAssets.ExpectedAmount = &wrong }, "conflict")
	check(func(v *MCPFlowInput) { v.ExpectedVersion = original.Version }, "version_conflict")
	check(func(v *MCPFlowInput) { v.PostFlowAssets.Currency = CNY }, "currency_mismatch")
	check(func(v *MCPFlowInput) { v.Action = "" }, "invalid_input")
	check(func(v *MCPFlowInput) { v.Note = &note }, "invalid_input")
	withBreakdown := filled.Record
	withBreakdown.ChannelAssets = []ChannelAsset{{Name: channel, Amount: filled.Record.TotalAssets}}
	_, err := (mcpFlowIntent{flowEditTool, correct}).command("synthetic-key", &withBreakdown)
	require.Equal(t, "conflict", mcpToolFailure(err).Code)

	contract := mcpCall[MCPWriteContract](t, c, "ledger_get_write_contract", MCPContractQuery{ToolName: flowEditTool, Action: "replace", AccountID: "a", RecordID: original.ID})
	require.Equal(t, correct.ExpectedVersion, contract.KnownContext["expected_version"])
	require.Equal(t, "conditional", contractRequirement(t, contract, "post_flow_assets.expected_amount").Status)
	result := mcpCall[MCPFlowWriteResult](t, c, flowEditTool, correct)
	expected := filled.Record
	value := Money(13456)
	expected.TotalAssets, expected.Version, expected.UpdatedAt = &value, "3", result.Record.UpdatedAt
	require.Equal(t, expected, result.Record)
	require.Equal(t, result, mcpCall[MCPFlowWriteResult](t, c, flowEditTool, correct))
	require.Equal(t, result, *mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{"a", correct.RequestID}).AccountFlow)
	require.Equal(t, filled, *mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{"a", fill.RequestID}).AccountFlow)
	d := mcpCall[MCPAssetDay](t, c, assetReadTool, MCPAssetQuery{"a", create.Date})
	require.Equal(t, 1, d.Count)
	require.Equal(t, original.ID, d.Latest.ID)
	page := mcpCall[MCPFlowPage](t, c, flowListTool, MCPFlowQuery{AccountID: "a", RecordID: original.ID})
	require.Equal(t, Money(12110), *page.Items[0].Reporting.TotalAssets)
	require.Equal(t, Money(1368), *page.Items[0].Reporting.Flow)
}

func TestMCPAccountFlowLifecycleThroughSDK(t *testing.T) {
	s, _ := mcpFixture(t)
	client, _ := mcpClient(t, s)
	ctx := t.Context()
	book, err := s.StockBook(ctx, MCPBookQuery{AccountID: "a"})
	require.NoError(t, err)
	in := MCPFlowInput{AccountID: "a", RequestID: "transfer", Currency: CNY, Date: "2026-09-05", Direction: "out", Amount: "80.25", SourceRef: "statement-1"}
	r := mcpCall[MCPFlowWriteResult](t, client, flowCreateTool, in)
	require.Equal(t, "-80.25", r.Record.Flow.String())
	require.Equal(t, "1", r.Record.Version)
	note := "checked"
	edit := MCPFlowInput{AccountID: "a", RequestID: "correct", RecordID: r.Record.ID, ExpectedVersion: "1", Currency: CNY, Reason: "statement", Note: &note}
	updated := mcpCall[MCPFlowWriteResult](t, client, flowEditTool, edit)
	require.Equal(t, "2", updated.Record.Version)
	require.Equal(t, "-80.25", updated.Record.Flow.String())
	lookup := mcpCall[MCPReceiptResult](t, client, "ledger_get_write_result", MCPReceiptQuery{"a", "transfer"})
	require.Nil(t, lookup.Result)
	require.Equal(t, r, *lookup.AccountFlow)
	require.Equal(t, updated, mcpCall[MCPFlowWriteResult](t, client, flowEditTool, edit))
	require.Equal(t, r, mcpCall[MCPFlowWriteResult](t, client, flowCreateTool, in))
	old := edit
	old.RequestID = "stale"
	_, err = s.writeFlow(ctx, flowEditTool, old)
	require.Equal(t, "version_conflict", mcpToolFailure(err).Code)
	in.Amount = "81.25"
	_, err = s.writeFlow(ctx, flowCreateTool, in)
	require.ErrorIs(t, err, ErrIdempotency)
	_, err = s.Write(ctx, "ledger_record_trade", mcpTrade("transfer", "0"))
	require.ErrorIs(t, err, ErrIdempotency)
	in.Currency = HKD
	in.RequestID = "wrong-currency"
	_, err = s.writeFlow(ctx, flowCreateTool, in)
	require.Error(t, err)
	contract := mcpCall[MCPWriteContract](t, client, "ledger_get_write_contract", MCPContractQuery{ToolName: flowEditTool, AccountID: "a", RecordID: r.Record.ID})
	require.Equal(t, "2", contract.KnownContext["expected_version"])
	require.NotContains(t, contract.KnownContext, "cash_anchor")
	page := mcpCall[MCPFlowPage](t, client, flowListTool, MCPFlowQuery{AccountID: "a", From: "2026-09-05", To: "2026-09-05"})
	require.Equal(t, []AccountRecord{updated.Record}, page.Items)
	detail := mcpCall[MCPFlowPage](t, client, flowListTool, MCPFlowQuery{AccountID: "a", RecordID: r.Record.ID, IncludeSummary: true})
	require.Equal(t, "statement", *detail.RecordReason)
	require.NotNil(t, detail.Summary)
	summary, err := s.Store.EffectiveSummary(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, "80.25", summary.TotalOut)
	require.Equal(t, 1, summary.RowCount)
	after, err := s.StockBook(ctx, MCPBookQuery{AccountID: "a"})
	require.NoError(t, err)
	require.Equal(t, book, after)
}

func TestMCPFlowEditPreservesImportedEvidenceAndInvalidatesPage(t *testing.T) {
	s, _ := mcpFixture(t)
	client, _ := mcpClient(t, s)
	ctx := t.Context()
	w := workbook(t, [7]string{"转入转出", "2020-01-01", "1", "20", "old note", "", ""}, [7]string{"转入转出", "2020-02-01", "2", "30", "second", "", ""})
	confirmWorkbook(t, s.Store, "a", "first", false, w)
	p := mcpCall[MCPFlowPage](t, client, flowListTool, MCPFlowQuery{AccountID: "a", Limit: 1})
	require.NotNil(t, p.NextCursor)
	p2, err := s.AccountFlows(ctx, MCPFlowQuery{AccountID: "a", Cursor: *p.NextCursor})
	require.NoError(t, err)
	require.Len(t, p2.Items, 1)
	r := p2.Items[0]
	require.NotNil(t, r.Original)
	in := MCPFlowInput{AccountID: "a", RequestID: "edit-import", Currency: CNY, RecordID: r.ID, ExpectedVersion: r.Version, Direction: "in", Amount: "1.50", Reason: "bank statement"}
	got := mcpCall[MCPFlowWriteResult](t, client, flowEditTool, in)
	require.Equal(t, r.Original, got.Record.Original)
	require.Equal(t, r.TotalAssets, got.Record.TotalAssets)
	require.Equal(t, r.Note, got.Record.Note)
	require.Equal(t, "1.50", got.Record.Flow.String())
	_, err = s.AccountFlows(ctx, MCPFlowQuery{AccountID: "a", Cursor: *p.NextCursor})
	require.Equal(t, "stale_cursor", mcpToolFailure(err).Code)
	require.Zero(t, confirmWorkbook(t, s.Store, "a", "after-edit", false, w).ImportedCount)
}
