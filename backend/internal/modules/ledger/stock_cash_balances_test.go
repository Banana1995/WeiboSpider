package ledger

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func cashInput(channel string, currency Currency, minor int64) CashBalanceInput {
	m := Money(minor)
	return CashBalanceInput{channel, currency, &m}
}

func TestChannelCashTransitionReplayAndAtomicReceipt(t *testing.T) {
	s, now := mcpFixture(t)
	ctx := t.Context()
	c, _ := mcpClient(t, s)
	seed := buyCommand("history", "0", "2026-09-04", 100, 5)
	seed.Entry.FX = 0
	seed.Entry.Channel = "甲"
	seed.Security = &instrumentJSON{"i", "SZ", "200596", "Synthetic B", HKD}
	stockWrite(t, s.Store, "seed-key", seed)
	var before int
	require.NoError(t, s.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM account_records`).Scan(&before))
	in := MCPCashInput{MCPWriteFields: MCPWriteFields{RequestID: "channel-cash", AccountID: "a", ExpectedVersion: "1"}, ObservedDate: "2026-09-06", Balances: []CashBalanceInput{cashInput("乙", CNY, 5000), cashInput("甲", HKD, 10000), cashInput("甲", CNY, 15000)}}
	first := mcpCall[MCPStockWriteResult](t, c, "ledger_set_cash_balance", in)
	require.Equal(t, "2", first.VersionAfter)
	require.Equal(t, Money(20000), first.Cash.After)
	require.Len(t, first.CashBalancesAfter, 3)
	require.Empty(t, first.PositionsChanged)
	require.Equal(t, first, mcpCall[MCPStockWriteResult](t, c, "ledger_set_cash_balance", in))
	sell := buyCommand("sell", "2", "2026-09-06", 10, 6)
	sell.Entry.Kind = "sell"
	sell.Entry.Channel = "甲"
	sell.Entry.FX = 0
	sell.Entry.Fee = 10
	stockWrite(t, s.Store, "sell-key", sell)
	book := readBook(t, s.Store)
	require.Contains(t, book.CashBalances, CashBalance{"甲", HKD, 15990})
	require.Equal(t, Money(20000), book.Cash)
	*now = now.AddDate(0, 0, 1)
	in.RequestID = "observe-one"
	in.ExpectedVersion = "3"
	in.ObservedDate = "2026-09-07"
	in.Balances = []CashBalanceInput{cashInput("乙", CNY, 0)}
	second := mcpCall[MCPStockWriteResult](t, c, "ledger_set_cash_balance", in)
	require.Contains(t, second.CashBalancesAfter, CashBalance{"甲", HKD, 15990})
	// A correction to yesterday's sell is still reflected in its own channel,
	// despite another channel being checked today.
	sell.Action = "replace"
	sell.ExpectedVersion = "4"
	sell.Entry.Fee = 20
	stockWrite(t, s.Store, "correct", sell)
	book = readBook(t, s.Store)
	require.Contains(t, book.CashBalances, CashBalance{"甲", HKD, 15980})
	require.Contains(t, book.CashBalances, CashBalance{"乙", CNY, 0})
	require.Equal(t, Money(15000), book.Cash)
	bad := buyCommand("overdraw", "5", "2026-09-07", 100, 2)
	bad.Entry.FX = 0
	bad.Entry.Channel = "甲"
	_, err := s.Store.WriteStock(ctx, "a", "overdraw-key", bad)
	require.ErrorIs(t, err, ErrStockCash)
	bad.Entry.Channel = "丙"
	_, err = s.Store.WriteStock(ctx, "a", "unobserved-key", bad)
	require.ErrorIs(t, err, errCashChannel)
	for _, rows := range [][]CashBalanceInput{{cashInput("甲", HKD, 1), cashInput("甲", HKD, 2)}, {{Channel: "甲", Currency: HKD}}, {cashInput("甲", USD, -1)}, {cashInput("", CNY, 0)}} {
		_, err = s.Store.WriteStock(ctx, "a", "bad", StockCommand{Action: "cash", ExpectedVersion: "5", CashBalances: rows})
		require.ErrorIs(t, err, ErrOperation)
	}
	scalar := Money(500)
	_, err = s.Store.WriteStock(ctx, "a", "legacy-overwrite", StockCommand{Action: "cash", ExpectedVersion: "5", Cash: &scalar})
	require.ErrorIs(t, err, ErrOperation)
	require.Equal(t, "5", readBook(t, s.Store).Version)
	var after int
	require.NoError(t, s.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM account_records`).Scan(&after))
	require.Equal(t, before, after)
}

func TestCashOnlyForeignCurrencyValuationRetainsEvidence(t *testing.T) {
	s, now := stockFixture(t)
	ctx := t.Context()
	stockWrite(t, s, "balance", StockCommand{Action: "cash", ExpectedVersion: "0", CashBalances: []CashBalanceInput{cashInput("甲", HKD, 10000), cashInput("乙", HKD, 10000), cashInput("甲", CNY, 1000)}})
	b := readBook(t, s)
	require.False(t, b.Complete)
	require.Nil(t, b.TotalAssets)
	require.Len(t, b.CashBalances, 3)
	for _, ch := range b.ChannelSummaries {
		require.Nil(t, ch.CashValue)
		require.Nil(t, ch.TotalAssets)
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	var calls int
	h := Handler{Store: s, Now: s.now, FX: valuationFX(func(_ context.Context, r FXRequest) (FXQuote, error) {
		calls++
		return FXQuote{Base: r.Base, Quote: r.Quote, Mode: r.Mode, Rate: 85000000, Date: "2026-09-06", QuotedAt: stamp, FetchedAt: stamp, Source: "fixture"}, nil
	})}
	b, err := h.stockBookView(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, Money(18000), *b.TotalAssets)
	require.Len(t, b.ChannelSummaries, 2)
	require.Equal(t, "甲", b.ChannelSummaries[0].Channel)
	require.Equal(t, Money(9500), *b.ChannelSummaries[0].TotalAssets)
	require.Empty(t, b.ChannelSummaries[0].Holdings)
	require.Equal(t, Money(8500), *b.ChannelSummaries[1].CashValue)
	require.Equal(t, 1, calls)
	v := sampleValuation(t, s, "a", h)
	require.Equal(t, Money(18000), v.Cash)
	require.Equal(t, Money(1000), v.CurrentHoldings.Snapshot.Cash)
	require.Len(t, v.CashFX, 1)
	require.Equal(t, 2, calls)
}
