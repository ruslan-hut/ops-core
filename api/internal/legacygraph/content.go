package legacygraph

import (
	"fmt"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
)

// maxContentChars caps one content page. The agent pages with offset;
// completeness numbers say how much is left.
const maxContentChars = 12000

// renderSection flattens one typed section to plain markdown-ish text.
// Images and files come back as titles, never binary.
func renderSection(s documents.Section) string {
	switch s.Type {
	case documents.SecH1:
		return "# " + s.Text
	case documents.SecH2:
		return "## " + s.Text
	case documents.SecH3:
		return "### " + s.Text
	case documents.SecP:
		return s.Text
	case documents.SecList:
		var b strings.Builder
		for i, item := range s.Items {
			switch {
			case len(s.Checked) == len(s.Items):
				mark := "[ ]"
				if s.Checked[i] {
					mark = "[x]"
				}
				fmt.Fprintf(&b, "- %s %s\n", mark, item)
			case s.Ordered:
				n := i + 1
				if s.Start > 0 {
					n = s.Start + i
				}
				fmt.Fprintf(&b, "%d. %s\n", n, item)
			default:
				fmt.Fprintf(&b, "- %s\n", item)
			}
		}
		return strings.TrimRight(b.String(), "\n")
	case documents.SecNote, documents.SecCallout, documents.SecExample:
		parts := make([]string, 0, 2)
		if s.Title != "" {
			parts = append(parts, s.Title)
		}
		if s.Body != "" {
			parts = append(parts, s.Body)
		}
		if s.Text != "" {
			parts = append(parts, s.Text)
		}
		return strings.Join(parts, ": ")
	case documents.SecQuote:
		return "> " + s.Text
	case documents.SecImage:
		if s.Alt != "" {
			return "[image: " + s.Alt + "]"
		}
		return "[image]"
	case documents.SecVideo:
		if s.Alt != "" {
			return "[video: " + s.Alt + "]"
		}
		return "[video]"
	case documents.SecTable:
		var b strings.Builder
		for _, row := range s.Rows {
			b.WriteString(strings.Join(row, " | "))
			b.WriteByte('\n')
		}
		return strings.TrimRight(b.String(), "\n")
	case documents.SecLink:
		label := s.Label
		if label == "" {
			label = s.URL
		}
		return "[" + label + "](" + s.URL + ")"
	case documents.SecDiagram:
		if s.Format == documents.DiagramMermaid && s.Source != "" {
			return "```mermaid\n" + s.Source + "\n```"
		}
		if s.URL != "" {
			return "[diagram: " + s.URL + "]"
		}
		return "[diagram]"
	}
	return s.Text
}

// sectionHeading is the short label shown in the section list.
func sectionHeading(s documents.Section) string {
	switch {
	case s.Text != "" && (s.Type == documents.SecH1 || s.Type == documents.SecH2 || s.Type == documents.SecH3):
		return s.Text
	case s.Title != "":
		return s.Title
	case s.Label != "":
		return s.Label
	}
	return snippet(renderSection(s), 60)
}

func snippet(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// pageOf slices rendered text by rune offset with the page cap.
func pageOf(text string, offset int) (page string, shown, total int) {
	r := []rune(text)
	total = len(r)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return "", 0, total
	}
	end := offset + maxContentChars
	if end > total {
		end = total
	}
	return string(r[offset:end]), end - offset, total
}

// renderDocument flattens the whole document with section separators.
func renderDocument(d documents.Document) string {
	parts := make([]string, 0, len(d.Sections))
	for _, s := range d.Sections {
		if t := renderSection(s); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}
