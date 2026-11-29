package ledger

import "strings"

// An explicit catalogue rather than granting fund identity to all 1xx/5xx codes.
var listedFunds = [...]InstrumentSearchItem{{"酒ETF鹏华", "SH", "512690", CNY}, {"国投白银LOF", "SZ", "161226", CNY}}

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
		if (market == "" || f.Market == market) && (query == f.Code || strings.EqualFold(query, f.Market+f.Code) || strings.EqualFold(query, f.Name)) {
			return f, true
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
