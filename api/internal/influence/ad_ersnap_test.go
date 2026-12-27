package influence

import (
	"context"
	"testing"
)

// The pult's erOf: the 14th day's reactions when they were counted, else the
// ER snapshot's own likes, comments and views.
func TestERFromSnapshot(t *testing.T) {
	snap := &ERSnap{Views: 2000, Likes: 150, Comments: 50, Reactions: true}
	tests := []struct {
		name     string
		ad       Ad
		want     float64
		ok, from bool
	}{
		{"fact counted, snapshot ignored", Ad{Fact: Fact{Views: 1000, Likes: 90, Comments: 10, Reactions: true}, ERSnap: snap}, 10, true, false},
		{"zero reactions counted still wins", Ad{Fact: Fact{Views: 1000, Reactions: true}, ERSnap: snap}, 0, true, false},
		{"no reactions on day 14 → snapshot", Ad{Fact: Fact{Views: 1000}, ERSnap: snap}, 10, true, true},
		{"no fact views → snapshot", Ad{ERSnap: snap}, 10, true, true},
		{"hidden likes, comments only", Ad{Fact: Fact{Views: 1000}, ERSnap: &ERSnap{Views: 1000, Comments: 30, Reactions: true}}, 3, true, true},
		{"snapshot without reactions", Ad{Fact: Fact{Views: 1000}, ERSnap: &ERSnap{Views: 1000}}, 0, false, false},
		{"snapshot without views", Ad{Fact: Fact{Views: 1000}, ERSnap: &ERSnap{Likes: 5, Reactions: true}}, 0, false, false},
		{"neither", Ad{Fact: Fact{Views: 1000}}, 0, false, false},
		{"snapshot above 50% is broken", Ad{ERSnap: &ERSnap{Views: 100, Likes: 60, Reactions: true}}, 60, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.ad.ER()
			if ok != tt.ok || !near(got, tt.want) {
				t.Errorf("ER() = %v, %v; want %v, %v", got, ok, tt.want, tt.ok)
			}
			if from := tt.ad.ERFromSnap(); from != tt.from {
				t.Errorf("ERFromSnap() = %v, want %v", from, tt.from)
			}
		})
	}
}

// The snapshot feeds the score's ER part, and the fact's views still set the
// price per view.
func TestScoreUsesTheSnapshot(t *testing.T) {
	ad := Ad{Fee: 3000, BlockSize: 1, ExpectedViews: 30000, ContentScore: 4,
		Fact:   Fact{Views: 30000},
		ERSnap: &ERSnap{Views: 10000, Likes: 400, Comments: 100, Reactions: true}}
	// price 100, er 5 against 10 → 50, content 80: (60 + 10 + 16) / 10 = 8.6
	got := ScoreOf(ad, Targets{PlannedCPV: 0.1, ER: 10})
	if !near(got.Value, 8.6) || len(got.Parts) != 3 {
		t.Fatalf("score = %+v, want 8.6 with three parts", got)
	}
	ad.ERSnap = nil
	// without it: (60 + 16) / 0.8 / 10 = 9.5
	if got := ScoreOf(ad, Targets{PlannedCPV: 0.1, ER: 10}); !near(got.Value, 9.5) || len(got.Parts) != 2 {
		t.Fatalf("score without snapshot = %+v, want 9.5 with two parts", got)
	}
}

// The country's average weighs the snapshot's reactions over its own views.
func TestCountryERTakesSnapshots(t *testing.T) {
	ads := []Ad{
		{Month: "2026-09", Fact: Fact{Views: 1000, Likes: 100, Reactions: true}},
		{Month: "2026-09", Fact: Fact{Views: 50000}, ERSnap: &ERSnap{Views: 3000, Likes: 200, Comments: 100, Reactions: true}},
		{Month: "2026-09", Fact: Fact{Views: 1000, Likes: 50, Reactions: true}},
		{Month: "2026-09", Fact: Fact{Views: 9000}}, // nothing counted
	}
	// (100 + 300 + 50) ÷ (1000 + 3000 + 1000) = 9%
	if got := CountryER(ads, "2026-09"); !near(got, 9) {
		t.Errorf("er = %v, want 9", got)
	}
}

func TestKnownStageFollowsThePult(t *testing.T) {
	for _, s := range []string{"planned", "agreed", "brief", "shipped", "published", "evaluated", "cancelled"} {
		if !KnownStage(s) {
			t.Errorf("%q must be known", s)
		}
	}
	for _, s := range []string{"plan", "", "sent"} {
		if KnownStage(s) {
			t.Errorf("%q must not be known", s)
		}
	}
	if !(Ad{Stage: StageShipped}).Live() || (Ad{Stage: StageShipped}).Out() {
		t.Error("shipped is live and not yet out")
	}
}

// A slice of the pult's v225 export: «Етап» folds everything before
// publication, «Етап (пульт)» has the real one; the ER-snapshot columns sit
// after the day-14 ones whose headers also say «перегляди» and «лайки».
const adPultCSV = "Блогер,ID інтеграції,Місяць,Дата виходу,Дата плану,Етап,Тип роботи,Бюджет,Очікувані перегляди,Факт переглядів,Лайки,Коментарі,Етап (пульт),Гонорар,День 14: дата,День 14: перегляди,День 14: лайки,День 14: коментарі,ER-знімок: дата,ER-знімок: перегляди,ER-знімок: лайки,ER-знімок: коментарі\n" +
	"olena,i1,2026-10,,2026-10-20,planned,payment,1000,20000,,,,agreed,1000,,,,,,,,\n" +
	"olena,i2,2026-10,,2026-10-21,planned,payment,1000,20000,,,,brief,1000,,,,,,,,\n" +
	"olena,i3,2026-10,,2026-10-22,planned,payment,1000,20000,,,,shipped,1000,,,,,,,,\n" +
	"olena,i4,2026-10,,2026-10-23,planned,payment,1000,20000,,,,plan,1000,,,,,,,,\n" +
	"olena,i5,2026-09,2026-09-05,,published,payment,1000,20000,18000,,,evaluated,1000,2026-09-19,18000,,,2026-10-26,21000,,42\n" +
	"olena,i6,2026-09,2026-09-06,,published,payment,1000,20000,18000,500,20,published,1000,2026-09-20,18000,500,20,,,,\n" +
	"olena,i7,2026-09,2026-09-07,,published,payment,1000,20000,,,,,1000,,,,,,,,\n"

func TestParseAdsReadsPultStageAndERSnapshot(t *testing.T) {
	rows, bad, err := ParseAds([]byte(adPultCSV))
	if err != nil || len(bad) != 0 || len(rows) != 7 {
		t.Fatalf("rows = %d, bad = %+v, err = %v", len(rows), bad, err)
	}
	want := []string{StageAgreed, StageBrief, StageShipped, StagePlanned, StageEvaluated, StagePublished, StagePublished}
	for i, r := range rows {
		if r.Ad.Stage != want[i] {
			t.Errorf("row %d stage = %q, want %q", i+1, r.Ad.Stage, want[i])
		}
	}
	// i5: views from «Факт переглядів», not from the snapshot or day 14.
	r := rows[4].Ad
	if r.Fact.Views != 18000 || r.Fact.Reactions {
		t.Errorf("fact = %+v", r.Fact)
	}
	if r.ERSnap == nil || r.ERSnap.Views != 21000 || r.ERSnap.Likes != 0 || r.ERSnap.Comments != 42 ||
		!r.ERSnap.Reactions || r.ERSnap.At == nil || r.ERSnap.At.Format("2006-01-02") != "2026-10-26" {
		t.Errorf("snapshot = %+v", r.ERSnap)
	}
	if rows[5].Ad.ERSnap != nil || rows[5].Ad.Fact.Likes != 500 {
		t.Errorf("i6: snapshot = %+v, fact = %+v", rows[5].Ad.ERSnap, rows[5].Ad.Fact)
	}
	if er, ok := r.ER(); !ok || !near(er, 0.2) {
		t.Errorf("i5 ER = %v %v, want 0.2 from the snapshot", er, ok)
	}
}

func TestParseAdsRefusesUnknownPultStage(t *testing.T) {
	file := "Блогер,Місяць,Етап,Етап (пульт)\nolena,2026-10,planned,someday\n"
	rows, bad, err := ParseAds([]byte(file))
	if err != nil || len(rows) != 0 || len(bad) != 1 {
		t.Fatalf("rows = %d, bad = %+v, err = %v", len(rows), bad, err)
	}
}

func TestMergeAdERSnapshot(t *testing.T) {
	rows, _, err := ParseAds([]byte(adPultCSV))
	if err != nil {
		t.Fatal(err)
	}
	src := rows[4]
	var ad Ad
	if !MergeAd(&ad, src) || ad.ERSnap == nil || ad.ERSnap.Comments != 42 {
		t.Fatalf("first merge: %+v", ad.ERSnap)
	}
	if MergeAd(&ad, src) {
		t.Error("the same row again must change nothing")
	}
	// An empty cell never clears: a file without the snapshot leaves it.
	blank, _, _ := ParseAds([]byte("Блогер,ID інтеграції,Місяць,Дата виходу,ER-знімок: дата,ER-знімок: перегляди,ER-знімок: лайки,ER-знімок: коментарі\nolena,i5,2026-09,2026-09-05,,,,\n"))
	if MergeAd(&ad, blank[0]) || ad.ERSnap == nil || ad.ERSnap.Views != 21000 {
		t.Errorf("blank row: changed the snapshot to %+v", ad.ERSnap)
	}
	// Only views arrive: the counted reactions stay.
	views, _, _ := ParseAds([]byte("Блогер,ID інтеграції,Місяць,ER-знімок: перегляди\nolena,i5,2026-09,25000\n"))
	if !MergeAd(&ad, views[0]) || ad.ERSnap.Views != 25000 || ad.ERSnap.Comments != 42 || !ad.ERSnap.Reactions {
		t.Errorf("views only: %+v", ad.ERSnap)
	}
}

// The v225 export against a real database: stages and snapshots land, the
// same file again is unchanged, and an older file without the pult columns
// doesn't fold the stages back into planned.
func TestTransferAdsPultStagesAndSnapshotRepeatable(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if _, err := h.planBloggers(ctx, []byte("Instagram,Країна\nolena,PL\n"), true); err != nil {
		t.Fatal(err)
	}
	first, err := h.planAds(ctx, []byte(adPultCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if first.Create != 7 || first.Applied != 7 {
		t.Fatalf("first run: %+v", first)
	}
	again, err := h.planAds(ctx, []byte(adPultCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if again.Unchanged != 7 || again.Applied != 0 {
		t.Errorf("second run: %+v", again)
	}
	ads, err := h.repo.ListAds(ctx, AdQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Ad{}
	for _, a := range ads {
		by[a.SourceID] = a
	}
	if by["i1"].Stage != StageAgreed || by["i3"].Stage != StageShipped || by["i5"].Stage != StageEvaluated {
		t.Errorf("stages: i1 %q, i3 %q, i5 %q", by["i1"].Stage, by["i3"].Stage, by["i5"].Stage)
	}
	if s := by["i5"].ERSnap; s == nil || s.Comments != 42 || s.Views != 21000 {
		t.Errorf("i5 snapshot stored as %+v", s)
	}
}
