package influence

import (
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Shipments handles GET /influence/shipments: «Відправки» for a month, a
// quarter or a year, optionally one country's.
func (h *Handler) Shipments(w http.ResponseWriter, r *http.Request) {
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	months, ok := ShipPeriodMonths(period)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_period", "period must be YYYY-MM, YYYY-Qn or YYYY", nil)
		return
	}
	ctx := r.Context()
	ads, err := h.repo.ListAds(ctx, AdQuery{Months: months, Country: NormCountry(r.URL.Query().Get("country")), Limit: periodAdsLimit})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	var ids []string
	for _, a := range ads {
		if a.ShipmentID != "" {
			ids = append(ids, a.ShipmentID)
		}
	}
	reqs, err := h.repo.RequestsByID(ctx, ids)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	var refs []string
	for _, q := range reqs {
		for _, it := range q.Items {
			refs = append(refs, it.ProductRef)
		}
	}
	products, err := h.repo.ProductsByRef(ctx, refs)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	list, err := h.repo.ListBloggers(ctx, BloggerQuery{Limit: 100000})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	bloggers := make(map[string]Blogger, len(list))
	for _, b := range list {
		bloggers[b.ID] = b
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	s.Base = "UAH" // Shipment documents and their table use UAH.
	rows, tot := Shipments(s.adsInBase(ads), reqs, products, bloggers)
	httpx.JSON(w, http.StatusOK, map[string]any{"period": period, "rows": rows, "total": tot})
}
