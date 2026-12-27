package influence

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func fp(v float64) *float64 { return &v }

func TestSplitPackage(t *testing.T) {
	planned := Ad{Stage: StagePlanned, PackageID: "P"}
	pending := Ad{Stage: StagePlanned, PackageID: "P", Extra: true, ExtraState: ExtraPending}
	ok := Ad{Stage: StagePublished, PackageID: "P", Extra: true, ExtraState: ExtraOK}
	rejected := Ad{Stage: StageCanceled, PackageID: "P", Extra: true, ExtraState: ExtraRejected}
	cancelled := Ad{Stage: StageCanceled, PackageID: "P"}
	tests := []struct {
		name  string
		total float64
		ads   []Ad
		share float64
		n     int
	}{
		{"three planned", 9000, []Ad{planned, planned, planned}, 3000, 3},
		{"rounded to kopiykas", 10000, []Ad{planned, planned, planned}, 3333.33, 3},
		{"a pending extra counts in a decision, as the pult's keep", 9000, []Ad{planned, planned, ok, pending, pending}, 1800, 5},
		{"a confirmed extra shares", 9000, []Ad{planned, planned, ok}, 3000, 3},
		{"a confirmed extra over a plan of two", 9000, []Ad{planned, planned, ok, ok}, 2250, 4},
		{"rejected and cancelled ads share nothing", 9000, []Ad{planned, rejected, cancelled}, 9000, 1},
		{"nothing left to share", 9000, []Ad{cancelled}, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			share, n := SplitPackage(tt.total, tt.ads)
			if share != tt.share || n != tt.n {
				t.Errorf("SplitPackage = %v, %d; want %v, %d", share, n, tt.share, tt.n)
			}
		})
	}
}

func TestPackageOf(t *testing.T) {
	ads := []Ad{
		{ID: "P", PackageID: "P", PackagePlanned: 2, PackageTotal: fp(6000), Stage: StagePublished},
		{ID: "b", PackageID: "P", PackagePlanned: 2, PackageTotal: fp(6000), Stage: StagePlanned},
		{ID: "c", PackageID: "P", Extra: true, ExtraState: ExtraOK, Stage: StagePublished},
		{ID: "d", PackageID: "P", Extra: true, ExtraState: ExtraPending, Stage: StagePlanned},
		{ID: "e", PackageID: "P", Extra: true, ExtraState: ExtraRejected, Stage: StageCanceled},
		{ID: "x", PackageID: "Q", Stage: StagePlanned},
	}
	got := PackageOf("P", ads)
	if got.Planned != 2 || got.Ads != 4 || got.Extra != 2 || got.Pending != 1 || got.Counted != 4 ||
		got.Total == nil || *got.Total != 6000 {
		t.Errorf("PackageOf = %+v", got)
	}
	// An old package without the planned count: its ads that are not extras.
	old := PackageOf("Q", ads)
	if old.Planned != 1 || old.Extra != 0 || old.Total != nil {
		t.Errorf("PackageOf without a count = %+v", old)
	}
}

func TestNewPackage(t *testing.T) {
	seq := 0
	ids := func() string { seq++; return fmt.Sprintf("AD%d", seq) }
	from := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	base := Ad{BloggerID: "BL1", Month: "2026-12", Stage: StagePlanned, PlanFrom: &from, PlannedDate: &to,
		BrandPage: PageWorld, ExpectedViews: 20000}

	ads := NewPackage(base, 3, fp(10000), false, ids)
	if len(ads) != 3 {
		t.Fatalf("ads = %d, want 3", len(ads))
	}
	for _, a := range ads {
		if a.PackageID != "AD1" || a.PackagePlanned != 3 || *a.PackageTotal != 10000 || a.MinOne {
			t.Errorf("package fields of %s = %+v", a.ID, a)
		}
		if a.Fee != 3333.33 || a.Price != 3333.33 {
			t.Errorf("fee of %s = %v, want the equal share", a.ID, a.Fee)
		}
		if a.WatchUntil == nil || !a.WatchUntil.Equal(to.AddDate(0, 0, WatchDays)) {
			t.Errorf("watch until = %v, want the plan's end + 15 days", a.WatchUntil)
		}
		if a.BrandPage != PageWorld || a.ExpectedViews != 20000 || !a.PlanFrom.Equal(from) {
			t.Errorf("the form's fields were not carried: %+v", a)
		}
	}
	if got := []string{ads[0].ID, ads[1].ID, ads[2].ID}; !slices.Equal(got, []string{"AD1", "AD2", "AD3"}) {
		t.Errorf("ids = %v", got)
	}

	// «At least one» without a window: watched to the month's end + 15 days,
	// and no price leaves the fee alone.
	one := NewPackage(Ad{Month: "2026-11", Fee: 500}, 1, nil, true, ids)
	want := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	if len(one) != 1 || !one[0].MinOne || one[0].PackageTotal != nil || one[0].Fee != 500 ||
		!one[0].WatchUntil.Equal(want) {
		t.Errorf("min one = %+v", one[0])
	}
	if n := len(NewPackage(base, 40, nil, false, ids)); n != MaxPackage {
		t.Errorf("a package of 40 = %d ads, want %d", n, MaxPackage)
	}
}

func TestDecideAndApplySplit(t *testing.T) {
	pkg := []Ad{
		{ID: "P", PackageID: "P", PackagePlanned: 2, PackageTotal: fp(9000), Fee: 4500, Price: 4500, Stage: StagePublished},
		{ID: "b", PackageID: "P", PackagePlanned: 2, PackageTotal: fp(9000), Fee: 4500, Price: 4500, Stage: StagePublished},
		{ID: "c", PackageID: "P", PackageTotal: fp(9000), Extra: true, ExtraState: ExtraPending, Stage: StagePublished},
	}
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	ok := pkg[2]
	Decide(&ok, true, now, "m@x")
	if ok.ExtraState != ExtraOK || ok.Stage != StagePublished || ok.ExtraBy != "m@x" {
		t.Errorf("confirmed = %+v", ok)
	}
	changed := ApplySplit([]Ad{pkg[0], pkg[1], ok})
	if len(changed) != 3 {
		t.Fatalf("changed = %d, want 3", len(changed))
	}
	for _, a := range changed {
		if a.Fee != 3000 || a.Price != 3000 {
			t.Errorf("fee of %s = %v, want 3000", a.ID, a.Fee)
		}
	}

	// A decision divides over every live ad, another pending extra included.
	other := Ad{ID: "d", PackageID: "P", Extra: true, ExtraState: ExtraPending, Stage: StagePlanned}
	changed = ApplySplit([]Ad{pkg[0], pkg[1], ok, other})
	if len(changed) != 4 {
		t.Fatalf("changed = %d, want 4", len(changed))
	}
	for _, a := range changed {
		if a.Fee != 2250 {
			t.Errorf("fee of %s = %v, want 2250", a.ID, a.Fee)
		}
	}

	no := pkg[2]
	Decide(&no, false, now, "m@x")
	if no.ExtraState != ExtraRejected || no.Stage != StageCanceled {
		t.Errorf("rejected = %+v", no)
	}
	if got := ApplySplit([]Ad{pkg[0], pkg[1], no}); len(got) != 0 {
		t.Errorf("a rejected extra moved the price: %+v", got)
	}
	// Rounded to kopiykas each, the remainder spread nowhere (the pult's r2).
	three := []Ad{{ID: "a", PackageTotal: fp(10000), Stage: StagePlanned}, {ID: "b", Stage: StagePlanned}, {ID: "c", Stage: StagePlanned}}
	for _, a := range ApplySplit(three) {
		if a.Fee != 3333.33 {
			t.Errorf("fee of %s = %v, want 3333.33", a.ID, a.Fee)
		}
	}

	// A price in another currency gives way to the package's hryvnias.
	eur := []Ad{{ID: "e", PackageID: "e", PackageTotal: fp(100), Fee: 100, Price: 3, Currency: "EUR", Stage: StagePlanned}}
	if got := ApplySplit(eur); len(got) != 1 || got[0].Currency != "" || got[0].Price != 100 {
		t.Errorf("foreign price = %+v", got)
	}
	// No package price, nothing to split.
	if got := ApplySplit([]Ad{{ID: "z", PackageID: "z", Fee: 7, Stage: StagePlanned}}); got != nil {
		t.Errorf("split without a price = %+v", got)
	}
}

func TestMonthAfterEdit(t *testing.T) {
	d := func(s string) *time.Time { v, _ := time.Parse(time.DateOnly, s); return &v }
	base := Ad{Month: "2026-11", PlannedDate: d("2026-11-30")}
	tests := []struct {
		name               string
		prev               Ad
		published, planned *time.Time
		want               string
	}{
		{"nothing moved", base, nil, d("2026-11-30"), "2026-11"},
		{"came out next month", base, d("2026-12-02"), d("2026-11-30"), "2026-12"},
		{"plan's end moved into December", base, nil, d("2026-12-10"), "2026-12"},
		{"plan's end moved within the month", base, nil, d("2026-11-20"), "2026-11"},
		{"plan's end already in another month, unchanged",
			Ad{Month: "2026-11", PlannedDate: d("2026-12-03")}, nil, d("2026-12-03"), "2026-11"},
		{"an extra stays with its package", Ad{Month: "2026-11", Extra: true}, d("2026-12-02"), nil, "2026-11"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MonthAfterEdit(tt.prev, tt.published, tt.planned); got != tt.want {
				t.Errorf("MonthAfterEdit = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMovedMark(t *testing.T) {
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name                    string
		prevMonth, prevFrom, to string
		wantFrom                string
	}{
		{"first move", "2026-11", "", "2026-12", "2026-11"},
		{"moved again keeps the original", "2026-12", "2026-11", "2027-01", "2026-11"},
		{"moved back clears the mark", "2026-12", "2026-11", "2026-11", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, at := MovedMark(tt.prevMonth, tt.prevFrom, tt.to, now)
			if from != tt.wantFrom || (from == "") != (at == nil) {
				t.Errorf("MovedMark = %q, %v; want %q", from, at, tt.wantFrom)
			}
		})
	}
}

func TestPageIssueOf(t *testing.T) {
	tests := []struct {
		name  string
		ad    Ad
		want  string // expected page of the issue, "" for none
		byDef bool
	}{
		{"no tag read yet", Ad{Country: "PL"}, "", false},
		{"the right default page", Ad{Country: "UA", TagPage: "@brand"}, "", false},
		{"Ukrainian blogger tagged the world page", Ad{Country: "UA", TagPage: "brand.world"}, PageMain, true},
		{"foreign blogger tagged the main page", Ad{Country: "PL", TagPage: "@brand"}, PageWorld, true},
		{"the page picked on the ad wins", Ad{Country: "PL", BrandPage: PageMain, TagPage: "brand.world"}, PageMain, false},
		{"both tagged, one of them right", Ad{Country: "PL", TagPage: "brand, @brand.world"}, "", false},
		{"no country, no expectation", Ad{TagPage: "brand"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PageIssueOf(tt.ad)
			switch {
			case tt.want == "" && got != nil:
				t.Errorf("issue = %+v, want none", got)
			case tt.want != "" && (got == nil || got.Expected != tt.want || got.ByDefault != tt.byDef):
				t.Errorf("issue = %+v, want expected %s, by default %v", got, tt.want, tt.byDef)
			}
		})
	}

	// «Вирішено» holds for the flag it was given for, and only for it.
	a := Ad{Country: "PL", TagPage: "brand"}
	a.PageOK = &Resolved{Sig: PageIssueOf(a).Sig}
	if PageIssueOf(a) != nil {
		t.Error("a resolved flag still shows")
	}
	a.TagPage = "brand brand.ua"
	if PageIssueOf(a) == nil {
		t.Error("a different wrong page stays hidden behind an old «resolved»")
	}
}
