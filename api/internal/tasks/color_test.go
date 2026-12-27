package tasks

import (
	"strings"
	"testing"
)

func TestValidColor(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"blue", true},
		{"pink", true},
		{"", false},
		{"Blue", false},
		{"#ff0000", false},
		{"orange", false},
	}
	for _, c := range cases {
		if got := ValidColor(c.in); got != c.want {
			t.Errorf("ValidColor(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestColorsAreUniqueAndLowercase(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Colors {
		if seen[c] {
			t.Errorf("duplicate colour %q", c)
		}
		seen[c] = true
		if c == "" || c != strings.ToLower(c) {
			t.Errorf("colour %q must be a non-empty lowercase name", c)
		}
	}
}
