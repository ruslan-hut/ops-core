package documents

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// roundTrip checks md → sections → md → sections: the sections must match,
// and the second rendering must equal the first.
func roundTrip(t *testing.T, name, md string) {
	t.Helper()
	s1, _, err := ParseMarkdown([]byte(md))
	if err != nil {
		t.Fatalf("%s: parse: %v", name, err)
	}
	md1 := ToMarkdown(s1)
	s2, _, err := ParseMarkdown([]byte(md1))
	if err != nil {
		t.Fatalf("%s: reparse: %v", name, err)
	}
	if len(s1) != len(s2) {
		t.Fatalf("%s: %d sections, %d after the round trip\n--- markdown:\n%s", name, len(s1), len(s2), md1)
	}
	for i := range s1 {
		if !reflect.DeepEqual(s1[i], s2[i]) {
			t.Fatalf("%s: section %d differs\n  was:  %+v\n  now:  %+v\n--- markdown:\n%s", name, i, s1[i], s2[i], md1)
		}
	}
	if md2 := ToMarkdown(s2); md2 != md1 {
		t.Errorf("%s: second rendering differs\n--- first:\n%s\n--- second:\n%s", name, md1, md2)
	}
}

func TestMarkdownRoundTripCases(t *testing.T) {
	cases := map[string]string{
		"headings and strong": "# Title\n\n## Part\n\n### Sub\n\n**Lead-in question?**\n\nPlain text.\n",
		"escapes": "Price 5 * 3 = 15, see [x] and <tag> #hash a_b ~x~ |pipe| C:\\path\\* `tick`\n\n" +
			"1\\. not a list\n\n\\- not a bullet\n\n\\# not a heading\n\n\\> not a quote\n",
		"lists": "- one\n- two\n\n* other list\n* right after\n\n- third list\n\n" +
			"1. first\n2. second\n\n3) resumes\n4) here\n\n- [x] done\n- [ ] todo\n",
		"nested list": "- top\n  - inner a\n  - inner b\n- next\n",
		"quote and callouts": "> Quoted line\n>\n> second paragraph\n\n> [!NOTE]\n> Info text\n\n" +
			"> [!WARNING]\n> Careful\n\n> [!CAUTION]\n> Danger\n",
		"code and example": "```\nplain example\n```\n\n```bsl\nПроцедура Тест()\n\tСообщить(\"```\");\nКонецПроцедуры\n```\n\n" +
			"```Go\nfunc main() {}\n```\n\n    indented example\n",
		"mermaid": "```mermaid\ngraph TD\n  A --> B\n```\n",
		"table":   "| Колонка | B \\| pipe |\n| --- | --- |\n| 1 | *x* |\n| | empty |\n",
		"links": "[OpsCore](https://ops.example.com/task/T1)\n\n<https://example.com/a>\n\n" +
			"- [One](https://a.example)\n- [Two](https://b.example)\n",
		"media": "![screen](https://img.example/a.png)\n\n![](https://cdn.example/clip.mp4?sig=1)\n\n" +
			"![upload](/api/v1/files/f0123abc-4567-89ab-cdef-0123456789ab)\n\n![sp](<https://img.example/a b.png>)\n",
		"adjacent ordered lists": "1. a\n2. b\n\n1) c\n\n1. d\n",
	}
	for name, md := range cases {
		roundTrip(t, name, md)
	}
}

// TestMarkdownRoundTripCorpus runs the repository's own Markdown documents
// (docs/, docs/wiki — what the portal is fed with) through the round trip.
func TestMarkdownRoundTripCorpus(t *testing.T) {
	var files []string
	_ = filepath.WalkDir("../../../docs", func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			files = append(files, p)
		}
		return nil
	})
	if len(files) == 0 {
		t.Skip("no docs corpus next to the package")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		roundTrip(t, f, string(data))
	}
}

func TestParseMarkdownCode(t *testing.T) {
	s, _, _ := ParseMarkdown([]byte("```BSL\nА = 1;\n```\n\n```\nplain\n```\n\n```mermaid\ngraph TD\n```\n"))
	want := []Section{
		{Type: SecCode, Lang: "bsl", Text: "А = 1;"},
		{Type: SecExample, Text: "plain"},
		{Type: SecDiagram, Format: DiagramMermaid, Source: "graph TD"},
	}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("got %+v\nwant %+v", s, want)
	}
}

func TestToMarkdownNonParsedSections(t *testing.T) {
	got := ToMarkdown([]Section{
		{Type: SecNote, Icon: "info", Title: "Важно", Body: "Текст *заметки*"},
		{Type: SecImage, FileID: "f0123abc-4567-89ab-cdef-0123456789ab", Alt: "скрин"},
		{Type: SecDiagram, Format: DiagramMiro, URL: "https://miro.com/app/board/x=/", Label: "Схема"},
		{Type: SecTable, Rows: [][]string{{"a", "b"}, {"1", "2"}}},
	})
	want := "> **Важно**\n>\n> Текст \\*заметки\\*\n\n" +
		"![скрин](/api/v1/files/f0123abc-4567-89ab-cdef-0123456789ab)\n\n" +
		"[Схема](https://miro.com/app/board/x=/)\n\n" +
		"| a | b |\n| --- | --- |\n| 1 | 2 |\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestValidateCodeSection(t *testing.T) {
	if err := ValidateSections([]Section{{Type: SecCode, Lang: "bsl", Text: "x"}}); err != nil {
		t.Errorf("valid code section refused: %v", err)
	}
	for _, lang := range []string{"", "two words", strings.Repeat("x", 33), "a`b"} {
		if err := ValidateSections([]Section{{Type: SecCode, Lang: lang, Text: "x"}}); err == nil {
			t.Errorf("code section with lang %q accepted", lang)
		}
	}
}

func TestCreateRefusesSectionsWithMarkdown(t *testing.T) {
	h := &Handler{}
	body := `{"title":"T","sections":[{"type":"p","text":"x"}],"markdown":"# T"}`
	r := httptest.NewRequest(http.MethodPost, "/documents", strings.NewReader(body))
	r = r.WithContext(httpx.WithClaims(r.Context(), &httpx.Claims{Email: "a@x", SystemRole: auth.SysAdmin}))
	w := httptest.NewRecorder()
	h.Create(w, r)
	if w.Code != http.StatusUnprocessableEntity || errCode(t, w) != "sections_and_markdown" {
		t.Fatalf("status %d, body %s", w.Code, w.Body.String())
	}
}

func TestGetRefusesUnknownFormat(t *testing.T) {
	h := &Handler{}
	r := httptest.NewRequest(http.MethodGet, "/documents/DC1?format=pdf", nil)
	w := httptest.NewRecorder()
	h.Get(w, r)
	if w.Code != http.StatusBadRequest || errCode(t, w) != "invalid_format" {
		t.Fatalf("status %d, body %s", w.Code, w.Body.String())
	}
}
