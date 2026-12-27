package documents

import (
	"errors"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

func TestPreviewDOCX(t *testing.T) {
	p, err := PreviewDOCX(buildDOCX(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sectionTypes(p.Sections), ","); got != "h1,p,h2,list,table,image" || p.Truncated || len(p.Warnings) != 0 {
		t.Fatalf("preview = %s truncated=%v warnings=%v", got, p.Truncated, p.Warnings)
	}
	if _, err := PreviewDOCX([]byte("PK\x03\x04 not a zip")); !errors.Is(err, files.ErrUnreadableDocument) {
		t.Fatalf("broken docx err = %v", err)
	}
}

func TestBoundPreview(t *testing.T) {
	img := Section{Type: SecImage, Src: strings.Repeat("A", 50)}
	p := func(text string) Section { return Section{Type: SecP, Text: text} }

	for _, tc := range []struct {
		name          string
		in            []Section
		budget        int
		want          string
		truncated     bool
		skippedImages int
	}{
		{"everything fits", []Section{p("ab"), img}, 100, "p,image", false, 0},
		{"an image past the budget is left out, text goes on", []Section{p("ab"), img, p("cd")}, 20, "p,p", false, 1},
		{"text past the budget ends the preview", []Section{p("ab"), p(strings.Repeat("x", 30)), p("cd")}, 20, "p", true, 0},
		{"a table counts its cells", []Section{{Type: SecTable, Rows: [][]string{{"aaaa", "bbbb"}}}, p("c")}, 8, "table", true, 0},
		{"a list counts its items", []Section{{Type: SecList, Items: []string{"aaaa", "bbbb"}}}, 7, "", true, 0},
	} {
		out := boundPreview(tc.in, nil, tc.budget)
		if got := strings.Join(sectionTypes(out.Sections), ","); got != tc.want || out.Truncated != tc.truncated || len(out.Warnings) != tc.skippedImages {
			t.Errorf("%s: got %q truncated=%v warnings=%v", tc.name, got, out.Truncated, out.Warnings)
		}
		if out.Sections == nil || out.Warnings == nil {
			t.Errorf("%s: nil slices encode as null", tc.name)
		}
	}

	many := make([]Section, MaxSections+1)
	for i := range many {
		many[i] = p("x")
	}
	if out := boundPreview(many, nil, 1<<20); len(out.Sections) != MaxSections || !out.Truncated {
		t.Errorf("section cap: %d truncated=%v", len(out.Sections), out.Truncated)
	}
}
