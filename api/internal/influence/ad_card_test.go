package influence

import (
	"testing"
	"time"
)

func TestExpectedPage(t *testing.T) {
	cases := []struct {
		name string
		ad   Ad
		want string
	}{
		{"picked wins", Ad{Country: "UA", BrandPage: PageWorld}, PageWorld},
		{"ukraine", Ad{Country: "UA"}, PageMain},
		{"elsewhere", Ad{Country: "PL"}, PageWorld},
		{"no country", Ad{}, ""},
	}
	for _, c := range cases {
		if got := ExpectedPage(c.ad); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPlanWindow(t *testing.T) {
	cases := []struct {
		name     string
		ad       Ad
		from, to string
	}{
		{"whole month", Ad{Month: "2026-02"}, "2026-02-01", "2026-02-28"},
		{"dates set", Ad{Month: "2026-02", PlanFrom: day("2026-02-10"), PlannedDate: day("2026-02-20")}, "2026-02-10", "2026-02-20"},
		{"old record: only the end", Ad{Month: "2026-11", PlannedDate: day("2026-11-15")}, "2026-11-01", "2026-11-15"},
		{"nothing", Ad{}, "", ""},
	}
	for _, c := range cases {
		from, to := PlanWindow(c.ad)
		if fmtDay(from) != c.from || fmtDay(to) != c.to {
			t.Errorf("%s: got %s–%s, want %s–%s", c.name, fmtDay(from), fmtDay(to), c.from, c.to)
		}
	}
}

func fmtDay(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

func TestReconcileFee(t *testing.T) {
	cases := []struct {
		name                  string
		prevPrice, fee, price float64
		cur                   string
		wantFee, wantPrice    float64
	}{
		{"card typed a price in UAH", 1000, 1000, 1500, "UAH", 1500, 1500},
		{"table typed a fee", 1000, 1200, 1000, "UAH", 1200, 1200},
		{"empty currency reads as UAH", 0, 800, 0, "", 800, 800},
		{"foreign price leaves the fee", 100, 5000, 150, "EUR", 5000, 150},
	}
	for _, c := range cases {
		fee, price := ReconcileFee(c.prevPrice, c.fee, c.price, c.cur)
		if fee != c.wantFee || price != c.wantPrice {
			t.Errorf("%s: got %v/%v, want %v/%v", c.name, fee, price, c.wantFee, c.wantPrice)
		}
	}
}

func TestNormPostURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                               "",
		" https://instagram.com/reel/x ": "https://instagram.com/reel/x",
		"instagram.com/reel/x":           "https://instagram.com/reel/x",
		"//instagram.com/reel/x":         "https://instagram.com/reel/x",
		"http://a.b":                     "http://a.b",
	} {
		if got := NormPostURL(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestReferral(t *testing.T) {
	off, on := false, true
	cases := []struct {
		name  string
		ad    Ad
		ref   bool
		shown bool
		pay   float64
		due   string
	}{
		{"plain payment", Ad{Deal: DealPayment}, false, false, 0, ""},
		{"referral deal: the minimum wins", Ad{Deal: DealReferral, PromoSales: 10000, RefMin: 3000, PublishedAt: day("2026-11-01")}, true, true, 3000, "2026-12-06"},
		{"the bonus wins", Ad{RefOn: &on, PromoSales: 50000, RefMin: 3000, PlannedDate: day("2026-11-10")}, true, true, 5000, "2026-12-15"},
		{"switched off but sales counted", Ad{RefOn: &off, PromoSales: 1000}, true, false, 100, ""},
		{"only a minimum opens the block", Ad{RefMin: 500}, false, true, 0, ""},
	}
	for _, c := range cases {
		r, ok := ReferralOf(c.ad, DefaultRulesSettings())
		if ok != c.ref || RefShown(c.ad) != c.shown || r.Pay != c.pay || fmtDay(r.Due) != c.due {
			t.Errorf("%s: got ref=%v shown=%v pay=%v due=%s", c.name, ok, RefShown(c.ad), r.Pay, fmtDay(r.Due))
		}
	}
}

func TestApplyAdCardFields(t *testing.T) {
	s := func(v string) *string { return &v }
	f := func(v float64) *float64 { return &v }
	on := true

	t.Run("a typed link needs the day it came out", func(t *testing.T) {
		ad := Ad{Stage: StageAgreed}
		if code, _ := applyAd(&ad, adReq{PostURL: "instagram.com/reel/1"}); code != "published_required" {
			t.Fatalf("got %q", code)
		}
	})
	t.Run("link and day: manual, published, scheme added", func(t *testing.T) {
		ad := Ad{Stage: StageAgreed}
		if code, _ := applyAd(&ad, adReq{PostURL: "instagram.com/reel/1", PublishedAt: "2026-11-03"}); code != "" {
			t.Fatal(code)
		}
		if !ad.URLManual || !ad.PubManual || ad.Stage != StagePublished || ad.PostURL != "https://instagram.com/reel/1" {
			t.Fatalf("got %+v", ad)
		}
	})
	t.Run("an unchanged link marks nothing", func(t *testing.T) {
		ad := Ad{Stage: StagePublished, PostURL: "https://x", PublishedAt: day("2026-11-03")}
		if code, _ := applyAd(&ad, adReq{PostURL: "https://x", PublishedAt: "2026-11-03"}); code != "" {
			t.Fatal(code)
		}
		if ad.URLManual || ad.PubManual {
			t.Fatalf("got %+v", ad)
		}
	})
	t.Run("a cancelled ad stays cancelled", func(t *testing.T) {
		ad := Ad{Stage: StageCanceled, PostURL: "https://x", PublishedAt: day("2026-11-03")}
		if code, _ := applyAd(&ad, adReq{PostURL: "https://x", PublishedAt: "2026-11-03"}); code != "" || ad.Stage != StageCanceled {
			t.Fatalf("%q %+v", code, ad)
		}
	})
	t.Run("card fields are written", func(t *testing.T) {
		ad := Ad{Stage: StagePlanned}
		req := adReq{
			PlanFrom: s("2026-11-05"), PlannedDate: "2026-11-20", Country: s("pl"), BrandPage: s("@brand.world"),
			Price: f(2500), Currency: s("uah"), Promo: s("ANNA10"), PromoResult: s("12 замовлень"),
			RefOn: &on, RefMin: f(3000), RefFrom: s("2026-11-01"), RefTo: s("2026-11-30"), RefPaidAt: s("2026-12-01"),
			Materials: s("база, топ"), TTN: s("2045"),
		}
		if code, reason := applyAd(&ad, req); code != "" {
			t.Fatal(code, reason)
		}
		if fmtDay(ad.PlanFrom) != "2026-11-05" || ad.Country != "PL" || ad.BrandPage != PageWorld ||
			ad.Price != 2500 || ad.Fee != 2500 || ad.Currency != "UAH" || ad.Promo != "ANNA10" ||
			ad.PromoResult != "12 замовлень" || ad.RefOn == nil || !*ad.RefOn || ad.RefMin != 3000 ||
			fmtDay(ad.RefFrom) != "2026-11-01" || fmtDay(ad.RefTo) != "2026-11-30" || fmtDay(ad.RefPaidAt) != "2026-12-01" ||
			ad.Materials != "база, топ" || ad.TTN != "2045" || ad.Month != "2026-11" {
			t.Fatalf("got %+v", ad)
		}
	})
	t.Run("a save without the card's fields keeps them", func(t *testing.T) {
		ad := Ad{Stage: StagePlanned, BrandPage: PageMain, Promo: "X", TTN: "1", RefMin: 5, RefOn: &on, Country: "UA", Price: 700, Fee: 700}
		if code, _ := applyAd(&ad, adReq{Fee: 700}); code != "" {
			t.Fatal(code)
		}
		if ad.BrandPage != PageMain || ad.Promo != "X" || ad.TTN != "1" || ad.RefMin != 5 || ad.RefOn == nil || ad.Country != "UA" || ad.Price != 700 {
			t.Fatalf("got %+v", ad)
		}
	})
	t.Run("refused values", func(t *testing.T) {
		for want, req := range map[string]adReq{
			"invalid_brand_page": {BrandPage: s("someone")},
			"invalid_currency":   {Currency: s("XYZ")},
			"invalid_country":    {Country: s("Poland")},
			"invalid_amount":     {Price: f(-1)},
			"invalid_date":       {RefPaidAt: s("1.12.2026")},
		} {
			ad := Ad{Stage: StagePlanned}
			if code, _ := applyAd(&ad, req); code != want {
				t.Errorf("%s: got %q", want, code)
			}
		}
	})
}

func TestCriteria(t *testing.T) {
	cases := []struct {
		name string
		b    Blogger
		want [2]string
	}{
		{"ukraine needs 3000", Blogger{Country: "UA", Followers: 2500, AvgViews: 6000}, [2]string{"bad", "ok"}},
		{"elsewhere 2000 is enough", Blogger{Country: "PL", Followers: 2500, AvgViews: 4000}, [2]string{"ok", "bad"}},
		{"not entered", Blogger{}, [2]string{"na", "na"}},
	}
	for _, c := range cases {
		got := Criteria(c.b)
		for i, cr := range got {
			v := "bad"
			switch {
			case cr.NA:
				v = "na"
			case cr.OK:
				v = "ok"
			}
			if v != c.want[i] {
				t.Errorf("%s: %s is %s, want %s", c.name, cr.Key, v, c.want[i])
			}
		}
	}
}

func TestLastAdPriceAndMissing(t *testing.T) {
	ads := []Ad{
		{ID: "a", Stage: StagePublished, Fee: 1000, PublishedAt: day("2026-10-05")},
		{ID: "b", Stage: StagePlanned, Fee: 1500, BarterValue: 200, PlannedDate: day("2026-11-15")},
		{ID: "c", Stage: StageCanceled, Fee: 9000, PlannedDate: day("2026-12-01")},
		{ID: "d", Stage: StagePlanned, PlannedDate: day("2026-12-10")},
		{ID: "e", Stage: StagePlanned, Kind: "content", Fee: 300, PlannedDate: day("2026-12-11")},
	}
	p, ok := LastAdPrice(ads)
	if !ok || p.AdID != "b" || p.Value != 1700 || p.At != "2026-11-15" {
		t.Fatalf("got %+v %v", p, ok)
	}
	if _, ok := LastAdPrice(nil); ok {
		t.Fatal("no ads, no price")
	}
	b := Blogger{Followers: 10}
	if got := MissingFields(b, false); len(got) != 3 || got[0] != ReqCountry || got[1] != ReqAvgViews || got[2] != ReqPrice {
		t.Fatalf("got %v", got)
	}
	if got := MissingFields(Blogger{Country: "UA", Followers: 1, AvgViews: 1}, true); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestTrackOf(t *testing.T) {
	now := *day("2026-11-20")
	cases := []struct {
		name  string
		ad    Ad
		v     string
		state string
		tone  string
		n     int
	}{
		{"cancelled", Ad{Stage: StageCanceled}, "", TrackCancelled, "", 0},
		{"content is not searched", Ad{Stage: StagePlanned, Kind: "content"}, "", TrackNotAd, "", 0},
		{"evaluated dear", Ad{Stage: StageEvaluated}, VerdictDear, TrackEvaluated, "bad", 0},
		{"evaluated without views", Ad{Stage: StageEvaluated}, "", TrackEvaluatedNone, "warn", 0},
		{"day 5 of 14", Ad{Stage: StagePublished, PublishedAt: day("2026-11-15")}, "", TrackDay, "ok", 5},
		{"waits for the result", Ad{Stage: StagePublished, PublishedAt: day("2026-11-01")}, "", TrackWaitResult, "warn", 19},
		{"out with no date", Ad{Stage: StagePublished}, "", TrackNoPubDate, "warn", 0},
		{"whole month, searching", Ad{Stage: StagePlanned, Month: "2026-11"}, "", TrackSearchMonth, "acc", 0},
		{"whole month over", Ad{Stage: StagePlanned, Month: "2026-10"}, "", TrackMonthOver, "bad", 0},
		{"next month", Ad{Stage: StagePlanned, Month: "2026-12"}, "", TrackNoDateYet, "", 0},
		{"plan ahead", Ad{Stage: StagePlanned, Month: "2026-11", PlanFrom: day("2026-11-25"), PlannedDate: day("2026-11-30")}, "", TrackFrom, "", 0},
		{"single day: search 3 days before", Ad{Stage: StagePlanned, Month: "2026-11", PlannedDate: day("2026-11-22")}, "", TrackSearching, "acc", 0},
		{"overdue", Ad{Stage: StageAgreed, Month: "2026-11", PlannedDate: day("2026-11-10")}, "", TrackOverdue, "bad", 10},
	}
	for _, c := range cases {
		got := TrackOf(c.ad, c.v, now, DefaultRulesSettings())
		n := got.Day + got.Late
		if got.State != c.state || got.Tone != c.tone || n != c.n {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	if got := LateDays(Ad{Stage: StageAgreed, Month: "2026-11", PlannedDate: day("2026-11-18")}, now); got != 2 {
		t.Errorf("late: got %d", got)
	}
	if got := LateDays(Ad{Stage: StagePublished, Month: "2026-10"}, now); got != 0 {
		t.Errorf("out is never late: got %d", got)
	}
}
