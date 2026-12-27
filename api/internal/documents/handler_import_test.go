package documents

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseRawDispatch(t *testing.T) {
	sections, _, err := parseRaw("", []byte("# Титул\n\nАбзац."), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTypes(sections); strings.Join(got, ",") != "h1,p" {
		t.Errorf("markdown default: types = %v", got)
	}

	sections, _, err = parseRaw("markdown", []byte("## Розділ"), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 1 || sections[0].Type != SecH2 {
		t.Errorf("markdown: sections = %+v", sections)
	}

	sections, _, err = parseRaw("html", []byte(`<body><h1>Т</h1><img src="x.png"></body>`), "https://example.com/doc/")
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 2 || sections[1].Src != "https://example.com/doc/x.png" {
		t.Errorf("html base url not applied: %+v", sections)
	}

	if _, _, err = parseRaw("docx", []byte("x"), ""); err == nil {
		t.Error("expected error for unknown format")
	}
}

func TestParseMarkdownLinkSections(t *testing.T) {
	src := "# Т\n\n[Регламент](https://app.notion.com/p/abc)\n\n- [Один](https://x.com/1)\n- [Два](https://x.com/2)\n\nрозділювач\n\n- [Три](https://x.com/3)\n- не лінк\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"h1", "link", "link", "link", "p", "list"}
	if got := sectionTypes(sections); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if sections[1].URL != "https://app.notion.com/p/abc" || sections[1].Label != "Регламент" {
		t.Errorf("sole link = %+v", sections[1])
	}
	if sections[2].Label != "Один" || sections[3].Label != "Два" {
		t.Errorf("link list = %+v / %+v", sections[2], sections[3])
	}
	// The mixed list stays a plain list with the link flattened to text.
	if len(sections[5].Items) != 2 || sections[5].Items[0] != "Три" {
		t.Errorf("mixed list = %+v", sections[5])
	}
}

func TestParseMarkdownHeadingLevels(t *testing.T) {
	src := "# Один\n\n## Два\n\n### Три\n\n#### Чотири\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTypes(sections); strings.Join(got, ",") != "h1,h2,h3,h3" {
		t.Fatalf("types = %v", got)
	}
}

func TestParseMarkdownChecklist(t *testing.T) {
	src := "- [ ] Один\n- [x] Два\n\nрозділювач\n\n- [ ] Три\n- звичайний\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTypes(sections); strings.Join(got, ",") != "list,p,list" {
		t.Fatalf("types = %v", got)
	}
	if len(sections[0].Checked) != 2 || sections[0].Checked[0] || !sections[0].Checked[1] {
		t.Errorf("checklist = items %v checked %v", sections[0].Items, sections[0].Checked)
	}
	if sections[0].Items[0] != "Один" || sections[0].Items[1] != "Два" {
		t.Errorf("checklist items = %v", sections[0].Items)
	}
	// A mixed list (checkbox + plain item) stays a plain list.
	if sections[2].Checked != nil {
		t.Errorf("mixed list should have no checked: %+v", sections[2])
	}
}

func TestParseMarkdownMermaid(t *testing.T) {
	src := "```mermaid\nflowchart TD\n  A --> B\n```\n\n```\nplain code\n```\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTypes(sections); strings.Join(got, ",") != "diagram,example" {
		t.Fatalf("types = %v", got)
	}
	if sections[0].Format != DiagramMermaid || !strings.Contains(sections[0].Source, "A --> B") {
		t.Errorf("mermaid = %+v", sections[0])
	}
	if sections[1].Text != "plain code" {
		t.Errorf("example = %+v", sections[1])
	}
}

func TestParseMarkdownAdmonitions(t *testing.T) {
	src := "> [!NOTE]\n> Довідка.\n\n> [!WARNING] Увага, дедлайн.\n\n> [!CAUTION]\n> Небезпечно.\n\n> Звичайна цитата.\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTypes(sections); strings.Join(got, ",") != "callout,callout,callout,quote" {
		t.Fatalf("types = %v", got)
	}
	if sections[0].Tone != "info" || sections[0].Text != "Довідка." {
		t.Errorf("note = %+v", sections[0])
	}
	if sections[1].Tone != "warning" || sections[1].Text != "Увага, дедлайн." {
		t.Errorf("warning = %+v", sections[1])
	}
	if sections[2].Tone != "danger" {
		t.Errorf("caution = %+v", sections[2])
	}
	if sections[3].Text != "Звичайна цитата." {
		t.Errorf("quote = %+v", sections[3])
	}
}

// importCall runs Import on a bare handler — only the validation paths that
// return before any repo access are exercised here (Mongo-free, like the
// rest of the package's tests).
func importCall(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := &Handler{}
	r := httptest.NewRequest(http.MethodPost, "/documents/import", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.Import(w, r)
	return w
}

func errCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("bad error body %q: %v", w.Body.String(), err)
	}
	return resp.Code
}

func TestImportValidation(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int
		code   string
	}{
		{"missing content", `{"sourceUrl":"https://x.com/a"}`, http.StatusBadRequest, "missing_content"},
		{"bad url", `{"sourceUrl":"not a url","content":"# T"}`, http.StatusUnprocessableEntity, "invalid_url"},
		{"bad format", `{"sourceUrl":"https://x.com/a","format":"docx","content":"# T"}`, http.StatusUnprocessableEntity, "invalid_format"},
		{"bad kind", `{"sourceUrl":"https://x.com/a","kind":"poster","content":"# T"}`, http.StatusUnprocessableEntity, "invalid_status"},
		{"no title anywhere", `{"sourceUrl":"https://x.com/a","content":"plain text"}`, http.StatusBadRequest, "missing_title"},
		{"unknown field", `{"sourceUrl":"https://x.com/a","content":"# T","status":"manual"}`, http.StatusBadRequest, "invalid_body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := importCall(t, tc.body)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tc.status, w.Body.String())
			}
			if got := errCode(t, w); got != tc.code {
				t.Errorf("code = %q, want %q", got, tc.code)
			}
		})
	}
}

func TestMarkdownPreview(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		code  int
		types string
	}{
		{"parses", `{"markdown":"# Бриф\n\nМета проєкту.\n\n- один\n- два"}`, http.StatusOK, "h1,p,list"},
		{"empty text is no sections", `{"markdown":""}`, http.StatusOK, ""},
		{"unknown field", `{"markdown":"x","sections":[]}`, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &Handler{}
			r := httptest.NewRequest(http.MethodPost, "/documents/markdown-preview", strings.NewReader(tt.body))
			w := httptest.NewRecorder()
			h.MarkdownPreview(w, r)
			if w.Code != tt.code {
				t.Fatalf("code = %d, want %d: %s", w.Code, tt.code, w.Body)
			}
			if tt.code != http.StatusOK {
				return
			}
			var res struct {
				Sections []Section `json:"sections"`
				Warnings []string  `json:"warnings"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if res.Sections == nil || res.Warnings == nil {
				t.Errorf("sections/warnings must be arrays: %s", w.Body)
			}
			if got := strings.Join(sectionTypes(res.Sections), ","); got != tt.types {
				t.Errorf("types = %q, want %q", got, tt.types)
			}
		})
	}
}
