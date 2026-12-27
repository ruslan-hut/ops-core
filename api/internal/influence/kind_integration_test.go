package influence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

// The screens' own endpoints, with and without integrations that are not
// adverts: the ads table, its summary, the goals and the dynamics answer the
// same; the integrations come back under `other` and in the parcels.
func TestNotAdvertsStayOutOfTheScreensFigures(t *testing.T) {
	r := testRepo(t)
	h := NewHandler(r, nil)
	ctx := context.Background()
	for _, b := range []Blogger{
		{ID: "BL1", Handle: "olena", Country: "UA"}, {ID: "BL2", Handle: "kasia", Country: "PL"},
	} {
		if err := r.SaveBlogger(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SavePlan(ctx, Plan{Month: "2026-11", Rows: map[string]PlanRow{"UA": {Reach: 50000, Budget: 5000}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveAd(ctx, Ad{ID: "a1", BloggerID: "BL1", Country: "UA", Month: "2026-11", Stage: StageEvaluated,
		Fee: 2000, ExpectedViews: 10000, PublishedAt: kindDay(2026, 11, 3),
		Fact: Fact{Views: 9000, Likes: 300, Reactions: true}}); err != nil {
		t.Fatal(err)
	}

	read := func(path string) map[string]any {
		t.Helper()
		w, req := httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)
		switch req.URL.Path {
		case "/ads":
			h.Ads(w, req)
		case "/goals":
			h.AdGoals(w, req)
		case "/dynamics":
			h.AdDynamics(w, req)
		case "/shipments":
			h.Shipments(w, req)
		}
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	paths := []string{"/ads?month=2026-11", "/ads?month=2026-11&country=UA", "/goals?month=2026-11", "/goals?month=2026",
		"/dynamics?month=2026-11"}
	before := map[string]map[string]any{}
	for _, p := range paths {
		before[p] = read(p)
		delete(before[p], "other")
	}

	for i, kind := range notAdKinds {
		for _, a := range []Ad{
			{ID: "n1" + kind, BloggerID: "BL1", Country: "UA"}, {ID: "n2" + kind, BloggerID: "BL2", Country: "PL"},
		} {
			a.Month, a.Kind, a.Stage, a.Fee, a.GoodsCost = "2026-11", kind, StagePublished, 9000, 400
			a.ExpectedViews, a.PublishedAt = 70000, kindDay(2026, 11, 10+i)
			a.Fact = Fact{Views: 80000, Likes: 9000, Reactions: true}
			if err := r.SaveAd(ctx, a); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, p := range paths {
		after := read(p)
		if other, ok := after["other"].([]any); ok {
			want := 2 * len(notAdKinds)
			if p == paths[1] {
				want = len(notAdKinds)
			}
			if len(other) != want {
				t.Errorf("%s: other = %d, want %d", p, len(other), want)
			}
			delete(after, "other")
		}
		if !reflect.DeepEqual(after, before[p]) {
			t.Errorf("%s moved:\n got %v\nwant %v", p, after, before[p])
		}
	}
	if rows := read("/shipments?period=2026-11")["rows"].([]any); len(rows) != 2 {
		t.Errorf("shipment rows = %d, want both bloggers", len(rows))
	}
}

func TestTransferKindsIsRepeatable(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if _, err := h.planBloggers(ctx, []byte("Instagram,Країна\nolena,PL\n"), true); err != nil {
		t.Fatal(err)
	}
	first, err := h.planAds(ctx, []byte(adKindsCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if first.Create != 4 || first.Skipped != 1 {
		t.Fatalf("first run: %+v", first)
	}
	again, err := h.planAds(ctx, []byte(adKindsCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if again.Unchanged != 4 || again.Applied != 0 {
		t.Errorf("second run: %+v", again)
	}
	ads, err := h.repo.ListAds(ctx, AdQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range ads {
		if a.SourceID == "mvpB" && a.Kind != KindLive {
			t.Errorf("kind = %q, want live", a.Kind)
		}
	}
}
