package influence

import (
	"slices"
	"testing"
	"time"
)

func recDay(s string) *time.Time {
	t, _ := time.Parse(time.DateOnly, s)
	return &t
}

// recBlogger is a complete card of a country: followers, views and a price.
func recBlogger(id, handle string, views, price float64) Blogger {
	return Blogger{ID: id, Handle: handle, Country: "PL", Followers: 10000, AvgViews: views, PriceReels: price, Currency: "UAH"}
}

// recPast is a published ad with its fact: cost ÷ views is its price per view.
func recPast(blogger, month string, cost, views float64) Ad {
	return Ad{ID: "AD" + blogger + month, BloggerID: blogger, Country: "PL", Month: month, Stage: StageEvaluated,
		PlannedDate: recDay(month + "-15"), Fee: cost, ExpectedViews: views, Fact: Fact{Views: views}}
}

func recHandles(r Recommendation) []string {
	out := []string{}
	for _, x := range r.Rows {
		out = append(out, x.Handle)
	}
	return out
}

func TestRecommend(t *testing.T) {
	plan := func(reach, budget float64) Plan {
		return Plan{Month: "2026-12", Rows: map[string]PlanRow{"PL": {Reach: reach, Budget: budget}}}
	}
	tests := []struct {
		name     string
		plan     Plan
		ads      []Ad
		bloggers []Blogger
		want     []string
		done     bool
		gap      float64
		left     float64
		skipped  RecSkipped
	}{
		{
			name: "cheapest first, until the gap is closed",
			plan: plan(10000, 10000),
			bloggers: []Blogger{
				recBlogger("B1", "dear", 5000, 750),  // 0.15
				recBlogger("B2", "cheap", 5000, 500), // 0.10
				recBlogger("B3", "mid", 5000, 600),   // 0.12
			},
			want: []string{"cheap", "mid"}, gap: 10000, left: 10000,
		},
		{
			name: "above the goal +25% is never picked",
			plan: plan(10000, 2000), // goal 0.20 → limit 0.25
			bloggers: []Blogger{
				recBlogger("B1", "over", 6000, 1560), // 0.26
				recBlogger("B2", "ok", 6000, 1200),   // 0.20
			},
			want: []string{"ok"}, gap: 10000, left: 2000,
		},
		{
			name: "a price that does not fit the budget left is passed over, the next one taken",
			plan: plan(100000, 1000), // goal 0.01
			bloggers: []Blogger{
				recBlogger("B1", "first", 75000, 600),  // 0.008
				recBlogger("B2", "second", 50000, 450), // 0.009, 600 + 450 > 1000
				recBlogger("B3", "third", 20000, 200),  // 0.010
			},
			want: []string{"first", "third"}, gap: 100000, left: 1000,
		},
		{
			name: "a goal the plan closes recommends nobody",
			plan: plan(5000, 0),
			ads:  []Ad{{ID: "A1", BloggerID: "B9", Country: "PL", Month: "2026-12", Stage: StagePlanned, ExpectedViews: 6000, Fee: 500}},
			bloggers: []Blogger{
				recBlogger("B1", "x", 5000, 500), recBlogger("B9", "inplan", 6000, 500),
			},
			want: []string{}, done: true, gap: 0, left: -1,
		},
		{
			name: "left out: stop, incomplete, last ad dear, no data",
			plan: plan(10000, 0),
			ads: []Ad{
				recPast("B3", "2026-10", 5000, 1000), // 5.00 against the default goal: dear
			},
			bloggers: []Blogger{
				{ID: "B1", Handle: "stop", Country: "PL", Status: BloggerStatusStop, Followers: 1, AvgViews: 1, PriceReels: 1},
				{ID: "B2", Handle: "nofollowers", Country: "PL", AvgViews: 1000, PriceReels: 100},
				recBlogger("B3", "dear", 1000, 100),
				{ID: "B4", Handle: "unknown", Country: "PL", Followers: 10000, AvgViews: 5000, PriceReels: 100, Currency: "XXX"},
				recBlogger("B5", "good", 5000, 500),
				{ID: "B6", Handle: "other", Country: "CZ", Followers: 10000, AvgViews: 5000, PriceReels: 100},
			},
			want: []string{"good"}, gap: 10000, left: -1,
			skipped: RecSkipped{Stop: 1, Incomplete: 1, Bad: 1, NoData: 1},
		},
		{
			name: "a new blogger under the selection thresholds is not offered at all",
			plan: plan(10000, 0),
			bloggers: []Blogger{
				{ID: "B1", Handle: "tiny", Country: "PL", Followers: 500, AvgViews: 6000, PriceReels: 100},
				recBlogger("B2", "fine", 6000, 600),
			},
			want: []string{"fine"}, gap: 10000, left: -1,
		},
		{
			name: "known before new, recent after the rest, then by price",
			plan: plan(1000000, 0),
			ads: []Ad{
				recPast("B1", "2026-09", 1000, 10000), // known, 0.10
				recPast("B2", "2026-11", 500, 10000),  // known, recent (last month)
			},
			bloggers: []Blogger{
				recBlogger("B1", "known", 10000, 900),
				recBlogger("B2", "recent", 10000, 100),
				recBlogger("B3", "newcheap", 10000, 50),
			},
			want: []string{"known", "recent", "newcheap"}, gap: 1000000 - 0, left: -1,
		},
		{
			name: "no goal of views: the pick stops at the budget",
			plan: plan(0, 700),
			bloggers: []Blogger{
				recBlogger("B1", "a", 5000, 500),
				recBlogger("B2", "b", 5000, 400),
			},
			want: []string{"b"}, gap: -1, left: 700,
		},
		{
			name: "nobody fits the budget: the cheapest are listed",
			plan: plan(100000, 1000), // goal 0.01
			bloggers: []Blogger{
				recBlogger("B1", "a", 100000, 1100),
				recBlogger("B2", "b", 120000, 1050),
			},
			want: []string{"b", "a"}, gap: 100000, left: 1000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plans := map[string]Plan{tt.plan.Month: tt.plan}
			r := Recommend(RecInput{Month: "2026-12", Country: "PL", Plan: tt.plan, Plans: plans, Ads: tt.ads, Bloggers: tt.bloggers}, DefaultRulesSettings())
			if got := recHandles(r); !slices.Equal(got, tt.want) {
				t.Errorf("rows = %v, want %v", got, tt.want)
			}
			if r.Done != tt.done {
				t.Errorf("done = %v", r.Done)
			}
			if (tt.gap < 0) != (r.Gap == nil) || (r.Gap != nil && *r.Gap != tt.gap) {
				t.Errorf("gap = %v, want %v", r.Gap, tt.gap)
			}
			if (tt.left < 0) != (r.Left == nil) || (r.Left != nil && *r.Left != tt.left) {
				t.Errorf("left = %v, want %v", r.Left, tt.left)
			}
			if r.Skipped != tt.skipped {
				t.Errorf("skipped = %+v, want %+v", r.Skipped, tt.skipped)
			}
		})
	}
}

func TestRecommendRow(t *testing.T) {
	plan := Plan{Month: "2026-12", Rows: map[string]PlanRow{"PL": {Reach: 50000, Budget: 20000}}} // goal 0.40
	ads := []Ad{
		recPast("B1", "2026-08", 1000, 10000), // 0.10 effective
		recPast("B1", "2026-09", 1000, 8000),
		recPast("B1", "2026-10", 3000, 12000), // 0.25 on the edge
	}
	ads[0].ContentScore, ads[1].ContentScore, ads[2].Deal = 4, 5, DealBarter
	b := recBlogger("B1", "olena", 3000, 9999)
	b.Name, b.LongTerm = "Олена", true
	r := Recommend(RecInput{Month: "2026-12", Country: "PL", Plan: plan, Plans: map[string]Plan{"2026-12": plan}, Ads: ads, Bloggers: []Blogger{b}}, DefaultRulesSettings())
	if len(r.Rows) != 1 {
		t.Fatalf("rows = %+v", r.Rows)
	}
	x := r.Rows[0]
	// The views are the history's median, not the card's; the price is the
	// latest ad's, in UAH, and that is what «+ В план» puts in.
	if x.Views != 10000 || x.ViewsSrc != recViewsHistory || x.ViewsN != 3 {
		t.Errorf("views = %v %q %d", x.Views, x.ViewsSrc, x.ViewsN)
	}
	if x.Price != 3000 || x.PlanPrice != 3000 || x.PlanCurrency != "UAH" || x.Deal != DealBarter {
		t.Errorf("price = %+v", x)
	}
	if x.Times != 3 || x.Effective != 2 || !x.LongTerm || x.Recent {
		t.Errorf("history = %+v", x)
	}
	if d := x.GoalDiff; d < -0.2501 || d > -0.2499 {
		t.Errorf("goal diff = %v, want -25%%", d)
	}
	if x.Content == nil || x.Content.Value != 4.5 || x.Content.N != 2 {
		t.Errorf("content = %+v", x.Content)
	}
	if r.TotalViews != 10000 || r.TotalBudget != 3000 || r.Picked != 1 {
		t.Errorf("totals = %+v", r)
	}
}

func TestRecCountries(t *testing.T) {
	p := Plan{Rows: map[string]PlanRow{"UA": {Reach: 1}, "PL": {Budget: 1}, "CZ": {CPV: 0.1}}}
	if got := RecCountries(p, ""); !slices.Equal(got, []string{"PL", "UA"}) {
		t.Errorf("all = %v", got)
	}
	if got := RecCountries(p, "UA"); !slices.Equal(got, []string{"UA"}) {
		t.Errorf("one = %v", got)
	}
}
