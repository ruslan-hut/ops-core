package influence

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A year is read whole: 2026 passed 500 ads and the year view dropped one.
func TestAdsReadsAWholeYear(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	for i := 0; i < 501; i++ {
		ad := Ad{ID: fmt.Sprintf("AD%03d", i), Month: fmt.Sprintf("2026-%02d", i%12+1), Stage: StagePlanned, Country: "UA"}
		if err := h.repo.SaveAd(ctx, ad); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		query string
		want  int
	}{
		{"month=2026", 501},
		{"month=2026&limit=10", 10},
		{"", 500}, // no period: the page size stays
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.Ads(w, httptest.NewRequest(http.MethodGet, "/influence/ads?"+tt.query, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			var body struct {
				Ads     []json.RawMessage `json:"ads"`
				Summary struct {
					Ads int `json:"ads"`
				} `json:"summary"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Ads) != tt.want || body.Summary.Ads != tt.want {
				t.Errorf("ads = %d, summary.ads = %d; want %d", len(body.Ads), body.Summary.Ads, tt.want)
			}
		})
	}
}

// The table's row carries the blogger's name and promo code, and the summary
// its «Разом» row, over the live ads listed.
func TestAdsCarryBloggerAndTotals(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if _, err := h.planBloggers(ctx, []byte("Instagram,Ім'я,Країна,Промокод\nolena,Олена,PL,OLENA10\n"), true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.planAds(ctx, []byte("Блогер,ID інтеграції,Місяць,Етап (пульт),Бюджет,Очікувані перегляди,Share\n"+
		"olena,a1,2026-10,agreed,1000,10000,yes\nolena,a2,2026-10,cancelled,500,1000,\n"), true); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.Ads(w, httptest.NewRequest(http.MethodGet, "/influence/ads?month=2026-10", nil))
	var body struct {
		Ads []struct {
			BloggerName  string `json:"bloggerName"`
			BloggerPromo string `json:"bloggerPromo"`
			ShareContent string `json:"shareContent"`
		} `json:"ads"`
		Summary struct {
			Table *AdTotals `json:"table"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(body.Ads) != 2 || body.Ads[0].BloggerName != "Олена" || body.Ads[0].BloggerPromo != "OLENA10" {
		t.Fatalf("ads: %+v", body.Ads)
	}
	tb := body.Summary.Table
	if tb == nil || tb.Ads != 1 || tb.Fee != 1000 || tb.Stages[StageAgreed] != 1 || tb.ShareYes != 1 || tb.Promo != 1 {
		t.Errorf("table: %+v", tb)
	}
}
