package influence

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The directories the team keeps itself: bloggers, countries and the monthly
// plans. Everyone who may open the section may also write here — access is
// the admin's rule, and inside the section the marketing team works as one
// (answers I5 and I7). The server still decides what a valid card is.

// bloggerReq is the editable part of a card. Delivery details are not in it:
// they are personal data and have their own route, so an ordinary save can
// never carry them past the seal by accident.
type bloggerReq struct {
	Handle        string   `json:"handle"`
	Name          string   `json:"name"`
	Status        string   `json:"status"`
	Type          string   `json:"type"`
	Country       string   `json:"country"`
	City          string   `json:"city"`
	Niche         string   `json:"niche"`
	Contact       string   `json:"contact"`
	Followers     int64    `json:"followers"`
	AvgViews      float64  `json:"avgViews"`
	TikTokViews   float64  `json:"tiktokViews"`
	ER            float64  `json:"er"`
	Currency      string   `json:"currency"`
	PriceReels    float64  `json:"priceReels"`
	PriceCollab   float64  `json:"priceCollab"`
	PricePost     float64  `json:"pricePost"`
	PriceStories  float64  `json:"priceStories"`
	PriceNote     string   `json:"priceNote"`
	Quality       string   `json:"quality"`
	Rating        int      `json:"rating"`
	ContentManual float64  `json:"contentManual"`
	LongTerm      bool     `json:"longTerm"`
	Notes         string   `json:"notes"`
	PromoCode     string   `json:"promoCode"`
	Source        []string `json:"source"`
}

// apply writes the request onto a card and reports the first thing wrong with
// it. Codes are the API's contract; see docs/API.md.
func (req bloggerReq) apply(b *Blogger) (code, reason string) {
	handle := NormHandle(req.Handle)
	if handle == "" {
		return "handle_required", "Instagram handle is required"
	}
	if !ValidHandle(handle) {
		return "invalid_handle", "a handle is up to 30 characters of a-z, 0-9, dot and underscore"
	}
	status := strings.TrimSpace(req.Status)
	if !KnownStatusCode(status) {
		return "invalid_status", "status must be one of active, talks, stop"
	}
	btype := strings.TrimSpace(req.Type)
	if !KnownType(btype) {
		return "invalid_type", "type must be one of blogger, teacher, master, studio"
	}
	country := NormCountry(req.Country)
	if country != "" && !ValidCountry(country) {
		return "invalid_country", "country must be an ISO-2 code"
	}
	quality := strings.TrimSpace(req.Quality)
	if !KnownQuality(quality) {
		return "invalid_quality", "experience must be one of top, avg, bad, none"
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency != "" && !KnownCurrency(currency) {
		return "invalid_currency", "currency is not one of the ones the module works with"
	}
	if req.Rating < 0 || req.Rating > 5 {
		return "invalid_rating", "rating is 0 to 5"
	}
	promo := NormPromo(req.PromoCode)
	if promo != "" && !ValidPromo(promo) {
		return "invalid_promo", "a promo code is 2 to 32 characters of A-Z, 0-9, dash and underscore"
	}

	// The handle this card used to answer to is kept: an ad or a message
	// still naming the old one has to find its way here.
	if b.Handle != "" && b.Handle != handle {
		b.OldHandles = appendUnique(b.OldHandles, b.Handle)
	}
	b.Handle, b.Name = handle, strings.TrimSpace(req.Name)
	b.Status, b.Type, b.Country = status, btype, country
	b.City, b.Niche, b.Contact = strings.TrimSpace(req.City), strings.TrimSpace(req.Niche), strings.TrimSpace(req.Contact)
	if req.Followers != b.Followers {
		b.FollowersPrev = b.Followers
		now := time.Now().UTC()
		b.FollowersAt, b.FollowersSrc = &now, "manual"
	}
	b.Followers, b.AvgViews, b.TikTokViews, b.ER = req.Followers, req.AvgViews, req.TikTokViews, req.ER
	b.Currency, b.PriceReels = currency, req.PriceReels
	b.PriceCollab, b.PricePost, b.PriceStories = req.PriceCollab, req.PricePost, req.PriceStories
	b.PriceNote, b.Quality, b.Rating = strings.TrimSpace(req.PriceNote), quality, req.Rating
	b.ContentManual, b.LongTerm, b.Notes = req.ContentManual, req.LongTerm, strings.TrimSpace(req.Notes)
	b.PromoCode = promo
	if len(req.Source) > 0 {
		b.Source = req.Source
	}
	return "", ""
}

// Bloggers handles GET /influence/bloggers.
func (h *Handler) Bloggers(w http.ResponseWriter, r *http.Request) {
	q := BloggerQuery{
		Text:            strings.TrimSpace(r.URL.Query().Get("q")),
		Country:         NormCountry(r.URL.Query().Get("country")),
		Status:          strings.TrimSpace(r.URL.Query().Get("status")),
		Type:            strings.TrimSpace(r.URL.Query().Get("type")),
		IncludeArchived: flag(r, "archived"),
		Limit:           limitParam(r, 200),
	}
	rows, err := h.repo.ListBloggers(r.Context(), q)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bloggers": rows})
}

// Blogger handles GET /influence/bloggers/{id}.
func (h *Handler) Blogger(w http.ResponseWriter, r *http.Request) {
	b, err := h.repo.GetBlogger(r.Context(), httpx.PathParam(r, "id"))
	if h.failed(w, err, "read failed") {
		return
	}
	b.ShipEnc = ""
	ads, err := h.repo.ListAds(r.Context(), AdQuery{BloggerID: b.ID, Limit: periodAdsLimit})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	card := bloggerCard{Criteria: Criteria(b)}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	price, ok := LastAdPrice(s.adsInBase(ads))
	price.Currency = s.Base
	if ok {
		card.Price = &price
	}
	card.Missing = MissingFields(b, ok)
	httpx.JSON(w, http.StatusOK, struct {
		Blogger
		Card bloggerCard `json:"card"`
	}{b, card})
}

// bloggerCard is what the blogger's card shows beside the stored fields, all
// computed on the read: the selection check, the price from the latest ad
// and what the card still lacks before a new ad may be planned.
type bloggerCard struct {
	Criteria []Criterion `json:"criteria"`
	Price    *AdPrice    `json:"price,omitempty"`
	Missing  []string    `json:"missing"`
}

// CreateBlogger handles POST /influence/bloggers.
func (h *Handler) CreateBlogger(w http.ResponseWriter, r *http.Request) {
	var req bloggerReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	c, _ := httpx.FromContext(r.Context())
	b := Blogger{ID: "BL" + uuid.NewString(), CreatedAt: time.Now().UTC()}
	if c != nil {
		b.CreatedBy = c.Email
	}
	if code, reason := req.apply(&b); code != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, code, reason, nil)
		return
	}
	if err := h.repo.SaveBlogger(r.Context(), b); err != nil {
		h.saveError(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, b)
}

// UpdateBlogger handles PUT /influence/bloggers/{id}.
func (h *Handler) UpdateBlogger(w http.ResponseWriter, r *http.Request) {
	var req bloggerReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	h.mergeMu.Lock()
	defer h.mergeMu.Unlock()
	b, err := h.repo.GetBlogger(r.Context(), httpx.PathParam(r, "id"))
	if h.failed(w, err, "read failed") {
		return
	}
	stored := b
	if code, reason := req.apply(&b); code != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, code, reason, nil)
		return
	}
	if b.Handle != stored.Handle {
		dst, err := h.repo.LiveBloggerByHandle(r.Context(), b.Handle, b.ID)
		switch {
		case errors.Is(err, ErrNotFound):
		case err != nil:
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		case !flag(r, "merge"):
			// The pult asks before it merges: say whose handle it is and what
			// would move, and let the person confirm with ?merge=1.
			ads, reqs, err := h.repo.CountBloggerRefs(r.Context(), b.ID)
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "count failed", nil)
				return
			}
			httpx.Error(w, http.StatusConflict, "handle_taken", "another blogger already has that handle",
				map[string]any{"bloggerId": dst.ID, "handle": dst.Handle, "ads": ads, "requests": reqs})
			return
		default:
			h.mergeInto(w, r, stored, b, dst)
			return
		}
	}
	h.stamp(r, &b)
	if err := h.repo.SaveBlogger(r.Context(), b); err != nil {
		h.saveError(w, err)
		return
	}
	b.ShipEnc = ""
	httpx.JSON(w, http.StatusOK, b)
}

// ArchiveBlogger handles DELETE /influence/bloggers/{id}: the card is hidden,
// never removed — shipments and sales still point at it.
func (h *Handler) ArchiveBlogger(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	by := ""
	if c != nil {
		by = c.Email
	}
	err := h.repo.ArchiveBlogger(r.Context(), httpx.PathParam(r, "id"), time.Now().UTC(), by)
	if h.failed(w, err, "archive failed") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// shippingReq is the delivery block as it arrives and leaves.
type shippingReq struct {
	Shipping
}

// Shipping handles GET /influence/bloggers/{id}/shipping: the delivery
// details, unsealed. They have a route of their own so that reading them is
// one deliberate act and shows up in the access log, as with a card number.
func (h *Handler) Shipping(w http.ResponseWriter, r *http.Request) {
	b, err := h.repo.GetBlogger(r.Context(), httpx.PathParam(r, "id"))
	if h.failed(w, err, "read failed") {
		return
	}
	out := Shipping{}
	if b.ShipEnc != "" {
		if h.cipher == nil {
			httpx.Error(w, http.StatusServiceUnavailable, "no_personal_key",
				"delivery details are stored but this server has no key to read them", nil)
			return
		}
		plain, err := h.cipher.Open(b.ShipEnc, b.ID)
		if err != nil {
			httpx.Error(w, http.StatusConflict, "unreadable",
				"delivery details cannot be decrypted with the configured key", nil)
			return
		}
		if err := decodeShipping(plain, &out); err != nil {
			httpx.Error(w, http.StatusConflict, "unreadable", "delivery details are stored in an unknown shape", nil)
			return
		}
	}
	c, _ := httpx.FromContext(r.Context())
	if c != nil && b.ShipEnc != "" {
		slog.Info("influence.shipping_read", "blogger", b.ID, "by", c.Email)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"shipping": out, "shipAt": b.ShipAt})
}

// SetShipping handles PUT /influence/bloggers/{id}/shipping.
func (h *Handler) SetShipping(w http.ResponseWriter, r *http.Request) {
	var req shippingReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	b, err := h.repo.GetBlogger(r.Context(), httpx.PathParam(r, "id"))
	if h.failed(w, err, "read failed") {
		return
	}
	switch {
	case req.Shipping.Empty():
		b.ShipEnc = ""
	case h.cipher == nil:
		// Refuse rather than store an address in the clear: the operator
		// fixes the key and saves again, and nothing has leaked meanwhile.
		httpx.Error(w, http.StatusServiceUnavailable, "no_personal_key",
			"this server has no key to seal delivery details — set influence.personal_key", nil)
		return
	default:
		plain, err := encodeShipping(req.Shipping)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "encode_failed", "could not store the details", nil)
			return
		}
		sealed, err := h.cipher.Seal(plain, b.ID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "seal_failed", "could not store the details", nil)
			return
		}
		b.ShipEnc = sealed
	}
	now := time.Now().UTC()
	b.ShipAt = &now
	h.stamp(r, &b)
	if err := h.repo.SaveBlogger(r.Context(), b); err != nil {
		h.saveError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"shipping": req.Shipping, "shipAt": b.ShipAt})
}

// ---------- countries ----------

type countryReq struct {
	StartAt            string `json:"startAt"`
	PartnersNotifiedAt string `json:"partnersNotifiedAt"`
	PartnerURL         string `json:"partnerUrl"`
	Notes              string `json:"notes"`
	Focus              bool   `json:"focus"`
}

// Countries handles GET /influence/countries, with how many bloggers each
// market holds.
func (h *Handler) Countries(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.ListCountries(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	counts, err := h.repo.CountBloggersByCountry(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "count failed", nil)
		return
	}
	type row struct {
		Country
		Bloggers int `json:"bloggers"`
	}
	out := make([]row, 0, len(rows))
	for _, c := range rows {
		out = append(out, row{Country: c, Bloggers: counts[c.Code]})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"countries": out})
}

// SaveCountry handles PUT /influence/countries/{code}.
func (h *Handler) SaveCountry(w http.ResponseWriter, r *http.Request) {
	code := NormCountry(httpx.PathParam(r, "code"))
	if !ValidCountry(code) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country", "country must be an ISO-2 code", nil)
		return
	}
	var req countryReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	start, ok := optionalDate(req.StartAt)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_date", "startAt must be YYYY-MM-DD", nil)
		return
	}
	notified, ok := optionalDate(req.PartnersNotifiedAt)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_date", "partnersNotifiedAt must be YYYY-MM-DD", nil)
		return
	}

	c, err := h.repo.GetCountry(r.Context(), code)
	if errors.Is(err, ErrNotFound) {
		c = Country{Code: code, CreatedAt: time.Now().UTC()}
		if claims, _ := httpx.FromContext(r.Context()); claims != nil {
			c.CreatedBy = claims.Email
		}
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	c.StartAt, c.PartnersNotifiedAt = start, notified
	c.PartnerURL, c.Notes, c.Focus = strings.TrimSpace(req.PartnerURL), strings.TrimSpace(req.Notes), req.Focus
	now := time.Now().UTC()
	c.UpdatedAt = &now
	if claims, _ := httpx.FromContext(r.Context()); claims != nil {
		c.UpdatedBy = claims.Email
	}
	if err := h.repo.SaveCountry(r.Context(), c); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, c)
}

// ---------- plans ----------

type planReq struct {
	Currency string             `json:"currency"`
	Rows     map[string]PlanRow `json:"rows"`
	Goals    string             `json:"goals"`
}

// Plans handles GET /influence/plans.
func (h *Handler) Plans(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.ListPlans(r.Context(), limitParam(r, 24))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"plans": rows})
}

// Plan handles GET /influence/plans/{month}.
func (h *Handler) Plan(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(httpx.PathParam(r, "month"))
	if !ValidMonth(month) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return
	}
	p, err := h.repo.GetPlan(r.Context(), month)
	if errors.Is(err, ErrNotFound) {
		// An unplanned month is an empty plan, not a 404: the screen opens on
		// it and the manager starts typing.
		httpx.JSON(w, http.StatusOK, Plan{Month: month, Rows: map[string]PlanRow{}})
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

// SavePlan handles PUT /influence/plans/{month}.
func (h *Handler) SavePlan(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(httpx.PathParam(r, "month"))
	if !ValidMonth(month) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return
	}
	var req planReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency != "" && !KnownCurrency(currency) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_currency", "currency is not one of the ones the module works with", nil)
		return
	}
	rows := map[string]PlanRow{}
	for code, row := range req.Rows {
		code = NormCountry(code)
		if !ValidCountry(code) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_country",
				"a plan row is keyed by an ISO-2 country code", map[string]string{"row": code})
			return
		}
		rows[code] = row
	}

	p, err := h.repo.GetPlan(r.Context(), month)
	if errors.Is(err, ErrNotFound) {
		created := time.Now().UTC()
		p = Plan{Month: month, CreatedAt: &created}
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	p.Currency, p.Rows, p.Goals = currency, rows, strings.TrimSpace(req.Goals)
	now := time.Now().UTC()
	p.UpdatedAt = &now
	if claims, _ := httpx.FromContext(r.Context()); claims != nil {
		p.UpdatedBy = claims.Email
	}
	if err := h.repo.SavePlan(r.Context(), p); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

// ---------- plumbing ----------

func (h *Handler) stamp(r *http.Request, b *Blogger) {
	now := time.Now().UTC()
	b.UpdatedAt = &now
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		b.UpdatedBy = c.Email
	}
}

// failed maps a repo error onto a response; it reports whether it answered.
func (h *Handler) failed(w http.ResponseWriter, err error, what string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "no such blogger", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", what, nil)
	}
	return true
}

func (h *Handler) saveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrHandleTaken):
		httpx.Error(w, http.StatusConflict, "handle_taken", "another blogger already has that handle", nil)
	case errors.Is(err, ErrPromoTaken):
		httpx.Error(w, http.StatusConflict, "promo_taken", "another blogger already has that promo code", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
	}
}

// optionalDate parses a YYYY-MM-DD day; an empty string clears the field.
func optionalDate(s string) (*time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, false
	}
	t = t.UTC()
	return &t, true
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
