package influence

import (
	"cmp"
	"errors"
	"net/http"
	"slices"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Where a blogger's price in the country card comes from.
const (
	priceFromAd   = "ad"
	priceFromCard = "manual"
)

// countryBlogger is one row of the country card's blogger table.
type countryBlogger struct {
	ID        string  `json:"id"`
	Handle    string  `json:"handle"`
	Status    string  `json:"status,omitempty"`
	Followers int64   `json:"followers,omitempty"`
	AvgViews  float64 `json:"avgViews,omitempty"`
	// ClaudeAvg is Claude's reading, shown under the manager's.
	ClaudeAvg float64       `json:"claudeAvg,omitempty"`
	Price     *countryPrice `json:"price,omitempty"`
	Barter    bool          `json:"barter,omitempty"`
	// Ads counts the adverts that were not cancelled, in any country.
	Ads int `json:"ads"`
}

// countryPrice is the price of the latest ad, or the one typed on the card.
type countryPrice struct {
	Value    float64 `json:"value"`
	Currency string  `json:"currency"`
	At       string  `json:"at,omitempty"`
	Source   string  `json:"source"`
}

// countryBloggers builds the pult's blogger table: those being worked with
// first, then by handle. The ads are the bloggers' own, in the reporting
// currency.
func countryBloggers(bloggers []Blogger, ads []Ad, base string) []countryBlogger {
	byBlogger := map[string][]Ad{}
	for _, a := range ads {
		byBlogger[a.BloggerID] = append(byBlogger[a.BloggerID], a)
	}
	out := make([]countryBlogger, 0, len(bloggers))
	for _, b := range bloggers {
		own := byBlogger[b.ID]
		row := countryBlogger{ID: b.ID, Handle: b.Handle, Status: b.Status, Followers: b.Followers, AvgViews: b.AvgViews, ClaudeAvg: b.ClaudeAvg()}
		for _, a := range own {
			if a.Counted() {
				row.Ads++
			}
		}
		deal := lastDeal(own)
		if p, ok := LastAdPrice(own); ok {
			row.Price = &countryPrice{Value: p.Value, Currency: base, At: p.At, Source: priceFromAd}
			if i := slices.IndexFunc(own, func(a Ad) bool { return a.ID == p.AdID }); own[i].Deal != "" {
				deal = own[i].Deal
			}
		} else if b.PriceReels > 0 {
			row.Price = &countryPrice{Value: b.PriceReels, Currency: cmp.Or(b.Currency, base), Source: priceFromCard}
		}
		row.Barter = deal == DealBarter
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(x, y countryBlogger) int {
		if (x.Status == BloggerStatusActive) != (y.Status == BloggerStatusActive) {
			if x.Status == BloggerStatusActive {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.Handle, y.Handle)
	})
	return out
}

// CountryCard handles GET /influence/countries/{code}/card.
func (h *Handler) CountryCard(w http.ResponseWriter, r *http.Request) {
	code := NormCountry(httpx.PathParam(r, "code"))
	if !ValidCountry(code) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country", "country must be an ISO-2 code", nil)
		return
	}
	c, err := h.repo.GetCountry(r.Context(), code)
	if err != nil && !errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	c.Code = code
	bloggers, err := h.repo.ListBloggers(r.Context(), BloggerQuery{Country: code, Limit: periodAdsLimit})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	here, err := h.repo.ListAds(r.Context(), AdQuery{Country: code, Limit: periodAdsLimit})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	worked := map[string]struct{}{}
	for _, a := range here {
		worked[a.BloggerID] = struct{}{}
	}
	ads := []Ad{}
	if len(bloggers) > 0 {
		ids := make([]string, len(bloggers))
		for i, b := range bloggers {
			ids[i] = b.ID
		}
		if ads, err = h.repo.ListAds(r.Context(), AdQuery{BloggerIDs: ids, Limit: periodAdsLimit}); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"country":  c,
		"worked":   len(worked),
		"bloggers": countryBloggers(bloggers, s.adsInBase(ads), s.Base),
	})
}
