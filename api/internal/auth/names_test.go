package auth

import "testing"

func TestDisplayName(t *testing.T) {
	for _, tc := range []struct{ first, last, want string }{
		{"Ксенія", "Артеменко", "Ксенія Артеменко"},
		{" Ксенія ", "  Артеменко", "Ксенія Артеменко"},
		{"Ксенія", "", "Ксенія"},
		{"", "Артеменко", "Артеменко"},
		{"", "  ", ""},
	} {
		if got := DisplayName(tc.first, tc.last); got != tc.want {
			t.Errorf("DisplayName(%q, %q) = %q, want %q", tc.first, tc.last, got, tc.want)
		}
	}
}

func TestSplitLegacyName(t *testing.T) {
	last, first, middle, ok := SplitLegacyName("  Артеменко  Ксенія Андріївна ")
	if !ok || last != "Артеменко" || first != "Ксенія" || middle != "Андріївна" {
		t.Errorf("three words: got %q %q %q %v", last, first, middle, ok)
	}
	// Two words could be either order; one or four are not 1C's shape.
	for _, name := range []string{"Роман Хоменко", "Артеменко", "", "A B C D"} {
		if _, _, _, ok := SplitLegacyName(name); ok {
			t.Errorf("%q: must not split", name)
		}
	}
}
