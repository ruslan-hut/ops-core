package documents

import (
	"archive/zip"
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func sectionTypes(sections []Section) []string {
	out := make([]string, len(sections))
	for i, s := range sections {
		out[i] = s.Type
	}
	return out
}

func TestParseHTML(t *testing.T) {
	src := `<!doctype html><html><head><style>.x{}</style></head><body>
	<h1>Регламент <span>складу</span></h1>
	<p>Перший   абзац.</p>
	<h2>Розділ</h2>
	<ul><li>Один</li><li>Два</li></ul>
	<ol><li>Раз</li><li>Два</li></ol>
	<blockquote>Цитата</blockquote>
	<pre>code line
second</pre>
	<table><thead><tr><th>А</th><th>Б</th></tr></thead><tbody><tr><td>1</td><td>2</td></tr></tbody></table>
	<p>Із зображенням <img src="/img/x.png" alt="схема"></p>
	<img src="https://cdn.example.com/pic.jpg">
	</body></html>`
	sections, warnings, err := ParseHTML([]byte(src), "https://docs.google.com/document/d/x/export")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"h1", "p", "h2", "list", "list", "quote", "example", "table", "p", "image", "image"}
	if got := sectionTypes(sections); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if sections[0].Text != "Регламент складу" {
		t.Errorf("h1 text = %q", sections[0].Text)
	}
	if len(sections[3].Items) != 2 || sections[3].Items[0] != "Один" || sections[3].Ordered {
		t.Errorf("ul = %+v", sections[3])
	}
	if len(sections[4].Items) != 2 || !sections[4].Ordered {
		t.Errorf("ol must be ordered: %+v", sections[4])
	}
	if !sections[7].Header || len(sections[7].Rows) != 2 {
		t.Errorf("table = %+v", sections[7])
	}
	if sections[9].Src != "https://docs.google.com/img/x.png" || sections[9].Alt != "схема" {
		t.Errorf("relative image not resolved: %+v", sections[9])
	}
	if sections[10].Src != "https://cdn.example.com/pic.jpg" {
		t.Errorf("absolute image: %+v", sections[10])
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
}

func TestParseHTMLRelativeWithoutBase(t *testing.T) {
	sections, warnings, err := ParseHTML([]byte(`<body><img src="x.png"></body>`), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 0 || len(warnings) != 1 {
		t.Errorf("expected skipped image warning, got %v / %v", sections, warnings)
	}
}

func TestParseMarkdown(t *testing.T) {
	src := "# Заголовок\n\nПерший абзац із [лінком](https://x.com).\n\n## Розділ \U0001F3AF\n\n- один\n- два\n\n1. раз\n2. два\n\n> цитата\n\n```\ncode\n```\n\n| А | Б |\n|---|---|\n| 1 | 2 |\n\n![схема](https://cdn.example.com/d.png)\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"h1", "p", "h2", "list", "list", "quote", "example", "table", "image"}
	if got := sectionTypes(sections); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if sections[1].Text != "Перший абзац із лінком." {
		t.Errorf("p text = %q", sections[1].Text)
	}
	// Emoji are content, not markup — they must survive the parse.
	if sections[2].Text != "Розділ \U0001F3AF" {
		t.Errorf("h2 text = %q", sections[2].Text)
	}
	if sections[1].Strong {
		t.Errorf("mixed paragraph must not be strong: %+v", sections[1])
	}
	if sections[3].Ordered {
		t.Errorf("bullet list must not be ordered: %+v", sections[3])
	}
	if !sections[4].Ordered || len(sections[4].Items) != 2 {
		t.Errorf("numbered list must be ordered: %+v", sections[4])
	}
	if sections[4].Start != 0 {
		t.Errorf("1-started list must not carry start: %+v", sections[4])
	}
	if !sections[7].Header || sections[7].Rows[1][1] != "2" {
		t.Errorf("table = %+v", sections[7])
	}
	if sections[8].Src != "https://cdn.example.com/d.png" || sections[8].Alt != "схема" {
		t.Errorf("image = %+v", sections[8])
	}
}

// A numbered list resuming after an interleaved image (Notion emits the
// image as a sibling block, splitting the list) must keep its numbering.
func TestParseOrderedListStart(t *testing.T) {
	src := "1. перший крок\n\n![скрін](https://cdn.example.com/a.png)\n\n2. другий крок\n\n![скрін](https://cdn.example.com/b.png)\n"
	sections, _, err := ParseMarkdown([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"list", "image", "list", "image"}
	if got := sectionTypes(sections); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if sections[0].Start != 0 {
		t.Errorf("first list must not carry start: %+v", sections[0])
	}
	if !sections[2].Ordered || sections[2].Start != 2 {
		t.Errorf("resumed list must carry start=2: %+v", sections[2])
	}
}

func TestParseStrongParagraphs(t *testing.T) {
	md, _, err := ParseMarkdown([]byte("**Питання?**\n\n**Жирний** і не тільки.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(md) != 2 || !md[0].Strong || md[1].Strong {
		t.Errorf("markdown strong flags = %+v", md)
	}
	h, _, err := ParseHTML([]byte(`<body><p><b>Питання?</b></p><p><b>Част</b>ково</p></body>`), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || !h[0].Strong || h[1].Strong {
		t.Errorf("html strong flags = %+v", h)
	}
}

func TestParseLeadStrongLine(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []Section
	}{
		{
			name: "bold line then body splits",
			in:   "**2.1. Принятие падает.**\n`ObjectModule.bsl:142` при проведении\nвызывает проверку.\n",
			want: []Section{
				{Type: SecP, Text: "2.1. Принятие падает.", Strong: true},
				{Type: SecP, Text: "ObjectModule.bsl:142 при проведении вызывает проверку."},
			},
		},
		{
			name: "hard break splits too",
			in:   "**1. Заголовок**  \nТело.\n",
			want: []Section{
				{Type: SecP, Text: "1. Заголовок", Strong: true},
				{Type: SecP, Text: "Тело."},
			},
		},
		{
			name: "a bold label on its own line splits too",
			in:   "**Примітка:**\nтекст далі\n",
			want: []Section{
				{Type: SecP, Text: "Примітка:", Strong: true},
				{Type: SecP, Text: "текст далі"},
			},
		},
		{
			name: "bold line then only an image is not split",
			in:   "**Схема**\n![i](a.png)\n",
			want: []Section{{Type: SecP, Text: "Схема"}},
		},
		{
			name: "bold lead on the same line stays one paragraph",
			in:   "**Жирний** і не тільки,\nдалі.\n",
			want: []Section{{Type: SecP, Text: "Жирний і не тільки, далі."}},
		},
		{
			name: "bold over two lines stays one strong paragraph",
			in:   "**Перший рядок\nдругий рядок**\n",
			want: []Section{{Type: SecP, Text: "Перший рядок другий рядок", Strong: true}},
		},
		{
			name: "italic lead does not split",
			in:   "*Курсив*\nтекст.\n",
			want: []Section{{Type: SecP, Text: "Курсив текст."}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := ParseMarkdown([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestParseText(t *testing.T) {
	sections, _, err := ParseText([]byte("Назва документа\r\n\r\nПерший абзац\nпродовження.\r\n\r\nДругий."))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"h1", "p", "p"}
	if got := sectionTypes(sections); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if sections[1].Text != "Перший абзац продовження." {
		t.Errorf("p = %q", sections[1].Text)
	}
}

// buildDOCX assembles a minimal in-memory .docx with headings, a list,
// a table and one embedded PNG.
func buildDOCX(t *testing.T) []byte {
	t.Helper()
	docXML := `<?xml version="1.0"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
            xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
            xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<w:body>
<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Назва</w:t></w:r></w:p>
<w:p><w:r><w:t>Абзац </w:t></w:r><w:r><w:t>тексту.</w:t></w:r></w:p>
<w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>Розділ</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/></w:numPr></w:pPr><w:r><w:t>перший</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/></w:numPr></w:pPr><w:r><w:t>другий</w:t></w:r></w:p>
<w:tbl>
<w:tr><w:tc><w:p><w:r><w:t>А</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Б</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>2</w:t></w:r></w:p></w:tc></w:tr>
</w:tbl>
<w:p><w:r><w:drawing><a:blip r:embed="rId7"/></w:drawing></w:r></w:p>
</w:body></w:document>`
	relsXML := `<?xml version="1.0"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId7" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image1.png"/>
</Relationships>`
	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range map[string][]byte{
		"word/document.xml":            []byte(docXML),
		"word/_rels/document.xml.rels": []byte(relsXML),
		"word/media/image1.png":        png,
	} {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseDOCX(t *testing.T) {
	sections, warnings, err := ParseDOCX(buildDOCX(t))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"h1", "p", "h2", "list", "table", "image"}
	if got := sectionTypes(sections); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("types = %v, want %v (warnings %v)", got, want, warnings)
	}
	if sections[0].Text != "Назва" {
		t.Errorf("h1 = %q", sections[0].Text)
	}
	if sections[1].Text != "Абзац тексту." {
		t.Errorf("p = %q", sections[1].Text)
	}
	if len(sections[3].Items) != 2 || sections[3].Items[1] != "другий" {
		t.Errorf("list = %v", sections[3].Items)
	}
	if len(sections[4].Rows) != 2 || sections[4].Rows[1][0] != "1" {
		t.Errorf("table = %+v", sections[4])
	}
	if !strings.HasPrefix(sections[5].Src, "data:image/png;base64,") {
		t.Errorf("image src = %q", sections[5].Src)
	}
}

func TestParseUploadRouting(t *testing.T) {
	// docx by magic bytes regardless of name
	if _, _, err := ParseUpload("whatever.bin", buildDOCX(t)); err != nil {
		t.Errorf("docx by magic: %v", err)
	}
	// html by content sniff
	s, _, err := ParseUpload("x.txt", []byte("<!DOCTYPE html><html><body><p>hi</p></body></html>"))
	if err != nil || len(s) != 1 || s[0].Type != SecP {
		t.Errorf("html sniff: %v %v", s, err)
	}
	// markdown by extension
	s, _, err = ParseUpload("notes.md", []byte("# T\n\nbody"))
	if err != nil || len(s) != 2 || s[0].Type != SecH1 {
		t.Errorf("md: %v %v", s, err)
	}
	// unknown binary
	if _, _, err := ParseUpload("x.exe", []byte{0x4D, 0x5A, 0x90}); err == nil {
		t.Error("expected unsupported_format for exe")
	}
	// zip that is not docx
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("hello.txt")
	_, _ = f.Write([]byte("hi"))
	_ = zw.Close()
	if _, _, err := ParseUpload("a.zip", buf.Bytes()); err == nil {
		t.Error("expected unsupported_format for plain zip")
	}
}

func TestValidateSections(t *testing.T) {
	ok := []Section{
		{Type: SecH1, Text: "T"},
		{Type: SecImage, Src: "data:image/png;base64,AA=="},
		{Type: SecTable, Rows: [][]string{{"a", "b"}, {"c", "d"}}},
		{Type: SecDiagram, Format: DiagramMiro, URL: "https://miro.com/app/board/x/"},
	}
	if err := ValidateSections(ok); err != nil {
		t.Errorf("valid sections rejected: %v", err)
	}
	bad := [][]Section{
		{{Type: "weird"}},
		{{Type: SecImage}}, // no fileId/src
		{{Type: SecVideo}}, // no fileId/src
		{{Type: SecTable, Rows: [][]string{{"a"}, {"b", "c"}}}}, // ragged
		{{Type: SecLink}}, // no url
		{{Type: SecDiagram, Format: "visio"}},
	}
	for i, s := range bad {
		if err := ValidateSections(s); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
	if err := ValidateSections([]Section{{Type: SecVideo, FileID: "f123"}}); err != nil {
		t.Errorf("video with fileId rejected: %v", err)
	}
	many := make([]Section, 0, MaxVideos+1)
	for range MaxVideos + 1 {
		many = append(many, Section{Type: SecVideo, FileID: "f123"})
	}
	if err := ValidateSections(many); err == nil {
		t.Error("expected too-many-videos error")
	}
}

func TestParseMarkdownVideoRefs(t *testing.T) {
	md := "# T\n\n" +
		"![clip](https://cdn.example.com/walkthrough.MP4?sig=abc)\n\n" +
		"![stored](/api/v1/files/fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f)\n\n" +
		"![stored abs](https://ops.example.com/api/v1/files/fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f)\n\n" +
		"![pic](https://cdn.example.com/shot.png)\n"
	sections, warnings, err := ParseMarkdown([]byte(md))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("parse failed: %v %v", err, warnings)
	}
	types := make([]string, 0, len(sections))
	for _, s := range sections {
		types = append(types, s.Type)
	}
	want := []string{SecH1, SecVideo, SecImage, SecImage, SecImage}
	if len(sections) != len(want) {
		t.Fatalf("got %d sections (%v), want %d", len(sections), types, len(want))
	}
	for i, w := range want {
		if sections[i].Type != w {
			t.Errorf("section %d: type %s, want %s", i, sections[i].Type, w)
		}
	}
	// Own-file references keep their src for the materialiser to resolve.
	for _, i := range []int{2, 3} {
		if sections[i].Src == "" || ownFileID(sections[i].Src) != "fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f" {
			t.Errorf("section %d: own-file src not preserved: %q", i, sections[i].Src)
		}
	}
}

func TestOwnFileID(t *testing.T) {
	cases := map[string]string{
		"/api/v1/files/fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f":                         "fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f",
		"https://ops.example.com/api/v1/files/fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f":  "fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f",
		"https://evil.example.com/api/v1/files/fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f": "fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f", // host is irrelevant — the id must exist under this doc's scope
		"https://cdn.example.com/walkthrough.mp4":                                     "",
		"/api/v1/files/notafileid":                                                    "",
		"/api/v1/files/fe8ecfbe6-1cee-4f5b-999c-33fabe18d76f/download":                "",
	}
	for src, want := range cases {
		if got := ownFileID(src); got != want {
			t.Errorf("ownFileID(%q) = %q, want %q", src, got, want)
		}
	}
}
