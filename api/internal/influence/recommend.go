package influence

import (
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The pult's «Рекомендації Claude» on «План / факт» (recommend(m, c)): for a
// country with a goal of views or a budget for the month, which bloggers to
// add to the plan to close the goal. It is the pult's arithmetic over our own
// ads and cards, not a call to a model — a pick through Claude and MCP is a
// task of its own (T8f1b63fd).
//
// Expected views come from ad history, Claude's reading of the recent reels
// (moved from the pult until the Instagram tracker supplies it) or the card.

// recMaxShown is how many of the cheapest the block lists when nobody fits
// the goal and the budget.
const recMaxShown = 10

// recHistoryAds is how many of a blogger's latest ads the expected views are
// the median of.
const recHistoryAds = 6

// recClaudeLow is the share of the history's median under which Claude's
// reading is believed instead: the blogger is seen less than they were.
const recClaudeLow = 0.7

// Where the expected views come from (the pult's evSrc).
const (
	recViewsHistory   = "history"
	recViewsClaude    = "claude"
	recViewsClaudeLow = "claudeLow"
	recViewsCard      = "card"
)

// RecInput is what one country's recommendation is computed from.
type RecInput struct {
	Month   string
	Country string
	// Plan is the month's; Plans are every month's, for the verdicts of a
	// blogger's past ads, each against the goal of its own month.
	Plan  Plan
	Plans map[string]Plan
	// Ads are every ad there is: the month's plan lines and every blogger's
	// history.
	Ads      []Ad
	Bloggers []Blogger
}

// RecSkipped counts the country's bloggers left out, and why.
type RecSkipped struct {
	Stop       int `json:"stop"`
	Incomplete int `json:"incomplete"`
	Bad        int `json:"bad"`
	NoData     int `json:"noData"`
}

// RecContent is the blogger's content mark: the average of their ads' marks,
// else the manager's own on the card.
type RecContent struct {
	Value  float64 `json:"value"`
	N      int     `json:"n"`
	Manual bool    `json:"manual,omitempty"`
}

// RecRow is one blogger offered.
type RecRow struct {
	BloggerID string `json:"bloggerId"`
	Handle    string `json:"handle"`
	Name      string `json:"name,omitempty"`

	Views    float64 `json:"views"`
	ViewsSrc string  `json:"viewsSrc"`
	// ViewsN is how many ads the history's median is of.
	ViewsN int `json:"viewsN,omitempty"`
	// Price is one ad's expected cost in the reporting currency; CPV is Price ÷ Views.
	Price float64 `json:"price"`
	CPV   float64 `json:"cpv"`
	// GoalDiff is CPV ÷ the country's goal − 1: below zero is cheaper.
	GoalDiff float64 `json:"goalDiff"`

	Times     int  `json:"times"`
	Effective int  `json:"effective,omitempty"`
	LongTerm  bool `json:"longTerm,omitempty"`
	Recent    bool `json:"recent,omitempty"`

	Content *RecContent `json:"content,omitempty"`

	// What «+ В план» creates: the card's price in its own currency when the
	// price came from the card, else Price in the reporting currency; the deal of the blogger's
	// latest ad.
	PlanPrice    float64 `json:"planPrice"`
	PlanCurrency string  `json:"planCurrency"`
	Deal         string  `json:"deal,omitempty"`

	isNew  bool
	over   bool
	picked bool
}

// Recommendation is one country's card in the block.
type Recommendation struct {
	Currency   string  `json:"currency"`
	Country    string  `json:"country"`
	GoalViews  float64 `json:"goalViews,omitempty"`
	GoalBudget money   `json:"goalBudget,omitempty"`
	GoalCPV    money   `json:"goalCpv"`
	// PlannedViews and PlannedBudget are the month's plan lines in it.
	PlannedViews  float64 `json:"plannedViews"`
	PlannedBudget money   `json:"plannedBudget"`
	// Gap is the views still missing and Left the budget still free; absent
	// when the plan sets no goal of views, or no budget.
	Gap  *float64 `json:"gap,omitempty"`
	Left *float64 `json:"left,omitempty"`
	// Done is a goal of views the plan already closes.
	Done bool `json:"done,omitempty"`
	// Picked is how many the pick takes and what they close; Rows are the
	// pick, or the cheapest when the pick is empty.
	Picked       int        `json:"picked"`
	PickedViews  float64    `json:"pickedViews"`
	PickedBudget float64    `json:"pickedBudget"`
	Rows         []RecRow   `json:"rows"`
	TotalCPV     *float64   `json:"totalCpv,omitempty"`
	TotalViews   float64    `json:"totalViews"`
	TotalBudget  float64    `json:"totalBudget"`
	Skipped      RecSkipped `json:"skipped"`
}

// RecCountries are the countries the block has a card for: the plan's rows
// with a goal of views or a budget, one of them when a country is picked.
func RecCountries(plan Plan, country string) []string {
	out := []string{}
	for c, r := range plan.Rows {
		if country != "" && c != country {
			continue
		}
		if r.Reach > 0 || r.Budget > 0 {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// Recommend computes one country's recommendation, rule for rule as the
// pult's recommend(m, c).
func Recommend(in RecInput, s RulesSettings) Recommendation {
	c := in.Country
	in.Ads = s.adsInBase(in.Ads)
	in.Plan = s.planInBase(in.Plan)
	row := in.Plan.Rows[c]
	goal := GoalCPV(in.Plan, c, s)
	limit := goal * (1 + float64(s.WarnPct)/100)

	byBlogger := map[string][]Ad{}
	for _, a := range in.Ads {
		if a.Counted() {
			byBlogger[a.BloggerID] = append(byBlogger[a.BloggerID], a)
		}
	}
	bloggers := map[string]Blogger{}
	for _, b := range in.Bloggers {
		bloggers[b.ID] = b
	}

	out := Recommendation{Currency: s.Base, Country: c, GoalViews: row.Reach, GoalBudget: money(row.Budget), GoalCPV: money(goal)}
	inPlan := map[string]bool{}
	for _, a := range in.Ads {
		if !a.Counted() || a.Month != in.Month || NormCountry(a.Country) != c {
			continue
		}
		inPlan[a.BloggerID] = true
		out.PlannedBudget += money(a.Cost())
		if a.ExpectedViews > 0 {
			out.PlannedViews += a.ExpectedViews
		} else if b, ok := bloggers[a.BloggerID]; ok {
			v, _, _ := expectedViews(b, byBlogger[b.ID])
			out.PlannedViews += v
		}
	}
	if row.Reach > 0 {
		gap := math.Max(0, row.Reach-out.PlannedViews)
		out.Gap, out.Done = &gap, gap == 0
	}
	if row.Budget > 0 && !math.IsNaN(float64(out.PlannedBudget)) {
		left := math.Max(0, row.Budget-float64(out.PlannedBudget))
		out.Left = &left
	}

	prev := shiftMonth(in.Month, -1)
	ids := make([]string, 0, len(in.Bloggers))
	for _, b := range in.Bloggers {
		ids = append(ids, b.ID)
	}
	// The pult walks its cards as the database hands them over, by document
	// id — the handle — and its sort is stable: two bloggers at one price
	// keep that order.
	sort.Slice(ids, func(i, j int) bool { return bloggers[ids[i]].Handle < bloggers[ids[j]].Handle })

	var cands []RecRow
	for _, id := range ids {
		b := bloggers[id]
		if b.Archived || NormCountry(b.Country) != c || inPlan[id] {
			continue
		}
		if b.Status == BloggerStatusStop {
			out.Skipped.Stop++
			continue
		}
		ads := byBlogger[id]
		lastPrice, hasAdPrice := LastAdPrice(ads)
		if len(MissingFields(b, hasAdPrice)) > 0 {
			out.Skipped.Incomplete++
			continue
		}
		h := pastVerdicts(ads, in.Plans, s)
		if h.last == VerdictDear && h.ok == 0 {
			out.Skipped.Bad++
			continue
		}
		views, src, n := expectedViews(b, ads)
		price, planPrice, planCur := lastPrice.Value, lastPrice.Value, s.Base
		if !hasAdPrice {
			price, planPrice, planCur = 0, b.PriceReels, b.Currency
			if planCur == "" {
				planCur = s.Base
			}
			price = s.amount(planPrice, planCur)
		} else {
			planPrice = math.Round(price)
		}
		if views <= 0 || !(price > 0) {
			out.Skipped.NoData++
			continue
		}
		isNew := h.n == 0
		if isNew && !criteriaMet(b) {
			continue
		}
		recent := !b.LongTerm && slices.ContainsFunc(ads, func(a Ad) bool { return a.Month == in.Month || a.Month == prev })
		cpv := price / views
		r := RecRow{
			BloggerID: id, Handle: b.Handle, Name: b.Name,
			Views: views, ViewsSrc: src, ViewsN: n, Price: price, CPV: cpv,
			Times: h.n, Effective: h.ok, LongTerm: b.LongTerm, Recent: recent,
			Content:   contentRate(b, ads),
			PlanPrice: planPrice, PlanCurrency: planCur, Deal: lastDeal(ads),
			isNew: isNew, over: goal > 0 && cpv > limit,
		}
		if goal > 0 {
			r.GoalDiff = cpv/goal - 1
		}
		cands = append(cands, r)
	}

	group := func(r RecRow) int {
		g := 0
		if r.over {
			g += 2
		}
		if r.isNew {
			g++
		}
		return g
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if ga, gb := group(a), group(b); ga != gb {
			return ga < gb
		}
		if a.Recent != b.Recent {
			return !a.Recent
		}
		return a.CPV < b.CPV
	})

	for i := range cands {
		x := &cands[i]
		if x.over || math.IsNaN(row.Budget) || row.Budget > 0 && out.Left == nil {
			continue
		}
		if out.Gap != nil && out.PickedViews >= *out.Gap {
			break
		}
		if out.Left != nil && out.PickedBudget+x.Price > *out.Left {
			continue
		}
		if out.Gap == nil && out.Left == nil {
			break
		}
		x.picked = true
		out.Picked++
		out.PickedViews += x.Views
		out.PickedBudget += x.Price
	}

	rows := []RecRow{}
	for _, x := range cands {
		if x.picked {
			rows = append(rows, x)
		}
	}
	if len(rows) == 0 {
		for _, x := range cands {
			if !x.over && len(rows) < recMaxShown {
				rows = append(rows, x)
			}
		}
	}
	if out.Done {
		rows = []RecRow{}
	}
	for _, x := range rows {
		out.TotalViews += x.Views
		out.TotalBudget += x.Price
	}
	if out.TotalViews > 0 {
		cpv := out.TotalBudget / out.TotalViews
		out.TotalCPV = &cpv
	}
	out.Rows = rows
	return out
}

// verdicts is a blogger's past (the pult's pastVerdicts): how many of their
// ads have a price per view, how many came out effective, and the latest
// verdict.
type verdicts struct {
	n, ok int
	last  string
}

func pastVerdicts(ads []Ad, plans map[string]Plan, s RulesSettings) verdicts {
	out := []Ad{}
	for _, a := range ads {
		if _, ok := a.FactCPV(); ok && a.Out() {
			out = append(out, a)
		}
	}
	sortByPlanDesc(out)
	v := verdicts{n: len(out)}
	for i, a := range out {
		w := Verdict(a, GoalCPV(plans[a.Month], NormCountry(a.Country), s), s)
		if i == 0 {
			v.last = w
		}
		if w == VerdictGood {
			v.ok++
		}
	}
	return v
}

// expectedViews is the pult's expViews: the median of the views of the
// blogger's latest published ads — unless Claude's reading is well under it —
// else Claude's reading, else the card's average. n is how many ads the
// median is of.
func expectedViews(b Blogger, ads []Ad) (views float64, src string, n int) {
	done := []Ad{}
	for _, a := range ads {
		if a.Out() && a.Fact.Views > 0 {
			done = append(done, a)
		}
	}
	sortByPlanDesc(done)
	if len(done) > recHistoryAds {
		done = done[:recHistoryAds]
	}
	if len(done) > 0 {
		vs := make([]float64, len(done))
		for i, a := range done {
			vs[i] = a.Fact.Views
		}
		hist := median(vs)
		if c := b.ClaudeAvg(); c > 0 && c < hist*recClaudeLow {
			return math.Round(c), recViewsClaudeLow, len(done)
		}
		return math.Round(hist), recViewsHistory, len(done)
	}
	if c := b.ClaudeAvg(); c > 0 {
		return math.Round(c), recViewsClaude, 0
	}
	if b.AvgViews > 0 {
		return b.AvgViews, recViewsCard, 0
	}
	return 0, "", 0
}

// sortByPlanDesc orders ads newest first by the pult's key: the planned day,
// else the month — compared as text, as it does.
func sortByPlanDesc(ads []Ad) {
	key := func(a Ad) string {
		if a.PlannedDate != nil {
			return a.PlannedDate.Format(time.DateOnly)
		}
		return a.Month
	}
	sort.SliceStable(ads, func(i, j int) bool { return key(ads[i]) > key(ads[j]) })
}

func median(vs []float64) float64 {
	s := slices.Clone(vs)
	slices.Sort(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// criteriaMet is the selection a new blogger must pass: every threshold met
// or not known yet.
func criteriaMet(b Blogger) bool {
	for _, c := range Criteria(b) {
		if !c.NA && !c.OK {
			return false
		}
	}
	return true
}

// contentRate is the pult's contentRate over the blogger's live ads.
func contentRate(b Blogger, ads []Ad) *RecContent {
	var sum float64
	n := 0
	for _, a := range ads {
		if a.ContentScore > 0 {
			sum += a.ContentScore
			n++
		}
	}
	if n > 0 {
		return &RecContent{Value: sum / float64(n), N: n}
	}
	if b.ContentManual > 0 {
		return &RecContent{Value: b.ContentManual, Manual: true}
	}
	return nil
}

// lastDeal is the deal of the blogger's latest ad that has one (lastDealOf).
func lastDeal(ads []Ad) string {
	list := slices.Clone(ads)
	sortByPlanDesc(list)
	for _, a := range list {
		if a.Deal != "" {
			return a.Deal
		}
	}
	return ""
}

// shiftMonth moves a YYYY-MM month by n months.
func shiftMonth(month string, n int) string {
	t, err := time.Parse("2006-01", strings.TrimSpace(month))
	if err != nil {
		return ""
	}
	return t.AddDate(0, n, 0).Format("2006-01")
}

// AdRecommend handles GET /influence/ads/recommend?month=&country=: the
// «Рекомендації Claude» block, a card per country with a goal of views or a
// budget. A year has none — the pult asks to pick a month.
func (h *Handler) AdRecommend(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	if !ValidMonth(month) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_month", "month must be YYYY-MM", nil)
		return
	}
	s, ok := h.readRules(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	plans, err := h.repo.ListPlans(ctx, 1000)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	byMonth := make(map[string]Plan, len(plans))
	for _, p := range plans {
		byMonth[p.Month] = p
	}
	countries := RecCountries(byMonth[month], NormCountry(r.URL.Query().Get("country")))
	out := make([]Recommendation, 0, len(countries))
	if len(countries) > 0 {
		ads, err := h.repo.ListAds(ctx, AdQuery{Limit: periodAdsLimit})
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
			return
		}
		bloggers, err := h.repo.ListBloggers(ctx, BloggerQuery{Limit: 100000})
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
			return
		}
		for _, c := range countries {
			out = append(out, Recommend(RecInput{
				Month: month, Country: c, Plan: byMonth[month], Plans: byMonth, Ads: ads, Bloggers: bloggers,
			}, s))
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"month": month, "countries": out})
}
