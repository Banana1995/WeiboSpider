package ledger

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelSummaryUsesIndependentCostsAndReconcilesToBook(t *testing.T) {
	s, _ := stockFixture(t)
	order := func(id, version, date, kind, channel string, price int64, fee Money) {
		c := buyCommand(id, version, date, 1, price)
		c.Entry.Kind, c.Entry.Channel, c.Entry.Fee = kind, channel, fee
		if version == "0" {
			c.Security = stockSecurity(HKD)
		}
		stockWrite(t, s, id, c)
	}
	order("old", "0", "2026-01-02", "buy", "A", 50, 0)
	order("hold", "1", "2026-01-03", "buy", "B", 12, 0)
	order("exit", "2", "2026-02-02", "sell", "A", 100, 0)
	order("back", "3", "2026-03-02", "buy", "A", 9, 1)
	stockWrite(t, s, "balance", StockCommand{Action: "cash", ExpectedVersion: "4", CashBalances: []CashBalanceInput{
		cashInput("A", CNY, 500), cashInput("A", HKD, 1), cashInput("B", HKD, 1),
	}})
	q := Quote{Symbol: "hk00700", Price: 10000000, Currency: HKD, Source: "Tencent", Date: "2026-09-04", QuotedAt: "2026-09-04T15:00:00+08:00", FetchedAt: "2026-09-04T07:00:01Z"}
	rate := FXQuote{Base: HKD, Quote: CNY, Mode: "latest", Rate: 50000000, Source: "fixture", Date: q.Date, QuotedAt: q.QuotedAt, FetchedAt: q.FetchedAt}
	require.NoError(t, s.saveStockPrices(t.Context(), savedStockQuotes{q.Symbol: &q}, savedStockFX{FXRequest{Base: HKD, Quote: CNY, Mode: "latest"}: rate}))
	book := readBook(t, s)
	require.Len(t, book.ChannelSummaries, 2)
	a, b := book.ChannelSummaries[0], book.ChannelSummaries[1]
	require.Equal(t, "A", a.Channel)
	require.Equal(t, Money(501), *a.CashValue) // HKD cents across brokers round only once
	require.Equal(t, Money(0), *b.CashValue)
	require.Equal(t, *book.PositionsValue, *a.PositionsValue+*b.PositionsValue)
	require.Equal(t, *book.TotalAssets, *a.TotalAssets+*b.TotalAssets)
	require.Len(t, a.Holdings, 1)
	require.Len(t, b.Holdings, 1)
	require.Equal(t, Quantity(1000000), *a.Holdings[0].Quantity)
	require.Equal(t, Price(9010000), *a.Holdings[0].Cost) // only the re-entry including its fee
	require.Equal(t, Price(12000000), *b.Holdings[0].Cost)
	require.Equal(t, Money(99), *a.Holdings[0].Profit)
	require.Equal(t, Money(50), *a.Holdings[0].AccountProfit)
	require.Equal(t, Money(50), *a.Profit)
	require.Equal(t, Money(-100), *b.Holdings[0].AccountProfit)
	require.Equal(t, Money(-100), *b.Profit)
}

func TestChannelSummaryKeepsUnknownsLocal(t *testing.T) {
	market := Money(1200)
	book := StockBook{Currency: CNY, AsOf: "2026-09-06", CashBalances: []CashBalance{{"B", CNY, 500}, {"C", HKD, 0}}, Items: []StockItem{
		{HoldingItem: HoldingItem{Instrument: *stockSecurity(CNY), Quantity: 1000000, MarketValue: &market, AccountMarketValue: &market}, Channels: []ChannelQuantity{{"A", 1000000}}},
		{HoldingItem: HoldingItem{Instrument: instrumentJSON{ID: "j", Currency: HKD}, Quantity: 2000000, MarketValue: &market}, Channels: []ChannelQuantity{{"B", 2000000}}},
	}}
	j := StockJournal{Openings: []OpeningPosition{{InstrumentID: "i", Channel: "A", Quantity: 1000000}, {InstrumentID: "j", Channel: "B", Quantity: 2000000}}}
	rows, err := stockChannelSummaries(&book, j, nil)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	byName := map[string]StockChannelSummary{}
	for _, r := range rows {
		byName[r.Channel] = r
	}
	a, b, c := byName["A"], byName["B"], byName["C"]
	require.Equal(t, market, *a.PositionsValue)
	require.Nil(t, a.CashValue) // holdings only: no balance was recorded
	require.Nil(t, a.TotalAssets)
	require.Nil(t, a.Profit)         // opening quantity without cost
	require.Nil(t, b.PositionsValue) // foreign position missing FX, not its native value
	require.Equal(t, market, *b.Holdings[0].MarketValue)
	require.Nil(t, b.Holdings[0].AccountProfit) // no FX, so no converted profit either
	require.Nil(t, b.TotalAssets)
	require.Equal(t, Money(0), *c.TotalAssets) // explicitly observed zero foreign cash needs no FX
	require.Empty(t, c.Holdings)
}

func TestChannelSummaryLegacyCashAndAmbiguousSale(t *testing.T) {
	s, _ := stockFixture(t)
	c := buyCommand("buy", "0", "2026-01-02", 3, 10)
	c.Security = stockSecurity(CNY)
	c.Entry.Channel = "A"
	stockWrite(t, s, "buy", c)
	sell := buyCommand("sell", "1", "2026-01-03", 1, 10)
	sell.Entry.Kind = "sell" // old sale without a channel
	stockWrite(t, s, "sell", sell)
	cash := Money(2000)
	stockWrite(t, s, "cash", StockCommand{Action: "cash", ExpectedVersion: "2", Cash: &cash})
	b := readBook(t, s)
	require.Len(t, b.ChannelSummaries, 2)
	unsplit, a := b.ChannelSummaries[0], b.ChannelSummaries[1]
	require.Equal(t, "", unsplit.Channel)
	require.Equal(t, cash, *unsplit.CashValue)
	require.Equal(t, "A", a.Channel)
	require.Nil(t, a.Holdings[0].Quantity)
	require.Nil(t, a.PositionsValue)
	require.Nil(t, a.TotalAssets)
	// A full exit resolves the old ambiguity. Re-opening in B must not leave
	// any ghost shares (or the original purchase price) at broker A.
	exit := buyCommand("exit", "3", "2026-01-04", 2, 10)
	exit.Entry.Kind = "sell"
	stockWrite(t, s, "exit", exit)
	back := buyCommand("back", "4", "2026-01-05", 1, 7)
	back.Entry.Channel = "B"
	stockWrite(t, s, "back", back)
	reopened := readBook(t, s).ChannelSummaries
	require.Len(t, reopened, 2)
	require.Equal(t, "B", reopened[1].Channel)
	require.Equal(t, Quantity(1000000), *reopened[1].Holdings[0].Quantity)
	require.Equal(t, Price(7000000), *reopened[1].Holdings[0].Cost)
}
