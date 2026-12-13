package ledger

import "strings"

// An explicit catalogue rather than granting fund identity to all 1xx/5xx codes.
// Broker display names are search aliases only; trades and quotes use market/code.
var listedFunds = [...]struct {
	InstrumentSearchItem
	aliases []string
}{
	{InstrumentSearchItem{"沪深300ETF华泰柏瑞", "SH", "510300", CNY}, []string{"300ETF", "沪深300ETF"}},
	{InstrumentSearchItem{"中证500ETF南方", "SH", "510500", CNY}, []string{"500ETF", "中证500ETF"}},
	{InstrumentSearchItem{"酒ETF鹏华", "SH", "512690", CNY}, nil},
	{InstrumentSearchItem{"中概互联网ETF易方达", "SH", "513050", CNY}, []string{"中概互联", "中概互联网ETF"}},
	{InstrumentSearchItem{"标普500ETF南方", "SH", "513650", CNY}, []string{"标普ETF", "标普500ETF"}},
	{InstrumentSearchItem{"中证红利ETF招商", "SH", "515080", CNY}, []string{"中证红利", "中证红利ETF"}},
	{InstrumentSearchItem{"国投白银LOF", "SZ", "161226", CNY}, nil},
	{InstrumentSearchItem{"电网设备ETF华夏", "SZ", "159326", CNY}, []string{"电网设备", "电网设备ETF", "华夏中证电网设备主题交易型开放式指数证券投资基金"}},
}

func listedFundName(market, code string) string {
	for _, f := range listedFunds {
		if f.Market == market && f.Code == code {
			return f.Name
		}
	}
	return ""
}

func findListedFund(query, market string) (InstrumentSearchItem, bool) {
	for _, f := range listedFunds {
		if market != "" && f.Market != market {
			continue
		}
		if query == f.Code || strings.EqualFold(query, f.Market+f.Code) || strings.EqualFold(query, f.Name) {
			return f.InstrumentSearchItem, true
		}
		for _, alias := range f.aliases {
			if strings.EqualFold(query, alias) {
				return f.InstrumentSearchItem, true
			}
		}
	}
	return InstrumentSearchItem{}, false
}

func isSubscriptionFund(market, code string) bool { return market == "SZ" && code == "161226" }

// A broker may display NAV to three decimals. Preserve its actual debit to the
// cent; only allow the rounding interval, not an arbitrary override of cost.
func validSubscription(q Quantity, nav Price, fee, debit Money) bool {
	if q <= 0 || nav <= 0 || fee < 0 || debit <= fee {
		return false
	}
	gross, err := TradeAmount(q, nav)
	if err != nil {
		return false
	}
	const halfTick = Price(500) // 0.0005 units per share, in millionths
	tolerance, err := TradeAmount(q, halfTick)
	if err != nil {
		return false
	}
	diff := debit - fee - gross
	return diff >= -tolerance-1 && diff <= tolerance+1
}
