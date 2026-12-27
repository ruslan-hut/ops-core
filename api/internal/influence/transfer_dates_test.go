package influence

import (
	"testing"
	"time"
)

// The pult's own export: «Додано» is the full time it was added, the follower
// count and the delivery block carry the day they were taken.
const datedBloggerCSV = "Instagram,Підписники,Отримувач,Дані для відправки,Додано,Підписники на дату,Дані для відправки: дата\n" +
	"olena,12000,Olena K.,вул. Тестова 1,2026-10-25T09:14:03.120Z,2026-11-02,2026-10-30\n" +
	"maria,,,,,2026-11-02,2026-10-30\n"

func TestParseBloggersReadsTheDates(t *testing.T) {
	rows, bad, err := ParseBloggers([]byte(datedBloggerCSV))
	if err != nil || len(bad) != 0 {
		t.Fatalf("err %v, refused %+v", err, bad)
	}
	olena, maria := rows[0], rows[1]
	want := time.Date(2026, 10, 25, 9, 14, 3, 120e6, time.UTC)
	if !olena.Blogger.CreatedAt.Equal(want) || !contains(olena.Fields, "createdAt") {
		t.Errorf("createdAt = %v, fields %v", olena.Blogger.CreatedAt, olena.Fields)
	}
	if olena.Blogger.FollowersAt == nil || olena.Blogger.FollowersAt.Format(time.DateOnly) != "2026-11-02" {
		t.Errorf("followersAt = %v", olena.Blogger.FollowersAt)
	}
	if olena.Blogger.Followers != 12000 || olena.Shipping.Raw != "вул. Тестова 1" {
		t.Errorf("the dated columns took the plain ones: %+v / %+v", olena.Blogger, olena.Shipping)
	}
	if olena.ShipAt == nil || olena.ShipAt.Format(time.DateOnly) != "2026-10-30" {
		t.Errorf("shipAt = %v", olena.ShipAt)
	}
	// A date with nothing it dates says nothing.
	if contains(maria.Fields, "followersAt") || contains(maria.Fields, "createdAt") || maria.ShipAt != nil {
		t.Errorf("maria: fields %v, shipAt %v", maria.Fields, maria.ShipAt)
	}
}

func TestMergeBloggerDatesAreRepeatable(t *testing.T) {
	rows, _, err := ParseBloggers([]byte(datedBloggerCSV))
	if err != nil {
		t.Fatal(err)
	}
	transferred := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	card := Blogger{Handle: "olena", Followers: 12000, CreatedAt: transferred}
	if !MergeBlogger(&card, rows[0]) {
		t.Fatal("the pult's dates over the transfer's stamp are a change")
	}
	if card.CreatedAt.Equal(transferred) || card.FollowersAt == nil {
		t.Errorf("card = %+v", card)
	}
	if MergeBlogger(&card, rows[0]) {
		t.Error("the same row again should change nothing")
	}
}

func TestAdTakesThePultsAddedTime(t *testing.T) {
	csv := "Блогер,ID інтеграції,Місяць,Перегляди,Додано\n" +
		"olena,gs-1,2026-11,,2026-11-03T08:00:00.5Z\n" +
		"olena,gs-2,2026-11,,\n" +
		"olena,gs-3,2026-11,,вчора\n"
	rows, bad, err := ParseAds([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(bad) != 1 || bad[0].Line != 4 {
		t.Fatalf("rows %d, refused %+v", len(rows), bad)
	}
	transferred := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	ad := Ad{SourceID: "gs-1", Month: "2026-11", Stage: StagePlanned, CreatedAt: transferred}
	if !MergeAd(&ad, rows[0]) || ad.CreatedAt != time.Date(2026, 11, 3, 8, 0, 0, 5e8, time.UTC) {
		t.Fatalf("createdAt = %v", ad.CreatedAt)
	}
	if MergeAd(&ad, rows[0]) {
		t.Error("the same row again should change nothing")
	}
	// Without the column the stamp stays.
	other := Ad{SourceID: "gs-2", Month: "2026-11", Stage: StagePlanned, CreatedAt: transferred}
	if MergeAd(&other, rows[1]) || !other.CreatedAt.Equal(transferred) {
		t.Errorf("an empty cell moved createdAt to %v", other.CreatedAt)
	}
}
