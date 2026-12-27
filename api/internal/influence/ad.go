package influence

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// An ad: what we planned, what came out of it, what it cost and how good it
// was. The formulas are section 3.3 of the brief, carried over from the MVV
// («Інфлюенс-пульт») where they ran in the browser — here they are the
// server's, pure and tested, so two people opening the same month see the
// same numbers.
//
// Three decisions shape them:
//
//   - The fact is fixed on the configured assessment day (default 14, Z16). Views keep growing; comparing an ad from yesterday with
//     one from last month is only fair at the same age.
//   - The cost of an ad is the fee plus its share of the parcel — goods at
//     cost, the decorative box, the delivery — and a parcel that carried
//     several ads is split equally between them (Z8, Z9).
//   - There is no target engagement per country (Z16): an ad is compared
//     with the other ads of its own country.

// Ad stages, as the MVP spells them; the pult's «plan» is StagePlanned.
const (
	StagePlanned   = "planned"
	StageAgreed    = "agreed"
	StageBrief     = "brief"
	StageShipped   = "shipped"
	StagePublished = "published"
	StageEvaluated = "evaluated"
	StageCanceled  = "cancelled"
)

// Stages is every stage in the pult's order.
//
// StageShipped is the manager's mark that the goods went out, as in the
// pult. It is not a status of the parcel: 1C owns that and the request card
// shows it, and neither side sets the other (Tc5c6ad6e).
var Stages = []string{StagePlanned, StageAgreed, StageBrief, StageShipped, StagePublished, StageEvaluated, StageCanceled}

// How the blogger is paid.
const (
	DealPayment  = "payment"
	DealBarter   = "barter"
	DealReferral = "referral"
)

// What the team does with the content an ad brings: whether it is waited
// for (the pult's «Чекаємо контент») and whether it was passed on to the
// shared group («Share content»). An empty wait is «not decided yet»; an
// empty share reads as ShareNo, as in the pult.
const (
	WaitYes  = "yes"
	WaitNo   = "no"
	ShareNo  = "no"
	ShareYes = "yes"
	ShareNA  = "na"
)

// ERBad is the engagement above which the numbers are wrong rather than
// excellent: such an ad counts for neither the score nor the country's
// average (PF-052).
const ERBad = 50.0

// Score weights (W_SC in the MVP): the price per view is what the company
// buys, so it carries the most.
const (
	WeightPrice   = 0.6
	WeightER      = 0.2
	WeightContent = 0.2
)

// Verdicts of the price per view.
const (
	VerdictGood   = "effective"
	VerdictEdge   = "on_the_edge"
	VerdictDear   = "expensive"
	VerdictNoGoal = "no_goal"
)

// Fact is what the post had on the 14th day.
type Fact struct {
	Views    float64 `bson:"views,omitempty"    json:"views,omitempty"`
	Likes    float64 `bson:"likes,omitempty"    json:"likes,omitempty"`
	Comments float64 `bson:"comments,omitempty" json:"comments,omitempty"`
	// Reactions says likes and comments were measured at all. Without it a
	// post nobody counted the likes of reads as one nobody liked, and its
	// zero drags its country's average engagement down with it.
	Reactions bool `bson:"reactions,omitempty" json:"reactions,omitempty"`
	// At is when the snapshot was taken — the 14th day, or when a person
	// typed the numbers in.
	At *time.Time `bson:"at,omitempty" json:"at,omitempty"`
	// Manual marks numbers a person entered, which the agent must not
	// overwrite.
	Manual bool `bson:"manual,omitempty" json:"manual,omitempty"`
}

// ERSnap is the pult's «знімок тільки для ER»: likes, comments and views of
// the same post read on one day, taken when the 14th day's fact has no
// reactions (hidden likes, a late check). It feeds engagement only — the
// views of the fact stay what they were.
type ERSnap struct {
	At       *time.Time `bson:"at,omitempty"       json:"at,omitempty"`
	Views    float64    `bson:"views,omitempty"    json:"views,omitempty"`
	Likes    float64    `bson:"likes,omitempty"    json:"likes,omitempty"`
	Comments float64    `bson:"comments,omitempty" json:"comments,omitempty"`
	// Reactions says likes or comments were read, as Fact.Reactions does.
	Reactions bool `bson:"reactions,omitempty" json:"reactions,omitempty"`
}

// DaySnap is the post as read on one day after publication — the pult's
// snaps.dN. The 14th day's views are the fact as well; the earlier days only
// show how the views grew, and none of them moves the cost or the score.
//
// Moved marks a snapshot carried over from the pult. The Instagram agent
// (T99c116e0) adds the days an ad has no snapshot for and never replaces a
// moved one: the pult read it on the day, and a later read is another number.
type DaySnap struct {
	Day       int        `bson:"day"                 json:"day"`
	At        *time.Time `bson:"at,omitempty"        json:"at,omitempty"`
	Views     float64    `bson:"views,omitempty"     json:"views,omitempty"`
	Likes     float64    `bson:"likes,omitempty"     json:"likes,omitempty"`
	Comments  float64    `bson:"comments,omitempty"  json:"comments,omitempty"`
	HasViews  bool       `bson:"has_views,omitempty" json:"hasViews,omitempty"`
	Reactions bool       `bson:"reactions,omitempty" json:"reactions,omitempty"`
	Moved     bool       `bson:"moved,omitempty"     json:"moved,omitempty"`
}

// Ad is one publication with one blogger.
type Ad struct {
	ID        string `bson:"_id"        json:"id"`
	BloggerID string `bson:"blogger_id" json:"bloggerId"`
	// Country is the blogger's at the time of planning: an ad is compared
	// with its own country's, and a blogger who moves must not rewrite
	// history.
	Country string `bson:"country,omitempty" json:"country,omitempty"`
	// Month is YYYY-MM, the month the ad belongs to for plan and fact.
	Month string `bson:"month" json:"month"`

	Stage string `bson:"stage"          json:"stage"`
	Kind  string `bson:"kind,omitempty" json:"kind,omitempty"`
	Deal  string `bson:"deal,omitempty" json:"deal,omitempty"`

	// PlanFrom and PlannedDate are the pult's «план: виставити з … по …»: the
	// days the blogger is to post in. PlannedDate is the end, the date every
	// older reader already knows; PlanWindow fills in a missing end.
	PlanFrom    *time.Time `bson:"plan_from,omitempty"    json:"planFrom,omitempty"`
	PlannedDate *time.Time `bson:"planned_date,omitempty" json:"plannedDate,omitempty"`
	PublishedAt *time.Time `bson:"published_at,omitempty" json:"publishedAt,omitempty"`
	PostURL     string     `bson:"post_url,omitempty"     json:"postUrl,omitempty"`
	// PubManual and URLManual mark the date and link a person entered: the
	// Instagram agent fills both itself and must leave a person's alone.
	PubManual bool `bson:"pub_manual,omitempty" json:"pubManual,omitempty"`
	URLManual bool `bson:"url_manual,omitempty" json:"urlManual,omitempty"`
	// BrandPage is the brand page the blogger is to tag; empty means the
	// default for the country (ExpectedPage).
	BrandPage string `bson:"brand_page,omitempty" json:"brandPage,omitempty"`

	// Price is the agreement in its original currency. A read converts the
	// quoted price at section rates; older ads carry just the fee in UAH.
	Price    float64 `bson:"price,omitempty"    json:"price,omitempty"`
	Currency string  `bson:"currency,omitempty" json:"currency,omitempty"`

	// Fee is what the blogger is paid, in UAH. Costs are taken as actually
	// paid, at the rate of the payment date (Z16, F2) — the conversion
	// happens where the payment is recorded, not here.
	Fee float64 `bson:"fee,omitempty" json:"fee,omitempty"`
	// BarterValue is goods given instead of a fee, at retail — the MVP added
	// it to the budget, and so do we.
	BarterValue float64 `bson:"barter_value,omitempty" json:"barterValue,omitempty"`

	// The parcel's side of the cost, in UAH, as 1C reported it.
	ShipmentID   string  `bson:"shipment_id,omitempty"   json:"shipmentId,omitempty"`
	GoodsCost    float64 `bson:"goods_cost,omitempty"    json:"goodsCost,omitempty"`
	BoxCost      float64 `bson:"box_cost,omitempty"      json:"boxCost,omitempty"`
	DeliveryCost float64 `bson:"delivery_cost,omitempty" json:"deliveryCost,omitempty"`
	// BlockSize is how many ads that parcel served. One parcel often carries
	// a month of work with one blogger, and charging it all to the first ad
	// would make that ad look ruinous and the rest free (Z9).
	BlockSize int `bson:"block_size,omitempty" json:"blockSize,omitempty"`

	ExpectedViews float64 `bson:"expected_views,omitempty" json:"expectedViews,omitempty"`
	Fact          Fact    `bson:"fact,omitempty"           json:"fact,omitempty"`
	// Snaps retain the original reading days, ordered by day.
	Snaps []DaySnap `bson:"snaps,omitempty" json:"snaps,omitempty"`
	// ERSnap stands in for the fact's reactions when it has none (ER).
	ERSnap *ERSnap `bson:"er_snap,omitempty" json:"erSnap,omitempty"`
	// ContentScore is the manager's 1–5 for the content itself.
	ContentScore float64 `bson:"content_score,omitempty" json:"contentScore,omitempty"`
	// Payment is 1C's word on paying for this ad: the document it stands on
	// and, once the money has left, the sum the cost is taken from.
	Payment      *AdPayment `bson:"payment,omitempty"      json:"payment,omitempty"`
	WaitContent  string     `bson:"wait_content,omitempty"  json:"waitContent,omitempty"`
	ShareContent string     `bson:"share_content,omitempty" json:"shareContent,omitempty"`
	PromoSales   float64    `bson:"promo_sales,omitempty"  json:"promoSales,omitempty"`
	PromoProfit  float64    `bson:"promo_profit,omitempty"  json:"promoProfit,omitempty"`
	Note         string     `bson:"note,omitempty"          json:"note,omitempty"`
	// Promo is the pult's «Промокод / посилання» on the ad, for reference:
	// the code sales are counted by is the blogger's own (C9). PromoResult
	// is «Промокод — результат», orders and sum as the manager wrote them.
	Promo       string `bson:"promo,omitempty"        json:"promo,omitempty"`
	PromoResult string `bson:"promo_result,omitempty" json:"promoResult,omitempty"`

	// The pult's «Реферальна система» block. RefOn is the switch as a
	// person set it; absent, IsReferral reads it off the deal and the
	// fields. PromoSales and PromoProfit are its sales and gross profit.
	RefOn     *bool      `bson:"ref_on,omitempty"      json:"refOn,omitempty"`
	RefMin    float64    `bson:"ref_min,omitempty"     json:"refMin,omitempty"`
	RefFrom   *time.Time `bson:"ref_from,omitempty"    json:"refFrom,omitempty"`
	RefTo     *time.Time `bson:"ref_to,omitempty"      json:"refTo,omitempty"`
	RefPaidAt *time.Time `bson:"ref_paid_at,omitempty" json:"refPaidAt,omitempty"`

	// «Матеріали й відправка»: what went out and the tracking number, as
	// typed. A parcel ordered through the portal carries its own (comex).
	Materials string `bson:"materials,omitempty" json:"materials,omitempty"`
	TTN       string `bson:"ttn,omitempty"       json:"ttn,omitempty"`
	// SourceID is the MVP's id of the integration this ad was moved from. It
	// is what a repeated transfer finds the ad by: blogger, month and date
	// cannot tell apart a package of reels agreed for the same day.
	SourceID string `bson:"source_id,omitempty" json:"sourceId,omitempty"`

	// A package (the pult's pkgKey): ads agreed with one blogger for one
	// price, created together. PackageID is the first ad's id, carried by
	// every ad of it; the planned count, the agreement price, «at least one»
	// and how long the page is watched live on each, as in the pult.
	PackageID       string     `bson:"package_id,omitempty"      json:"packageId,omitempty"`
	PackagePlanned  int        `bson:"package_planned,omitempty" json:"packagePlanned,omitempty"`
	PackageCurrency string     `bson:"package_currency,omitempty" json:"packageCurrency,omitempty"`
	PackageTotal    *float64   `bson:"package_total,omitempty"   json:"packageTotal,omitempty"`
	MinOne          bool       `bson:"min_one,omitempty"         json:"minOne,omitempty"`
	WatchUntil      *time.Time `bson:"watch_until,omitempty"     json:"watchUntil,omitempty"`
	// Extra marks an ad beyond the package's plan (the pult's extraOf). It
	// waits for a decision and shares the price only once confirmed.
	Extra      bool       `bson:"extra,omitempty"       json:"extra,omitempty"`
	ExtraState string     `bson:"extra_state,omitempty" json:"extraState,omitempty"`
	ExtraAt    *time.Time `bson:"extra_at,omitempty"    json:"extraAt,omitempty"`
	ExtraBy    string     `bson:"extra_by,omitempty"    json:"extraBy,omitempty"`

	// MovedFrom is the month the ad was planned in before it moved to
	// Month (MovedMark); that month shows it as a grey row and counts it
	// nowhere.
	MovedFrom string     `bson:"moved_from,omitempty" json:"movedFrom,omitempty"`
	MovedAt   *time.Time `bson:"moved_at,omitempty"   json:"movedAt,omitempty"`

	// TagPage is the brand page the blogger tagged, as the pult's tracker
	// wrote it («brand, brand.world»). PageOK is «Вирішено» on the
	// page flag, for the flag as it read then (PageIssue.Sig).
	TagPage string    `bson:"tag_page,omitempty" json:"tagPage,omitempty"`
	PageOK  *Resolved `bson:"page_ok,omitempty"  json:"pageOk,omitempty"`

	CreatedAt time.Time  `bson:"created_at"           json:"createdAt"`
	CreatedBy string     `bson:"created_by,omitempty" json:"createdBy,omitempty"`
	UpdatedAt *time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// Live reports whether the ad still counts: a cancelled one is kept for the
// record and counted nowhere.
func (a Ad) Live() bool { return a.Stage != StageCanceled }

// Out reports whether the ad has been published.
func (a Ad) Out() bool { return a.Stage == StagePublished || a.Stage == StageEvaluated }

// ParcelShare is this ad's share of the parcel: goods at cost, the box and
// the delivery, divided between the ads the parcel served.
func (a Ad) ParcelShare() float64 {
	total := a.GoodsCost + a.BoxCost + a.DeliveryCost
	if total == 0 {
		return 0
	}
	n := a.BlockSize
	if n < 1 {
		n = 1
	}
	return total / float64(n)
}

// Cost adds the fee, retail barter value and parcel share in one currency.
// Reports pass the calculation copy from adsInBase.
//
// Once 1C says the money has left, the paid sum replaces the planned fee:
// costs are counted as actually paid (Z16). The fee is left as it was, so
// the plan it was part of stays readable beside what really happened.
func (a Ad) Cost() float64 {
	return a.adCost() + a.ParcelShare()
}

func (a Ad) adCost() float64 {
	fee := a.Fee
	if a.Payment != nil && a.Payment.Paid && a.Payment.PaidUAH > 0 {
		fee = a.Payment.PaidUAH
	}
	return fee + a.BarterValue
}

// LiveViews is the pult's «зараз … — ще ростуть»: the views of the latest
// snapshot while the ad has no fact yet, zero once it has one.
func (a Ad) LiveViews() float64 {
	if a.Fact.Views > 0 {
		return 0
	}
	for i := len(a.Snaps) - 1; i >= 0; i-- {
		if a.Snaps[i].HasViews {
			return a.Snaps[i].Views
		}
	}
	return 0
}

// Paid reports whether 1C has confirmed the money left.
func (a Ad) Paid() bool { return a.Payment != nil && a.Payment.Paid }

// EvalDate is the configured assessment date after publication.
func (a Ad) EvalDate(s RulesSettings) *time.Time {
	if a.PublishedAt == nil {
		return nil
	}
	t := a.PublishedAt.AddDate(0, 0, s.EvalDays)
	return &t
}

// FactReady reports whether the assessment date has passed by `now`.
func (a Ad) FactReady(now time.Time, s RulesSettings) bool {
	d := a.EvalDate(s)
	return d != nil && !now.Before(*d)
}

// Measured reports whether the fact carries likes and comments. A fact saved
// before the flag existed counts as measured when it has any: a non-zero
// count was certainly read off the post.
func (f Fact) Measured() bool {
	return f.Reactions || f.Likes+f.Comments > 0
}

// engagement is what ER is computed from: the 14th day's likes, comments
// and views when the reactions were counted, else the ER snapshot's — the
// pult's erOf. fromSnap tells which; ok is false when neither has them.
func (a Ad) engagement() (react, views float64, fromSnap, ok bool) {
	if a.Fact.Views > 0 && a.Fact.Measured() {
		return a.Fact.Likes + a.Fact.Comments, a.Fact.Views, false, true
	}
	if s := a.ERSnap; s != nil && s.Views > 0 && s.Reactions {
		return s.Likes + s.Comments, s.Views, true, true
	}
	return 0, 0, false, false
}

// ER is engagement in percent, and whether it can be trusted: no counted
// reactions give no engagement at all, and above ERBad the numbers are
// wrong, not brilliant.
func (a Ad) ER() (float64, bool) {
	react, views, _, ok := a.engagement()
	if !ok {
		return 0, false
	}
	er := react / views * 100
	if er > ERBad {
		return er, false
	}
	return er, true
}

// ERFromSnap reports whether ER comes from the ER snapshot.
func (a Ad) ERFromSnap() bool {
	_, _, snap, ok := a.engagement()
	return ok && snap
}

// PlanCPV is the price per view we expected to pay.
func (a Ad) PlanCPV() (float64, bool) {
	cost := a.Cost()
	if !(cost > 0) || a.ExpectedViews <= 0 {
		return 0, false
	}
	return cost / a.ExpectedViews, true
}

// FactCPV is the price per view we actually paid, on the 14th day's views.
func (a Ad) FactCPV() (float64, bool) {
	cost := a.Cost()
	if !(cost > 0) || a.Fact.Views <= 0 {
		return 0, false
	}
	return cost / a.Fact.Views, true
}

// CPM is the price of a thousand views — the number the market quotes.
func (a Ad) CPM() (float64, bool) {
	cpv, ok := a.FactCPV()
	return cpv * 1000, ok
}

// Targets are what one ad is measured against: the country's planned price
// per view, the plan's own goal, and the country's average engagement.
type Targets struct {
	// PlannedCPV is Σ cost ÷ Σ expected views over the month's ads in that
	// country — what the team planned to pay, not what it hoped for.
	PlannedCPV float64
	// GoalCPV comes from the month's plan (budget ÷ reach, else the row's
	// cpv, else the configured fallback).
	GoalCPV float64
	// ER is the country's average engagement.
	ER float64
}

// PlannedCPV computes Σ cost ÷ Σ expected views over the ads given (the
// month's live ads of one country that have both a cost and an expectation).
func PlannedCPV(ads []Ad) float64 {
	var cost, views float64
	for _, a := range ads {
		if !a.Counted() {
			continue
		}
		c := a.Cost()
		if !(c > 0) || a.ExpectedViews <= 0 {
			continue
		}
		cost += c
		views += a.ExpectedViews
	}
	if views <= 0 {
		return 0
	}
	return cost / views
}

// FactCPVOf is the weighted price per view of a set of ads: the money spent
// divided by the views bought. It is not the average of their prices — an ad
// with a hundred views would otherwise weigh as much as one with a million.
func FactCPVOf(ads []Ad) (float64, bool) {
	var cost, views float64
	for _, a := range ads {
		if !a.Counted() || a.Fact.Views <= 0 {
			continue
		}
		c := a.Cost()
		if !(c > 0) {
			continue
		}
		cost += c
		views += a.Fact.Views
	}
	if views <= 0 {
		return 0, false
	}
	return cost / views, true
}

// GoalCPV reads the month's goal for a country out of its plan: the budget
// per planned view, the row's own price goal, or the default.
func GoalCPV(plan Plan, country string, s RulesSettings) float64 {
	row, ok := plan.Rows[country]
	if math.IsNaN(row.Budget) || row.Budget <= 0 && math.IsNaN(row.CPV) {
		return math.NaN()
	}
	switch {
	case ok && row.Reach > 0 && row.Budget > 0:
		return s.amount(row.Budget, plan.Currency) / row.Reach
	case ok && row.CPV > 0:
		return s.amount(row.CPV, plan.Currency)
	}
	return s.amount(s.DefaultCPV, "UAH")
}

// CountryER averages engagement over a country's ads: the ad's month and the
// two before it, and when that is fewer than three ads, everything there is.
// It is weighted — Σ(likes + comments) ÷ Σ views — for the same reason.
func CountryER(ads []Ad, month string) float64 {
	window := monthsBack(month, 2)
	inWindow := make([]Ad, 0, len(ads))
	all := make([]Ad, 0, len(ads))
	for _, a := range ads {
		if !a.Counted() {
			continue
		}
		if _, ok := a.ER(); !ok {
			continue
		}
		all = append(all, a)
		if window[a.Month] {
			inWindow = append(inWindow, a)
		}
	}
	use := inWindow
	if len(use) < 3 {
		use = all
	}
	var react, views float64
	for _, a := range use {
		r, v, _, _ := a.engagement()
		react += r
		views += v
	}
	if views <= 0 {
		return 0
	}
	return react / views * 100
}

// monthsBack returns the month and the n months before it, as a set.
func monthsBack(month string, n int) map[string]bool {
	out := map[string]bool{month: true}
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return out
	}
	for i := 1; i <= n; i++ {
		out[t.AddDate(0, -i, 0).Format("2006-01")] = true
	}
	return out
}

// ScorePart is one component of the score, as the "why this score" panel
// shows it: what it measured, how many points out of how many.
type ScorePart struct {
	Key    string  `json:"key"`
	Points float64 `json:"points"`
	Max    float64 `json:"max"`
	// Detail carries the comparison in words the screen can translate:
	// the percentage above or below the reference.
	Detail string `json:"detail,omitempty"`
}

// Score is the ad's 0–10 and what it is made of.
type Score struct {
	Value float64     `json:"value"`
	Parts []ScorePart `json:"parts,omitempty"`
	// Preliminary marks a score with no content mark yet (the MVP's «≈»).
	Preliminary bool `json:"preliminary,omitempty"`
	// Why is empty when the score could be computed; otherwise it names
	// what is missing, so the screen never shows a bare dash.
	Why string `json:"why,omitempty"`
}

// Reasons a score cannot be given.
const (
	NoFact     = "no_fact"
	NoCost     = "no_cost"
	NoExpected = "no_expected"
	NoCountry  = "no_country_plan"
	// NotAd is an integration that is not an advert: it is never graded.
	NotAd = "not_ad"
)

// ScoreOf grades one ad out of 10 against its country's own numbers: the
// price per view against what the country planned to pay, engagement against
// the country's average, and the content mark. A component nobody can
// measure is left out and the weights of the rest are re-normalised, rather
// than counted as zero — a missing content mark is not a bad one.
func ScoreOf(a Ad, t Targets) Score {
	switch {
	case !a.IsAd():
		return Score{Why: NotAd}
	case a.Fact.Views <= 0:
		return Score{Why: NoFact}
	case !(a.Cost() > 0):
		return Score{Why: NoCost}
	case a.ExpectedViews <= 0:
		return Score{Why: NoExpected}
	case t.PlannedCPV <= 0:
		return Score{Why: NoCountry}
	}

	factCPV, _ := a.FactCPV()
	var sum, weights float64
	var parts []ScorePart

	price := math.Min(100, t.PlannedCPV/factCPV*100)
	sum += price * WeightPrice
	weights += WeightPrice
	parts = append(parts, ScorePart{
		Key: "price", Points: round1(price * WeightPrice / 10), Max: round1(WeightPrice * 10),
		Detail: pctAgainst(factCPV, t.PlannedCPV),
	})

	preliminary := true
	if er, ok := a.ER(); ok && t.ER > 0 {
		p := math.Min(100, er/t.ER*100)
		sum += p * WeightER
		weights += WeightER
		parts = append(parts, ScorePart{
			Key: "er", Points: round1(p * WeightER / 10), Max: round1(WeightER * 10),
			// Engagement reads as "above or below the country's average",
			// the opposite way round from the price: more is better.
			Detail: pctAgainst(er, t.ER),
		})
	}
	if a.ContentScore > 0 {
		p := a.ContentScore / 5 * 100
		sum += p * WeightContent
		weights += WeightContent
		parts = append(parts, ScorePart{
			Key: "content", Points: round1(p * WeightContent / 10), Max: round1(WeightContent * 10),
		})
		preliminary = false
	}

	return Score{Value: round1(sum / weights / 10), Parts: parts, Preliminary: preliminary}
}

// Verdict grades the price per view against the month's goal.
func Verdict(a Ad, goalCPV float64, s RulesSettings) string {
	cpv, ok := a.FactCPV()
	if !ok {
		return ""
	}
	if !(goalCPV > 0) {
		return VerdictNoGoal
	}
	switch r := cpv / goalCPV; {
	case r <= 1:
		return VerdictGood
	case r <= 1+float64(s.WarnPct)/100:
		return VerdictEdge
	default:
		return VerdictDear
	}
}

// Brand pages an ad may ask the blogger to tag (BRAND_PAGES in the pult).
// SetBrandPages sets them once from the config, before anything is served.
var (
	PageMain  = "brand"
	PageWorld = "brand.world"
)

// SetBrandPages sets the brand pages, with or without the @. An empty value
// keeps the default.
func SetBrandPages(main, world string) {
	if p := strings.TrimPrefix(strings.TrimSpace(main), "@"); p != "" {
		PageMain = p
	}
	if p := strings.TrimPrefix(strings.TrimSpace(world), "@"); p != "" {
		PageWorld = p
	}
}

// KnownBrandPage reports whether s is a brand page ("" means the default).
func KnownBrandPage(s string) bool {
	switch s {
	case "", PageMain, PageWorld:
		return true
	}
	return false
}

// ExpectedPage is the page the blogger has to tag: the one picked on the ad,
// else PageMain for a Ukrainian blogger and PageWorld for anyone
// else (marketing lead, 02.11.2026). Empty while the ad has no country.
func ExpectedPage(a Ad) string {
	switch {
	case a.BrandPage != "":
		return a.BrandPage
	case a.Country == "UA":
		return PageMain
	case a.Country != "":
		return PageWorld
	}
	return ""
}

// PlanWindow is «план: виставити з … по …»: the dates set on the ad, and
// where one is missing the ad's month — from its first day to its last
// (marketing lead, 03.11.2026). Both nil when there is neither a date nor a month.
func PlanWindow(a Ad) (from, to *time.Time) {
	from, to = a.PlanFrom, a.PlannedDate
	m, err := time.Parse("2006-01", a.Month)
	if err != nil {
		return from, to
	}
	if from == nil {
		f := m.UTC()
		from = &f
	}
	if to == nil {
		t := m.AddDate(0, 1, -1).UTC()
		to = &t
	}
	return from, to
}

// ReconcileFee keeps the fee in step with the price typed in the card. A
// price in hryvnias is the fee: whichever of the two was changed carries the
// other along (the card types the price, the table the fee). A price in
// another currency stays in the currency of the agreement until the read.
func ReconcileFee(prevPrice, fee, price float64, currency string) (newFee, newPrice float64) {
	if currency != "" && currency != "UAH" {
		return fee, price
	}
	if price != prevPrice {
		return price, price
	}
	return fee, fee
}

// NormPostURL trims a pasted link and gives it a scheme when it has none,
// as the pult does: «instagram.com/reel/…» opens as a page, not a path.
func NormPostURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	return "https://" + strings.TrimLeft(s, "/")
}

// Referral is what a referral ad owes the blogger.
type Referral struct {
	Sales float64 `json:"sales"`
	Bonus float64 `json:"bonus"`
	Min   float64 `json:"min"`
	// Pay is the larger of the bonus and the minimum.
	Pay float64 `json:"pay"`
	// Due is the payment deadline, nil while the ad has no date at all.
	Due  *time.Time `json:"due,omitempty"`
	Paid bool       `json:"paid,omitempty"`
	// PaidAt is the day it was paid, nil when 1C confirmed it without one.
	PaidAt *time.Time `json:"paidAt,omitempty"`
	// Status is where the payment stands on the day of the read.
	Status string `json:"status,omitempty"`
}

// Where a referral payment stands.
const (
	ReferralPaid    = "paid"
	ReferralLate    = "late"
	ReferralWaiting = "waiting"
)

// StatusAt says where the payment stands on the day of now: late is the day
// after the deadline, not the deadline itself.
func (r Referral) StatusAt(now time.Time) string {
	switch {
	case r.Paid:
		return ReferralPaid
	case r.Due != nil && dayOf(*r.Due).Before(dayOf(now)):
		return ReferralLate
	}
	return ReferralWaiting
}

// IsReferral reports whether the ad runs on the referral terms — the pult's
// isRef: a referral deal, the card's switch on, or sales already counted.
func IsReferral(a Ad) bool {
	return a.Deal == DealReferral || (a.RefOn != nil && *a.RefOn) || a.PromoSales > 0
}

// RefShown is the position of the card's «Реферальна система: Так / Ні»: the
// switch as a person set it, else on when anything of the block is filled.
func RefShown(a Ad) bool {
	if a.RefOn != nil {
		return *a.RefOn
	}
	return a.Deal == DealReferral || a.PromoProfit != 0 || a.RefMin > 0 || a.RefPaidAt != nil || a.RefFrom != nil
}

// ReferralOf computes the referral payment (the pult's refCalc). On a
// referral deal the ad's payment in 1C is this payment, so 1C's word marks it
// paid (F1); on any other deal 1C paid the fee, which says nothing of it.
func ReferralOf(a Ad, s RulesSettings) (Referral, bool) {
	if !IsReferral(a) {
		return Referral{}, false
	}
	r := Referral{Sales: a.PromoSales, Min: a.RefMin, Paid: a.RefPaidAt != nil, PaidAt: a.RefPaidAt}
	if a.Deal == DealReferral && a.Paid() {
		r.Paid = true
		if a.Payment.PaidAt != nil {
			r.PaidAt = a.Payment.PaidAt
		}
	}
	r.Bonus = r.Sales * s.RefPct / 100
	r.Pay = math.Max(r.Bonus, r.Min)
	start := a.PublishedAt
	if start == nil {
		start = a.PlannedDate
	}
	if start != nil {
		d := start.AddDate(0, 0, s.RefPayDays)
		r.Due = &d
	}
	return r, true
}

// ROMI is the return on one ad for a referral deal: the gross profit its
// promo code brought, against what the ad cost.
func ROMI(a Ad) (float64, bool) {
	cost := a.Cost()
	if !(cost > 0) || a.PromoProfit == 0 {
		return 0, false
	}
	return (a.PromoProfit - cost) / cost * 100, true
}

// pctAgainst says how far `value` sits from `reference`, in whole percent;
// negative is cheaper (or lower) than the reference.
func pctAgainst(value, reference float64) string {
	if reference <= 0 {
		return ""
	}
	diff := (value - reference) / reference * 100
	return trimNum(math.Round(diff)) + "%"
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// SortAds puts the newest first by the date that matters: when it came out,
// else when it was meant to, else its month.
func SortAds(ads []Ad) {
	sort.SliceStable(ads, func(i, j int) bool {
		return adDate(ads[i]).After(adDate(ads[j]))
	})
}

func adDate(a Ad) time.Time {
	switch {
	case a.PublishedAt != nil:
		return *a.PublishedAt
	case a.PlannedDate != nil:
		return *a.PlannedDate
	}
	t, err := time.Parse("2006-01", a.Month)
	if err != nil {
		return time.Time{}
	}
	return t
}

// NormMonthOf reads a month out of a date, for an ad that has one.
func NormMonthOf(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01")
}

// KnownStage reports whether s is a stage the module understands.
func KnownStage(s string) bool {
	return slices.Contains(Stages, strings.TrimSpace(s))
}

// KnownWait reports whether s is a «Чекаємо контент» answer ("" = not decided).
func KnownWait(s string) bool {
	switch s {
	case "", WaitYes, WaitNo:
		return true
	}
	return false
}

// KnownShare reports whether s is a «Share content» answer ("" = ShareNo).
func KnownShare(s string) bool {
	switch s {
	case "", ShareNo, ShareYes, ShareNA:
		return true
	}
	return false
}

// Share is the ad's «Share content», ShareNo when none was set.
func (a Ad) Share() string {
	if a.ShareContent == "" {
		return ShareNo
	}
	return a.ShareContent
}

// ShareAfterContent is the pult's rule between the content mark and sharing:
// weak content (1–3) is not shared, and good content (4–5) that was marked
// «not shared» goes back to «not yet». No mark leaves the share as it is.
func ShareAfterContent(score float64, share string) string {
	switch {
	case score > 0 && score <= 3:
		return ShareNA
	case score >= 4 && share == ShareNA:
		return ShareNo
	}
	return share
}

// KnownDeal reports whether s is a kind of deal ("" means not set).
func KnownDeal(s string) bool {
	switch strings.TrimSpace(s) {
	case "", DealPayment, DealBarter, DealReferral:
		return true
	}
	return false
}

// DynMonth is one column of the «Динаміка» block: what a country's
// published ads came to in one month. Clean numbers only — no plan, no
// percentages, no scores: the pult's rule (marketing lead, 25.10.2026).
type DynMonth struct {
	Month    string  `json:"month,omitempty"`
	Ads      int     `json:"ads"`
	Bloggers int     `json:"bloggers"`
	Views    float64 `json:"views"`
	Spent    money   `json:"spent"`
	// CPV is the weighted price per view (FactCPVOf); absent while no ad
	// of the month has both a cost and its 14th-day views.
	CPV *float64 `json:"cpv,omitempty"`
}

// DynamicsWindow is the months the block covers: the chosen one and the
// eleven before it, oldest first.
func DynamicsWindow(month string) []string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return nil
	}
	out := make([]string, 0, 12)
	for i := 11; i >= 0; i-- {
		out = append(out, t.AddDate(0, -i, 0).Format("2006-01"))
	}
	return out
}

// Dynamics sums one country's published ads by month over the window
// ending at `month`. A month with no published ad is left out, as the pult
// leaves it out; the total is over the whole window.
func Dynamics(ads []Ad, country, month string) ([]DynMonth, DynMonth) {
	window := DynamicsWindow(month)
	in := make(map[string]bool, len(window))
	for _, m := range window {
		in[m] = true
	}
	by := map[string][]Ad{}
	var all []Ad
	for _, a := range ads {
		if !a.Counted() || !a.Out() || !in[a.Month] || NormCountry(a.Country) != country {
			continue
		}
		by[a.Month] = append(by[a.Month], a)
		all = append(all, a)
	}
	rows := []DynMonth{}
	for _, m := range window {
		if len(by[m]) > 0 {
			rows = append(rows, dynOf(m, by[m]))
		}
	}
	return rows, dynOf("", all)
}

func dynOf(month string, ads []Ad) DynMonth {
	d := DynMonth{Month: month, Ads: len(ads)}
	bloggers := map[string]bool{}
	for _, a := range ads {
		bloggers[a.BloggerID] = true
		d.Views += a.Fact.Views
		d.Spent += money(a.Cost())
	}
	d.Bloggers = len(bloggers)
	if cpv, ok := FactCPVOf(ads); ok {
		d.CPV = &cpv
	}
	return d
}

// DynamicsCountries is who the block can be about when the filter says
// «all countries»: every country with a published ad in the window, sorted.
func DynamicsCountries(ads []Ad, month string) []string {
	in := map[string]bool{}
	for _, m := range DynamicsWindow(month) {
		in[m] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, a := range ads {
		c := NormCountry(a.Country)
		if c == "" || seen[c] || !a.Counted() || !a.Out() || !in[a.Month] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// DynamicsCountry is the country the block is about: the screen's filter as
// given; without one, the user's last pick if it has published ads in the
// window, else the first country that does ("" when none has).
func DynamicsCountry(filter, prefer string, countries []string) string {
	if c := NormCountry(filter); c != "" {
		return c
	}
	if p := NormCountry(prefer); p != "" && slices.Contains(countries, p) {
		return p
	}
	if len(countries) > 0 {
		return countries[0]
	}
	return ""
}

// TotalRow is one ad of the table as its totals see it: the ad, the score
// gradeAds gave it, and whether its blogger has a promo code.
type TotalRow struct {
	Ad       Ad
	Score    Score
	HasPromo bool
}

// AdTotals is the «Разом» row under «Хто робить рекламу / звіт»: what the
// live ads of the table come to, column by column, as the pult adds them up.
type AdTotals struct {
	Bloggers int `json:"bloggers"`
	Ads      int `json:"ads"`
	Out      int `json:"out"`
	// Fee is Σ «Ціна реклами», Cost Σ «Загальна ціна».
	Fee      money   `json:"fee"`
	Cost     money   `json:"cost"`
	Expected float64 `json:"expected"`
	// FactViews is Σ the 14th day's views over WithFact ads, and
	// FactExpected what those same ads were expected to bring.
	FactViews    float64        `json:"factViews"`
	FactExpected float64        `json:"factExpected"`
	WithFact     int            `json:"withFact"`
	ER           *float64       `json:"er,omitempty"`
	PlanCPV      *float64       `json:"planCpv,omitempty"`
	FactCPV      *float64       `json:"factCpv,omitempty"`
	Stages       map[string]int `json:"stages"`
	WaitYes      int            `json:"waitYes"`
	WaitNo       int            `json:"waitNo"`
	ContentAvg   *float64       `json:"contentAvg,omitempty"`
	Contented    int            `json:"contented"`
	ScoreAvg     *float64       `json:"scoreAvg,omitempty"`
	Scored       int            `json:"scored"`
	ShareYes     int            `json:"shareYes"`
	ShareNA      int            `json:"shareNa"`
	Promo        int            `json:"promo"`
	Sales        float64        `json:"sales"`
	Paid         int            `json:"paid"`
}

// Totals adds up the table's live ads. The prices and the engagement are
// weighted (Σ money ÷ Σ views, Σ reactions ÷ Σ views), the marks are plain
// means over the ads that have one, as the pult computes them.
func Totals(rows []TotalRow) *AdTotals {
	t := &AdTotals{Stages: map[string]int{}}
	bloggers := map[string]bool{}
	var planCost, planViews, factCost, factViews, react, erViews, content, score float64
	for _, r := range rows {
		a := r.Ad
		if !a.Counted() {
			continue
		}
		t.Ads++
		bloggers[NormCountry(a.Country)+"|"+a.BloggerID] = true
		t.Stages[a.Stage]++
		if a.Out() {
			t.Out++
		}
		cost := a.Cost()
		t.Fee += money(math.Max(0, a.Fee))
		t.Cost += money(math.Max(0, cost))
		t.Expected += math.Max(0, a.ExpectedViews)
		if a.Fact.Views > 0 {
			t.WithFact++
			t.FactViews += a.Fact.Views
			t.FactExpected += math.Max(0, a.ExpectedViews)
			if cost > 0 {
				factCost += cost
				factViews += a.Fact.Views
			}
		}
		if cost > 0 && a.ExpectedViews > 0 {
			planCost += cost
			planViews += a.ExpectedViews
		}
		if _, ok := a.ER(); ok {
			rr, v, _, _ := a.engagement()
			react += rr
			erViews += v
		}
		switch a.WaitContent {
		case WaitYes:
			t.WaitYes++
		case WaitNo:
			t.WaitNo++
		}
		if a.ContentScore > 0 {
			t.Contented++
			content += a.ContentScore
		}
		if r.Score.Why == "" && len(r.Score.Parts) > 0 {
			t.Scored++
			score += r.Score.Value
		}
		switch a.Share() {
		case ShareYes:
			t.ShareYes++
		case ShareNA:
			t.ShareNA++
		}
		if r.HasPromo {
			t.Promo++
		}
		t.Sales += math.Max(0, a.PromoSales)
		if a.Paid() {
			t.Paid++
		}
	}
	t.Bloggers = len(bloggers)
	ratio := func(num, den, scale float64) *float64 {
		if den <= 0 {
			return nil
		}
		v := num / den * scale
		return &v
	}
	t.ER = ratio(react, erViews, 100)
	t.PlanCPV = ratio(planCost, planViews, 1)
	t.FactCPV = ratio(factCost, factViews, 1)
	t.ContentAvg = ratio(content, float64(t.Contented), 1)
	t.ScoreAvg = ratio(score, float64(t.Scored), 1)
	return t
}

// Track states, the screen's i18n keys.
const (
	TrackCancelled     = "cancelled"
	TrackNotAd         = "not_ad"
	TrackEvaluated     = "evaluated"
	TrackEvaluatedNone = "evaluated_none"
	TrackWaitResult    = "wait_result"
	TrackDay           = "day"
	TrackNoPubDate     = "no_pub_date"
	TrackNoDate        = "no_date"
	TrackNoDateYet     = "no_date_yet"
	TrackMonthOver     = "month_over"
	TrackSearching     = "searching"
	TrackSearchMonth   = "searching_month"
	TrackFrom          = "will_search"
	TrackOverdue       = "overdue"
)

// Track is the ad's publication state. Tone is the pill's colour in the
// pult's words: ok, warn, bad, acc or empty.
type Track struct {
	State string     `json:"state"`
	Tone  string     `json:"tone,omitempty"`
	Day   int        `json:"day,omitempty"`
	Of    int        `json:"of,omitempty"`
	Late  int        `json:"late,omitempty"`
	From  *time.Time `json:"from,omitempty"`
}

// TrackOf reads the ad's publication state on `now`, the verdict being the
// one its price per view earned (Verdict).
func TrackOf(a Ad, verdict string, now time.Time, s RulesSettings) Track {
	today := dayOf(now)
	switch {
	case a.Stage == StageCanceled:
		return Track{State: TrackCancelled}
	case !a.IsAd() && !a.Out():
		return Track{State: TrackNotAd}
	case a.Stage == StageEvaluated:
		switch verdict {
		case "":
			return Track{State: TrackEvaluatedNone, Tone: "warn"}
		case VerdictGood:
			return Track{State: TrackEvaluated, Tone: "ok"}
		case VerdictEdge:
			return Track{State: TrackEvaluated, Tone: "warn"}
		case VerdictDear:
			return Track{State: TrackEvaluated, Tone: "bad"}
		}
		return Track{State: TrackEvaluated}
	case a.Out() && a.PublishedAt != nil:
		d := max(0, daysBetween(dayOf(*a.PublishedAt), today))
		if d >= s.EvalDays {
			return Track{State: TrackWaitResult, Tone: "warn", Day: d}
		}
		return Track{State: TrackDay, Tone: "ok", Day: d, Of: s.EvalDays}
	case a.Out():
		return Track{State: TrackNoPubDate, Tone: "warn"}
	}
	if a.PlannedDate == nil && a.PlanFrom == nil {
		m, err := time.Parse("2006-01", a.Month)
		if err != nil {
			return Track{State: TrackNoDate}
		}
		if today.Before(m) {
			return Track{State: TrackNoDateYet, From: &m}
		}
		end := m.AddDate(0, 1, -1)
		if daysBetween(end, today) > s.GraceDays {
			return Track{State: TrackMonthOver, Tone: "bad"}
		}
		return Track{State: TrackSearchMonth, Tone: "acc"}
	}
	from, to := PlanWindow(a)
	start := dayOf(*to).AddDate(0, 0, -s.StartDays)
	if a.PlanFrom != nil {
		start = dayOf(*from)
	}
	if today.Before(start) {
		return Track{State: TrackFrom, From: &start}
	}
	if late := daysBetween(dayOf(*to), today); late > s.GraceDays {
		return Track{State: TrackOverdue, Tone: "bad", Late: late}
	}
	return Track{State: TrackSearching, Tone: "acc", From: &start}
}

// LateDays is how many days the post is past the plan's end and still not
// out (the pult's lateIssue); zero when it isn't late.
func LateDays(a Ad, now time.Time) int {
	if a.PublishedAt != nil || !a.Live() || a.Out() || !a.IsAd() {
		return 0
	}
	_, to := PlanWindow(a)
	if to == nil {
		return 0
	}
	return max(0, daysBetween(dayOf(*to), dayOf(now)))
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}
