package documents

import (
	"fmt"
	"strings"
)

// ToMarkdown renders sections as Markdown that ParseMarkdown reads back into
// the same sections. The round trip holds for every section ParseMarkdown can
// produce; the rest is written as close as Markdown allows:
//   - note → a blockquote with the title in bold (reads back as a quote);
//   - table without a header row → its first row becomes the header;
//   - miro diagram → a link to the board;
//   - stored image / video → a reference to /api/v1/files/{id}, which the
//     commit path adopts again without a copy.
//
// Text is plain (sections keep no inline markup), so every character that
// Markdown would read as markup is escaped.
func ToMarkdown(sections []Section) string {
	blocks := make([]string, 0, len(sections))
	// Two lists in a row with the same marker would read back as one list,
	// so a list right after a list of the same kind takes the other bullet
	// (or delimiter), and the next one switches back.
	prevList, prevOrdered, prevAlt := false, false, false
	for i := range sections {
		s := &sections[i]
		var b string
		if s.Type == SecList {
			alt := prevList && prevOrdered == s.Ordered && !prevAlt
			b = listMarkdown(s, alt)
			if b != "" {
				prevList, prevOrdered, prevAlt = true, s.Ordered, alt
			}
		} else {
			b = sectionMarkdown(s)
			if b != "" {
				prevList = false
			}
		}
		if b != "" {
			blocks = append(blocks, b)
		}
	}
	if len(blocks) == 0 {
		return ""
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

func sectionMarkdown(s *Section) string {
	switch s.Type {
	case SecH1:
		return "# " + mdEscape(s.Text)
	case SecH2:
		return "## " + mdEscape(s.Text)
	case SecH3:
		return "### " + mdEscape(s.Text)
	case SecP:
		if s.Strong {
			return "**" + mdEscape(s.Text) + "**"
		}
		return mdEscape(s.Text)
	case SecQuote:
		return quoteMarkdown("", escapeParas(s.Text))
	case SecCallout:
		return quoteMarkdown("[!"+calloutMarker(s.Tone)+"]", escapeParas(s.Text))
	case SecNote:
		var paras []string
		if s.Title != "" {
			paras = append(paras, "**"+mdEscape(s.Title)+"**")
		}
		return quoteMarkdown("", append(paras, escapeParas(s.Body)...))
	case SecExample:
		return fence("", s.Text)
	case SecCode:
		return fence(s.Lang, s.Text)
	case SecDiagram:
		if s.Format == DiagramMermaid {
			return fence("mermaid", s.Source)
		}
		if s.URL == "" {
			return ""
		}
		return linkMarkdown(s.Label, s.URL)
	case SecTable:
		return tableMarkdown(s)
	case SecLink:
		return linkMarkdown(s.Label, s.URL)
	case SecImage, SecVideo:
		src := s.Src
		if s.FileID != "" {
			src = "/api/v1/files/" + s.FileID
		}
		if src == "" {
			return ""
		}
		return "![" + mdEscape(s.Alt) + "](" + mdDestination(src) + ")"
	}
	return ""
}

func listMarkdown(s *Section, alt bool) string {
	if len(s.Items) == 0 {
		return ""
	}
	start := 1
	if s.Ordered && s.Start > 1 {
		start = s.Start
	}
	lines := make([]string, len(s.Items))
	for i, item := range s.Items {
		var marker string
		switch {
		case s.Ordered && alt:
			marker = fmt.Sprintf("%d)", start+i)
		case s.Ordered:
			marker = fmt.Sprintf("%d.", start+i)
		case alt:
			marker = "*"
		default:
			marker = "-"
		}
		box := ""
		if len(s.Checked) == len(s.Items) {
			box = "[ ] "
			if s.Checked[i] {
				box = "[x] "
			}
		}
		lines[i] = marker + " " + box + mdEscape(item)
	}
	return strings.Join(lines, "\n")
}

// escapeParas splits text into its paragraphs (one per line) and escapes each.
func escapeParas(text string) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if para = strings.TrimSpace(para); para != "" {
			out = append(out, mdEscape(para))
		}
	}
	return out
}

// quoteMarkdown writes ready paragraphs as a blockquote, with an optional
// first line (the admonition marker) that joins the first paragraph.
func quoteMarkdown(first string, paras []string) string {
	var lines []string
	if first != "" {
		lines = append(lines, "> "+first)
	}
	for i, para := range paras {
		if i > 0 {
			lines = append(lines, ">")
		}
		lines = append(lines, "> "+para)
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

// calloutMarker is the GitHub alert word that ParseMarkdown maps back to tone.
func calloutMarker(tone string) string {
	switch tone {
	case "warning":
		return "WARNING"
	case "danger":
		return "CAUTION"
	}
	return "NOTE"
}

// fence wraps text in a code fence longer than any backtick run inside it.
func fence(lang, text string) string {
	if text == "" {
		return ""
	}
	n := 3
	run := 0
	for _, r := range text {
		if r == '`' {
			run++
			if run >= n {
				n = run + 1
			}
			continue
		}
		run = 0
	}
	f := strings.Repeat("`", n)
	return f + lang + "\n" + text + "\n" + f
}

func tableMarkdown(s *Section) string {
	if len(s.Rows) == 0 || len(s.Rows[0]) == 0 {
		return ""
	}
	row := func(cells []string) string {
		out := make([]string, len(cells))
		for i, c := range cells {
			out[i] = mdEscape(c)
		}
		return "| " + strings.Join(out, " | ") + " |"
	}
	lines := []string{row(s.Rows[0])}
	sep := make([]string, len(s.Rows[0]))
	for i := range sep {
		sep[i] = "---"
	}
	lines = append(lines, "| "+strings.Join(sep, " | ")+" |")
	for _, r := range s.Rows[1:] {
		lines = append(lines, row(r))
	}
	return strings.Join(lines, "\n")
}

func linkMarkdown(label, url string) string {
	if url == "" {
		return ""
	}
	if label == "" {
		return "<" + url + ">"
	}
	return "[" + mdEscape(label) + "](" + mdDestination(url) + ")"
}

// mdDestination wraps a URL in <> when it would break a (…) destination.
func mdDestination(u string) string {
	if strings.ContainsAny(u, " ()<>") {
		return "<" + strings.NewReplacer("<", "%3C", ">", "%3E").Replace(u) + ">"
	}
	return u
}

// mdEscape backslash-escapes every character Markdown could read as markup in
// a single-line text: inline markup anywhere, and a leading ordered-list
// number (1. / 1)) that would start a list.
func mdEscape(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '<', '>', '#', '|', '~', '-', '+', '!':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	out := b.String()
	// "1. text" / "1) text" at the start would open an ordered list.
	digits := 0
	for digits < len(out) && out[digits] >= '0' && out[digits] <= '9' {
		digits++
	}
	if digits > 0 && digits < len(out) && (out[digits] == '.' || out[digits] == ')') {
		out = out[:digits] + "\\" + out[digits:]
	}
	return out
}
