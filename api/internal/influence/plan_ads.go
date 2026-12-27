package influence

import (
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// PlanAdsBlogger is a blogger's line under a country of «Реклама за
// країнами» (the pult's planAdsBand, 15.12.2026): their page, followers, the
// work format of their ads, the average reach and what they are paid in the
// period.
type PlanAdsBlogger struct {
	BloggerID string  `json:"bloggerId"`
	Handle    string  `json:"handle"`
	Name      string  `json:"name,omitempty"`
	Followers int64   `json:"followers,omitempty"`
	Deal      string  `json:"deal,omitempty"`
	AvgViews  float64 `json:"avgViews,omitempty"`
	Ads       int     `json:"ads"`
	Pay       money   `json:"pay"`
	// AdID is the ad a click on the line opens: the blogger's first.
	AdID string `json:"adId"`
}

// PlanAdsCountry is one country of the plan with its bloggers.
type PlanAdsCountry struct {
	Country  string           `json:"country"`
	Bloggers []PlanAdsBlogger `json:"bloggers"`
	Ads      int              `json:"ads"`
	Pay      money            `json:"pay"`
}

// planAdsByCountry groups the period's live adverts under the plan's
// countries, a blogger per line sorted by handle. ads are in the reporting
// currency (adsInBase); pay is the fee — the paid sum once 1C says so — plus
// the barter, without the parcel, as the pult's adCost.
func planAdsByCountry(countries []string, ads []Ad, bloggers map[string]Blogger) []PlanAdsCountry {
	out := make([]PlanAdsCountry, 0, len(countries))
	for _, c := range countries {
		lines := map[string]*PlanAdsBlogger{}
		pc := PlanAdsCountry{Country: c, Bloggers: []PlanAdsBlogger{}}
		for _, a := range ads {
			if !a.Counted() || NormCountry(a.Country) != c {
				continue
			}
			l := lines[a.BloggerID]
			if l == nil {
				b := bloggers[a.BloggerID]
				l = &PlanAdsBlogger{BloggerID: a.BloggerID, Handle: b.Handle, Name: b.Name, Followers: b.Followers, AdID: a.ID}
				if l.Handle == "" {
					l.Handle = a.BloggerID
				}
				if b.AvgViews > 0 {
					l.AvgViews = b.AvgViews
				} else if v := b.ClaudeAvg(); v > 0 {
					l.AvgViews = math.Round(v)
				}
				lines[a.BloggerID] = l
			}
			if l.Deal == "" {
				l.Deal = a.Deal
			}
			p := money(a.adCost())
			l.Ads++
			l.Pay += p
			pc.Ads++
			pc.Pay += p
		}
		for _, l := range lines {
			pc.Bloggers = append(pc.Bloggers, *l)
		}
		sort.Slice(pc.Bloggers, func(i, j int) bool { return pc.Bloggers[i].Handle < pc.Bloggers[j].Handle })
		out = append(out, pc)
	}
	return out
}

// AdPlanCountries handles GET /influence/ads/by-country?month=: «Реклама за
// країнами» under the plan table — the plan's countries, each with the
// bloggers of the period. A quarter or a year adds its months up.
func (h *Handler) AdPlanCountries(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	months, ok := PeriodMonths(month)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM, a quarter YYYY-Qn or a year, YYYY", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	plan, err := h.periodPlan(r.Context(), month, s)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	ads, err := h.repo.ListAds(r.Context(), AdQuery{Months: months, Limit: 100000})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	bs, err := h.repo.ListBloggers(r.Context(), BloggerQuery{IncludeArchived: true, Limit: 100000})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	bloggers := make(map[string]Blogger, len(bs))
	for _, b := range bs {
		bloggers[b.ID] = b
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"month":     month,
		"currency":  s.Base,
		"order":     plan.Order,
		"countries": planAdsByCountry(goalCountries(plan), s.adsInBase(ads), bloggers),
	})
}

// quickAdReq is «+ Додати блогера» under a country: a handle, and whether to
// make the card when the base has none.
type quickAdReq struct {
	Handle  string `json:"handle"`
	Country string `json:"country"`
	Month   string `json:"month"`
	Create  bool   `json:"create"`
}

// countryCurrency is the pult's CUR_BY_COUNTRY: the currency a country's
// bloggers quote in, EUR for the rest.
var countryCurrency = map[string]string{
	"UA": "UAH", "PL": "PLN", "CZ": "CZK", "RO": "RON", "HU": "HUF", "KZ": "KZT",
	"MD": "MDL", "GE": "GEL", "GB": "GBP", "US": "USD", "CA": "USD",
}

func currencyOf(country string) string {
	if c, ok := countryCurrency[country]; ok {
		return c
	}
	return "EUR"
}

// quickAd is the pult's addPlanLine for one ad: the window is the whole
// month, the price the blogger's latest ad's (in the reporting currency) or
// the card's reels price in its own, the views expected as the
// recommendations count them, the deal the latest one. A card without a
// country takes the one it was added under.
func quickAd(b Blogger, country, month string, ads []Ad, base string) adReq {
	from := month + "-01"
	end := monthEnd(month)
	kind := KindAd
	req := adReq{BloggerID: b.ID, Month: month, PlanFrom: &from, PlannedDate: end, Kind: &kind, Count: 1, Deal: lastDeal(ads)}
	if b.Country == "" {
		req.Country = &country
	}
	if last, ok := LastAdPrice(ads); ok {
		p, cur := math.Round(last.Value), base
		req.Price, req.Currency = &p, &cur
	} else if b.PriceReels > 0 {
		p, cur := b.PriceReels, b.Currency
		if cur == "" {
			cur = base
		}
		req.Price, req.Currency = &p, &cur
	}
	if v, _, _ := expectedViews(b, ads); v > 0 {
		req.ExpectedViews = v
	}
	return req
}

// monthEnd is the last day of a YYYY-MM month.
func monthEnd(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 1, -1).Format(time.DateOnly)
}

var ukMonths = [...]string{"Січень", "Лютий", "Березень", "Квітень", "Травень", "Червень",
	"Липень", "Серпень", "Вересень", "Жовтень", "Листопад", "Грудень"}

// ukMonthLabel is the pult's monthLabel: «Січень 2027».
func ukMonthLabel(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return month
	}
	return ukMonths[t.Month()-1] + " " + t.Format("2006")
}

// AdQuick handles POST /influence/ads/quick: «+ Додати блогера» under a
// country. A blogger in the base gets an ad at once; one who isn't answers
// 404 unknown_blogger until the request says create, and then gets a card —
// the country's, «перемовини», the country's currency — and the ad.
func (h *Handler) AdQuick(w http.ResponseWriter, r *http.Request) {
	var req quickAdReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	handle, country, month := NormHandle(req.Handle), NormCountry(req.Country), strings.TrimSpace(req.Month)
	switch {
	case !ValidHandle(handle):
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_handle", "a handle is letters, digits, dots and underscores", nil)
		return
	case !ValidMonth(month):
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return
	case !ValidCountry(country):
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country", "country must be ISO-2", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	b, created, ok := h.quickBlogger(w, r, handle, country, month, req.Create)
	if !ok {
		return
	}
	var ads []Ad
	if !created {
		list, err := h.repo.ListAds(r.Context(), AdQuery{BloggerID: b.ID, Limit: 100000})
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
			return
		}
		ads = s.adsInBase(list)
	}
	ad, ok := h.createAds(w, r, b, quickAd(b, country, month, ads, s.Base))
	if !ok {
		return
	}
	b.ShipEnc = ""
	httpx.JSON(w, http.StatusCreated, map[string]any{"ad": ad, "blogger": b, "created": created})
}

// quickBlogger finds the live card with the handle, or makes one when asked.
// Under mergeMu, so two presses never make two cards.
func (h *Handler) quickBlogger(w http.ResponseWriter, r *http.Request, handle, country, month string, create bool) (Blogger, bool, bool) {
	h.mergeMu.Lock()
	defer h.mergeMu.Unlock()
	b, err := h.repo.LiveBloggerByHandle(r.Context(), handle, "")
	switch {
	case err == nil:
		return b, false, true
	case !errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return Blogger{}, false, false
	case !create:
		httpx.Error(w, http.StatusNotFound, "unknown_blogger", "no blogger with that handle", map[string]any{"handle": handle})
		return Blogger{}, false, false
	}
	b = Blogger{
		ID: "BL" + uuid.NewString(), Handle: handle, Country: country, Status: BloggerStatusTalks,
		Currency: currencyOf(country), Source: []string{"План / факт · " + ukMonthLabel(month)},
		CreatedAt: time.Now().UTC(),
	}
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		b.CreatedBy = c.Email
	}
	if err := h.repo.SaveBlogger(r.Context(), b); err != nil {
		h.saveError(w, err)
		return Blogger{}, false, false
	}
	return b, true, true
}
