package tg

import "testing"

func TestLinkCodeInput(t *testing.T) {
	cases := []struct {
		in    string
		match bool
		want  string
	}{
		{"590649", true, "590649"},
		{"590 649", true, "590649"},
		{"590-649", true, "590649"},
		{"5 9 0 6 4 9", true, "590649"},
		{"59064", false, ""},
		{"5906490", false, ""},
		{"590 64a", false, ""},
		{"user@example.com", false, ""},
	}
	for _, c := range cases {
		if got := linkCodePattern.MatchString(c.in); got != c.match {
			t.Errorf("match(%q) = %v, want %v", c.in, got, c.match)
			continue
		}
		if c.match {
			if got := normalizeLinkCode(c.in); got != c.want {
				t.Errorf("normalize(%q) = %q, want %q", c.in, got, c.want)
			}
		}
	}
}
