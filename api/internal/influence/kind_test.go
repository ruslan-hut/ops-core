package influence

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var notAdKinds = []string{KindContent, KindPressPack, KindLive, KindStories}

func TestIsAd(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want bool
	}{
		{"", true}, {KindAd, true}, {KindAdContent, true}, {KindUnboxing, true},
		{KindContent, false}, {KindPressPack, false}, {KindLive, false}, {KindStories, false},
		{"something", false},
	} {
		if got := (Ad{Kind: tc.kind}).IsAd(); got != tc.want {
			t.Errorf("IsAd(%q) = %v, want %v", tc.kind, got, tc.want)
		}
		if (Ad{Kind: tc.kind, Stage: StageCanceled}).Counted() {
			t.Errorf("a cancelled %q is counted", tc.kind)
		}
	}
	for _, k := range Kinds {
		if !KnownKind(k) {
			t.Errorf("%q is not known", k)
		}
	}
	if !KnownKind("") || KnownKind("something") {
		t.Error("only the pult's kinds and empty are known")
	}
}

func kindDay(y int, m time.Month, d int) *time.Time {
	v := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &v
}

// figures is every number the section makes out of a list of ads.
type figures struct {
	PlannedCPV float64
	FactCPV    float64
	ER         float64
	Dyn        []DynMonth
	DynTotal   DynMonth
	DynOf      []string
	Totals     *AdTotals
	Rec        Recommendation
	Last       AdPrice
	ROMICost   float64
	ROMIAds    int
	Package    PackageInfo
	Share      float64
	ShareOf    int
	Split      []Ad
	Scores     []Score
}

func figuresOf(ads []Ad, graded int) figures {
	var f figures
	f.PlannedCPV = PlannedCPV(ads)
	f.FactCPV, _ = FactCPVOf(ads)
	f.ER = CountryER(ads, "2026-11")
	f.Dyn, f.DynTotal = Dynamics(ads, "UA", "2026-11")
	f.DynOf = DynamicsCountries(ads, "2026-11")
	targets := Targets{PlannedCPV: f.PlannedCPV, GoalCPV: 0.1, ER: f.ER}
	rows := make([]TotalRow, 0, len(ads))
	for _, a := range ads {
		rows = append(rows, TotalRow{Ad: a, Score: ScoreOf(a, targets), HasPromo: true})
	}
	for _, r := range rows[:graded] {
		f.Scores = append(f.Scores, r.Score)
	}
	f.Totals = Totals(rows)
	f.Rec = Recommend(RecInput{
		Month: "2026-11", Country: "UA", Ads: ads,
		Plan: Plan{Month: "2026-11", Rows: map[string]PlanRow{"UA": {Reach: 100000, Budget: 20000}}},
		Bloggers: []Blogger{
			{ID: "BL1", Handle: "olena", Country: "UA", AvgViews: 10000, Status: BloggerStatusActive},
			{ID: "BL2", Handle: "iryna", Country: "UA", AvgViews: 12000, Status: BloggerStatusActive},
		},
	}, DefaultRulesSettings())
	f.Last, _ = LastAdPrice(ads)
	f.ROMICost, f.ROMIAds = PublishedCost(ads, *kindDay(2026, 11, 1), *kindDay(2026, 11, 30))
	f.Package = PackageOf("a1", ads)
	f.Share, f.ShareOf = SplitPackage(6000, ads)
	f.Split = ApplySplit(ads)
	return f
}

// The task's proof: an integration that is not an advert, however well it
// did, moves no figure of the plan or the fact — and the parcels show it.
func TestNotAdvertsMoveNoFigure(t *testing.T) {
	price := 6000.0
	base := []Ad{
		{ID: "a1", BloggerID: "BL1", Country: "UA", Month: "2026-11", Stage: StageEvaluated, Fee: 3000,
			PackageID: "a1", PackagePlanned: 2, PackageTotal: &price,
			PlannedDate: kindDay(2026, 11, 5), PublishedAt: kindDay(2026, 11, 5), ExpectedViews: 10000, ContentScore: 4,
			Fact: Fact{Views: 9000, Likes: 300, Comments: 20, Reactions: true}},
		{ID: "a2", BloggerID: "BL1", Country: "UA", Month: "2026-11", Stage: StagePlanned, Kind: KindAdContent, Fee: 3000,
			PackageID: "a1", PackagePlanned: 2, PackageTotal: &price,
			PlannedDate: kindDay(2026, 11, 20), ExpectedViews: 10000},
		{ID: "a3", BloggerID: "BL2", Country: "UA", Month: "2026-10", Stage: StageEvaluated, Kind: KindUnboxing, Fee: 2000,
			PublishedAt: kindDay(2026, 10, 7), ExpectedViews: 12000,
			Fact: Fact{Views: 15000, Likes: 500, Comments: 10, Reactions: true}},
	}
	want := figuresOf(base, len(base))
	if want.PlannedCPV == 0 || want.FactCPV == 0 || want.ER == 0 || len(want.Dyn) == 0 || want.Totals.Ads != 3 ||
		want.Last.Value == 0 || want.ROMIAds != 1 || want.Package.Ads != 2 {
		t.Fatalf("the base measures nothing: %+v", want)
	}
	shipBefore, _ := Shipments(base, nil, nil, nil)

	for _, kind := range notAdKinds {
		t.Run(kind, func(t *testing.T) {
			extra := []Ad{
				// Same blogger and month, and in the package on paper.
				{ID: "n1", BloggerID: "BL1", Country: "UA", Month: "2026-11", Stage: StageEvaluated, Kind: kind, Fee: 50000,
					PackageID: "a1", PackagePlanned: 2, PackageTotal: &price, GoodsCost: 700, DeliveryCost: 80,
					PlannedDate: kindDay(2026, 11, 25), PublishedAt: kindDay(2026, 11, 25), ExpectedViews: 900000, ContentScore: 1,
					WaitContent: WaitYes, ShareContent: ShareYes, PromoSales: 1000,
					Fact: Fact{Views: 800000, Likes: 90000, Comments: 5000, Reactions: true}},
				// A blogger and a country with nothing else in them.
				{ID: "n2", BloggerID: "BL3", Country: "PL", Month: "2026-11", Stage: StagePublished, Kind: kind, Fee: 7000,
					GoodsCost: 500, PublishedAt: kindDay(2026, 11, 9), ExpectedViews: 5000,
					Fact: Fact{Views: 4000, Likes: 100, Reactions: true}},
			}
			all := append(append([]Ad{}, base...), extra...)
			if got := figuresOf(all, len(base)); !reflect.DeepEqual(got, want) {
				t.Errorf("figures moved:\n got %+v\nwant %+v", got, want)
			}
			if s := ScoreOf(extra[0], Targets{PlannedCPV: 1, GoalCPV: 1, ER: 1}); s.Why != NotAd || s.Value != 0 {
				t.Errorf("score = %+v, want none", s)
			}

			rows, _ := Shipments(all, nil, nil, nil)
			if len(rows) != len(shipBefore)+1 {
				t.Fatalf("shipment rows = %d, want %d", len(rows), len(shipBefore)+1)
			}
			for _, r := range rows {
				switch {
				case r.BloggerID == "BL3":
					if r.Ads != 0 || r.Goods != 500 || r.AdCost != 7000 || r.Lead != "n2" {
						t.Errorf("its own parcel: %+v", r)
					}
				case r.BloggerID == "BL1" && r.Month == "2026-11":
					if r.Ads != 2 || r.Goods != 700 || r.Delivery != 80 {
						t.Errorf("the shared parcel: %+v", r)
					}
				}
			}
		})
	}
}

// No post is looked for and nothing is late; once it is out the dates read
// as for any other, as in the pult's trackInfo.
func TestTrackOfNotAdvert(t *testing.T) {
	now := *kindDay(2026, 12, 12)
	for _, kind := range notAdKinds {
		a := Ad{Kind: kind, Stage: StagePlanned, Month: "2026-11", PlannedDate: kindDay(2026, 11, 5)}
		if got := TrackOf(a, "", now, DefaultRulesSettings()); got.State != TrackNotAd {
			t.Errorf("%s: track = %+v", kind, got)
		}
		if n := LateDays(a, now); n != 0 {
			t.Errorf("%s: late %d days", kind, n)
		}
	}
	if n := LateDays(Ad{Kind: KindUnboxing, Stage: StagePlanned, PlannedDate: kindDay(2026, 12, 2)}, now); n != 10 {
		t.Errorf("a late unboxing: %d days, want 10", n)
	}
}

func TestApplyAdKind(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, tc := range []struct {
		name, stored string
		sent         *string
		want, code   string
	}{
		{"set", "", str(KindPressPack), KindPressPack, ""},
		{"back to an advert", KindLive, str(KindAd), KindAd, ""},
		{"absent keeps it", KindLive, nil, KindLive, ""},
		{"unknown", KindLive, str("banner"), KindLive, "invalid_kind"},
		{"unknown but stored", "banner", str("banner"), "banner", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ad := Ad{Kind: tc.stored, Month: "2026-11", Stage: StagePlanned}
			code, _ := applyAd(&ad, adReq{Kind: tc.sent})
			if code != tc.code || ad.Kind != tc.want {
				t.Errorf("kind = %q, code = %q; want %q, %q", ad.Kind, code, tc.want, tc.code)
			}
		})
	}
}

const adKindsCSV = `Блогер,ID інтеграції,Місяць,Дата виходу,Дата плану,Бюджет,Вид
olena,mvpA,2026-09,,15.09.2026,1000,ad
olena,mvpB,2026-09,,15.09.2026,2000,live
olena,mvpC,2026-09,,15.09.2026,3000,Преспак (розсилка)
olena,mvpD,2026-09,,15.09.2026,4000,
olena,mvpE,2026-09,,15.09.2026,5000,банер
`

func TestParseAdsKind(t *testing.T) {
	rows, bad, err := ParseAds([]byte(adKindsCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || len(bad) != 1 || !strings.Contains(bad[0].Reason, "unknown kind") {
		t.Fatalf("rows = %d, bad = %+v", len(rows), bad)
	}
	for i, want := range []string{KindAd, KindLive, KindPressPack, ""} {
		if rows[i].Ad.Kind != want || containsField(rows[i].Fields, "kind") != (want != "") {
			t.Errorf("row %d: kind %q, fields %v; want %q", i, rows[i].Ad.Kind, rows[i].Fields, want)
		}
		if rows[i].Ad.PlannedDate == nil || rows[i].Ad.Fee == 0 {
			t.Errorf("row %d lost a column: %+v", i, rows[i].Ad)
		}
	}
}

func TestParseKindReadsThePultsWords(t *testing.T) {
	for in, want := range map[string]string{
		"Контент для сторінки DARK": KindContent, "Реклама + контент": KindAdContent, "Прямий ефір": KindLive,
		"Тільки сторіс": KindStories, "Розпаковка": KindUnboxing, " STORIES ": KindStories, "": "",
	} {
		if got, ok := parseKind(in); !ok || got != want {
			t.Errorf("parseKind(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestMergeAdKind(t *testing.T) {
	for _, tc := range []struct {
		name, stored string
		row          AdTransfer
		want         string
		changed      bool
	}{
		{"set", "", AdTransfer{Ad: Ad{Kind: KindLive}, Fields: []string{"kind"}}, KindLive, true},
		{"the default spelled out", "", AdTransfer{Ad: Ad{Kind: KindAd}, Fields: []string{"kind"}}, "", false},
		{"an empty cell keeps it", KindLive, AdTransfer{}, KindLive, false},
		{"again", KindLive, AdTransfer{Ad: Ad{Kind: KindLive}, Fields: []string{"kind"}}, KindLive, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ad := Ad{Kind: tc.stored, Stage: StagePlanned}
			if changed := MergeAd(&ad, tc.row); changed != tc.changed || ad.Kind != tc.want {
				t.Errorf("kind = %q, changed = %v; want %q, %v", ad.Kind, changed, tc.want, tc.changed)
			}
		})
	}
}

// The file again changes nothing, and a live agreed for the same day as an
// advert moved without an id does not take that advert over.
func TestAdIndexKinds(t *testing.T) {
	rows, _, err := ParseAds([]byte(adKindsCSV))
	if err != nil {
		t.Fatal(err)
	}
	handles := map[string]string{"BL1": "olena"}
	created, _, ads := runAds(t, newAdIndex(nil, nil), rows)
	if created != 4 {
		t.Fatalf("created = %d, want 4", created)
	}
	if created, changed, _ := runAds(t, newAdIndex(ads, handles), rows); created != 0 || changed != 0 {
		t.Errorf("second run: created %d, changed %d; want nothing", created, changed)
	}

	old := Ad{ID: "ADold", BloggerID: "BL1", Month: "2026-09", PlannedDate: rows[1].Ad.PlannedDate, Stage: StagePlanned}
	if a, ok := newAdIndex([]Ad{old}, handles).find(rows[1]); ok {
		t.Errorf("a live adopted the advert %s", a.ID)
	}
	if a, ok := newAdIndex([]Ad{old}, handles).find(rows[0]); !ok || a.ID != "ADold" {
		t.Error("the advert's own row should adopt it")
	}
}

// Without ids and without the column, an integration a person made a press
// pack here is still the one the row is about.
func TestAdIndexFindsARelabelledAd(t *testing.T) {
	rows, _, err := ParseAds([]byte("Блогер,Місяць,Дата плану,Бюджет\nolena,2026-09,15.09.2026,1000\n"))
	if err != nil {
		t.Fatal(err)
	}
	stored := Ad{ID: "AD1", BloggerID: "BL1", Month: "2026-09", PlannedDate: rows[0].Ad.PlannedDate, Kind: KindPressPack}
	if a, ok := newAdIndex([]Ad{stored}, map[string]string{"BL1": "olena"}).find(rows[0]); !ok || a.ID != "AD1" {
		t.Errorf("found = %v %+v", ok, a)
	}
}

func TestParseAdsCountry(t *testing.T) {
	rows, bad, err := ParseAds([]byte(`Блогер,ID інтеграції,Місяць,Бюджет,Вид,Країна реклами
olena,mvpA,2026-02,706,ad,CZ
olena,mvpB,2026-02,706,ad,
olena,mvpC,2026-02,706,ad,Чехія
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(bad) != 1 || !strings.Contains(bad[0].Reason, "ISO-2") {
		t.Fatalf("rows = %+v, bad = %+v", rows, bad)
	}
	if rows[0].Ad.Country != "CZ" || rows[0].Ad.Kind != KindAd || rows[0].Ad.Fee != 706 {
		t.Errorf("row 0 = %+v", rows[0].Ad)
	}
	if containsField(rows[1].Fields, "country") {
		t.Errorf("an empty cell counts as a country: %v", rows[1].Fields)
	}
}

func TestMergeAdCountry(t *testing.T) {
	ad := Ad{Country: "GB", Stage: StagePlanned}
	row := AdTransfer{Ad: Ad{Country: "CZ"}, Fields: []string{"country"}}
	if !MergeAd(&ad, row) || ad.Country != "CZ" {
		t.Errorf("country = %q, want the ad's own", ad.Country)
	}
	if MergeAd(&ad, row) {
		t.Error("the same row again is a change")
	}
	if MergeAd(&ad, AdTransfer{}) || ad.Country != "CZ" {
		t.Errorf("a file without the column changed the country to %q", ad.Country)
	}
}
