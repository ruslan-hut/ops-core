package responsibility

import "testing"

func testMatcher() *Matcher {
	units := []UnitOption{
		{ID: "u1", Name: "Маркетолог", Path: "Маркетинг / Маркетолог", Active: true},
		{ID: "u2", Name: "CMO", Path: "Маркетинг / CMO", Active: true},
		{ID: "u3", Name: "Керівник відділу закупок", Path: "Закупки / Керівник відділу закупок", Active: true},
		{ID: "u4", Name: "Старий маркетолог", Path: "Архів / Старий маркетолог", Active: false},
	}
	users := []UserOption{
		{Email: "ksenia@example.com", Name: "Артеменко Ксенія Андріївна", Active: true},
		{Email: "ivan@example.com", Name: "Петренко Іван Олегович", Active: true},
		{Email: "ivan2@example.com", Name: "Петренко Іван Сергійович", Active: true},
	}
	return NewMatcher(units, users)
}

func TestPositionExact(t *testing.T) {
	m := testMatcher()
	res := m.Position("  маркетолог ")
	if res.ID != "u1" || res.Confidence != MatchExact {
		t.Fatalf("res = %+v", res)
	}
	if res.Label != "Маркетинг / Маркетолог" {
		t.Errorf("label = %q", res.Label)
	}
}

func TestPositionFuzzy(t *testing.T) {
	m := testMatcher()
	// One-letter typo → fuzzy hit on the unique best candidate.
	res := m.Position("Маркитолог")
	if res.ID != "u1" || res.Confidence != MatchFuzzy {
		t.Fatalf("res = %+v", res)
	}
	// RU/UK drift: "Кер. відділу закупок" vs full "Керівник ..." — too far
	// for Levenshtein, must come back none, not a wrong guess.
	res = m.Position("Невідома посада")
	if res.Confidence != MatchNone || res.Reason != "no_match" {
		t.Fatalf("res = %+v", res)
	}
}

func TestPositionEmptyAndNone(t *testing.T) {
	m := testMatcher()
	if res := m.Position(""); res.Confidence != MatchNone || res.Reason != "" {
		t.Fatalf("empty cell must be none without a reason: %+v", res)
	}
}

func TestPositionInactive(t *testing.T) {
	m := testMatcher()
	res := m.Position("Старий маркетолог")
	if res.ID != "u4" || res.Reason != "inactive_unit" {
		t.Fatalf("res = %+v", res)
	}
}

func TestEmployeeExactAndEmail(t *testing.T) {
	m := testMatcher()
	if res := m.Employee("Артеменко Ксенія Андріївна"); res.ID != "ksenia@example.com" || res.Confidence != MatchExact {
		t.Fatalf("full name: %+v", res)
	}
	if res := m.Employee("KSENIA@example.com"); res.ID != "ksenia@example.com" || res.Confidence != MatchExact {
		t.Fatalf("email: %+v", res)
	}
}

func TestEmployeeWordOrder(t *testing.T) {
	m := testMatcher()
	res := m.Employee("Ксенія Андріївна Артеменко")
	if res.ID != "ksenia@example.com" || res.Confidence != MatchExact {
		t.Fatalf("word-order: %+v", res)
	}
}

func TestEmployeeSubset(t *testing.T) {
	m := testMatcher()
	// Sheet has surname+given name, user row carries the patronymic too.
	res := m.Employee("Артеменко Ксенія")
	if res.ID != "ksenia@example.com" || res.Confidence != MatchFuzzy {
		t.Fatalf("subset: %+v", res)
	}
	// "Петренко Іван" is a subset of two users → ambiguous, never a guess.
	res = m.Employee("Петренко Іван")
	if res.Confidence != MatchAmbiguous || res.Reason != "ambiguous" {
		t.Fatalf("ambiguous subset: %+v", res)
	}
}

func TestEmployeeNone(t *testing.T) {
	m := testMatcher()
	if res := m.Employee("Зовсім Інша Людина"); res.Confidence != MatchNone {
		t.Fatalf("res = %+v", res)
	}
}

func TestLevenshteinWithin(t *testing.T) {
	cases := []struct {
		a, b  string
		limit int
		d     int
		ok    bool
	}{
		{"кот", "кіт", 2, 1, true},
		{"маркетолог", "маркитолог", 2, 1, true},
		{"abc", "xyz", 2, 0, false},
		{"same", "same", 2, 0, true},
		{"long", "longer", 1, 0, false}, // length gap alone exceeds limit
	}
	for _, c := range cases {
		d, ok := levenshteinWithin(c.a, c.b, c.limit)
		if ok != c.ok || (ok && d != c.d) {
			t.Errorf("levenshteinWithin(%q, %q, %d) = %d,%v want %d,%v", c.a, c.b, c.limit, d, ok, c.d, c.ok)
		}
	}
}

// A Latin-typed code finds its Cyrillic 1C post, and a short code never
// fuzzy-matches another code one letter away (CMO must not become CFO).
func TestPositionCodesMatchAcrossScriptsNotByDistance(t *testing.T) {
	m := NewMatcher([]UnitOption{
		{ID: "u-cmo", Name: "СМО", Active: true}, // Cyrillic, as 1C spells it
		{ID: "u-cfo", Name: "CFO", Active: true}, // Latin
		{ID: "u-ceo", Name: "СЕО", Active: true},
	}, nil)
	for raw, want := range map[string]string{"CMO": "u-cmo", "СМО": "u-cmo", "CFO": "u-cfo", "CEO": "u-ceo", "CPO": "", "COO": ""} {
		if got := m.Position(raw).ID; got != want {
			t.Errorf("%s → %q, want %q", raw, got, want)
		}
	}
}

// A name typed with a Latin "i" still finds the Ukrainian spelling, and the
// patronymic in the sheet doesn't stop the match.
func TestEmployeeMatchesAcrossScripts(t *testing.T) {
	m := NewMatcher(nil, []UserOption{{Email: "leonid@x", Name: "Леон" + "i" + "д Агафонов"}})
	if got := m.Employee("Агафонов Леонід Анатолійович"); got.ID != "leonid@x" {
		t.Errorf("got %+v", got)
	}
}
