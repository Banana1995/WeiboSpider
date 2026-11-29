package ledger

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBrokerChannelPreservesStatementAndReceipt(t *testing.T) {
	s, _ := mcpFixture(t)
	c, _ := mcpClient(t, s)
	a := mcpCall[brokerAccountResult](t, c, brokerAccountTool, exampleStatement())
	q := MCPBookQuery{AccountID: a.AccountID, IncludeEntries: true, IncludeClosed: true}
	before := mcpCall[MCPBook](t, c, "ledger_get_stock_book", q)
	in := MCPBrokerChannelInput{MCPWriteFields{AccountID: a.AccountID, RequestID: "confirm-sole-broker", ExpectedVersion: before.Version}, "示例券商", "账户持有人确认唯一券商"}
	out := mcpCall[MCPStockWriteResult](t, c, brokerChannelTool, in)
	require.Equal(t, len(before.Entries), out.RelatedChanges.Count)
	require.Empty(t, out.PositionsChanged)
	require.Zero(t, out.Cash.Delta)
	after := mcpCall[MCPBook](t, c, "ledger_get_stock_book", q)
	require.Equal(t, in.Channel, after.DefaultChannel)
	require.Len(t, after.Entries, len(before.Entries))
	for n, old := range before.Entries {
		next := after.Entries[n]
		require.Equal(t, in.Channel, next.Channel)
		require.Equal(t, "2", next.Version)
		old.Channel, old.Version, old.UpdatedAt = next.Channel, next.Version, next.UpdatedAt
		require.Equal(t, old, next)
	}
	for n, p := range after.Positions {
		require.Equal(t, before.Positions[n].Metrics, p.Metrics)
		if p.Quantity > 0 {
			require.Equal(t, []ChannelQuantity{{in.Channel, p.Quantity}}, p.Channels)
		}
	}
	read, err := (Handler{Store: s.Store}).stockBookView(t.Context(), a.AccountID)
	require.NoError(t, err)
	require.Len(t, read.Closed, 1)
	require.Equal(t, in.Channel, read.Closed[0].Channel)
	stored := mcpCall[MCPReceiptResult](t, c, "ledger_get_write_result", MCPReceiptQuery{a.AccountID, in.RequestID})
	require.Equal(t, out, *stored.Result)
	other := mcpCall[MCPBook](t, c, "ledger_get_stock_book", MCPBookQuery{AccountID: "a"})
	require.Empty(t, other.DefaultChannel)
	trade := mcpTrade("new-fill", after.Version)
	trade.AccountID = a.AccountID
	r := mcpCall[MCPStockWriteResult](t, c, "ledger_record_trade", trade)
	require.Equal(t, in.Channel, r.Entry.Channel)
	replay := mcpCall[MCPStockWriteResult](t, c, brokerChannelTool, in)
	require.Equal(t, out, replay)
}

func TestBrokerChannelRejectsExistingDifferentBrokerAtomically(t *testing.T) {
	s, _ := mcpFixture(t)
	x := exampleStatement()
	x.Statement.Rows[3].Channel = "另一券商"
	a, err := s.createBrokerAccount(t.Context(), x)
	require.NoError(t, err)
	q := MCPBookQuery{AccountID: a.AccountID, IncludeClosed: true, IncludeEntries: true}
	before, err := s.StockBook(t.Context(), q)
	require.NoError(t, err)
	cnt := auditCount(t, s.Store)
	in := MCPBrokerChannelInput{MCPWriteFields{AccountID: a.AccountID, RequestID: "label", ExpectedVersion: before.Version}, "示例券商", "单渠道"}
	_, err = s.Write(t.Context(), brokerChannelTool, in)
	require.ErrorIs(t, err, ErrConflict)
	after, err := s.StockBook(t.Context(), q)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, cnt, auditCount(t, s.Store))
}
