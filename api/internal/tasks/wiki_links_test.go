package tasks

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestCleanWikiLinks(t *testing.T) {
	got, ok := cleanWikiLinks([]string{
		" article:task-standard ", "doc:DC0c9f1a2b-3c4d-4e5f-8a9b-0c1d2e3f4a5b",
		"article:task-standard", "",
	})
	want := []string{"article:task-standard", "doc:DC0c9f1a2b-3c4d-4e5f-8a9b-0c1d2e3f4a5b"}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v ok=%v, want %v", got, ok, want)
	}

	if got, ok := cleanWikiLinks([]string{}); !ok || got == nil || len(got) != 0 {
		t.Fatalf("empty input must clear to a non-nil empty list, got %v ok=%v", got, ok)
	}

	for _, bad := range []string{
		"task-standard", "article:", "article:../etc", "article:Task", "doc:123",
		"https://example.com", "doc:DC" + strings.Repeat("a", 65),
	} {
		if _, ok := cleanWikiLinks([]string{bad}); ok {
			t.Errorf("%q accepted, want rejected", bad)
		}
	}

	many := make([]string, maxWikiLinks+1)
	for i := range many {
		many[i] = "article:a" + strings.Repeat("b", i)
	}
	if _, ok := cleanWikiLinks(many); ok {
		t.Errorf("%d links accepted, cap is %d", len(many), maxWikiLinks)
	}
}

func TestCleanWikiLinksAnchors(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
		ok   bool
	}{
		{"a section of a document", []string{"doc:DC1f2e#f-2-1", "doc:DC1f2e#s-баги"}, []string{"doc:DC1f2e#f-2-1", "doc:DC1f2e#s-баги"}, true},
		{"the document and its section are two refs", []string{"doc:DC1f2e", "doc:DC1f2e#f-1", " doc:DC1f2e#f-1 "}, []string{"doc:DC1f2e", "doc:DC1f2e#f-1"}, true},
		{"empty anchor", []string{"doc:DC1f2e#"}, nil, false},
		{"anchor with a space", []string{"doc:DC1f2e#f 1"}, nil, false},
		{"anchor with markup", []string{"doc:DC1f2e#<b>"}, nil, false},
		{"anchor on an article", []string{"article:tasks#x"}, nil, false},
		{"anchor too long", []string{"doc:DC1f2e#" + strings.Repeat("a", 81)}, nil, false},
	}
	for _, tt := range tests {
		got, ok := cleanWikiLinks(tt.in)
		if ok != tt.ok || (ok && !reflect.DeepEqual(got, tt.want)) {
			t.Errorf("%s: got %v %v, want %v %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

func TestWikiDocFilterMatchesTheDocumentAndItsSections(t *testing.T) {
	got := render(t, Query{WikiDoc: "DC1f2e"}.buildFilter())
	if !strings.Contains(got, `"wiki_links":{"$regex":"^doc:DC1f2e(#|$)"}`) {
		t.Fatalf("wiki doc filter: %s", got)
	}
	re := regexp.MustCompile(`^doc:DC1f2e(#|$)`)
	for ref, want := range map[string]bool{
		"doc:DC1f2e":        true,
		"doc:DC1f2e#f-2-1":  true,
		"doc:DC1f2e0":       false,
		"article:DC1f2e":    false,
		"doc:DC1f2e-other#": false,
	} {
		if re.MatchString(ref) != want {
			t.Errorf("%s: match = %v, want %v", ref, !want, want)
		}
	}
	if q := render(t, Query{WikiDoc: "DC.*"}.buildFilter()); !strings.Contains(q, `^doc:DC\\.\\*(#|$)`) {
		t.Errorf("the id must be quoted: %s", q)
	}
}
