package tasks

import (
	"errors"
	"strings"
	"testing"
)

func TestTaskRefPrefix(t *testing.T) {
	tests := []struct {
		ref  string
		want string
	}{
		{"Tc32d41b2", "Tc32d41b2"},
		{"tC32D41B2", "Tc32d41b2"},
		{"c32d41b2", "Tc32d41b2"},
		{" Tc32d41b2-f27b ", "Tc32d41b2-f27b"},
		{"Tc32d41b2-f27b-456c-ab5a-35e066b66012", "Tc32d41b2-f27b-456c-ab5a-35e066b66012"},
		{"T0034ff..", "T0034ff"},
		{"T0034ff…", "T0034ff"},
		{"Tc32d41", "Tc32d41"},
		{"Tc32d4", ""}, // too short to tell from a word
		{"beef", ""},   // ordinary search word
		{"PL-670", ""}, // not hex
		{"T-c32d41b2", ""},
		{"", ""},
		{"Tc32d41b2-f27b-456c-ab5a-35e066b66012-00", ""}, // longer than an id
	}
	for _, tt := range tests {
		if got := TaskRefPrefix(tt.ref); got != tt.want {
			t.Errorf("TaskRefPrefix(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}

func TestIDFragment(t *testing.T) {
	tests := []struct {
		search string
		want   string
	}{
		{"eb39", "eb39"},
		{"EB39", "eb39"},
		{"Teb39", "eb39"},
		{" f825-4eea ", "f825-4eea"},
		{"-4eea-", "-4eea-"},
		{"beef", "beef"},
		{"2026", "2026"},
		{"eb3", ""},   // three hex is a word
		{"T-eb3", ""}, // dashes don't count
		{"eb39x", ""},
		{"eb 39", ""},
		{"T", ""},
		{"", ""},
		{"Tc32d41b2-f27b-456c-ab5a-35e066b66012-00", ""}, // longer than an id
	}
	for _, tt := range tests {
		if got := idFragment(tt.search); got != tt.want {
			t.Errorf("idFragment(%q) = %q, want %q", tt.search, got, tt.want)
		}
	}
}

func TestSearchByIDFragmentMatchesAnywhere(t *testing.T) {
	got := render(t, Query{Search: "EB39"}.buildFilter())
	for _, want := range []string{
		`"title":{"$options":"i","$regex":"EB39"}`,
		`"_id":{"$options":"i","$regex":"eb39"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("filter %s lacks %s", got, want)
		}
	}
	if got := render(t, Query{Search: "eb3"}.buildFilter()); strings.Contains(got, "_id") {
		t.Errorf("three hex must stay title only, got %s", got)
	}
}

func TestShortTaskRef(t *testing.T) {
	if got := ShortTaskRef("Tc32d41b2-f27b-456c-ab5a-35e066b66012"); got != "Tc32d41b2" {
		t.Errorf("ShortTaskRef = %q", got)
	}
	if got := ShortTaskRef("T1"); got != "T1" {
		t.Errorf("ShortTaskRef(short id) = %q", got)
	}
}

func TestSearchByTaskRefMatchesIdOrTitle(t *testing.T) {
	got := render(t, Query{Search: "tc32d41b2", AttachedTo: "dev@x"}.buildFilter())
	for _, want := range []string{
		`"title":{"$options":"i","$regex":"tc32d41b2"}`,
		`"_id":{"$regex":"^Tc32d41b2"}`,
		// the mine lens keeps its own $or
		`"owner_email":{"$options":"i","$regex":"^dev@x$"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("filter %s lacks %s", got, want)
		}
	}
}

func TestSearchWordStaysTitleOnly(t *testing.T) {
	got := render(t, Query{Search: "invoice"}.buildFilter())
	if strings.Contains(got, "_id") || strings.Contains(got, "$and") {
		t.Fatalf("plain search must match the title only, got %s", got)
	}
}

func TestIDPrefixIsAnchoredAndQuoted(t *testing.T) {
	got := render(t, Query{IDPrefix: "Tc32d41b2"}.buildFilter())
	if !strings.Contains(got, `"_id":{"$regex":"^Tc32d41b2"}`) {
		t.Fatalf("id prefix filter: %s", got)
	}
}

func TestNewTaskIDRedrawsTakenShortForm(t *testing.T) {
	ids := []string{"Taaaaaaaa-1", "Taaaaaaaa-2", "Tbbbbbbbb-3"}
	n := 0
	gen := func() string { n++; return ids[n-1] }
	taken := func(short string) (bool, error) { return short == "Taaaaaaaa", nil }
	if got := newTaskID(gen, taken); got != "Tbbbbbbbb-3" {
		t.Fatalf("got %s", got)
	}

	n = 0
	always := func(string) (bool, error) { return true, nil }
	gen = func() string { n++; return "Taaaaaaaa" }
	if got := newTaskID(gen, always); got != "Taaaaaaaa" || n != newTaskIDAttempts {
		t.Fatalf("got %s after %d draws", got, n)
	}

	n = 0
	failing := func(string) (bool, error) { return false, errors.New("down") }
	if got := newTaskID(gen, failing); got != "Taaaaaaaa" || n != 1 {
		t.Fatalf("a failed check must not block: %s after %d", got, n)
	}
}
