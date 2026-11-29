package ledger

import (
	"context"
	"net/http"

	"github.com/Banana1995/WeiboSpider/backend/internal/httpapi"
)

// Real-time and historical quotes come from the same provider used for
// valuation. Every record is restated at its own date's rate, so the switch
// needs one quote per distinct record date.
func (h Handler) currencyRates(ctx context.Context, id string, from, to Currency) (map[string]Rate, error) {
	if h.FX == nil {
		return nil, ErrFXUnavailable
	}
	dates, err := h.Store.RecordDates(ctx, id)
	if err != nil {
		return nil, err
	}
	rates := map[string]Rate{}
	for _, d := range dates {
		q, err := h.FX.Fetch(ctx, FXRequest{Base: from, Quote: to, Mode: "historical", Date: d})
		if err != nil {
			return nil, err
		}
		if q.Rate <= 0 || q.Date > d {
			return nil, ErrFXUnavailable
		}
		rates[d] = q.Rate
	}
	return rates, nil
}

func (h Handler) switchCurrency(w http.ResponseWriter, r *http.Request, key, id string, target Currency, expected, reason string) {
	info, _, err := h.Store.Account(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rates, err := h.currencyRates(r.Context(), id, info.Currency, target)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	result, err := h.Store.ChangeCurrency(r.Context(), key, id, target, expected, reason, rates)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpapi.Write(w, 200, result)
}
