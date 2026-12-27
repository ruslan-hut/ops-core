package influence

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// «+ Додати блогера» under a country: a handle the base has gets an ad at
// once; one it hasn't is refused until the press says create, and then gets
// a card and the ad — and a second press makes no second card.
func TestAdQuick(t *testing.T) {
	r := testRepo(t)
	h := NewHandler(r, nil)
	ctx := context.Background()
	if err := r.SaveBlogger(ctx, Blogger{ID: "BL1", Handle: "olena", Country: "GB", PriceReels: 250, Currency: "GBP", AvgViews: 30000}); err != nil {
		t.Fatal(err)
	}
	if err := r.SavePlan(ctx, Plan{Month: "2027-01", Rows: map[string]PlanRow{"GB": {Count: 20}, "ES": {Count: 20}}}); err != nil {
		t.Fatal(err)
	}
	post := func(body map[string]any) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		h.AdQuick(w, httptest.NewRequest("POST", "/influence/ads/quick", bytes.NewReader(b)))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	code, out := post(map[string]any{"handle": "https://www.instagram.com/Olena/", "country": "GB", "month": "2027-01"})
	if code != 201 || out["created"] != false {
		t.Fatalf("known handle: %d %v", code, out)
	}
	ad := out["ad"].(map[string]any)
	if ad["bloggerId"] != "BL1" || ad["price"] != 250.0 || ad["currency"] != "GBP" || ad["expectedViews"] != 30000.0 {
		t.Errorf("ad %v", ad)
	}

	if code, out = post(map[string]any{"handle": "@new.one", "country": "es", "month": "2027-01"}); code != 404 {
		t.Fatalf("unknown handle without create: %d %v", code, out)
	}
	if code, out = post(map[string]any{"handle": "@new.one", "country": "es", "month": "2027-01", "create": true}); code != 201 || out["created"] != true {
		t.Fatalf("create: %d %v", code, out)
	}
	nb := out["blogger"].(map[string]any)
	if nb["handle"] != "new.one" || nb["country"] != "ES" || nb["status"] != BloggerStatusTalks || nb["currency"] != "EUR" {
		t.Errorf("new card %v", nb)
	}
	if src := nb["source"].([]any); len(src) != 1 || src[0] != "План / факт · Січень 2027" {
		t.Errorf("source %v", src)
	}
	if code, out = post(map[string]any{"handle": "new.one", "country": "ES", "month": "2027-01", "create": true}); code != 201 || out["created"] != false {
		t.Fatalf("second press: %d %v", code, out)
	}
	cards, err := r.ListBloggers(ctx, BloggerQuery{Text: "new.one"})
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards %d %v", len(cards), err)
	}

	for _, bad := range []map[string]any{
		{"handle": "", "country": "GB", "month": "2027-01"},
		{"handle": "x", "country": "GBR", "month": "2027-01"},
		{"handle": "x", "country": "GB", "month": "2027-Q1"},
	} {
		if code, _ := post(bad); code != 422 {
			t.Errorf("%v: %d", bad, code)
		}
	}

	w := httptest.NewRecorder()
	h.AdPlanCountries(w, httptest.NewRequest("GET", "/influence/ads/by-country?month=2027-Q1", nil))
	if w.Code != 200 {
		t.Fatalf("by-country %d %s", w.Code, w.Body)
	}
	var got struct {
		Countries []struct {
			Country  string
			Ads      int
			Bloggers []struct {
				Handle string
				Ads    int
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	ads := map[string]int{}
	for _, c := range got.Countries {
		ads[c.Country] = c.Ads
	}
	if len(got.Countries) != 2 || ads["GB"] != 1 || ads["ES"] != 2 {
		t.Errorf("by-country %+v", got.Countries)
	}
}
