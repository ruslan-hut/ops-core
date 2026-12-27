package influence

import (
	"math"
	"slices"
	"testing"
	"time"
)

func day(s string) *time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	t = t.UTC()
	return &t
}

func near(got, want float64) bool { return math.Abs(got-want) < 0.0001 }

// The parcel is split equally between the ads it served: charging it all to
// the first would make that one look ruinous and the rest free (Z9).
func TestCostSharesTheParcel(t *testing.T) {
	ad := Ad{Fee: 3000, GoodsCost: 800, BoxCost: 100, DeliveryCost: 300, BlockSize: 2}

	if got := ad.ParcelShare(); !near(got, 600) {
		t.Errorf("parcel share = %v, want 600", got)
	}
	if got := ad.Cost(); !near(got, 3600) {
		t.Errorf("cost = %v, want 3600", got)
	}

	// A parcel with no block size is one ad's.
	single := Ad{Fee: 1000, GoodsCost: 500, BlockSize: 0}
	if got := single.Cost(); !near(got, 1500) {
		t.Errorf("cost = %v, want 1500", got)
	}
	// Barter counts as money: it is goods the company gave up.
	barter := Ad{BarterValue: 2000, GoodsCost: 400, BlockSize: 1}
	if got := barter.Cost(); !near(got, 2400) {
		t.Errorf("cost = %v, want 2400", got)
	}
}

// The fact is taken on the 14th day and fixed there (Z16).
func TestEvalDate(t *testing.T) {
	ad := Ad{PublishedAt: day("2026-09-01")}

	got := ad.EvalDate(DefaultRulesSettings())
	if got == nil || got.Format(time.DateOnly) != "2026-09-15" {
		t.Fatalf("eval date = %v, want 2026-09-15", got)
	}
	if ad.FactReady(*day("2026-09-14"), DefaultRulesSettings()) {
		t.Error("the 13th day is not the 14th")
	}
	if !ad.FactReady(*day("2026-09-15"), DefaultRulesSettings()) {
		t.Error("the 14th day is ready")
	}
	if (Ad{}).EvalDate(DefaultRulesSettings()) != nil {
		t.Error("an unpublished ad has no evaluation date")
	}
}

func TestCPV(t *testing.T) {
	ad := Ad{Fee: 3000, BlockSize: 1, ExpectedViews: 30000, Fact: Fact{Views: 20000}}

	plan, ok := ad.PlanCPV()
	if !ok || !near(plan, 0.1) {
		t.Errorf("plan cpv = %v (%v), want 0.1", plan, ok)
	}
	fact, ok := ad.FactCPV()
	if !ok || !near(fact, 0.15) {
		t.Errorf("fact cpv = %v (%v), want 0.15", fact, ok)
	}
	cpm, _ := ad.CPM()
	if !near(cpm, 150) {
		t.Errorf("cpm = %v, want 150", cpm)
	}
	if _, ok := (Ad{Fee: 100}).FactCPV(); ok {
		t.Error("no views, no fact price")
	}
	if _, ok := (Ad{Fact: Fact{Views: 100}}).FactCPV(); ok {
		t.Error("no cost, no fact price")
	}
}

// Above 50% the numbers are wrong, not brilliant: such an ad counts for
// neither the score nor the country's average (PF-052).
func TestERRejectsImpossibleNumbers(t *testing.T) {
	good := Ad{Fact: Fact{Views: 1000, Likes: 80, Comments: 20}}
	er, ok := good.ER()
	if !ok || !near(er, 10) {
		t.Errorf("er = %v (%v), want 10", er, ok)
	}
	bad := Ad{Fact: Fact{Views: 100, Likes: 60, Comments: 10}}
	if _, ok := bad.ER(); ok {
		t.Error("70% engagement is a data error")
	}
	if _, ok := (Ad{}).ER(); ok {
		t.Error("no views, no engagement")
	}
}

// The country's price per view is weighted: an ad with a hundred views must
// not weigh as much as one with a million.
func TestPlannedAndFactCPVAreWeighted(t *testing.T) {
	ads := []Ad{
		{Fee: 1000, BlockSize: 1, ExpectedViews: 10000, Fact: Fact{Views: 10000}},
		{Fee: 1000, BlockSize: 1, ExpectedViews: 90000, Fact: Fact{Views: 90000}},
		{Fee: 500, BlockSize: 1, Stage: StageCanceled, ExpectedViews: 1, Fact: Fact{Views: 1}},
	}

	if got := PlannedCPV(ads); !near(got, 0.02) {
		t.Errorf("planned cpv = %v, want 0.02 (2000 ÷ 100000)", got)
	}
	fact, ok := FactCPVOf(ads)
	if !ok || !near(fact, 0.02) {
		t.Errorf("fact cpv = %v (%v), want 0.02", fact, ok)
	}
	// Were it an average of the two prices it would be 0.055 — and the
	// cancelled ad at 500 per view would have dragged it anywhere.
	if near(fact, 0.055) {
		t.Error("the prices were averaged instead of the money being divided by the views")
	}
}

func TestGoalCPV(t *testing.T) {
	plan := Plan{Rows: map[string]PlanRow{
		"PL": {Reach: 500000, Budget: 50000},
		"CZ": {CPV: 0.2},
	}}

	if got := GoalCPV(plan, "PL", DefaultRulesSettings()); !near(got, 0.1) {
		t.Errorf("budget ÷ reach = %v, want 0.1", got)
	}
	if got := GoalCPV(plan, "CZ", DefaultRulesSettings()); !near(got, 0.2) {
		t.Errorf("the row's own goal = %v, want 0.2", got)
	}
	if got := GoalCPV(plan, "DE", DefaultRulesSettings()); !near(got, 0.16) {
		t.Errorf("no row = %v, want the default", got)
	}
}

// Fewer than three ads in the three-month window: look at everything there
// is, rather than call one ad "the country's average".
func TestCountryERWidensWhenThinlyCovered(t *testing.T) {
	ads := []Ad{
		{Month: "2026-09", Fact: Fact{Views: 1000, Likes: 100}},
		{Month: "2026-01", Fact: Fact{Views: 1000, Likes: 300}},
		{Month: "2026-02", Fact: Fact{Views: 1000, Likes: 300}},
	}

	// One ad in the window → everything counts: 700 ÷ 3000.
	if got := CountryER(ads, "2026-09"); !near(got, round1(700.0/3000*100)) && !near(got, 23.3333) {
		t.Errorf("er = %v, want about 23.33", got)
	}

	wide := append(ads,
		Ad{Month: "2026-08", Fact: Fact{Views: 1000, Likes: 100}},
		Ad{Month: "2026-07", Fact: Fact{Views: 1000, Likes: 100}},
	)
	// Three in the window (09, 08, 07) → only those: 300 ÷ 3000.
	if got := CountryER(wide, "2026-09"); !near(got, 10) {
		t.Errorf("er = %v, want 10", got)
	}
}

func TestCountryERIgnoresImpossibleOnes(t *testing.T) {
	ads := []Ad{
		{Month: "2026-09", Fact: Fact{Views: 1000, Likes: 100}},
		{Month: "2026-09", Fact: Fact{Views: 100, Likes: 90}}, // 90%, a data error
	}
	if got := CountryER(ads, "2026-09"); !near(got, 10) {
		t.Errorf("er = %v, want 10 — the broken ad must not count", got)
	}
}

// The weights are content 0.2, price 0.6, ER 0.2, and the score is out of 10.
func TestScoreOf(t *testing.T) {
	ad := Ad{
		Fee: 3000, BlockSize: 1, ExpectedViews: 30000,
		Fact: Fact{Views: 30000, Likes: 2700, Comments: 300}, ContentScore: 4,
	}
	// fact cpv = 0.1, planned = 0.1 → price 100; er = 10 against 10 → 100;
	// content 4/5 → 80. (100*0.6 + 100*0.2 + 80*0.2) / 1 / 10 = 9.6
	got := ScoreOf(ad, Targets{PlannedCPV: 0.1, ER: 10})
	if got.Why != "" || !near(got.Value, 9.6) {
		t.Fatalf("score = %+v, want 9.6", got)
	}
	if got.Preliminary {
		t.Error("a content mark was given, so the score is not preliminary")
	}
	if len(got.Parts) != 3 {
		t.Fatalf("parts = %+v", got.Parts)
	}
}

// A component nobody measured is left out and the rest re-normalised: a
// missing content mark is not a bad one.
func TestScoreWithoutContentIsNotPunished(t *testing.T) {
	ad := Ad{Fee: 3000, BlockSize: 1, ExpectedViews: 30000, Fact: Fact{Views: 30000, Likes: 3000}}

	got := ScoreOf(ad, Targets{PlannedCPV: 0.1, ER: 10})
	if !near(got.Value, 10) {
		t.Fatalf("score = %v, want 10 (price and engagement both at target)", got.Value)
	}
	if !got.Preliminary {
		t.Error("a score with no content mark is preliminary")
	}
}

// Twice the planned price halves the price points, and the score with it.
func TestScoreFallsWithThePrice(t *testing.T) {
	dear := Ad{Fee: 6000, BlockSize: 1, ExpectedViews: 30000, Fact: Fact{Views: 30000}, ContentScore: 5}
	got := ScoreOf(dear, Targets{PlannedCPV: 0.1})
	// price = 0.1 / 0.2 * 100 = 50 → (50*0.6 + 100*0.2) / 0.8 / 10 = 6.25 → 6.3
	if !near(got.Value, 6.3) {
		t.Fatalf("score = %v, want 6.3", got.Value)
	}
}

// Beating the target does not earn more than full marks.
func TestScoreCaps(t *testing.T) {
	cheap := Ad{Fee: 300, BlockSize: 1, ExpectedViews: 30000, Fact: Fact{Views: 30000, Likes: 9000}, ContentScore: 5}
	got := ScoreOf(cheap, Targets{PlannedCPV: 0.1, ER: 5})
	if got.Value > 10 {
		t.Fatalf("score = %v, must not exceed 10", got.Value)
	}
}

func TestScoreSaysWhyItCannot(t *testing.T) {
	cases := map[string]Ad{
		NoFact:     {Fee: 100, ExpectedViews: 10},
		NoCost:     {ExpectedViews: 10, Fact: Fact{Views: 10}},
		NoExpected: {Fee: 100, Fact: Fact{Views: 10}},
	}
	for want, ad := range cases {
		if got := ScoreOf(ad, Targets{PlannedCPV: 0.1}); got.Why != want {
			t.Errorf("why = %q, want %q", got.Why, want)
		}
	}
	full := Ad{Fee: 100, ExpectedViews: 10, Fact: Fact{Views: 10}}
	if got := ScoreOf(full, Targets{}); got.Why != NoCountry {
		t.Errorf("why = %q, want %q", got.Why, NoCountry)
	}
}

func TestVerdict(t *testing.T) {
	ad := func(cost float64) Ad { return Ad{Fee: cost, BlockSize: 1, Fact: Fact{Views: 10000}} }

	if got := Verdict(ad(1000), 0.1, DefaultRulesSettings()); got != VerdictGood {
		t.Errorf("at the goal = %q", got)
	}
	if got := Verdict(ad(1200), 0.1, DefaultRulesSettings()); got != VerdictEdge {
		t.Errorf("20%% over = %q, want on the edge", got)
	}
	if got := Verdict(ad(1300), 0.1, DefaultRulesSettings()); got != VerdictDear {
		t.Errorf("30%% over = %q, want expensive", got)
	}
	if got := Verdict(ad(1000), 0, DefaultRulesSettings()); got != VerdictNoGoal {
		t.Errorf("no goal = %q", got)
	}
	if got := Verdict(Ad{Fee: 100}, 0.1, DefaultRulesSettings()); got != "" {
		t.Errorf("no fact, no verdict: %q", got)
	}
}

func TestROMI(t *testing.T) {
	ad := Ad{Fee: 1000, BlockSize: 1, PromoProfit: 1500}
	got, ok := ROMI(ad)
	if !ok || !near(got, 50) {
		t.Errorf("romi = %v (%v), want 50", got, ok)
	}
	if _, ok := ROMI(Ad{PromoProfit: 100}); ok {
		t.Error("no cost, no romi")
	}
}

func TestSortAdsNewestFirst(t *testing.T) {
	ads := []Ad{
		{ID: "month only", Month: "2026-08"},
		{ID: "published", Month: "2026-09", PublishedAt: day("2026-09-20")},
		{ID: "planned", Month: "2026-09", PlannedDate: day("2026-09-10")},
	}
	SortAds(ads)
	if ads[0].ID != "published" || ads[2].ID != "month only" {
		t.Fatalf("order = %v %v %v", ads[0].ID, ads[1].ID, ads[2].ID)
	}
}

// The details read the way a person asks the question: the price "dearer
// than planned", the engagement "above the country's average".
func TestScoreDetailsPointTheRightWay(t *testing.T) {
	dear := Ad{Fee: 7200, BlockSize: 1, ExpectedViews: 30000, Fact: Fact{Views: 30000, Likes: 3000}}
	got := ScoreOf(dear, Targets{PlannedCPV: 0.12, ER: 8})

	byKey := map[string]ScorePart{}
	for _, p := range got.Parts {
		byKey[p.Key] = p
	}
	// 0.24 against 0.12 planned: twice as dear.
	if byKey["price"].Detail != "100%" {
		t.Errorf("price detail = %q, want 100%%", byKey["price"].Detail)
	}
	// 10% engagement against the country's 8%: a quarter above.
	if byKey["er"].Detail != "25%" {
		t.Errorf("er detail = %q, want 25%%", byKey["er"].Detail)
	}
}

// Once 1C says the money has left, the ad costs what was paid — not what was
// planned (Z16).
func TestCostUsesWhatWasActuallyPaid(t *testing.T) {
	planned := Ad{Fee: 3000, GoodsCost: 800, BoxCost: 100, DeliveryCost: 300, BlockSize: 2}
	if got := planned.Cost(); !near(got, 3600) {
		t.Fatalf("before payment = %v, want the planned 3600", got)
	}

	paid := planned
	paid.Payment = &AdPayment{Paid: true, PaidUAH: 3300, Shared: 2}
	if got := paid.Cost(); !near(got, 3900) {
		t.Fatalf("after payment = %v, want 3300 + 600", got)
	}
	if !paid.Paid() {
		t.Error("the ad should read as paid")
	}
	// The planned fee is left alone: the plan stays readable beside the fact.
	if paid.Fee != 3000 {
		t.Errorf("fee = %v, the planned number should survive", paid.Fee)
	}

	// A request that reached 1C but has not been paid changes nothing.
	awaiting := planned
	awaiting.Payment = &AdPayment{Status: "ПринятоКОплате", PaidUAH: 3300}
	if got := awaiting.Cost(); !near(got, 3600) {
		t.Fatalf("awaiting payment = %v, want the planned 3600", got)
	}
	if awaiting.Paid() {
		t.Error("a request is not a payment")
	}
}

// The plan table has a row for every country added to the plan, and only
// those (plan spec §2.4, the pult since 15.12.2026): ads in a country
// nobody planned stay in the ads table below.
func TestGoalCountriesArePlanned(t *testing.T) {
	plan := Plan{Month: "2026-11", Rows: map[string]PlanRow{"ua": {Reach: 1000}, "PL": {Budget: 50}, "DE": {}}}
	got := goalCountries(plan)
	if want := []string{"DE", "PL", "UA"}; !slices.Equal(got, want) {
		t.Fatalf("goalCountries() = %v; want %v", got, want)
	}
}

// The «Динаміка» block: one country's published ads by month, clean sums,
// a weighted price per view, months without a published ad left out.
func TestDynamics(t *testing.T) {
	pub := func(id, blogger, country, month string, fee, views float64) Ad {
		return Ad{ID: id, BloggerID: blogger, Country: country, Month: month, Stage: StagePublished,
			Fee: fee, Fact: Fact{Views: views}}
	}
	ads := []Ad{
		pub("a1", "b1", "UA", "2026-11", 1000, 10000),
		pub("a2", "b1", "ua", "2026-11", 500, 0), // same blogger; no views yet — spent, but not in the price
		pub("a3", "b2", "UA", "2026-09", 300, 3000),
		{ID: "a4", BloggerID: "b3", Country: "UA", Month: "2026-11", Stage: StagePlanned, Fee: 900},  // not out
		{ID: "a5", BloggerID: "b3", Country: "UA", Month: "2026-10", Stage: StageCanceled, Fee: 900}, // cancelled
		pub("a6", "b4", "PL", "2026-11", 2000, 1000),                                                 // other country
		pub("a7", "b5", "UA", "2025-11", 100, 100),                                                   // 12 months back: outside
		{ID: "a8", BloggerID: "b6", Country: "UA", Month: "2026-08", Stage: StageEvaluated, Fee: 200, Fact: Fact{Views: 400}},
	}

	rows, total := Dynamics(ads, "UA", "2026-11")

	want := []struct {
		month         string
		ads, bloggers int
		views, spent  float64
		cpv           float64
		hasCPV        bool
	}{
		{"2026-08", 1, 1, 400, 200, 0.5, true},
		{"2026-09", 1, 1, 3000, 300, 0.1, true},
		{"2026-11", 2, 1, 10000, 1500, 0.1, true},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d: %+v", len(rows), len(want), rows)
	}
	for i, w := range want {
		r := rows[i]
		if r.Month != w.month || r.Ads != w.ads || r.Bloggers != w.bloggers || !near(r.Views, w.views) || !near(float64(r.Spent), w.spent) {
			t.Errorf("row %d = %+v, want %+v", i, r, w)
		}
		if (r.CPV != nil) != w.hasCPV || (r.CPV != nil && !near(*r.CPV, w.cpv)) {
			t.Errorf("row %d cpv = %v, want %v", i, r.CPV, w.cpv)
		}
	}
	if total.Ads != 4 || total.Bloggers != 3 || !near(total.Views, 13400) || !near(float64(total.Spent), 2000) {
		t.Errorf("total = %+v", total)
	}
	// 1500 spent on 13400 views; a2's 500 bought no counted views yet.
	if total.CPV == nil || !near(*total.CPV, 1500.0/13400) {
		t.Errorf("total cpv = %v", total.CPV)
	}

	if got := DynamicsCountries(ads, "2026-11"); len(got) != 2 || got[0] != "PL" || got[1] != "UA" {
		t.Errorf("countries = %v, want [PL UA]", got)
	}
	if got := DynamicsWindow("2026-03"); len(got) != 12 || got[0] != "2025-04" || got[11] != "2026-03" {
		t.Errorf("window = %v", got)
	}
	if rows, _ := Dynamics(ads, "DE", "2026-11"); len(rows) != 0 {
		t.Errorf("no ads: rows = %v", rows)
	}
}

// The block is about one country: the filter's as given, else the last
// pick if it has data, else the first that does.
func TestDynamicsCountry(t *testing.T) {
	has := []string{"PL", "UA"}
	cases := []struct {
		name, filter, prefer string
		countries            []string
		want                 string
	}{
		{"filter wins, data or not", "de", "UA", has, "DE"},
		{"last pick with data", "", "ua", has, "UA"},
		{"last pick without data falls back", "", "DE", has, "PL"},
		{"no pick", "", "", has, "PL"},
		{"nothing published", "", "UA", nil, ""},
	}
	for _, c := range cases {
		if got := DynamicsCountry(c.filter, c.prefer, c.countries); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// Likes nobody counted are not zero likes: the ad gets no engagement, and
// the score is made of what was measured (the MVP's erOf returns null).
func TestERNeedsMeasuredReactions(t *testing.T) {
	unknown := Ad{Fact: Fact{Views: 1000}}
	if _, ok := unknown.ER(); ok {
		t.Error("uncounted reactions gave an engagement")
	}
	zero := Ad{Fact: Fact{Views: 1000, Reactions: true}}
	if er, ok := zero.ER(); !ok || er != 0 {
		t.Errorf("counted zero = %v (%v), want 0, true", er, ok)
	}
	// Saved before the flag: a non-zero count was certainly measured.
	legacy := Ad{Fact: Fact{Views: 1000, Likes: 50}}
	if er, ok := legacy.ER(); !ok || !near(er, 5) {
		t.Errorf("legacy = %v (%v), want 5", er, ok)
	}
}

func TestCountryERSkipsUnmeasured(t *testing.T) {
	ads := []Ad{
		{Month: "2026-09", Fact: Fact{Views: 1000, Likes: 100}},
		{Month: "2026-09", Fact: Fact{Views: 9000}},
		{Month: "2026-09", Fact: Fact{Views: 1000, Reactions: true}},
	}
	// 100 ÷ 2000: the counted zero weighs in, the uncounted one does not.
	if got := CountryER(ads, "2026-09"); !near(got, 5) {
		t.Errorf("er = %v, want 5", got)
	}
}

func TestScoreWithoutReactionsLeavesERout(t *testing.T) {
	ad := Ad{Fee: 3000, BlockSize: 1, ExpectedViews: 30000, Fact: Fact{Views: 30000}, ContentScore: 5}
	s := ScoreOf(ad, Targets{PlannedCPV: 0.1, ER: 5})
	if s.Value != 10 {
		t.Errorf("score = %v, want 10 — price and content are full marks", s.Value)
	}
	for _, p := range s.Parts {
		if p.Key == "er" {
			t.Error("an unmeasured engagement scored")
		}
	}
}
