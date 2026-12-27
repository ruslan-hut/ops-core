package influence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestCountryBloggers(t *testing.T) {
	on := func(day string) *time.Time {
		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	bloggers := []Blogger{
		{ID: "a", Handle: "a", PriceReels: 50, Currency: "EUR"},
		{ID: "b", Handle: "b", Status: BloggerStatusActive, PriceReels: 50, Currency: "EUR"},
		{ID: "c", Handle: "c"},
	}
	ads := []Ad{
		{ID: "1", BloggerID: "b", Month: "2026-10", PlannedDate: on("2026-10-05"), Fee: 900, Deal: DealPayment},
		{ID: "2", BloggerID: "b", Month: "2026-11", PlannedDate: on("2026-11-05"), Fee: 100, Deal: DealBarter},
		{ID: "3", BloggerID: "b", Month: "2026-12", PlannedDate: on("2026-12-05"), Fee: 700, Stage: StageCanceled},
		{ID: "4", BloggerID: "b", Month: "2026-12", PlannedDate: on("2026-12-06"), Fee: 700, Kind: KindContent},
	}
	got := countryBloggers(bloggers, ads, "UAH")
	if len(got) != 3 || got[0].ID != "b" || got[1].ID != "a" || got[2].ID != "c" {
		t.Fatalf("order: %+v", got)
	}
	b, a, c := got[0], got[1], got[2]
	if b.Ads != 2 || !b.Barter || b.Price == nil || *b.Price != (countryPrice{100, "UAH", "2026-11-05", priceFromAd}) {
		t.Errorf("latest counted ad: %+v %+v", b, b.Price)
	}
	if a.Ads != 0 || a.Price == nil || *a.Price != (countryPrice{50, "EUR", "", priceFromCard}) {
		t.Errorf("price by hand: %+v %+v", a, a.Price)
	}
	if c.Price != nil || c.Barter {
		t.Errorf("no price: %+v", c)
	}
}

func TestCountryCard(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	for _, b := range []Blogger{
		{ID: "pl1", Handle: "pl1", Country: "PL"},
		{ID: "pl2", Handle: "pl2", Country: "PL", Archived: true},
		{ID: "cz1", Handle: "cz1", Country: "CZ"},
	} {
		if _, err := repo.bloggers.InsertOne(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []Ad{
		{ID: "1", BloggerID: "pl1", Country: "PL", Month: "2026-11"},
		{ID: "2", BloggerID: "pl1", Country: "CZ", Month: "2026-11"},
		{ID: "3", BloggerID: "cz1", Country: "PL", Month: "2026-11", Stage: StageCanceled},
	} {
		if err := repo.SaveAd(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	r := chi.NewRouter()
	r.Get("/countries/{code}/card", NewHandler(repo, nil).CountryCard)
	for _, tc := range []struct {
		code         string
		status       int
		worked, rows int
	}{{"pl", 200, 2, 1}, {"DE", 200, 0, 0}, {"POL", 422, 0, 0}} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/countries/"+tc.code+"/card", nil))
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.code, w.Code, w.Body)
		}
		if w.Code != 200 {
			continue
		}
		var got struct {
			Worked   int              `json:"worked"`
			Bloggers []countryBlogger `json:"bloggers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Worked != tc.worked || got.Bloggers == nil || len(got.Bloggers) != tc.rows {
			t.Errorf("%s: %+v", tc.code, got)
		}
		if tc.rows == 1 && got.Bloggers[0].Ads != 2 {
			t.Errorf("ads in every country: %+v", got.Bloggers[0])
		}
	}
}
