package influence

import "testing"

func TestShareAfterContent(t *testing.T) {
	tests := []struct {
		score       float64
		share, want string
	}{
		{0, ShareYes, ShareYes},
		{1, ShareYes, ShareNA},
		{3, ShareNo, ShareNA},
		{4, ShareNA, ShareNo},
		{5, ShareNA, ShareNo},
		{4, ShareYes, ShareYes},
		{5, ShareNo, ShareNo},
	}
	for _, tt := range tests {
		if got := ShareAfterContent(tt.score, tt.share); got != tt.want {
			t.Errorf("ShareAfterContent(%v, %q) = %q, want %q", tt.score, tt.share, got, tt.want)
		}
	}
}

func TestKnownWaitAndShare(t *testing.T) {
	for _, s := range []string{"", WaitYes, WaitNo} {
		if !KnownWait(s) {
			t.Errorf("wait %q must be known", s)
		}
	}
	for _, s := range []string{"", ShareNo, ShareYes, ShareNA} {
		if !KnownShare(s) {
			t.Errorf("share %q must be known", s)
		}
	}
	if KnownWait("maybe") || KnownShare("maybe") {
		t.Error("unknown answers must be refused")
	}
	if (Ad{}).Share() != ShareNo {
		t.Error("an unset share reads as no")
	}
}

// A content mark moves the share as the pult's select does; a save that
// leaves the mark alone keeps the share picked by hand.
func TestApplyAdMovesShareWithContent(t *testing.T) {
	yes := ShareYes
	ad := Ad{ContentScore: 5, ShareContent: ShareYes}
	if code, _ := applyAd(&ad, adReq{ContentScore: 2}); code != "" || ad.ShareContent != ShareNA {
		t.Fatalf("mark 2: share = %q (%s)", ad.ShareContent, code)
	}
	if code, _ := applyAd(&ad, adReq{ContentScore: 4}); code != "" || ad.ShareContent != ShareNo {
		t.Fatalf("mark 4 after na: share = %q (%s)", ad.ShareContent, code)
	}
	if code, _ := applyAd(&ad, adReq{ContentScore: 4, ShareContent: &yes}); code != "" || ad.ShareContent != ShareYes {
		t.Fatalf("same mark, share picked: %q (%s)", ad.ShareContent, code)
	}
	if code, _ := applyAd(&ad, adReq{ContentScore: 4}); code != "" || ad.ShareContent != ShareYes {
		t.Fatalf("a save without share keeps it: %q (%s)", ad.ShareContent, code)
	}
	bad := "maybe"
	if code, _ := applyAd(&ad, adReq{ContentScore: 4, ShareContent: &bad}); code != "invalid_share_content" {
		t.Errorf("unknown share: code %q", code)
	}
	if code, _ := applyAd(&ad, adReq{ContentScore: 4, WaitContent: &bad}); code != "invalid_wait_content" {
		t.Errorf("unknown wait: code %q", code)
	}
}

func TestTotals(t *testing.T) {
	scored := Score{Value: 8, Parts: []ScorePart{{Key: "price"}}}
	rows := []TotalRow{
		{Ad: Ad{BloggerID: "a", Country: "PL", Stage: StageEvaluated, Fee: 1000, ExpectedViews: 10000,
			Fact: Fact{Views: 20000, Likes: 900, Comments: 100, Reactions: true}, ContentScore: 4,
			WaitContent: WaitYes, ShareContent: ShareYes, PromoSales: 500,
			Payment: &AdPayment{Paid: true}}, Score: scored, HasPromo: true},
		{Ad: Ad{BloggerID: "a", Country: "PL", Stage: StagePublished, Fee: 1000, ExpectedViews: 10000,
			Fact: Fact{Views: 5000}, ERSnap: &ERSnap{Views: 4000, Likes: 200, Reactions: true}, ContentScore: 2,
			WaitContent: WaitNo, ShareContent: ShareNA}, Score: Score{Value: 6, Parts: []ScorePart{{Key: "price"}}, Preliminary: true}, HasPromo: true},
		{Ad: Ad{BloggerID: "b", Country: "PL", Stage: StageAgreed, Fee: 2000, ExpectedViews: 30000}, Score: Score{Why: NoFact}},
		{Ad: Ad{BloggerID: "c", Country: "PL", Stage: StageCanceled, Fee: 9999}},
	}
	got := Totals(rows)
	if got.Ads != 3 || got.Bloggers != 2 || got.Out != 2 {
		t.Errorf("counts: ads %d bloggers %d out %d", got.Ads, got.Bloggers, got.Out)
	}
	if got.Fee != 4000 || got.Cost != 4000 || got.Expected != 50000 {
		t.Errorf("money: fee %v cost %v expected %v", got.Fee, got.Cost, got.Expected)
	}
	if got.WithFact != 2 || got.FactViews != 25000 || got.FactExpected != 20000 {
		t.Errorf("fact: %d %v %v", got.WithFact, got.FactViews, got.FactExpected)
	}
	// (1000 + 200) ÷ (20000 + 4000): the snapshot weighs by its own views.
	if got.ER == nil || !near(*got.ER, 5) {
		t.Errorf("er = %v, want 5", got.ER)
	}
	// plan: 4000 ÷ 50000; fact: 2000 ÷ 25000
	if got.PlanCPV == nil || !near(*got.PlanCPV, 0.08) || got.FactCPV == nil || !near(*got.FactCPV, 0.08) {
		t.Errorf("cpv: plan %v fact %v", got.PlanCPV, got.FactCPV)
	}
	if got.Stages[StageEvaluated] != 1 || got.Stages[StageAgreed] != 1 || got.Stages[StageCanceled] != 0 {
		t.Errorf("stages: %v", got.Stages)
	}
	if got.WaitYes != 1 || got.WaitNo != 1 || got.ShareYes != 1 || got.ShareNA != 1 {
		t.Errorf("content flags: %+v", got)
	}
	if got.ContentAvg == nil || !near(*got.ContentAvg, 3) || got.Contented != 2 {
		t.Errorf("content avg %v of %d", got.ContentAvg, got.Contented)
	}
	if got.ScoreAvg == nil || !near(*got.ScoreAvg, 7) || got.Scored != 2 {
		t.Errorf("score avg %v of %d", got.ScoreAvg, got.Scored)
	}
	if got.Promo != 2 || got.Sales != 500 || got.Paid != 1 {
		t.Errorf("promo %d sales %v paid %d", got.Promo, got.Sales, got.Paid)
	}
	if empty := Totals(nil); empty.Ads != 0 || empty.ER != nil || empty.PlanCPV != nil {
		t.Errorf("empty table: %+v", empty)
	}
}

func TestParseAdsWaitAndShare(t *testing.T) {
	file := "Блогер,ID інтеграції,Місяць,Оцінка контенту,Чекаємо контент,Share\n" +
		"olena,s1,2026-10,5,yes,yes\n" +
		"olena,s2,2026-10,2,,na\n" +
		"olena,s3,2026-10,,Ні,\n" +
		"olena,s4,2026-10,,,maybe\n"
	rows, bad, err := ParseAds([]byte(file))
	if err != nil || len(rows) != 3 || len(bad) != 1 {
		t.Fatalf("rows %d bad %+v err %v", len(rows), bad, err)
	}
	if rows[0].Ad.WaitContent != WaitYes || rows[0].Ad.ShareContent != ShareYes || rows[0].Ad.ContentScore != 5 {
		t.Errorf("s1: %+v", rows[0].Ad)
	}
	if rows[1].Ad.ShareContent != ShareNA || rows[1].Ad.WaitContent != "" {
		t.Errorf("s2: %+v", rows[1].Ad)
	}
	if rows[2].Ad.WaitContent != WaitNo {
		t.Errorf("s3: %+v", rows[2].Ad)
	}
	var ad Ad
	if !MergeAd(&ad, rows[0]) || ad.ShareContent != ShareYes || ad.WaitContent != WaitYes {
		t.Fatalf("merge: %+v", ad)
	}
	if MergeAd(&ad, rows[0]) {
		t.Error("the same row again must change nothing")
	}
	// s3 says nothing about share: the stored one stays.
	if MergeAd(&ad, rows[2]); ad.ShareContent != ShareYes || ad.WaitContent != WaitNo {
		t.Errorf("empty share cleared it: %+v", ad)
	}
}
