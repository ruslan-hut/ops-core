package influence

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ROMI over a period the manager picks by hand (Z10).
//
// Who sees what (F3): the return itself is for everyone who may open the
// section; the gross profit and the cost of sales behind it are for a head
// of department and above. The split is honest about what it is — ROMI and
// the ad cost together do imply the profit — so it is about not putting the
// sales figures on the screen, not a boundary that survives arithmetic.

// romiView is the answer, narrowed to what the caller may see.
type romiView struct {
	BloggerID string    `json:"bloggerId"`
	Promo     string    `json:"promo,omitempty"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	Value     float64   `json:"value,omitempty"`
	Known     bool      `json:"known"`
	AdCost    money     `json:"adCost"`
	Ads       int       `json:"ads"`
	Documents int       `json:"documents"`
	Returns   int       `json:"returns"`
	// Revenue, Cost and Profit are present only for a head of department and
	// above (F3); everyone else sees the return and the counts.
	Revenue *float64 `json:"revenue,omitempty"`
	Cost    *float64 `json:"cost,omitempty"`
	Profit  *float64 `json:"profit,omitempty"`
	// Financials says whether the figures above were included, so the screen
	// can say "not shown to you" rather than "zero".
	Financials bool `json:"financials"`
}

// ROMI handles GET /influence/romi.
func (h *Handler) ROMI(w http.ResponseWriter, r *http.Request) {
	blogger, err := h.repo.GetBlogger(r.Context(), strings.TrimSpace(r.URL.Query().Get("blogger")))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_blogger", "no such blogger", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	if blogger.PromoCode == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "no_promo",
			"the blogger has no promo code, so there are no sales to count", nil)
		return
	}
	from, to, ok := periodOf(r)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_period",
			"from and to are days, YYYY-MM-DD, and from may not be after to", nil)
		return
	}

	res, err := h.repo.BloggerROMI(r.Context(), blogger, from, to)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	out := romiView{
		BloggerID: res.BloggerID, Promo: res.Promo, From: res.From, To: res.To,
		Value: res.Value, Known: res.Known, AdCost: money(res.AdCost), Ads: res.Ads,
		Documents: res.Sales.Documents, Returns: res.Sales.Returns,
	}
	c, _ := httpx.FromContext(r.Context())
	if auth.IsChief(c) || auth.IsSystemAdmin(c) {
		revenue, cost, profit := res.Sales.Revenue, res.Sales.Cost, res.Sales.Profit
		out.Revenue, out.Cost, out.Profit = &revenue, &cost, &profit
		out.Financials = true
	}
	httpx.JSON(w, http.StatusOK, out)
}

// periodOf reads the period: two days, inclusive. The default is the last
// thirty days — a period is always picked by hand (Z10), and this is only
// what the screen opens on.
func periodOf(r *http.Request) (from, to time.Time, ok bool) {
	q := r.URL.Query()
	to = time.Now().UTC()
	from = to.AddDate(0, 0, -30)
	if v := strings.TrimSpace(q.Get("from")); v != "" {
		t, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return from, to, false
		}
		from = t.UTC()
	}
	if v := strings.TrimSpace(q.Get("to")); v != "" {
		t, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return from, to, false
		}
		// Inclusive: a period written as 01–30 means the whole of the 30th.
		to = t.UTC().Add(24*time.Hour - time.Second)
	}
	if from.After(to) {
		return from, to, false
	}
	return from, to, true
}
