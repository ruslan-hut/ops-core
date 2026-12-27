package influence

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestSettingsChangeAdFigures(t *testing.T) {
	pub := day("2026-10-01")
	a := Ad{PublishedAt: pub, Stage: StagePublished, Fee: 120, Fact: Fact{Views: 1000}, PromoSales: 1000}
	planned := Ad{PlannedDate: pub, Stage: StagePlanned}
	for _, tc := range []struct {
		setting       string
		change        func(*RulesSettings)
		read          func(RulesSettings) any
		before, after any
	}{
		{"evalDays", func(s *RulesSettings) { s.EvalDays = 7 }, func(s RulesSettings) any { return a.EvalDate(s).Day() }, 15, 8},
		{"snapDays", func(s *RulesSettings) { s.SnapDays = []int{9, 3, 9} }, func(s RulesSettings) any { return s.snapshotDays() }, []int{1, 3, 7, 14}, []int{3, 9, 14}},
		{"defaultCpv", func(s *RulesSettings) { s.DefaultCPV = 0 }, func(s RulesSettings) any { return GoalCPV(Plan{}, "UA", s) }, 0.16, 0.0},
		{"warnPct", func(s *RulesSettings) { s.WarnPct = 0 }, func(s RulesSettings) any { return Verdict(a, 0.1, s) }, VerdictEdge, VerdictDear},
		{"startDays", func(s *RulesSettings) { s.StartDays = 0 }, func(s RulesSettings) any { return TrackOf(planned, "", *day("2026-09-29"), s).State }, TrackSearching, TrackFrom},
		{"graceDays", func(s *RulesSettings) { s.GraceDays = 0 }, func(s RulesSettings) any { return TrackOf(planned, "", *day("2026-10-03"), s).State }, TrackSearching, TrackOverdue},
		{"refPct", func(s *RulesSettings) { s.RefPct = 0 }, func(s RulesSettings) any { v, _ := ReferralOf(a, s); return v.Pay }, 100.0, 0.0},
		{"refPayDays", func(s *RulesSettings) { s.RefPayDays = 0 }, func(s RulesSettings) any { v, _ := ReferralOf(a, s); return v.Due.Format("2006-01-02") }, "2026-11-05", "2026-10-01"},
		{"base", func(s *RulesSettings) { s.Base = "EUR" }, func(s RulesSettings) any { return s.adsInBase([]Ad{{Currency: "EUR", Price: 1}})[0].Cost() }, 50.5766, 1.0},
		{"rates", func(s *RulesSettings) { s.Rates["EUR"] = 60 }, func(s RulesSettings) any { return s.adsInBase([]Ad{{Currency: "EUR", Price: 1}})[0].Cost() }, 50.5766, 60.0},
	} {
		t.Run(tc.setting, func(t *testing.T) {
			s := DefaultRulesSettings()
			if got := tc.read(s); !reflect.DeepEqual(got, tc.before) {
				t.Fatalf("default: got %v, want %v", got, tc.before)
			}
			tc.change(&s)
			if got := tc.read(s); !reflect.DeepEqual(got, tc.after) {
				t.Fatalf("changed: got %v, want %v", got, tc.after)
			}
		})
	}
}

func TestEvaluationReadsSnapshotsWithoutChangingThem(t *testing.T) {
	raw := []Ad{{Snaps: []DaySnap{{Day: 7, HasViews: true, Views: 700}, {Day: 14, HasViews: true, Views: 1400}}}}
	for _, tc := range []struct {
		day  int
		want float64
	}{{7, 700}, {14, 1400}, {21, 0}} {
		s := DefaultRulesSettings()
		s.EvalDays = tc.day
		s.SnapDays = []int{1}
		got := s.adsInBase(raw)[0]
		if got.Fact.Views != tc.want || raw[0].Fact.Views != 0 || !slices.Equal(raw[0].Snaps, got.Snaps) {
			t.Fatal(got, raw)
		}
	}
	raw[0].Fact = Fact{Views: 30, Manual: true}
	if got := DefaultRulesSettings().adsInBase(raw)[0]; got.Fact.Views != 30 {
		t.Fatal(got)
	}
}

func TestReportingCurrencies(t *testing.T) {
	s := DefaultRulesSettings()
	s.Base = "USD"
	s.Rates["USD"] = 40
	s.Rates["EUR"] = 50
	plans := []Plan{{Month: "2026-01", Currency: "EUR", Rows: map[string]PlanRow{"PL": {Budget: 80, Reach: 4000}}}, {Month: "2026-02", Currency: "UAH", Rows: map[string]PlanRow{"PL": {Budget: 400, Reach: 400}}}}
	year := SumPlans("2026", plans, s)
	if year.Currency != "USD" || !year.MixedCurrency || year.Rows["PL"].Budget != 110 || GoalCPV(year, "PL", s) != 0.025 || plans[0].Rows["PL"].Budget != 80 {
		t.Fatal(year, plans)
	}
	ads := []Ad{{Price: 8, Currency: "EUR", BarterValue: 2, GoodsCost: 80, BlockSize: 2}}
	for _, tc := range []struct {
		name string
		paid *AdPayment
		want float64
	}{{"planned", nil, 13.5}, {"settled", &AdPayment{Paid: true, PaidUAH: 320}, 11.5}} {
		ads[0].Payment = tc.paid
		converted := s.adsInBase(ads)
		price, ok := LastAdPrice(converted)
		if !ok || price.Value != 12.5 || converted[0].Cost() != tc.want || ads[0].GoodsCost != 80 {
			t.Fatalf("%s: %+v %+v", tc.name, price, converted)
		}
	}
	ads[0].Payment = nil
	ads[0].Currency = "XXX"
	unknown := s.adsInBase(ads)[0]
	j, err := json.Marshal(adView{Cost: money(unknown.Cost())})
	var view map[string]any
	if err != nil || json.Unmarshal(j, &view) != nil || view["cost"] != nil || !math.IsNaN(unknown.Cost()) {
		t.Fatal(string(j), err)
	}
	if _, ok := unknown.PlanCPV(); ok {
		t.Fatal("price per view with missing rate")
	}
}

func TestPackageKeepsAgreementCurrency(t *testing.T) {
	s := DefaultRulesSettings()
	s.Base = "USD"
	s.Rates["EUR"] = 50
	s.Rates["USD"] = 40
	pkg := NewPackage(Ad{Currency: "EUR"}, 2, fp(100), false, func() string { return "A" })
	extra := NewExtra(pkg[0], "extra", *day("2026-11-01"), "manager")
	pkg = append(pkg, extra)
	changed := ApplySplit(pkg)
	if len(changed) != 3 {
		t.Fatalf("split changed %d ads", len(changed))
	}
	for _, a := range changed {
		if a.Price != 33.33 || a.Currency != "EUR" || !near(s.adsInBase([]Ad{a})[0].Cost(), 41.6625) {
			t.Fatal(a)
		}
	}
}

func TestImportLegacyAndConfiguredDays(t *testing.T) {
	file := "handle,month,day 1: views,day 3: views,day 5: views,day 7: views,day 14: views,day 21: views\nanna,2026-10,10,30,50,70,140,210\n"
	rows, bad, err := ParseAds([]byte(file))
	if err != nil || len(rows) != 1 || len(bad) != 0 || len(rows[0].Ad.Snaps) != 6 {
		t.Fatal(rows, bad, err)
	}
	for i, d := range []int{1, 3, 5, 7, 14, 21} {
		if snap := rows[0].Ad.Snaps[i]; snap.Day != d || snap.Views != float64(10*d) {
			t.Fatal(snap)
		}
	}
}

func TestRecommendationUsesAgreementAndPlanCurrencies(t *testing.T) {
	s := DefaultRulesSettings()
	s.Rates["EUR"] = 50
	s.Rates["USD"] = 40
	plan := Plan{Currency: "EUR", Rows: map[string]PlanRow{"PL": {Reach: 10000, Budget: 200}}}
	b := recBlogger("B", "anna", 5000, 110)
	b.Currency = "EUR"
	in := RecInput{Country: "PL", Month: "2026-10", Plan: plan, Bloggers: []Blogger{b}}
	for _, tc := range []struct {
		base          string
		warn          int
		budget, price float64
		picked        int
	}{
		{"UAH", 25, 10000, 5500, 1}, {"USD", 25, 250, 137.5, 1}, {"USD", 0, 250, 137.5, 0},
	} {
		s.Base, s.WarnPct = tc.base, tc.warn
		r := Recommend(in, s)
		if r.Left == nil || *r.Left != tc.budget || r.Picked != tc.picked {
			t.Fatalf("%+v: %+v", tc, r)
		}
		if tc.picked > 0 && (r.Rows[0].Price != tc.price || r.Rows[0].PlanPrice != 110 || r.Rows[0].PlanCurrency != "EUR") {
			t.Fatal(r.Rows)
		}
	}
}

func TestClearForeignQuote(t *testing.T) {
	a := Ad{Price: 10, Currency: "EUR", Fee: 500}
	fields, _, _ := readCard(adReq{Price: fp(0)})
	fields.applyTo(&a)
	if got := DefaultRulesSettings().adsInBase([]Ad{a})[0].Cost(); got != 0 {
		t.Fatalf("cleared quote still costs %v", got)
	}
}

func TestTransferredFeeMovesTheCost(t *testing.T) {
	s := DefaultRulesSettings()
	for _, tc := range []struct {
		name      string
		ad        Ad
		cost, fee float64
		price     float64
	}{
		{"hryvnia quote follows the file", Ad{Fee: 100, Price: 100, Currency: "UAH"}, 250, 250, 250},
		{"no currency is hryvnia", Ad{Fee: 100, Price: 100}, 250, 250, 250},
		{"no quote", Ad{Fee: 100}, 250, 250, 0},
		{"foreign quote stays", Ad{Price: 10, Currency: "EUR"}, 10 * s.Rates["EUR"], 250, 10},
	} {
		MergeAd(&tc.ad, AdTransfer{Ad: Ad{Fee: 250}, Fields: []string{"fee"}})
		if got := s.adsInBase([]Ad{tc.ad})[0].Cost(); !near(got, tc.cost) || tc.ad.Fee != tc.fee || tc.ad.Price != tc.price {
			t.Errorf("%s: cost %v, ad %+v", tc.name, got, tc.ad)
		}
	}
	stale := Ad{Fee: 250, Price: 100, Currency: "UAH"}
	if got := s.adsInBase([]Ad{stale})[0].Cost(); got != 250 {
		t.Errorf("stored fee = %v", got)
	}
}
