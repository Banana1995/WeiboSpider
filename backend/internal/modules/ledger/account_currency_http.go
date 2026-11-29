package ledger

import (
	"net/http"

	"github.com/Banana1995/WeiboSpider/backend/internal/httpapi"
)

func (h Handler) switchCurrency(w http.ResponseWriter, r *http.Request, key, id string, target Currency, expected, reason string) {
	result, _, err := h.Store.ChangeCurrency(r.Context(), key, id, target, expected, reason, h.FX)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpapi.Write(w, 200, result)
}
