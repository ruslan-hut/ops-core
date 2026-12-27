package influence

import (
	"reflect"
	"testing"
)

func TestPlanAdsByCountry(t *testing.T) {
	bloggers := map[string]Blogger{
		"BL1": {ID: "BL1", Handle: "zoya", Name: "Zoya", Followers: 12000, AvgViews: 8000},
		"BL2": {ID: "BL2", Handle: "anna", Followers: 5000, ClaudeViews: &ClaudeViews{Avg: 3100.4}},
	}
	paid := &AdPayment{Paid: true, PaidUAH: 1500}
	ads := []Ad{
		{ID: "a1", BloggerID: "BL1", Country: "GB", Kind: KindAd, Stage: StagePlanned, Fee: 1000, BarterValue: 200, Deal: ""},
		{ID: "a2", BloggerID: "BL1", Country: "GB", Kind: KindAd, Stage: StagePublished, Fee: 1000, Deal: DealBarter, GoodsCost: 900, BlockSize: 1},
		{ID: "a3", BloggerID: "BL2", Country: "gb", Kind: KindAd, Stage: StagePlanned, Fee: 1000, Payment: paid},
		{ID: "a4", BloggerID: "BL2", Country: "GB", Kind: KindAd, Stage: StageCanceled, Fee: 9999},
		{ID: "a5", BloggerID: "BL2", Country: "GB", Kind: KindContent, Stage: StagePlanned, Fee: 9999},
		{ID: "a6", BloggerID: "BL9", Country: "ES", Kind: KindAd, Stage: StagePlanned, Fee: 300},
	}
	got := planAdsByCountry([]string{"GB", "DE", "ES"}, ads, bloggers)
	want := []PlanAdsCountry{
		{Country: "GB", Ads: 3, Pay: 3700, Bloggers: []PlanAdsBlogger{
			{BloggerID: "BL2", Handle: "anna", Followers: 5000, AvgViews: 3100, Ads: 1, Pay: 1500, AdID: "a3"},
			{BloggerID: "BL1", Handle: "zoya", Name: "Zoya", Followers: 12000, AvgViews: 8000, Deal: DealBarter, Ads: 2, Pay: 2200, AdID: "a1"},
		}},
		{Country: "DE", Bloggers: []PlanAdsBlogger{}},
		{Country: "ES", Ads: 1, Pay: 300, Bloggers: []PlanAdsBlogger{{BloggerID: "BL9", Handle: "BL9", Ads: 1, Pay: 300, AdID: "a6"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestQuickAd(t *testing.T) {
	tests := []struct {
		name    string
		b       Blogger
		ads     []Ad
		price   float64
		cur     string
		views   float64
		deal    string
		country bool
	}{
		{name: "the card's reels price in its currency", b: Blogger{ID: "B", Country: "GB", PriceReels: 300, Currency: "GBP", AvgViews: 20000},
			price: 300, cur: "GBP", views: 20000},
		{name: "no currency on the card is the base", b: Blogger{ID: "B", Country: "GB", PriceReels: 300}, price: 300, cur: "UAH"},
		{name: "the latest ad's price, its deal and views", b: Blogger{ID: "B", Country: "GB", PriceReels: 300, Currency: "GBP"},
			ads: []Ad{
				{ID: "o", Kind: KindAd, Stage: StageEvaluated, Month: "2026-10", Fee: 9000, Deal: DealPayment, Fact: Fact{Views: 40000}},
				{ID: "n", Kind: KindAd, Stage: StageEvaluated, Month: "2026-11", Fee: 12000.4, BarterValue: 1000, Deal: DealBarter, Fact: Fact{Views: 60000}},
			},
			price: 13000, cur: "UAH", views: 50000, deal: DealBarter},
		{name: "nothing known", b: Blogger{ID: "B"}, country: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := quickAd(tt.b, "GB", "2027-02", tt.ads, "UAH")
			if r.BloggerID != "B" || r.Month != "2027-02" || *r.PlanFrom != "2027-02-01" || r.PlannedDate != "2027-02-28" || *r.Kind != KindAd || r.Count != 1 {
				t.Errorf("window %+v", r)
			}
			price, cur := 0.0, ""
			if r.Price != nil {
				price, cur = *r.Price, *r.Currency
			}
			if price != tt.price || cur != tt.cur || r.ExpectedViews != tt.views || r.Deal != tt.deal {
				t.Errorf("price %v %q views %v deal %q", price, cur, r.ExpectedViews, r.Deal)
			}
			if (r.Country != nil) != tt.country {
				t.Errorf("country %v", r.Country)
			}
		})
	}
}

func TestUkMonthLabelAndEnd(t *testing.T) {
	if got := ukMonthLabel("2027-01"); got != "Січень 2027" {
		t.Errorf("label %q", got)
	}
	if got := monthEnd("2028-02"); got != "2028-02-29" {
		t.Errorf("end %q", got)
	}
	if currencyOf("GB") != "GBP" || currencyOf("ES") != "EUR" {
		t.Error("currency by country")
	}
}
