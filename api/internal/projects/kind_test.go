package projects

import "testing"

func TestKindAndStatus(t *testing.T) {
	if !ValidKind(KindProduct) || !ValidKind(KindInitiative) || ValidKind("") || ValidKind("Product") {
		t.Fatal("ValidKind accepts exactly product and initiative")
	}
	// A product never completes; an initiative does.
	if ValidStatusFor(KindProduct, StatusCompleted) {
		t.Error("a product must not be completed")
	}
	for _, s := range []string{StatusActive, StatusArchived} {
		if !ValidStatusFor(KindProduct, s) {
			t.Errorf("product status %q must be valid", s)
		}
	}
	if !ValidStatusFor(KindInitiative, StatusCompleted) {
		t.Error("an initiative completes")
	}
}

func TestCleanLinks(t *testing.T) {
	got, err := cleanLinks([]Link{
		{Label: " repo ", URL: " https://github.com/x/pick "},
		{URL: "https://pick.example.com/panel"},
		{}, // blank row dropped
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Label != "repo" || got[0].URL != "https://github.com/x/pick" || got[1].Label != "pick.example.com" {
		t.Fatalf("got %#v", got)
	}
	for _, bad := range []string{"ftp://x", "javascript:alert(1)", "/relative", "https://"} {
		if _, err := cleanLinks([]Link{{URL: bad}}); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	many := make([]Link, maxLinks+1)
	for i := range many {
		many[i] = Link{URL: "https://x.io"}
	}
	if _, err := cleanLinks(many); err == nil {
		t.Error("more than maxLinks must be rejected")
	}
}

func TestSlug(t *testing.T) {
	for _, s := range []string{"pick", "PickApp", "web-store", "a.cf", "a_b", "x"} {
		if !validSlug(s) {
			t.Errorf("%q must be valid", s)
		}
	}
	for _, s := range []string{"", "-pick", ".x", "a b", "pick/app", "пік"} {
		if validSlug(s) {
			t.Errorf("%q must be rejected", s)
		}
	}
	if slugKey(" PickApp ") != "pickapp" {
		t.Error("slugKey folds case and trims")
	}
}
