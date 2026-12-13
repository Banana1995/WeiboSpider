package ledger

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDividendChannelsUseHistoricalEntitlementWithoutCashAnchor(t *testing.T) {
	const share = Quantity(1_000_000)
	dividend := StockEntry{ID: "distribution", InstrumentID: "stock", Kind: "dividend", Date: "2025-03-06", Quantity: 3 * share, Amount: 100,
		Event: &DividendEvent{Market: "SH", RecordDate: "2025-03-05", ExDate: "2025-03-06"}}
	st := stockState{entries: []StockEntry{
		{InstrumentID: "stock", Kind: "buy", Date: "2025-03-04", Channel: "A", Quantity: share, Amount: 100},
		{InstrumentID: "stock", Kind: "buy", Date: "2025-03-05", Channel: "B", Quantity: 2 * share, Amount: 200},
		{InstrumentID: "stock", Kind: "sell", Date: "2025-03-06", Channel: "B", Quantity: 2 * share, Amount: 200},
		dividend,
	}}
	const today = "2025-04-01"
	require.ElementsMatch(t, []cashPart{
		{Channel: "A", Quantity: share, Amount: 33},
		{Channel: "B", Quantity: 2 * share, Amount: 67},
	}, st.dividendChannels(today)[dividend.ID])
	st.entries[3].Quantity = share
	require.Empty(t, st.dividendChannels(today))
	st.entries[3] = dividend
	st.entries[3].Override = true
	require.Empty(t, st.dividendChannels(today))
}
