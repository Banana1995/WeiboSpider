package ledger

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func exampleStatement() brokerAccountInput {
	i := MCPInstrumentSelector{"SZ", "161226"}
	return brokerAccountInput{RequestID: "synthetic-import", Name: "合成凭证账户", Currency: HKD, OpeningDate: "2026-01-01", Statement: &initialStatement{Through: "2026-04-01", Rows: []statementRow{
		{Instrument: i, Currency: CNY, Kind: "subscribe", Date: "2026-01-02", Quantity: "50", Price: "2.123", Fee: "1.00", Amount: "107.16", SourceRef: "example-a#1"},
		{Instrument: i, Currency: CNY, Kind: "subscribe", Date: "2026-01-02", Quantity: "50", Price: "2.123", Fee: "1.00", Amount: "107.16", SourceRef: "example-a#2"},
		{Instrument: i, Currency: CNY, Kind: "sell", Date: "2026-02-02", Quantity: "100", Price: "3", Fee: "2.00", Amount: "298.00", SourceRef: "example-a#3"},
		{Instrument: MCPInstrumentSelector{"SH", "600036"}, Currency: CNY, Kind: "buy", Date: "2026-02-05", Quantity: "100", Price: "10", Fee: "1.00", Amount: "1001.00", SourceRef: "example-b#1"},
		{Instrument: MCPInstrumentSelector{"SH", "600036"}, Currency: CNY, Kind: "dividend", Date: "2026-03-05", Time: "16:00:00", Quantity: "0", Price: "9.44", Fee: "0", Amount: "10.01", SourceRef: "example-b#2"},
	}}}
}

func TestInitialStatementThroughMCP(t *testing.T) {
	s, _ := mcpFixture(t)
	c, _ := mcpClient(t, s)
	in := exampleStatement()
	result := mcpCall[brokerAccountResult](t, c, brokerAccountTool, in)
	require.Equal(t, 5, result.Imported)
	book, err := s.StockBook(t.Context(), MCPBookQuery{AccountID: result.AccountID, IncludeEntries: true, IncludeClosed: true})
	require.NoError(t, err)
	require.Nil(t, book.CashAnchor)
	require.Len(t, book.Entries, 5)
	require.Len(t, book.Positions, 2)
	names := map[string]string{}
	for _, p := range book.Positions {
		names[p.Instrument.ID] = p.Instrument.Name
	}
	require.Equal(t, names[book.Entries[0].InstrumentID]+"分红 10.01 CNY", book.Entries[0].Note)
	require.Equal(t, "申购"+names[book.Entries[4].InstrumentID]+" 50 份，实际扣款 107.16 CNY", book.Entries[4].Note)
	require.Equal(t, "云铝股份分红 709.60 CNY", (statementRow{Instrument: MCPInstrumentSelector{"SZ", "000807"}, Currency: CNY, Kind: "dividend", Amount: "709.6"}).readableNote("云铝股份", 0))
	require.Equal(t, "买入"+names[book.Entries[1].InstrumentID]+" 100 股，成交单价 10 CNY", book.Entries[1].Note)
	for _, r := range in.Statement.Rows {
		var proof string
		id := "broker-row-" + receiptDigest(result.AccountID+"/"+r.SourceRef)
		require.NoError(t, s.Store.db.QueryRowContext(t.Context(), `SELECT metadata_json FROM audit_log WHERE account_id=? AND entity_type='stock_entry' AND entity_id=? AND version=1`, result.AccountID, id).Scan(&proof))
		var original statementRow
		require.NoError(t, json.Unmarshal([]byte(proof), &original))
		require.Equal(t, r, original)
	}
	require.Zero(t, book.Entries[0].Price)
	require.Zero(t, book.Entries[0].FX)
	require.True(t, book.Entries[4].Subscription)
	require.Equal(t, Money(10716), book.Entries[4].Amount)
	require.NotEqual(t, book.Entries[3].ID, book.Entries[4].ID)
	view, err := (Handler{Store: s.Store}).stockBookView(t.Context(), result.AccountID)
	require.NoError(t, err)
	require.Len(t, view.Closed, 1)
	require.Equal(t, Money(8368), view.Closed[0].Closed.Profit)
	require.Equal(t, "subscribe", view.Closed[0].Closed.Flows[0].Kind)
	before := auditCount(t, s.Store)
	s.Instruments = nil
	replay, err := s.createBrokerAccount(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, result, replay)
	require.Equal(t, before, auditCount(t, s.Store))
	in.Statement.Rows[4].Amount = "10.02"
	_, err = s.createBrokerAccount(t.Context(), in)
	require.ErrorIs(t, err, ErrIdempotency)
}

func TestInitialStatementRollbackAndSameName(t *testing.T) {
	s, _ := mcpFixture(t)
	in := exampleStatement()
	before := auditCount(t, s.Store)
	// All rows are individually valid but the final sale overdraws the position.
	sale := in.Statement.Rows[2]
	sale.Date = "2026-03-06"
	sale.SourceRef = "example-a#4"
	in.Statement.Rows = append(in.Statement.Rows, sale)
	_, err := s.createBrokerAccount(t.Context(), in)
	require.Error(t, err)
	require.Equal(t, before, auditCount(t, s.Store))
	ls, err := s.Accounts(t.Context(), MCPAccountQuery{Query: in.Name})
	require.NoError(t, err)
	require.Empty(t, ls.Items)
	in.Statement = nil
	a, err := s.createBrokerAccount(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, 0, a.Imported)
	in.RequestID = "different"
	_, err = s.createBrokerAccount(t.Context(), in)
	require.Error(t, err)
	ls, err = s.Accounts(t.Context(), MCPAccountQuery{Query: in.Name})
	require.NoError(t, err)
	require.Len(t, ls.Items, 1)
}

func TestInitialStatementRejectsInconsistentInputs(t *testing.T) {
	s, _ := mcpFixture(t)
	for _, mutate := range []func(*initialStatement){
		func(b *initialStatement) { b.Rows[0].Amount = "9876" }, func(b *initialStatement) { b.Rows[0].Fee = "" }, func(b *initialStatement) { b.Rows[0].Currency = HKD },
		func(b *initialStatement) { b.Rows[0].Instrument = MCPInstrumentSelector{"SH", "600036"} }, func(b *initialStatement) { b.Rows[1].SourceRef = b.Rows[0].SourceRef },
		func(b *initialStatement) { b.Rows[3].Amount = "1000" }, func(b *initialStatement) { b.Rows[3].Date = "2027-01-02" },
	} {
		in := exampleStatement()
		mutate(in.Statement)
		_, err := s.createBrokerAccount(t.Context(), in)
		require.Error(t, err)
	}
}

func TestStatementDividendCoverageUsesPaymentDateAndLeavesFutureOpen(t *testing.T) {
	s, _ := mcpFixture(t)
	in := exampleStatement()
	in.Statement.Rows = in.Statement.Rows[3:]
	in.Currency = CNY
	created, err := s.createBrokerAccount(t.Context(), in)
	require.NoError(t, err)
	provider := &stockDivFixture{events: []DividendEvent{
		testDividend("SH", "600036", "2026-03-05", "2026-03-06", "2026-03-06", 100000),
		testDividend("SH", "600036", "2026-03-31", "2026-04-01", "2026-04-02", 200000),
	}}
	w := NewDividendWorker(s.Store, provider, nil, nil)
	require.NoError(t, w.Tick(t.Context()))
	book, err := s.StockBook(t.Context(), MCPBookQuery{AccountID: created.AccountID, IncludeEntries: true})
	require.NoError(t, err)
	require.Len(t, book.Entries, 3)
	require.Equal(t, Money(3001), book.Positions[0].Metrics.Dividends)
}
