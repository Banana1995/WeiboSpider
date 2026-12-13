package ledger

import (
	"context"
	"encoding/json"
)

type bShareDistribution struct {
	Ex      string `json:"cqr"`
	Record  string `json:"djr"`
	PerTen  string `json:"fh_sh"`
	Content string `json:"FHcontent"`
}

type bShareDistributions struct {
	first, last string
	byEx        map[string]bShareDistribution
}

// Eastmoney publishes the implementation dates, but its plan is in CNY.
// Tencent attaches the amount in the security's trading currency to the
// unadjusted ex-day bar. Require the nested quote to identify that currency.
func (p *PublicDividends) bShareDistributions(ctx context.Context, i Instrument, symbol string) (*bShareDistributions, error) {
	var response struct {
		Code *int `json:"code"`
		Data map[string]struct {
			Day    [][]json.RawMessage `json:"day"`
			Quotes map[string][]string `json:"qt"`
		} `json:"data"`
	}
	if err := p.get(ctx, "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param="+symbol+",day,,,640,", &response); err != nil {
		return nil, err
	}
	series := response.Data[symbol]
	quote := series.Quotes[symbol]
	if response.Code == nil || *response.Code != 0 || len(series.Day) == 0 || len(quote) <= 82 || quote[2] != i.Code || Currency(quote[82]) != i.Currency {
		return nil, ErrOperation
	}
	history := &bShareDistributions{byEx: map[string]bShareDistribution{}}
	for _, bar := range series.Day {
		var day string
		if len(bar) < 6 || json.Unmarshal(bar[0], &day) != nil || !validDate(day) || day <= history.last {
			return nil, ErrOperation
		}
		if history.first == "" {
			history.first = day
		}
		history.last = day
		for _, extra := range bar[6:] {
			var row bShareDistribution
			if json.Unmarshal(extra, &row) != nil || row.PerTen == "" {
				continue
			}
			if row.Ex != day || history.byEx[day].PerTen != "" {
				return nil, ErrConflict
			}
			history.byEx[day] = row
		}
	}
	return history, nil
}

func (h *bShareDistributions) apply(e *DividendEvent, cnyPerTen string) error {
	row, ok := h.byEx[e.ExDate]
	if !ok || row.Record != e.RecordDate {
		return ErrOperation
	}
	price, ok := dividendPrice(row.Content, false, e.Currency)
	amount, err := ParsePrice(row.PerTen)
	// A duplicated RMB plan, mixed stock/cash action or ambiguous unit is not
	// evidence of the actual foreign payout. Never substitute a spot FX rate.
	base, errBase := ParsePrice(cnyPerTen)
	if !ok || err != nil || errBase != nil || base <= 0 || amount == base || amount != price*10 {
		return ErrOperation
	}
	e.PerShare, e.Source, e.Content = price, "Tencent", "每10股派"+row.PerTen+" "+string(e.Currency)
	if !e.valid() {
		return ErrOperation
	}
	return nil
}
