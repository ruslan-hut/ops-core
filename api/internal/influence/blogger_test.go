package influence

import "testing"

func TestNormHandle(t *testing.T) {
	cases := map[string]string{
		" @Nails.By_Olena ":                "nails.by_olena",
		"https://www.instagram.com/olena/": "olena",
		"instagram.com/olena?igshid=1":     "olena",
		"OLENA":                            "olena",
	}
	for in, want := range cases {
		if got := NormHandle(in); got != want {
			t.Errorf("NormHandle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidHandle(t *testing.T) {
	if !ValidHandle("nails.by_olena") {
		t.Error("a normal handle should pass")
	}
	for _, bad := range []string{"", "Olena", "olena!", "ab cd", "012345678901234567890123456789x"} {
		if ValidHandle(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestPromoCode(t *testing.T) {
	if NormPromo(" olena10 ") != "OLENA10" {
		t.Error("a promo code is stored upper-case and trimmed")
	}
	if !ValidPromo("OLENA-10") || !ValidPromo("OL_10") {
		t.Error("dash and underscore are printable in a code")
	}
	for _, bad := range []string{"", "O", "OLENA 10", "OLENA!", "ОЛЕНА"} {
		if ValidPromo(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestCodeTables(t *testing.T) {
	if !KnownStatusCode("") || !KnownStatusCode(BloggerStatusStop) || KnownStatusCode("paused") {
		t.Error("statuses are the MVP's three plus not-set")
	}
	if !KnownType("") || !KnownType(BloggerTypeStudio) || KnownType("shop") {
		t.Error("types are the MVP's four plus not-set")
	}
	if !KnownQuality("") || !KnownQuality(QualityTop) || KnownQuality("great") {
		t.Error("experience codes are the MVP's four plus not-set")
	}
	if !KnownCurrency("PLN") || KnownCurrency("RUB") {
		t.Error("currencies are the module's list")
	}
}

func TestCountryAndMonth(t *testing.T) {
	if NormCountry(" pl ") != "PL" || !ValidCountry("PL") || ValidCountry("POL") {
		t.Error("a country is ISO-2, upper-case")
	}
	if !ValidMonth("2026-11") || ValidMonth("2026-13") || ValidMonth("2026-1") {
		t.Error("a plan month is YYYY-MM")
	}
}

// Delivery details are sealed with the blogger's id bound in, so a value
// copied onto another card does not open.
func TestPersonalCipherBindsTheCard(t *testing.T) {
	c, err := NewPersonalCipher("ZGV2LW9ubHkta2V5LWZvci1sb2NhbC13b3JrLTMyYiE=")
	if err != nil || c == nil {
		t.Fatalf("cipher: %v", err)
	}
	sealed, err := c.Seal(`{"city":"Kraków"}`, "BL1")
	if err != nil {
		t.Fatal(err)
	}
	if sealed == `{"city":"Kraków"}` {
		t.Fatal("the stored value is the plain text")
	}
	back, err := c.Open(sealed, "BL1")
	if err != nil || back != `{"city":"Kraków"}` {
		t.Fatalf("open: %q, %v", back, err)
	}
	if _, err := c.Open(sealed, "BL2"); err == nil {
		t.Fatal("a value moved onto another card should not open")
	}
}

// No key is a refusal to store, never a fallback to plain text.
func TestNoPersonalKey(t *testing.T) {
	c, err := NewPersonalCipher("  ")
	if err != nil || c != nil {
		t.Fatalf("empty key should give a nil cipher without error, got %v, %v", c, err)
	}
	if _, err := NewPersonalCipher("not-base64!"); err == nil {
		t.Error("a malformed key should be refused at boot")
	}
	if _, err := NewPersonalCipher("c2hvcnQ="); err == nil {
		t.Error("a short key should be refused at boot")
	}
}

func TestShippingCodecRoundTrip(t *testing.T) {
	in := Shipping{Country: "PL", Name: "Olena", Phone: "+48...", City: "Kraków", Raw: "як прийшло"}
	plain, err := encodeShipping(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Shipping
	if err := decodeShipping(plain, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("got %+v, want %+v", out, in)
	}
	if !(Shipping{}).Empty() || in.Empty() {
		t.Error("Empty should tell a filled block from a blank one")
	}
}

// A card keeps the handle it used to answer to, so an old mention still finds
// it; the id never changes.
func TestApplyKeepsOldHandle(t *testing.T) {
	b := Blogger{ID: "BL1", Handle: "olena"}
	req := bloggerReq{Handle: "@Olena.New", Status: BloggerStatusActive, Country: "pl"}

	if code, reason := req.apply(&b); code != "" {
		t.Fatalf("%s: %s", code, reason)
	}
	if b.Handle != "olena.new" || b.ID != "BL1" {
		t.Fatalf("got %+v", b)
	}
	if len(b.OldHandles) != 1 || b.OldHandles[0] != "olena" {
		t.Fatalf("old handles = %v", b.OldHandles)
	}
	if b.Country != "PL" {
		t.Errorf("country = %q", b.Country)
	}
}

// A changed follower count records what it was and when it was checked: the
// previous value is what the MVP showed as growth.
func TestApplyTracksFollowers(t *testing.T) {
	b := Blogger{ID: "BL1", Handle: "olena", Followers: 1000}
	req := bloggerReq{Handle: "olena", Followers: 1200}

	if code, _ := req.apply(&b); code != "" {
		t.Fatalf("refused: %s", code)
	}
	if b.Followers != 1200 || b.FollowersPrev != 1000 || b.FollowersAt == nil || b.FollowersSrc != "manual" {
		t.Fatalf("got %+v", b)
	}
}

func TestApplyRefusals(t *testing.T) {
	cases := map[string]bloggerReq{
		"handle_required":  {Handle: " "},
		"invalid_handle":   {Handle: "Olena!"},
		"invalid_status":   {Handle: "olena", Status: "paused"},
		"invalid_type":     {Handle: "olena", Type: "shop"},
		"invalid_country":  {Handle: "olena", Country: "POL"},
		"invalid_quality":  {Handle: "olena", Quality: "great"},
		"invalid_currency": {Handle: "olena", Currency: "RUB"},
		"invalid_rating":   {Handle: "olena", Rating: 6},
		"invalid_promo":    {Handle: "olena", PromoCode: "no spaces"},
	}
	for want, req := range cases {
		t.Run(want, func(t *testing.T) {
			b := Blogger{ID: "BL1"}
			code, reason := req.apply(&b)
			if code != want {
				t.Fatalf("code = %q (%s), want %q", code, reason, want)
			}
		})
	}
}
