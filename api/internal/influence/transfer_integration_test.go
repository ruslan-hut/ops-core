package influence

import (
	"context"
	"testing"
)

// The whole ads transfer against a real database: a package of reels agreed
// for one day lands as three ads, and the same file again changes nothing.
func TestTransferAdsPackageIsRepeatable(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()

	if _, err := h.planBloggers(ctx, []byte("Instagram,Країна\nolena,PL\n"), true); err != nil {
		t.Fatal(err)
	}
	first, err := h.planAds(ctx, []byte(adPackageCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if first.Create != 3 || first.Applied != 3 {
		t.Fatalf("first run: %+v", first)
	}
	again, err := h.planAds(ctx, []byte(adPackageCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if again.Unchanged != 3 || again.Applied != 0 {
		t.Errorf("second run: %+v", again)
	}
	ads, err := h.repo.ListAds(ctx, AdQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(ads) != 3 {
		t.Errorf("stored %d ads, want 3", len(ads))
	}
	for _, a := range ads {
		if a.SourceID == "mvpA" && (a.PromoSales != 12500.5 || a.PromoProfit != 4000) {
			t.Errorf("promo numbers: %+v", a)
		}
	}
}

// A preview counts a repeated row the way the commit will.
func TestTransferAdsPreviewMatchesCommit(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if _, err := h.planBloggers(ctx, []byte("Instagram,Країна\nolena,PL\n"), true); err != nil {
		t.Fatal(err)
	}
	file := []byte(adPackageCSV + "olena,mvpA,2026-09,15.09.2026,1000,,\n")
	preview, err := h.planAds(ctx, file, false)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := h.planAds(ctx, file, true)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Create != commit.Create || preview.Create != 3 {
		t.Errorf("preview creates %d, commit %d; want 3", preview.Create, commit.Create)
	}
}

// The cost's parts and the days' snapshots go in once: the same export again
// changes nothing, and what was stored adds up to the pult's budget.
func TestTransferAdsPartsAndSnapsAreRepeatable(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if _, err := h.planBloggers(ctx, []byte("Instagram,Країна\nolena,PL\n"), true); err != nil {
		t.Fatal(err)
	}
	first, err := h.planAds(ctx, []byte(adPartsCSV), true)
	if err != nil {
		t.Fatal(err)
	}
	if first.Create != 3 || first.Applied != 3 {
		t.Fatalf("first run: %+v", first)
	}
	again, err := h.planAds(ctx, []byte(adPartsCSV), false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Unchanged != 3 || again.Update != 0 || again.Create != 0 {
		t.Errorf("preview of the second run: %+v", again)
	}
	ads, err := h.repo.ListAds(ctx, AdQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range ads {
		if a.SourceID != "mvpA" {
			continue
		}
		if a.Cost() != 5000 || a.GoodsCost != 1000 || len(a.Snaps) != 3 || a.Snaps[2].Day != 14 {
			t.Errorf("stored = %+v", a)
		}
	}
}

// An ad moved before the file named its country carries the blogger's; the
// next file puts its own back, and a file without the column leaves it.
func TestTransferAdsCountryIsTheAdsOwn(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if _, err := h.planBloggers(ctx, []byte("Instagram,Країна\nveronika,GB\n"), true); err != nil {
		t.Fatal(err)
	}
	const before = "Блогер,ID інтеграції,Місяць,Бюджет\nveronika,mvpV,2026-02,706\n"
	const named = "Блогер,ID інтеграції,Місяць,Бюджет,Країна реклами\nveronika,mvpV,2026-02,706,CZ\n"
	for _, step := range []struct {
		name, file, country string
		applied             int
	}{
		{"without the column", before, "GB", 1},
		{"with it", named, "CZ", 1},
		{"again", named, "CZ", 0},
		{"the old file", before, "CZ", 0},
	} {
		plan, err := h.planAds(ctx, []byte(step.file), true)
		if err != nil {
			t.Fatal(err)
		}
		ads, err := h.repo.ListAds(ctx, AdQuery{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(ads) != 1 || ads[0].Country != step.country || plan.Applied != step.applied {
			t.Errorf("%s: applied %d, ads %+v; want %s, %d", step.name, plan.Applied, ads, step.country, step.applied)
		}
	}
}
