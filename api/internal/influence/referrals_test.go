package influence

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestReferralPaidAndStatus(t *testing.T) {
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	// 35 days before the 24th and the 23rd of December.
	dueToday, dueYesterday := day("2026-11-19"), day("2026-11-18")
	paid := func(at *time.Time) *AdPayment { return &AdPayment{Paid: true, PaidAt: at} }
	cases := []struct {
		name   string
		ad     Ad
		due    string
		paidAt string
		status string
	}{
		{"no date: no deadline, waiting", Ad{Deal: DealReferral}, "", "", ReferralWaiting},
		{"the deadline day is not late", Ad{Deal: DealReferral, PublishedAt: dueToday}, "2026-12-24", "", ReferralWaiting},
		{"the day after is", Ad{Deal: DealReferral, PublishedAt: dueYesterday}, "2026-12-23", "", ReferralLate},
		{"publication wins over the plan", Ad{Deal: DealReferral, PublishedAt: dueToday, PlannedDate: day("2026-10-01")}, "2026-12-24", "", ReferralWaiting},
		{"the card's date, past the deadline", Ad{Deal: DealReferral, PublishedAt: dueYesterday, RefPaidAt: day("2026-12-24")}, "2026-12-23", "2026-12-24", ReferralPaid},
		{"1C paid a referral deal", Ad{Deal: DealReferral, PublishedAt: dueYesterday, Payment: paid(day("2026-12-20"))}, "2026-12-23", "2026-12-20", ReferralPaid},
		{"1C paid without a date", Ad{Deal: DealReferral, Payment: paid(nil)}, "", "", ReferralPaid},
		{"1C has not paid yet", Ad{Deal: DealReferral, PublishedAt: dueYesterday, Payment: &AdPayment{}}, "2026-12-23", "", ReferralLate},
		{"1C paid the fee, not the bonus", Ad{Deal: DealPayment, PromoSales: 1000, PublishedAt: dueYesterday, Payment: paid(day("2026-12-20"))}, "2026-12-23", "", ReferralLate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, ok := ReferralOf(c.ad, DefaultRulesSettings())
			if !ok {
				t.Fatal("not a referral")
			}
			if fmtDay(r.Due) != c.due || fmtDay(r.PaidAt) != c.paidAt || r.StatusAt(now) != c.status {
				t.Errorf("due %q, paid %q, status %q", fmtDay(r.Due), fmtDay(r.PaidAt), r.StatusAt(now))
			}
		})
	}
}

func TestReferralAds(t *testing.T) {
	got := referralAds([]Ad{
		{ID: "undated", Deal: DealReferral, Month: "2026-01"},
		{ID: "later", Deal: DealReferral, PublishedAt: day("2026-11-20")},
		{ID: "plain", Deal: DealPayment, PublishedAt: day("2026-11-01")},
		{ID: "cancelled", Deal: DealReferral, Stage: StageCanceled, PublishedAt: day("2026-11-01")},
		{ID: "b", PromoSales: 10, PlannedDate: day("2026-11-10")},
		{ID: "a", PromoSales: 10, PublishedAt: day("2026-11-10")},
		{ID: "content", Deal: DealReferral, Kind: KindContent, PublishedAt: day("2025-05-01")},
	}, DefaultRulesSettings())
	ids := []string{}
	for _, a := range got {
		ids = append(ids, a.ID)
	}
	if want := []string{"content", "a", "b", "later", "undated"}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

// The table is not cut to a period: only the country narrows it.
func TestAdReferralsReadsEveryMonth(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	for _, a := range []Ad{
		{ID: "ua26", Month: "2026-11", Country: "UA", Stage: StagePublished, Deal: DealReferral, PublishedAt: day("2026-11-01"), PromoSales: 50000, RefMin: 3000},
		{ID: "ua25", Month: "2025-03", Country: "UA", Stage: StagePublished, Deal: DealReferral, PublishedAt: day("2025-03-01"), RefMin: 3000, RefPaidAt: day("2025-04-01")},
		{ID: "pl27", Month: "2027-01", Country: "PL", Stage: StagePlanned, Deal: DealReferral},
		{ID: "fee", Month: "2026-11", Country: "UA", Stage: StagePublished, Deal: DealPayment},
	} {
		if err := h.repo.SaveAd(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string][]string{
		"":            {"ua25", "ua26", "pl27"},
		"?country=ua": {"ua25", "ua26"},
		"?country=DE": {},
	} {
		w := httptest.NewRecorder()
		h.AdReferrals(w, httptest.NewRequest(http.MethodGet, "/influence/ads/referrals"+query, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%q: %d %s", query, w.Code, w.Body)
		}
		var body struct {
			RefPct float64 `json:"refPct"`
			Ads    []struct {
				ID       string   `json:"id"`
				Referral Referral `json:"referral"`
			} `json:"ads"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, a := range body.Ads {
			ids = append(ids, a.ID)
			if a.ID == "ua26" && (a.Referral.Pay != 5000 || a.Referral.Bonus != 5000) {
				t.Errorf("ua26: %+v", a.Referral)
			}
			if a.ID == "ua25" && (a.Referral.Pay != 3000 || a.Referral.Status != ReferralPaid) {
				t.Errorf("ua25: %+v", a.Referral)
			}
		}
		if !slices.Equal(ids, want) || body.RefPct != 10 {
			t.Errorf("%q: got %v (%v%%), want %v", query, ids, body.RefPct, want)
		}
	}
}
