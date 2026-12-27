package documents

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Marks a review report's headings carry (the bsl-review report format):
// the first three grade the findings beneath them, the rest name the
// reference parts of the report.
const (
	MarkBug      = "bug"
	MarkRisk     = "risk"
	MarkQuality  = "quality"
	MarkMetadata = "metadata"
	MarkClean    = "clean"
	MarkCheck    = "check"
)

// reviewMarks maps the glyph a heading opens with onto its mark.
var reviewMarks = map[rune]string{
	'🔴': MarkBug,
	'🟠': MarkRisk,
	'🟡': MarkQuality,
	'📐': MarkMetadata,
	'✅': MarkClean,
	'❓': MarkCheck,
}

// isSeverity reports whether a mark grades findings.
func isSeverity(mark string) bool {
	return mark == MarkBug || mark == MarkRisk || mark == MarkQuality
}

// Outline item kinds.
const (
	OutlineHeading = "heading"
	OutlineFinding = "finding"
)

// OutlineItem is one entry of a review report's table of contents: a heading
// or a numbered finding, pointing at its section by index.
type OutlineItem struct {
	Index  int    `json:"index"`
	Anchor string `json:"anchor"`
	Kind   string `json:"kind"`
	// Level is 1–3 for a heading, 0 for a finding.
	Level int `json:"level,omitempty"`
	// Text is the heading or finding title without the glyph it opens with.
	Text string `json:"text"`
	// Mark is the heading's own mark; on a finding, the severity it sits
	// under (bug | risk | quality) or empty.
	Mark string `json:"mark,omitempty"`
}

// FindingCounts counts a report's findings by severity; Other holds the ones
// under no graded heading.
type FindingCounts struct {
	Bug     int `json:"bug"`
	Risk    int `json:"risk"`
	Quality int `json:"quality"`
	Other   int `json:"other"`
}

// Total is the number of findings.
func (c FindingCounts) Total() int { return c.Bug + c.Risk + c.Quality + c.Other }

// ReviewOutline is the navigation a review report is read by.
type ReviewOutline struct {
	Items  []OutlineItem `json:"items"`
	Counts FindingCounts `json:"counts"`
}

// findingNumber matches the number a finding paragraph opens with: "2.1. …",
// "12. …". Up to three digits a part, so a date ("30.10.2026 …") is not one,
// and up to five parts, so the anchor stays well inside a task ref's limit.
var findingNumber = regexp.MustCompile(`^(\d{1,3}(?:\.\d{1,3}){0,4})\.\s+\S`)

// maxFindingText caps a finding's title when the paragraph is its whole body.
const maxFindingText = 160

// maxSlug caps a heading anchor's slug, in runes.
const maxSlug = 48

// BuildReviewOutline derives the table of contents of a review report from its
// sections. Nothing of it is stored: anchors come from a finding's number
// ("f-2-1") or a heading's text ("s-баги"), so they survive the report being
// uploaded again with the same numbering — a section's position would not.
// A repeated anchor gets "-2", "-3" in order of appearance.
func BuildReviewOutline(secs []Section) ReviewOutline {
	out := ReviewOutline{Items: []OutlineItem{}}
	seen := map[string]bool{}
	// A suffix may itself be another section's anchor ("x", "x", "x 2"), so
	// the next free one is taken rather than the count of the base.
	unique := func(a string) string {
		cand := a
		for n := 2; seen[cand]; n++ {
			cand = a + "-" + strconv.Itoa(n)
		}
		seen[cand] = true
		return cand
	}
	// marks[l] is the mark of the open heading at level l (1–3).
	var marks [4]string
	for i, s := range secs {
		switch s.Type {
		case SecH1, SecH2, SecH3:
			level := int(s.Type[1] - '0')
			mark, text := splitMark(s.Text)
			for l := level; l < len(marks); l++ {
				marks[l] = ""
			}
			marks[level] = mark
			out.Items = append(out.Items, OutlineItem{
				Index: i, Anchor: unique("s-" + slug(text)), Kind: OutlineHeading,
				Level: level, Text: text, Mark: mark,
			})
		case SecP:
			m := findingNumber.FindStringSubmatch(s.Text)
			if m == nil {
				continue
			}
			severity := ""
			for l := len(marks) - 1; l >= 1; l-- {
				if marks[l] != "" {
					if isSeverity(marks[l]) {
						severity = marks[l]
					}
					break
				}
			}
			switch severity {
			case MarkBug:
				out.Counts.Bug++
			case MarkRisk:
				out.Counts.Risk++
			case MarkQuality:
				out.Counts.Quality++
			default:
				out.Counts.Other++
			}
			out.Items = append(out.Items, OutlineItem{
				Index: i, Anchor: unique("f-" + strings.ReplaceAll(m[1], ".", "-")), Kind: OutlineFinding,
				Text: clip(s.Text, maxFindingText), Mark: severity,
			})
		}
	}
	return out
}

// splitMark takes the glyph a heading opens with off its text and names the
// mark it stands for (empty for a glyph that isn't one). Any other leading
// emoji is dropped too: the screen draws icons, not emoji. Typographic
// symbols (№, ©, °) are text and stay.
func splitMark(text string) (mark, rest string) {
	rest = strings.TrimSpace(text)
	for rest != "" {
		r, size := utf8.DecodeRuneInString(rest)
		if !isGlyph(r) {
			break
		}
		if m, ok := reviewMarks[r]; ok && mark == "" {
			mark = m
		}
		rest = strings.TrimLeftFunc(rest[size:], unicode.IsSpace)
	}
	if rest == "" {
		return mark, strings.TrimSpace(text)
	}
	return mark, rest
}

// isGlyph reports an emoji — the miscellaneous symbols and dingbats blocks
// (✅ ❓) and everything from the pictographs on (🔴 📐) — or one of the
// joiners and modifiers an emoji is built with.
func isGlyph(r rune) bool {
	switch {
	case r == 0xFE0F, r == 0x200D, r >= 0x1F3FB && r <= 0x1F3FF:
		return true
	case r >= 0x2600 && r <= 0x27BF, r >= 0x2B00 && r <= 0x2BFF, r >= 0x1F000:
		return unicode.Is(unicode.So, r)
	}
	return false
}

// slug lowers a heading to letters and digits joined by hyphens, Cyrillic
// kept, everything else a separator.
func slug(text string) string {
	var b strings.Builder
	n, dash := 0, false
	for _, r := range strings.ToLower(text) {
		if n >= maxSlug {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
				n++
			}
			b.WriteRune(r)
			n++
			dash = false
			continue
		}
		dash = true
	}
	if b.Len() == 0 {
		return "section"
	}
	return strings.TrimRight(b.String(), "-")
}

// clip shortens text to max runes on a word boundary, with an ellipsis.
func clip(text string, max int) string {
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	r := []rune(text)[:max]
	for i := len(r) - 1; i > max/2; i-- {
		if r[i] == ' ' {
			r = r[:i]
			break
		}
	}
	return strings.TrimRight(string(r), " ,;:") + "…"
}
