package influence

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ---------- storage ----------

// AdQuery narrows an ad list.
type AdQuery struct {
	Month string
	// Months narrows to any of these months; used instead of Month.
	Months    []string
	Country   string
	BloggerID string
	// BloggerIDs narrows to the ads of any of these bloggers.
	BloggerIDs []string
	// PackageIDs narrows to the ads of these packages, any month.
	PackageIDs []string
	// MovedFrom narrows to the ads moved out of these months into others.
	MovedFrom []string
	Limit     int64
}

// ListAds returns ads, newest first by the date that matters.
func (r *Repo) ListAds(ctx context.Context, q AdQuery) ([]Ad, error) {
	filter := bson.M{}
	switch {
	case len(q.MovedFrom) > 0:
		filter["moved_from"] = bson.M{"$in": q.MovedFrom}
		filter["month"] = bson.M{"$nin": q.MovedFrom}
	case q.Month != "":
		filter["month"] = q.Month
	case len(q.Months) > 0:
		filter["month"] = bson.M{"$in": q.Months}
	}
	if len(q.PackageIDs) > 0 {
		filter["package_id"] = bson.M{"$in": q.PackageIDs}
	}
	if q.Country != "" {
		filter["country"] = q.Country
	}
	if q.BloggerID != "" {
		filter["blogger_id"] = q.BloggerID
	} else if len(q.BloggerIDs) > 0 {
		filter["blogger_id"] = bson.M{"$in": q.BloggerIDs}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 500
	}
	cur, err := r.ads.Find(ctx, filter, options.Find().SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Ad{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	SortAds(out)
	return out, nil
}

// GetAd returns one ad.
func (r *Repo) GetAd(ctx context.Context, id string) (Ad, error) {
	var ad Ad
	err := r.ads.FindOne(ctx, bson.M{"_id": id}).Decode(&ad)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Ad{}, ErrNotFound
	}
	return ad, err
}

// SaveAd inserts or replaces an ad.
func (r *Repo) SaveAd(ctx context.Context, ad Ad) error {
	_, err := r.ads.ReplaceOne(ctx, bson.M{"_id": ad.ID}, ad, options.Replace().SetUpsert(true))
	return err
}

// ---------- the screen's shapes ----------

// adView is one ad with everything the formulas say about it. None of it is
// stored: a price per view computed last week against stock and plans that
// have since moved would be a number nobody could reproduce.
type adView struct {
	SplitCount   int    `json:"splitCount,omitempty"`
	CurrencyBase string `json:"base"`
	SnapshotDays []int  `json:"snapDays"`
	MeasuredFact Fact   `json:"measuredFact"`
	AdCost       money  `json:"adCost"`
	FeeBase      money  `json:"feeBase"`
	Ad
	BloggerHandle string `json:"bloggerHandle,omitempty"`
	BloggerName   string `json:"bloggerName,omitempty"`
	// BloggerPromo is the blogger's one permanent code (C9) — the pult kept a
	// code per ad, the module keeps it on the blogger.
	BloggerPromo string  `json:"bloggerPromo,omitempty"`
	Cost         money   `json:"cost"`
	ParcelShare  float64 `json:"parcelShare,omitempty"`
	PlanCPV      float64 `json:"planCpv,omitempty"`
	FactCPV      float64 `json:"factCpv,omitempty"`
	CPM          float64 `json:"cpm,omitempty"`
	ER           float64 `json:"er,omitempty"`
	// ERBroken marks engagement above 50%: the numbers are wrong, and the ad
	// counts for neither the score nor the country's average.
	ERBroken bool `json:"erBroken,omitempty"`
	// ERSnap says the engagement was read off the ER snapshot.
	ERSnap   bool       `json:"erFromSnap,omitempty"`
	EvalDate *time.Time `json:"evalDate,omitempty"`
	// LiveViews is the latest snapshot's views while the fact is still
	// ahead: the card's «зараз … — ще ростуть».
	LiveViews float64  `json:"liveViews,omitempty"`
	Score     Score    `json:"score"`
	Verdict   string   `json:"verdict,omitempty"`
	ROMI      *float64 `json:"romi,omitempty"`

	// For the ad's card: the blogger's average views, the plan window with
	// the month filled in, the page the blogger has to tag, whether the
	// referral block is open and what it owes.
	BloggerAvgViews float64    `json:"bloggerAvgViews,omitempty"`
	PlanFromEff     *time.Time `json:"planFromEff,omitempty"`
	PlanToEff       *time.Time `json:"planToEff,omitempty"`
	ExpectedPage    string     `json:"expectedPage,omitempty"`
	RefShown        bool       `json:"refShown,omitempty"`
	Referral        *Referral  `json:"referral,omitempty"`
	GoalCPV         money      `json:"goalCpv,omitempty"`
	Track           Track      `json:"track"`
	LateDays        int        `json:"lateDays,omitempty"`

	// Package is what the ad's package came to (the pult's pkgInfo), for
	// the tags under the blogger and the price's note.
	Package *PackageInfo `json:"package,omitempty"`
	// PageIssue is the «!» of a wrong brand page, absent once resolved.
	PageIssue *PageIssue `json:"pageIssue,omitempty"`
	// MovedOut marks an ad moved out of the month being read: a grey row
	// there, counted in the month it moved to.
	MovedOut bool `json:"movedOut,omitempty"`
}

// adSummary is the month's plan against its fact, for one country or all.
type adSummary struct {
	Currency string `json:"currency"`
	Month    string `json:"month"`
	Country  string `json:"country,omitempty"`
	// GoalCPV comes from the month's plan; PlannedCPV is what the ads
	// themselves add up to; FactCPV is what was paid.
	GoalCPV    money   `json:"goalCpv,omitempty"`
	PlannedCPV float64 `json:"plannedCpv,omitempty"`
	FactCPV    float64 `json:"factCpv,omitempty"`
	CountryER  float64 `json:"countryEr,omitempty"`

	PlannedBudget money   `json:"plannedBudget"`
	SpentBudget   money   `json:"spentBudget"`
	PlannedViews  float64 `json:"plannedViews"`
	FactViews     float64 `json:"factViews"`
	// OutViews is the 14th-day fact of the ads that are out — the grey hint
	// of an empty «Факт: перегляди».
	OutViews   float64 `json:"outViews"`
	GoalViews  float64 `json:"goalViews,omitempty"`
	GoalBudget money   `json:"goalBudget,omitempty"`

	Ads       int `json:"ads"`
	Published int `json:"published"`
	WithFact  int `json:"withFact"`

	// Table is the «Разом» row of the ads table, over the ads listed.
	Table *AdTotals `json:"table,omitempty"`
}

// periodAdsLimit bounds a month's or a year's ads: it is a guard against a
// runaway read, not a page size.
const periodAdsLimit = 100000

// Ads handles GET /influence/ads.
func (h *Handler) Ads(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	months, ok := PeriodMonths(month)
	if month != "" && !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM, a quarter YYYY-Qn or a year, YYYY", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	country := NormCountry(r.URL.Query().Get("country"))
	// A period is read whole: the summary adds up the ads listed, and a year
	// outgrows any page size (2026 passed 500). The cap stays for a query
	// with no period, and an explicit ?limit still applies.
	limit := limitParam(r, 500)
	if month != "" && strings.TrimSpace(r.URL.Query().Get("limit")) == "" {
		limit = periodAdsLimit
	}
	ads, err := h.repo.ListAds(r.Context(), AdQuery{
		Months: months, Country: country,
		BloggerID: strings.TrimSpace(r.URL.Query().Get("blogger")),
		Limit:     limit,
	})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	views, summary, err := h.gradeAds(r.Context(), ads, month, country, s)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	// The ads moved out of the period come after, marked: the summary above
	// never saw them, so the month they left counts them nowhere.
	if month != "" {
		moved, err := h.repo.ListAds(r.Context(), AdQuery{MovedFrom: months, Country: country, Limit: periodAdsLimit})
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
			return
		}
		views = append(views, h.movedViews(r.Context(), moved)...)
	}
	if err := h.withPackages(r.Context(), views, s); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	// What is not an advert is listed apart: the table and its totals are
	// about adverts, the blogger's card and the parcels show the rest too.
	adverts, other := make([]adView, 0, len(views)), []adView{}
	for _, v := range views {
		if v.IsAd() || v.MovedOut {
			adverts = append(adverts, v)
		} else {
			other = append(other, v)
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"settings": s, "ads": adverts, "other": other, "summary": summary})
}

// movedViews are the grey rows of ads moved out of a period: the ad and
// its blogger, nothing graded — they are graded where they now belong.
func (h *Handler) movedViews(ctx context.Context, moved []Ad) []adView {
	out := make([]adView, 0, len(moved))
	for _, a := range moved {
		if !a.Live() {
			continue
		}
		v := adView{Ad: a, MovedOut: true}
		if b, err := h.repo.GetBlogger(ctx, a.BloggerID); err == nil {
			v.BloggerHandle, v.BloggerName = b.Handle, b.Name
		}
		out = append(out, v)
	}
	return out
}

// withPackages fills in what each listed ad's package came to, read over
// the whole package: its ads may sit in other months.
func (h *Handler) withPackages(ctx context.Context, views []adView, s RulesSettings) error {
	var ids []string
	seen := map[string]bool{}
	for _, v := range views {
		if v.PackageID != "" && !seen[v.PackageID] {
			seen[v.PackageID] = true
			ids = append(ids, v.PackageID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ads, err := h.repo.ListAds(ctx, AdQuery{PackageIDs: ids, Limit: periodAdsLimit})
	if err != nil {
		return err
	}
	infos := make(map[string]*PackageInfo, len(ids))
	for _, id := range ids {
		p := PackageOf(id, ads)
		p.Total = ConvertCurrency(p.Total, p.Currency, s.Base, s)
		p.Currency = s.Base
		infos[id] = &p
	}
	for i := range views {
		v := &views[i]
		v.Package = infos[v.PackageID]
		if v.PackageTotal != nil {
			price := v.Price
			if v.PackageCurrency == "" {
				price = v.Fee
			}
			if price > 0 {
				n := math.Round(*v.PackageTotal / price)
				if n >= 2 && round2(*v.PackageTotal/n) == price {
					v.SplitCount = int(n)
				}
			}
		}
	}
	return nil
}

// adReq is the editable part of an ad.
type adReq struct {
	BloggerID     string  `json:"bloggerId"`
	Month         string  `json:"month"`
	Stage         string  `json:"stage"`
	Deal          string  `json:"deal"`
	PlannedDate   string  `json:"plannedDate"`
	PublishedAt   string  `json:"publishedAt"`
	PostURL       string  `json:"postUrl"`
	Fee           float64 `json:"fee"`
	BarterValue   float64 `json:"barterValue"`
	ShipmentID    string  `json:"shipmentId"`
	GoodsCost     float64 `json:"goodsCost"`
	BoxCost       float64 `json:"boxCost"`
	DeliveryCost  float64 `json:"deliveryCost"`
	BlockSize     int     `json:"blockSize"`
	ExpectedViews float64 `json:"expectedViews"`
	Views         float64 `json:"views"`
	// Likes and Comments are absent when nobody counted them, which is not
	// the same as a post with none.
	Likes        *float64 `json:"likes"`
	Comments     *float64 `json:"comments"`
	ContentScore float64  `json:"contentScore"`
	PromoSales   float64  `json:"promoSales"`
	PromoProfit  float64  `json:"promoProfit"`
	Note         string   `json:"note"`
	// Kind absent leaves the stored one: a save that does not carry it must
	// not turn a press pack into an advert.
	Kind *string `json:"kind"`
	// WaitContent and ShareContent absent leave the stored answer as it is.
	WaitContent  *string `json:"waitContent"`
	ShareContent *string `json:"shareContent"`
	// ERSnap absent leaves the stored snapshot as it is, so a save from a
	// screen that doesn't show it never wipes it; present replaces it, and
	// an empty one clears it.
	ERSnap *erSnapReq `json:"erSnap"`

	// The ad card's fields (T2a046db6). Each one absent leaves the stored
	// value as it is, so the table's saves, which don't carry them, never
	// wipe what the card wrote.
	PlanFrom    *string  `json:"planFrom"`
	Country     *string  `json:"country"`
	BrandPage   *string  `json:"brandPage"`
	Price       *float64 `json:"price"`
	Currency    *string  `json:"currency"`
	Promo       *string  `json:"promo"`
	PromoResult *string  `json:"promoResult"`
	RefOn       *bool    `json:"refOn"`
	RefMin      *float64 `json:"refMin"`
	RefFrom     *string  `json:"refFrom"`
	RefTo       *string  `json:"refTo"`
	RefPaidAt   *string  `json:"refPaidAt"`
	Materials   *string  `json:"materials"`
	TTN         *string  `json:"ttn"`

	// The plan form's package, on create only: how many ads (1–10), «at
	// least one», and the price of them all in UAH. Any of them makes the
	// ads a package (NewPackage).
	Count        int      `json:"count"`
	MinOne       bool     `json:"minOne"`
	PackageTotal *float64 `json:"packageTotal"`
}

// erSnapReq is the ER snapshot as a person types it in.
type erSnapReq struct {
	At       string   `json:"at"`
	Views    float64  `json:"views"`
	Likes    *float64 `json:"likes"`
	Comments *float64 `json:"comments"`
}

// CreateAd handles POST /influence/ads.
func (h *Handler) CreateAd(w http.ResponseWriter, r *http.Request) {
	var req adReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	blogger, err := h.repo.GetBlogger(r.Context(), strings.TrimSpace(req.BloggerID))
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_blogger", "no such blogger", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	if ad, ok := h.createAds(w, r, blogger, req); ok {
		httpx.JSON(w, http.StatusCreated, ad)
	}
}

// createAds makes the ad of a create request — or the package it asks for —
// for the blogger, and answers the error itself when it can't. The first ad
// is returned.
func (h *Handler) createAds(w http.ResponseWriter, r *http.Request, blogger Blogger, req adReq) (Ad, bool) {
	ad := Ad{
		ID: "AD" + uuid.NewString(), BloggerID: blogger.ID,
		// The country is the blogger's as they are now: an ad is measured
		// against its own country's, and a blogger who moves later must not
		// rewrite what has already happened.
		Country: blogger.Country, Stage: StagePlanned, CreatedAt: time.Now().UTC(),
	}
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		ad.CreatedBy = c.Email
	}
	if code, reason := applyAd(&ad, req); code != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, code, reason, nil)
		return Ad{}, false
	}
	if req.Count < 0 || req.Count > MaxPackage {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_count", "a package is 1 to 10 ads", nil)
		return Ad{}, false
	}
	if req.PackageTotal != nil && *req.PackageTotal < 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_amount", "an amount can't be negative", nil)
		return Ad{}, false
	}
	ads := []Ad{ad}
	if req.Count > 0 || req.MinOne || req.PackageTotal != nil {
		if !ad.IsAd() {
			httpx.Error(w, http.StatusUnprocessableEntity, "not_an_advert", "only adverts make a package", nil)
			return Ad{}, false
		}
		n := req.Count
		if req.MinOne {
			n = 1
		}
		if req.PackageTotal != nil && ad.Currency == "" {
			s, ok := h.readRules(w, r)
			if !ok {
				return Ad{}, false
			}
			ad.Currency = s.Base
		}
		ads = NewPackage(ad, n, req.PackageTotal, req.MinOne, func() string { return "AD" + uuid.NewString() })
	}
	for _, a := range ads {
		if err := h.repo.SaveAd(r.Context(), a); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
			return Ad{}, false
		}
	}
	return ads[0], true
}

// UpdateAd handles PUT /influence/ads/{id}.
func (h *Handler) UpdateAd(w http.ResponseWriter, r *http.Request) {
	var req adReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	ad, ok := h.lockedAd(w, r)
	if !ok {
		return
	}
	defer ad.unlock()
	// The card may put the ad on another blogger, as the pult's does; the
	// country stays the one the card sends.
	if id := strings.TrimSpace(req.BloggerID); id != "" && id != ad.BloggerID {
		b, err := h.repo.GetBlogger(r.Context(), id)
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_blogger", "no such blogger", nil)
			return
		case err != nil:
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		ad.BloggerID = b.ID
	}
	if code, reason := applyAd(&ad.Ad, req); code != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, code, reason, nil)
		return
	}
	now := time.Now().UTC()
	ad.UpdatedAt = &now
	ad.UpdatedBy = actor(r)
	// Cancelling an ad of a package, or bringing it back, leaves the other
	// ads' prices as they are, as in the pult.
	if err := h.repo.SaveAd(r.Context(), ad.Ad); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, ad.Ad)
}

// lockedAd is an ad read under its package's lock, when it has a package.
type lockedAd struct {
	Ad
	unlock func()
}

// lockedAd reads the ad the path names and, for an ad of a package, takes
// the package's lock and reads it again under it. It answers the request
// itself when the ad can't be read.
func (h *Handler) lockedAd(w http.ResponseWriter, r *http.Request) (lockedAd, bool) {
	id := httpx.PathParam(r, "id")
	ad, err := h.repo.GetAd(r.Context(), id)
	unlock := func() {}
	if err == nil && ad.PackageID != "" {
		unlock = h.lockPackage(ad.PackageID)
		ad, err = h.repo.GetAd(r.Context(), id)
	}
	switch {
	case errors.Is(err, ErrNotFound):
		unlock()
		httpx.Error(w, http.StatusNotFound, "not_found", "no such ad", nil)
		return lockedAd{}, false
	case err != nil:
		unlock()
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return lockedAd{}, false
	}
	return lockedAd{Ad: ad, unlock: unlock}, true
}

// saveInPackage saves an ad of a package and divides the package's price
// again over its ads (ApplySplit). It returns the ad as saved and the
// package's ads as they now stand. The caller holds the package's lock.
func (h *Handler) saveInPackage(ctx context.Context, ad Ad) (Ad, []Ad, error) {
	pkg, err := h.repo.ListAds(ctx, AdQuery{PackageIDs: []string{ad.PackageID}, Limit: periodAdsLimit})
	if err != nil {
		return ad, nil, err
	}
	found := false
	for i := range pkg {
		if pkg[i].ID == ad.ID {
			pkg[i], found = ad, true
		}
	}
	if !found {
		pkg = append(pkg, ad)
	}
	changed := map[string]Ad{}
	for _, c := range ApplySplit(pkg) {
		changed[c.ID] = c
	}
	if c, ok := changed[ad.ID]; ok {
		ad = c
	}
	if err := h.repo.SaveAd(ctx, ad); err != nil {
		return ad, nil, err
	}
	for i, a := range pkg {
		c, ok := changed[a.ID]
		if !ok {
			continue
		}
		pkg[i] = c
		if c.ID == ad.ID {
			continue
		}
		if err := h.repo.SaveAd(ctx, c); err != nil {
			return ad, nil, err
		}
	}
	return ad, pkg, nil
}

// actor is the caller's email, for the stamps on a write.
func actor(r *http.Request) string {
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		return c.Email
	}
	return ""
}

// AddExtra handles POST /influence/ads/{id}/extra: one more ad in the
// package of the ad named, beyond its plan, waiting for a decision. An ad
// added outside a package becomes a package of one, its fee the price — the
// pult makes every plan line one.
func (h *Handler) AddExtra(w http.ResponseWriter, r *http.Request) {
	of, err := h.repo.GetAd(r.Context(), httpx.PathParam(r, "id"))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "no such ad", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	pkg := of.PackageID
	if pkg == "" {
		pkg = of.ID
	}
	defer h.lockPackage(pkg)()
	if of, err = h.repo.GetAd(r.Context(), of.ID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	if !of.Live() {
		httpx.Error(w, http.StatusConflict, "ad_cancelled", "a cancelled ad takes no extras", nil)
		return
	}
	if !of.IsAd() {
		httpx.Error(w, http.StatusConflict, "not_an_advert", "only an advert takes extras", nil)
		return
	}
	now, by := time.Now().UTC(), actor(r)
	if of.PackageID == "" {
		of.PackageID, of.PackagePlanned = of.ID, 1
		if of.Price > 0 && of.Currency != "" {
			t := of.Price
			of.PackageTotal = &t
			of.PackageCurrency = of.Currency
		} else if of.Fee > 0 {
			t := of.Fee
			of.PackageTotal = &t
		}
		of.UpdatedAt, of.UpdatedBy = &now, by
		if err := h.repo.SaveAd(r.Context(), of); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
			return
		}
	}
	extra := NewExtra(of, "AD"+uuid.NewString(), now, by)
	if err := h.repo.SaveAd(r.Context(), extra); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusCreated, extra)
}

// decideReq is the manager's word on an extra ad.
type decideReq struct {
	OK bool `json:"ok"`
}

// DecideExtra handles POST /influence/ads/{id}/decide: an extra ad is
// confirmed, and the package's price is divided over it too, or rejected —
// cancelled — and divided over the ads left.
func (h *Handler) DecideExtra(w http.ResponseWriter, r *http.Request) {
	var req decideReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	ad, ok := h.lockedAd(w, r)
	if !ok {
		return
	}
	defer ad.unlock()
	switch {
	case !ad.Extra || ad.PackageID == "":
		httpx.Error(w, http.StatusConflict, "not_extra", "only an ad beyond the package's plan is decided on", nil)
		return
	case ad.ExtraState != ExtraPending:
		httpx.Error(w, http.StatusConflict, "already_decided", "this ad has been decided on", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	Decide(&ad.Ad, req.OK, now, actor(r))
	ad.UpdatedAt, ad.UpdatedBy = &now, actor(r)
	saved, pkg, err := h.saveInPackage(r.Context(), ad.Ad)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	info := PackageOf(saved.PackageID, pkg)
	out := map[string]any{"ad": saved}
	if info.Total != nil && info.Counted > 0 {
		out["share"] = money(s.amount(round2(*info.Total/float64(info.Counted)), info.Currency))
	}
	info.Total = ConvertCurrency(info.Total, info.Currency, s.Base, s)
	info.Currency = s.Base
	out["package"] = info
	httpx.JSON(w, http.StatusOK, out)
}

// ResolvePage handles POST /influence/ads/{id}/page-ok: «✓ Вирішено» on the
// wrong-page flag, recorded against the flag as it reads now — a different
// wrong page later flags again.
func (h *Handler) ResolvePage(w http.ResponseWriter, r *http.Request) {
	ad, ok := h.lockedAd(w, r)
	if !ok {
		return
	}
	defer ad.unlock()
	issue := PageIssueOf(ad.Ad)
	if issue == nil {
		httpx.Error(w, http.StatusConflict, "no_page_issue", "the ad's brand page is fine", nil)
		return
	}
	now := time.Now().UTC()
	ad.PageOK = &Resolved{Sig: issue.Sig, At: now, By: actor(r)}
	ad.UpdatedAt, ad.UpdatedBy = &now, actor(r)
	if err := h.repo.SaveAd(r.Context(), ad.Ad); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, ad.Ad)
}

// applyAd writes a request onto an ad and reports the first thing wrong.
func applyAd(ad *Ad, req adReq) (code, reason string) {
	if s := strings.TrimSpace(req.Stage); s != "" {
		if !KnownStage(s) {
			return "invalid_stage", "stage must be one of " + strings.Join(Stages, ", ")
		}
		ad.Stage = s
	}
	if !KnownDeal(req.Deal) {
		return "invalid_deal", "the deal must be payment, barter or referral"
	}
	kind := ad.Kind
	if req.Kind != nil {
		kind = strings.TrimSpace(*req.Kind)
		if !KnownKind(kind) && kind != ad.Kind {
			return "invalid_kind", "kind must be one of " + strings.Join(Kinds, ", ")
		}
	}
	planned, ok := optionalDate(req.PlannedDate)
	if !ok {
		return "invalid_date", "plannedDate must be YYYY-MM-DD"
	}
	published, ok := optionalDate(req.PublishedAt)
	if !ok {
		return "invalid_date", "publishedAt must be YYYY-MM-DD"
	}
	month := strings.TrimSpace(req.Month)
	if month == "" && ad.Month != "" {
		// An ad being edited moves as the pult's card moves it: to the
		// month it came out in, or the one its plan was moved into.
		month = MonthAfterEdit(*ad, published, planned)
	} else if month == "" {
		// The month follows the dates, so an ad always lands in a plan: the
		// one it came out in, else the one it was meant for.
		if m := NormMonthOf(published); m != "" {
			month = m
		} else if m := NormMonthOf(planned); m != "" {
			month = m
		}
	}
	if month != "" && !ValidMonth(month) {
		return "invalid_month", "month must be YYYY-MM"
	}
	if req.ContentScore < 0 || req.ContentScore > 5 {
		return "invalid_content_score", "the content mark is 1 to 5"
	}
	if req.BlockSize < 0 {
		return "invalid_block", "a parcel serves at least one ad"
	}
	if req.WaitContent != nil && !KnownWait(strings.TrimSpace(*req.WaitContent)) {
		return "invalid_wait_content", "waitContent must be yes, no or empty"
	}
	if req.ShareContent != nil && !KnownShare(strings.TrimSpace(*req.ShareContent)) {
		return "invalid_share_content", "shareContent must be no, yes, na or empty"
	}
	var snap *ERSnap
	if r := req.ERSnap; r != nil {
		at, ok := optionalDate(r.At)
		if !ok {
			return "invalid_date", "erSnap.at must be YYYY-MM-DD"
		}
		if r.Views < 0 || (r.Likes != nil && *r.Likes < 0) || (r.Comments != nil && *r.Comments < 0) {
			return "invalid_er_snap", "the ER snapshot's numbers can't be negative"
		}
		s := ERSnap{At: at, Views: r.Views, Reactions: r.Likes != nil || r.Comments != nil}
		if r.Likes != nil {
			s.Likes = *r.Likes
		}
		if r.Comments != nil {
			s.Comments = *r.Comments
		}
		if s.At != nil || s.Views > 0 || s.Reactions {
			snap = &s
		}
	}

	card, code, reason := readCard(req)
	if code != "" {
		return code, reason
	}
	postURL := NormPostURL(req.PostURL)
	// A date or a link a person typed is theirs, as in the pult: the agent
	// that finds publications leaves them alone. A link typed by hand needs
	// the day it came out — without it the 14th day has nothing to count from.
	urlTyped := postURL != "" && postURL != ad.PostURL
	if urlTyped && published == nil {
		return "published_required", "a link typed by hand needs the day the post came out"
	}
	if !sameDay(published, ad.PublishedAt) && published != nil {
		ad.PubManual = true
	}
	if urlTyped {
		ad.URLManual = true
	}

	if ad.Month != "" && month != ad.Month {
		ad.MovedFrom, ad.MovedAt = MovedMark(ad.Month, ad.MovedFrom, month, time.Now().UTC())
	}
	ad.Month, ad.PlannedDate, ad.PublishedAt = month, planned, published
	ad.Kind, ad.Deal = kind, strings.TrimSpace(req.Deal)
	ad.PostURL, ad.Note = postURL, strings.TrimSpace(req.Note)
	ad.Fee, ad.BarterValue = req.Fee, req.BarterValue
	card.applyTo(ad)
	// A link means the ad is out: the pult moves its stage on save.
	if ad.PostURL != "" && !ad.Out() && ad.Stage != StageCanceled {
		ad.Stage = StagePublished
	}
	ad.ShipmentID = strings.TrimSpace(req.ShipmentID)
	ad.GoodsCost, ad.BoxCost, ad.DeliveryCost = req.GoodsCost, req.BoxCost, req.DeliveryCost
	ad.BlockSize, ad.ExpectedViews = req.BlockSize, req.ExpectedViews
	if req.WaitContent != nil {
		ad.WaitContent = strings.TrimSpace(*req.WaitContent)
	}
	if req.ShareContent != nil {
		ad.ShareContent = strings.TrimSpace(*req.ShareContent)
	}
	// A new content mark moves the share as the pult's contentSel does; a
	// share picked in the same save wins over the rule only when the mark
	// stayed put.
	if req.ContentScore != ad.ContentScore {
		ad.ShareContent = ShareAfterContent(req.ContentScore, ad.Share())
	}
	ad.ContentScore = req.ContentScore
	ad.PromoSales, ad.PromoProfit = req.PromoSales, req.PromoProfit
	if req.ERSnap != nil {
		ad.ERSnap = snap
	}

	// A fact typed by a person is theirs: it is marked manual so the
	// Instagram agent leaves it alone when it starts writing snapshots.
	fact := Fact{Views: req.Views, Reactions: req.Likes != nil || req.Comments != nil}
	if req.Likes != nil {
		fact.Likes = *req.Likes
	}
	if req.Comments != nil {
		fact.Comments = *req.Comments
	}
	if fact.Views != ad.Fact.Views || fact.Likes != ad.Fact.Likes || fact.Comments != ad.Fact.Comments ||
		fact.Measured() != ad.Fact.Measured() {
		now := time.Now().UTC()
		fact.At, fact.Manual = &now, true
		ad.Fact = fact
	}
	return "", ""
}

// cardFields are the ad card's fields of a request, read and checked; nil
// keeps the stored value.
type cardFields struct {
	req                      adReq
	planFrom, refFrom, refTo *time.Time
	refPaidAt                *time.Time
	country, brandPage, curr string
}

// readCard checks the card's fields of a request.
func readCard(req adReq) (cardFields, string, string) {
	c := cardFields{req: req}
	for _, d := range []struct {
		in   *string
		out  **time.Time
		name string
	}{{req.PlanFrom, &c.planFrom, "planFrom"}, {req.RefFrom, &c.refFrom, "refFrom"},
		{req.RefTo, &c.refTo, "refTo"}, {req.RefPaidAt, &c.refPaidAt, "refPaidAt"}} {
		if d.in == nil {
			continue
		}
		t, ok := optionalDate(*d.in)
		if !ok {
			return c, "invalid_date", d.name + " must be YYYY-MM-DD"
		}
		*d.out = t
	}
	if req.Country != nil {
		c.country = NormCountry(*req.Country)
		if c.country != "" && !ValidCountry(c.country) {
			return c, "invalid_country", "country must be an ISO-2 code"
		}
	}
	if req.BrandPage != nil {
		c.brandPage = strings.TrimPrefix(strings.TrimSpace(*req.BrandPage), "@")
		if !KnownBrandPage(c.brandPage) {
			return c, "invalid_brand_page", "the brand page is " + PageMain + " or " + PageWorld
		}
	}
	if req.Currency != nil {
		c.curr = strings.ToUpper(strings.TrimSpace(*req.Currency))
		if c.curr != "" && !KnownCurrency(c.curr) {
			return c, "invalid_currency", "currency is not one of the ones the module works with"
		}
	}
	if (req.Price != nil && *req.Price < 0) || (req.RefMin != nil && *req.RefMin < 0) {
		return c, "invalid_amount", "an amount can't be negative"
	}
	return c, "", ""
}

// applyTo writes the card's fields onto an ad; called after the fee is set,
// which the price may carry along (ReconcileFee).
func (c cardFields) applyTo(ad *Ad) {
	r := c.req
	if r.PlanFrom != nil {
		ad.PlanFrom = c.planFrom
	}
	if r.Country != nil {
		ad.Country = c.country
	}
	if r.BrandPage != nil {
		ad.BrandPage = c.brandPage
	}
	currencyChanged := r.Currency != nil && c.curr != ad.Currency
	if r.Currency != nil {
		ad.Currency = c.curr
	}
	price := ad.Price
	if r.Price != nil {
		price = *r.Price
	}
	if currencyChanged && r.Price != nil && (ad.Currency == "" || ad.Currency == "UAH") {
		ad.Fee = price
	}
	// Clearing a foreign quote also clears its old UAH fallback.
	if r.Price != nil && price == 0 && ad.Price != 0 {
		ad.Fee = 0
	}
	ad.Fee, ad.Price = ReconcileFee(ad.Price, ad.Fee, price, ad.Currency)
	if r.Promo != nil {
		ad.Promo = strings.TrimSpace(*r.Promo)
	}
	if r.PromoResult != nil {
		ad.PromoResult = strings.TrimSpace(*r.PromoResult)
	}
	if r.RefOn != nil {
		on := *r.RefOn
		ad.RefOn = &on
	}
	if r.RefMin != nil {
		ad.RefMin = *r.RefMin
	}
	if r.RefFrom != nil {
		ad.RefFrom = c.refFrom
	}
	if r.RefTo != nil {
		ad.RefTo = c.refTo
	}
	if r.RefPaidAt != nil {
		ad.RefPaidAt = c.refPaidAt
	}
	if r.Materials != nil {
		ad.Materials = strings.TrimSpace(*r.Materials)
	}
	if r.TTN != nil {
		ad.TTN = strings.TrimSpace(*r.TTN)
	}
}

// CancelAd handles DELETE /influence/ads/{id}: an ad is cancelled, never
// deleted — it was planned, someone was told about it, and the month's
// history should show that it did not happen.
func (h *Handler) CancelAd(w http.ResponseWriter, r *http.Request) {
	ad, ok := h.lockedAd(w, r)
	if !ok {
		return
	}
	defer ad.unlock()
	now := time.Now().UTC()
	ad.Stage, ad.UpdatedAt, ad.UpdatedBy = StageCanceled, &now, actor(r)
	// A cancelled ad of a package drops out of the sums; the others keep
	// their prices, as in the pult.
	if err := h.repo.SaveAd(r.Context(), ad.Ad); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// gradeAds runs the formulas over a month's ads and builds the summary. The
// references — what the country planned to pay and what it usually engages
// at — are read from the same country's ads, which is the comparison the
// team asked for in place of a target per country (Z16).
//
// Every ad is graded against its own country and month whatever the page
// shows: a score that moved when someone picked "all countries" would be a
// property of the filter, not of the ad. The summary is the page's own.
func (h *Handler) gradeAds(ctx context.Context, ads []Ad, month, country string, s RulesSettings) ([]adView, adSummary, error) {
	summary := adSummary{Month: month, Country: country, Currency: s.Base}
	now := time.Now().UTC()

	// The references need each country's whole history, not the page being
	// shown, so they are read separately.
	reference, err := h.repo.ListAds(ctx, AdQuery{Country: country, Limit: 100000})
	if err != nil {
		return nil, summary, err
	}
	history := map[string][]Ad{}
	for _, a := range s.adsInBase(reference) {
		c := NormCountry(a.Country)
		history[c] = append(history[c], a)
	}
	plans := map[string]Plan{}
	planOf := func(period string) (Plan, error) {
		if p, ok := plans[period]; ok {
			return p, nil
		}
		p, err := h.periodPlan(ctx, period, s)
		if err != nil {
			return Plan{}, err
		}
		plans[period] = p
		return p, nil
	}
	type scope struct{ country, month string }
	targetsOf := map[scope]Targets{}
	targetsFor := func(c, m string) (Targets, error) {
		k := scope{c, m}
		if t, ok := targetsOf[k]; ok {
			return t, nil
		}
		hist := history[c]
		t := Targets{PlannedCPV: PlannedCPV(inPeriod(hist, m)), ER: CountryER(hist, m)}
		if m != "" && c != "" {
			plan, err := planOf(m)
			if err != nil {
				return t, err
			}
			t.GoalCPV = GoalCPV(plan, c, s)
		}
		targetsOf[k] = t
		return t, nil
	}

	// A year is read at one month for the engagement window (PeriodAnchor);
	// its plan is the months added up, so the goal price is weighted.
	calculated := s.adsInBase(ads)
	anchor := PeriodAnchor(month, time.Now())
	if country != "" {
		hist := history[country]
		summary.PlannedCPV, summary.CountryER = PlannedCPV(inPeriod(hist, month)), CountryER(hist, anchor)
		if month != "" {
			plan, err := planOf(month)
			if err != nil {
				return nil, summary, err
			}
			summary.GoalCPV = money(GoalCPV(plan, country, s))
			if row, ok := plan.Rows[country]; ok {
				summary.GoalViews, summary.GoalBudget = row.Reach, money(row.Budget)
			}
		}
	} else {
		// Across countries there is no one goal; the planned price and the
		// engagement are those of the page as a whole.
		summary.PlannedCPV, summary.CountryER = PlannedCPV(inPeriod(calculated, month)), CountryER(calculated, anchor)
	}

	bloggers := map[string]Blogger{}
	if bs, err := h.repo.ListBloggers(ctx, BloggerQuery{IncludeArchived: true, Limit: 100000}); err == nil {
		for _, b := range bs {
			bloggers[b.ID] = b
		}
	}
	totals := make([]TotalRow, 0, len(ads))

	out := make([]adView, 0, len(ads))
	snapDays := s.snapshotDays()
	for i, a := range calculated {
		targets, err := targetsFor(NormCountry(a.Country), a.Month)
		if err != nil {
			return nil, summary, err
		}
		b := bloggers[a.BloggerID]
		v := adView{Ad: ads[i], CurrencyBase: s.Base, SnapshotDays: snapDays, MeasuredFact: a.Fact, FeeBase: money(a.Fee), AdCost: money(a.adCost()), BloggerHandle: b.Handle, BloggerName: b.Name, BloggerPromo: b.PromoCode,
			Cost: money(a.Cost()), ParcelShare: a.ParcelShare()}
		v.EvalDate, v.LiveViews = a.EvalDate(s), a.LiveViews()
		if cpv, ok := a.PlanCPV(); ok {
			v.PlanCPV = cpv
		}
		if cpv, ok := a.FactCPV(); ok {
			v.FactCPV = cpv
			v.CPM, _ = a.CPM()
			v.Verdict = Verdict(a, targets.GoalCPV, s)
		}
		if er, ok := a.ER(); ok {
			v.ER = er
		} else if er > 0 {
			v.ER, v.ERBroken = er, true
		}
		v.ERSnap = v.ER > 0 && a.ERFromSnap()
		v.Score = ScoreOf(a, targets)
		if romi, ok := ROMI(a); ok && IsReferral(a) {
			v.ROMI = &romi
		}
		v.BloggerAvgViews, v.GoalCPV = cmp.Or(b.ClaudeAvg(), b.AvgViews), money(targets.GoalCPV)
		v.PlanFromEff, v.PlanToEff = PlanWindow(a)
		v.ExpectedPage, v.RefShown = ExpectedPage(a), RefShown(a)
		if ref, ok := ReferralOf(ads[i], s); ok {
			ref.Status = ref.StatusAt(now)
			v.Referral = &ref
		}
		v.Track, v.LateDays = TrackOf(a, v.Verdict, now, s), LateDays(a, now)
		v.PageIssue = PageIssueOf(a)
		out = append(out, v)
		totals = append(totals, TotalRow{Ad: a, Score: v.Score, HasPromo: b.PromoCode != ""})

		if !a.Counted() {
			continue
		}
		summary.Ads++
		summary.PlannedBudget += money(a.Cost())
		summary.PlannedViews += a.ExpectedViews
		if a.Out() {
			summary.Published++
			summary.SpentBudget += money(a.Cost())
			summary.OutViews += a.Fact.Views
		}
		if a.Fact.Views > 0 {
			summary.WithFact++
			summary.FactViews += a.Fact.Views
		}
	}
	if cpv, ok := FactCPVOf(calculated); ok {
		summary.FactCPV = cpv
	}
	summary.Table = Totals(totals)
	return out, summary, nil
}

// inPeriod keeps the ads of a period (a month or a year); an empty period
// keeps them all.
func inPeriod(ads []Ad, period string) []Ad {
	months, ok := PeriodMonths(period)
	if !ok {
		return ads
	}
	out := make([]Ad, 0, len(ads))
	for _, a := range ads {
		if slices.Contains(months, a.Month) {
			out = append(out, a)
		}
	}
	return out
}

// periodPlan is a month's plan (empty when none was set), or a year's
// months added up (SumPlans).
func (h *Handler) periodPlan(ctx context.Context, period string, s RulesSettings) (Plan, error) {
	if !IsSum(period) {
		p, err := h.repo.GetPlan(ctx, period)
		if errors.Is(err, ErrNotFound) {
			return Plan{Currency: s.Base}, nil
		}
		return s.planInBase(p), err
	}
	plans, err := h.repo.ListPlans(ctx, 1000)
	if err != nil {
		return Plan{}, err
	}
	return SumPlans(period, plans, s), nil
}

// AdGoals handles GET /influence/ads/goals: the month's goals against its
// fact, a row per country — the pult's «Цілі» block.
//
// Each row is built by the same gradeAds path the single-country view uses,
// not by adding the numbers up here. The goal price, the planned price and
// the country's engagement are references the server owns; two places
// computing them would drift, and a screen that adds money up on its own is
// exactly what the module was built to stop.
func (h *Handler) AdGoals(w http.ResponseWriter, r *http.Request) {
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
	ads, err := h.repo.ListAds(r.Context(), AdQuery{Months: months, Limit: 100000})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	plan, err := h.periodPlan(r.Context(), month, s)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	// A month's goals are typed and shown in the plan's own currency; a
	// year's or a quarter's are added up in the reporting one.
	typed := plan
	if !IsSum(month) {
		stored, err := h.repo.GetPlan(r.Context(), month)
		if err != nil && !errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		if typed = stored; typed.Currency == "" {
			typed.Currency = s.Base
		}
	}

	ads = Adverts(ads)
	countries := goalCountries(plan)
	rows := make([]goalRow, 0, len(countries))
	for _, c := range countries {
		of := make([]Ad, 0, len(ads))
		for _, a := range ads {
			if NormCountry(a.Country) == c {
				of = append(of, a)
			}
		}
		_, row, err := h.gradeAds(r.Context(), of, month, c, s)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		goal := typed.Rows[c]
		g := goalRow{adSummary: row, PlanBudget: goal.Budget}
		g.Bloggers, g.OutBloggers = countBloggers(of)
		if goal.Reach > 0 && goal.Budget > 0 {
			g.PlanCPV = money(goal.Budget / goal.Reach)
		} else {
			cpv := float64(row.GoalCPV)
			if v := ConvertCurrency(&cpv, s.Base, typed.Currency, s); v != nil {
				g.PlanCPV = money(*v)
			}
		}
		g.fillPlanFact(goal, plan.Rows[c])
		rows = append(rows, g)
	}
	_, total, err := h.gradeAds(r.Context(), ads, month, "", s)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"month": month, "currency": plan.Currency, "mixedCurrency": plan.MixedCurrency,
		"planCurrency": typed.Currency, "updatedAt": typed.UpdatedAt, "order": typed.Order,
		"rows": rows, "total": totalGoals(total, rows),
	})
}

// goalCountries is which countries the plan table has a row for: the ones
// the period plans for, and only those — a country is added to the plan by
// hand (plan spec §2.4). Sorted, so the block does not reshuffle between
// reads; the screen puts them in the plan's order.
func goalCountries(plan Plan) []string {
	out := make([]string, 0, len(plan.Rows))
	for code := range plan.Rows {
		if c := NormCountry(code); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// DataMonths is every month that has an ad or a plan, newest first — what
// the period picker offers from the past. Cancelled ads count: the month
// was planned, and it is still a month someone may look back at.
func (r *Repo) DataMonths(ctx context.Context) ([]string, error) {
	var fromAds, fromPlans []string
	if err := r.ads.Distinct(ctx, "month", bson.M{}).Decode(&fromAds); err != nil {
		return nil, err
	}
	if err := r.plans.Distinct(ctx, "_id", bson.M{}).Decode(&fromPlans); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, m := range append(fromAds, fromPlans...) {
		if ValidMonth(m) && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out, nil
}

// AdMonths handles GET /influence/ads/months: the months that have data,
// newest first. The screen adds the current month and the ones ahead.
func (h *Handler) AdMonths(w http.ResponseWriter, r *http.Request) {
	months, err := h.repo.DataMonths(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"months": months})
}

// AdDynamics handles GET /influence/ads/dynamics: the «Динаміка» block —
// one country's published ads by month, over the twelve months ending at
// `month`.
//
// The block is always about one country. `country` is the screen's filter
// and is taken as given, ads or not. Without it the block picks among the
// countries that have published ads in the window: `prefer` (the one the
// user last picked) if it is among them, else the first. The list comes
// back so the screen can offer the others.
func (h *Handler) AdDynamics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	period := strings.TrimSpace(q.Get("month"))
	if _, ok := PeriodMonths(period); !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM, a quarter YYYY-Qn or a year, YYYY", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	// A year or a quarter shows the window that ends at its last month.
	month := period
	if months, _ := PeriodMonths(period); IsSum(period) {
		month = months[len(months)-1]
	}
	// A year of ads for every country: hundreds today. The limit is a guard,
	// not a page — hitting it would drop ads from the sums, so it sits far
	// above anything the team plans.
	ads, err := h.repo.ListAds(r.Context(), AdQuery{Months: DynamicsWindow(month), Limit: 100000})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	countries := DynamicsCountries(ads, month)
	country := DynamicsCountry(q.Get("country"), q.Get("prefer"), countries)
	rows, total := []DynMonth{}, DynMonth{}
	if country != "" {
		rows, total = Dynamics(s.adsInBase(ads), country, month)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"currency": s.Base, "month": period, "country": country, "countries": countries, "rows": rows, "total": total,
	})
}
