package influence

import (
	"math"
	"testing"
)

func pct(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}
	return *p
}

// The plan table's «Факт»: a typed cell wins, an empty one counts with what
// the published ads add up to (the grey hint), and the % columns follow
// whichever is used — the pult's renderPlanning since 15.12.2026.
func TestFillPlanFact(t *testing.T) {
	ads := adSummary{SpentBudget: 30000, OutViews: 200000}
	cases := []struct {
		name               string
		typed, base        PlanRow
		out                int
		bloggers, reach    float64
		spent, cpv         float64
		pctB, pctV, pctCPV float64 // NaN = no %
	}{
		{
			name:  "empty fact takes the ads",
			typed: PlanRow{Reach: 400000, Budget: 60000, Count: 20}, base: PlanRow{Reach: 400000, Budget: 60000},
			out: 8, bloggers: 8, reach: 200000, spent: 30000, cpv: 0.15,
			pctB: 0.4, pctV: 0.5, pctCPV: 1,
		},
		{
			name:  "typed fact wins, its money converted",
			typed: PlanRow{Reach: 400000, Budget: 1000, Count: 20, FCount: 21, FReach: 500000, FBudget: 1000},
			base:  PlanRow{Reach: 400000, Budget: 50000, FBudget: 50000},
			out:   8, bloggers: 21, reach: 500000, spent: 50000, cpv: 0.1,
			pctB: 1.05, pctV: 1.25, pctCPV: 0.8,
		},
		{
			name:  "no plan, no %",
			typed: PlanRow{}, base: PlanRow{},
			out: 0, bloggers: 0, reach: 200000, spent: 30000, cpv: 0.15,
			pctB: math.NaN(), pctV: math.NaN(), pctCPV: math.NaN(),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := goalRow{adSummary: ads, OutBloggers: c.out}
			g.fillPlanFact(c.typed, c.base)
			if g.FactBloggers != c.bloggers || g.FactReach != c.reach || !near(float64(g.FactSpent), c.spent) || !near(float64(g.FactCPVRow), c.cpv) {
				t.Errorf("fact %v / %v / %v / %v", g.FactBloggers, g.FactReach, g.FactSpent, g.FactCPVRow)
			}
			for _, p := range []struct {
				name      string
				got, want float64
			}{{"bloggers", pct(g.PctBloggers), c.pctB}, {"views", pct(g.PctViews), c.pctV}, {"cpv", pct(g.PctCPV), c.pctCPV}} {
				if math.IsNaN(p.want) != math.IsNaN(p.got) || !math.IsNaN(p.want) && !near(p.got, p.want) {
					t.Errorf("%% %s = %v; want %v", p.name, p.got, p.want)
				}
			}
		})
	}
}

// «Наразі заплановано»: the price is its money over its views, the format
// is carried as typed.
func TestFillPlanFactPlanned(t *testing.T) {
	var g goalRow
	g.fillPlanFact(PlanRow{SCount: 15, SReach: 300000, SBudget: 45000, SFmt: "mixed"}, PlanRow{})
	if g.SCPV != 0.15 || g.SFmt != "mixed" || g.SCount != 15 {
		t.Errorf("planned %+v", g)
	}
}

// «Разом»: sums, each price its sums over each other, no % on the price.
func TestTotalGoalsPlanFact(t *testing.T) {
	a := goalRow{Count: 20, SCount: 15, SReach: 300000, SBudget: 45000, FactBloggers: 10, FactReach: 200000, FactSpent: 30000}
	a.GoalViews = 400000
	b := goalRow{Count: 20, SReach: 100000, SBudget: 5000, FactBloggers: 30, FactReach: 300000, FactSpent: 20000}
	b.GoalViews = 400000
	tot := totalGoals(adSummary{}, []goalRow{a, b})
	if tot.Count != 40 || tot.SCount != 15 || !near(tot.SCPV, 0.125) || !near(float64(tot.FactCPVRow), 0.1) {
		t.Errorf("total %+v", tot)
	}
	if pct(tot.PctBloggers) != 1 || !near(pct(tot.PctViews), 0.625) || tot.PctCPV != nil {
		t.Errorf("total %% %v %v %v", tot.PctBloggers, tot.PctViews, tot.PctCPV)
	}
}

// A quarter adds its three months up, the money in the reporting currency.
func TestSumPlansQuarter(t *testing.T) {
	s := DefaultRulesSettings()
	q := SumPlans("2027-Q1", []Plan{
		{Month: "2027-01", Currency: s.Base, Rows: map[string]PlanRow{"GB": {Reach: 400000, Count: 20, SCount: 5, FBudget: 100, SFmt: "paid"}}},
		{Month: "2027-03", Currency: s.Base, Rows: map[string]PlanRow{"GB": {Reach: 100000, Count: 20, FReach: 7}}},
		{Month: "2027-04", Currency: s.Base, Rows: map[string]PlanRow{"GB": {Reach: 999}}},
	}, s)
	gb := q.Rows["GB"]
	if gb.Reach != 500000 || gb.Count != 40 || gb.SCount != 5 || gb.FBudget != 100 || gb.FReach != 7 || gb.SFmt != "" {
		t.Errorf("GB %+v", gb)
	}
}
