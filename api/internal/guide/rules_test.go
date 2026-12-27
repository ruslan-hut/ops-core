package guide

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Every closed refusal is valid text that names its category in lowercase
// and its owner — the category names are Cyrillic, so a byte-wise
// lowercase once cut the first letter in half.
func TestClosedRefusalText(t *testing.T) {
	for _, c := range closedCats {
		got := closedRefusal(c.name)
		if !utf8.ValidString(got) || strings.ContainsRune(got, utf8.RuneError) {
			t.Fatalf("%s: invalid text %q", c.name, got)
		}
		want := "Ці дані закриті (" + strings.ToLower(c.name)
		if !strings.HasPrefix(strings.ToLower(got), strings.ToLower(want)) || !strings.Contains(got, c.owner) {
			t.Fatalf("%s: got %q", c.name, got)
		}
	}
	if got := closedRefusal(closedCategory("Яка собівартість гель-лаку?")); !strings.HasPrefix(got, "Ці дані закриті (ціни закупівлі й собівартість).") {
		t.Fatalf("got %q", got)
	}
}
