package influence

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// testRepo needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run. It
// works in a uniquely named database and drops it afterwards.
func testRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("influence_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return NewRepo(db)
}

// The period picker's past: months with an ad or a plan, once each, newest
// first; and the dynamics window's query by a set of months.
func TestDataMonthsAndMonthsFilter(t *testing.T) {
	r := testRepo(t)
	ctx := context.Background()
	for _, a := range []Ad{
		{ID: "a1", Month: "2026-11", Stage: StagePublished, Country: "UA"},
		{ID: "a2", Month: "2026-11", Stage: StageCanceled, Country: "UA"},
		{ID: "a3", Month: "2025-03", Stage: StagePlanned, Country: "PL"},
	} {
		if err := r.SaveAd(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.plans.InsertOne(ctx, Plan{Month: "2026-12"}); err != nil {
		t.Fatal(err)
	}

	got, err := r.DataMonths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"2026-12", "2026-11", "2025-03"}; !slices.Equal(got, want) {
		t.Errorf("months = %v, want %v", got, want)
	}

	ads, err := r.ListAds(ctx, AdQuery{Months: []string{"2026-11", "2026-10"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ads) != 2 {
		t.Errorf("ads in window = %d, want 2", len(ads))
	}
}

// An ad's grade is its own: picking "all countries" must not move it, and
// the verdict reads its country's goal either way.
func TestGradeAdsIgnoresTheCountryFilter(t *testing.T) {
	r := testRepo(t)
	h := NewHandler(r, nil)
	ctx := context.Background()
	ads := []Ad{
		{ID: "u1", Country: "UA", Month: "2026-09", Stage: StageEvaluated, Fee: 1000, BlockSize: 1,
			ExpectedViews: 10000, Fact: Fact{Views: 8000, Likes: 400, Reactions: true}},
		{ID: "u2", Country: "UA", Month: "2026-09", Stage: StageEvaluated, Fee: 3000, BlockSize: 1,
			ExpectedViews: 20000, Fact: Fact{Views: 30000, Likes: 600, Reactions: true}},
		{ID: "p1", Country: "PL", Month: "2026-09", Stage: StageEvaluated, Fee: 5000, BlockSize: 1,
			ExpectedViews: 10000, Fact: Fact{Views: 5000, Likes: 50, Reactions: true}},
	}
	for _, a := range ads {
		if err := r.SaveAd(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SavePlan(ctx, Plan{Month: "2026-09", Rows: map[string]PlanRow{
		"UA": {Reach: 50000, Budget: 5000}, "PL": {CPV: 0.5},
	}}); err != nil {
		t.Fatal(err)
	}

	all, _, err := h.gradeAds(ctx, ads, "2026-09", "", DefaultRulesSettings())
	if err != nil {
		t.Fatal(err)
	}
	graded := map[string]adView{}
	for _, v := range all {
		graded[v.ID] = v
	}
	for _, c := range []string{"UA", "PL"} {
		var of []Ad
		for _, a := range ads {
			if a.Country == c {
				of = append(of, a)
			}
		}
		one, _, err := h.gradeAds(ctx, of, "2026-09", c, DefaultRulesSettings())
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range one {
			a := graded[v.ID]
			if a.Score.Value != v.Score.Value || a.Verdict != v.Verdict {
				t.Errorf("%s: all countries %v/%s, %s alone %v/%s",
					v.ID, a.Score.Value, a.Verdict, c, v.Score.Value, v.Verdict)
			}
			if v.Verdict == VerdictNoGoal || v.Verdict == "" {
				t.Errorf("%s: verdict %q, want one against the goal", v.ID, v.Verdict)
			}
		}
	}
}

// A year is the sum of its months: its ads, its plans added up, every ad
// still graded against its own month.
func TestYearPeriod(t *testing.T) {
	r := testRepo(t)
	h := NewHandler(r, nil)
	ctx := context.Background()
	ads := []Ad{
		{ID: "s1", Country: "PL", Month: "2026-09", Stage: StageEvaluated, Fee: 1000, BlockSize: 1,
			ExpectedViews: 10000, Fact: Fact{Views: 10000}},
		{ID: "o1", Country: "PL", Month: "2026-10", Stage: StageEvaluated, Fee: 9000, BlockSize: 1,
			ExpectedViews: 30000, Fact: Fact{Views: 30000}},
		{ID: "x1", Country: "PL", Month: "2025-10", Stage: StageEvaluated, Fee: 5, BlockSize: 1,
			ExpectedViews: 5, Fact: Fact{Views: 5}},
	}
	for _, a := range ads {
		if err := r.SaveAd(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []Plan{
		{Month: "2026-09", Rows: map[string]PlanRow{"PL": {Reach: 10000, Budget: 1000}}},
		{Month: "2026-10", Rows: map[string]PlanRow{"PL": {Reach: 30000, Budget: 9000}}},
	} {
		if err := r.SavePlan(ctx, p); err != nil {
			t.Fatal(err)
		}
	}

	year, err := r.ListAds(ctx, AdQuery{Months: func() []string { m, _ := PeriodMonths("2026"); return m }()})
	if err != nil {
		t.Fatal(err)
	}
	if len(year) != 2 {
		t.Fatalf("year ads = %d, want 2", len(year))
	}
	views, sum, err := h.gradeAds(ctx, year, "2026", "PL", DefaultRulesSettings())
	if err != nil {
		t.Fatal(err)
	}
	if sum.GoalViews != 40000 || sum.GoalBudget != 10000 || !near(float64(sum.GoalCPV), 0.25) || !near(sum.PlannedCPV, 0.25) {
		t.Errorf("summary = %+v", sum)
	}
	// Each ad against its own month's goal: 0.1 is on target in September,
	// 0.3 is on target in October.
	for _, v := range views {
		if v.Verdict != VerdictGood {
			t.Errorf("%s: verdict %q, want effective against its own month", v.ID, v.Verdict)
		}
	}
}
