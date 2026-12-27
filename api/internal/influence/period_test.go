package influence

import (
	"slices"
	"testing"
	"time"
)

func TestPeriodMonths(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		ok   bool
	}{
		{"2026-09", []string{"2026-09"}, true},
		{"2026", []string{"2026-01", "2026-02", "2026-03", "2026-04", "2026-05", "2026-06",
			"2026-07", "2026-08", "2026-09", "2026-10", "2026-11", "2026-12"}, true},
		{"", nil, false},
		{"2026-Q4", []string{"2026-10", "2026-11", "2026-12"}, true},
		{"2026-Q5", nil, false},
		{"26", nil, false},
	}
	for _, c := range cases {
		got, ok := PeriodMonths(c.in)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("%q: %v %v, want %v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// A running year is read at today's month, a past one at its December.
func TestPeriodAnchor(t *testing.T) {
	now := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{"2026": "2026-11", "2025": "2025-12", "2026-03": "2026-03", "2026-Q4": "2026-11", "2026-Q1": "2026-03"} {
		if got := PeriodAnchor(in, now); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// The year's goal price is its budget over its views, not the average of the
// months' prices: 1000/10000 and 9000/30000 make 0.25, not 0.2.
func TestSumPlansIsWeighted(t *testing.T) {
	y := SumPlans("2026", []Plan{
		{Month: "2026-09", Currency: "UAH", Rows: map[string]PlanRow{"PL": {Reach: 10000, Budget: 1000, CPV: 0.3}}},
		{Month: "2026-10", Currency: "UAH", Rows: map[string]PlanRow{"PL": {Reach: 30000, Budget: 9000}, "UA": {CPV: 0.2}}},
		{Month: "2025-10", Currency: "UAH", Rows: map[string]PlanRow{"PL": {Reach: 99999, Budget: 99999}}},
	}, DefaultRulesSettings())
	if y.Currency != "UAH" || y.MixedCurrency {
		t.Errorf("currency = %q mixed %v", y.Currency, y.MixedCurrency)
	}
	if r := y.Rows["PL"]; r.Reach != 40000 || r.Budget != 10000 || r.CPV != 0 {
		t.Errorf("PL = %+v", r)
	}
	if got := GoalCPV(y, "PL", DefaultRulesSettings()); !near(got, 0.25) {
		t.Errorf("goal = %v, want 0.25", got)
	}
	// A month's own price goal does not add up into a year.
	if got := GoalCPV(y, "UA", DefaultRulesSettings()); got != 0.16 {
		t.Errorf("UA goal = %v, want the default", got)
	}

	mixed := SumPlans("2026", []Plan{{Month: "2026-01", Currency: "UAH"}, {Month: "2026-02", Currency: "EUR"}}, DefaultRulesSettings())
	if !mixed.MixedCurrency || mixed.Currency != "UAH" {
		t.Errorf("mixed = %q %v", mixed.Currency, mixed.MixedCurrency)
	}
}
