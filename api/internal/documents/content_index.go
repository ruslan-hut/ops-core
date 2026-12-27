package documents

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Search query bounds, in characters of the normalised query.
const (
	MinSearchLen = 3
	MaxSearchLen = 200
)

// Snippet geometry, in characters: a snippet starts at most snippetLead
// before the match — so the match stays on the first lines of a narrow,
// clamped row — runs about snippetLen, and each cut moves to a word boundary
// within snippetSnap.
const (
	snippetLen  = 180
	snippetLead = 40
	snippetSnap = 16
)

// normText is the search spelling of a text — the server twin of normText in
// web/src/app/shared/doc-catalog.ts: lower case, no apostrophes of any kind,
// ё as е, no emoji, single spaces. Mongo's $text has no Ukrainian stemming,
// so matching is a substring of this spelling: "регламент" finds
// "регламенту".
func normText(s string) string {
	n, _ := normMapped(cleanText(s))
	return n
}

// cleanText is a text as a snippet shows it: no emoji (the UI renders none),
// single spaces, trimmed.
func cleanText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := true
	for _, r := range s {
		switch {
		case isPictograph(r):
			continue
		case unicode.IsSpace(r):
			if !space {
				b.WriteByte(' ')
				space = true
			}
			continue
		}
		b.WriteRune(r)
		space = false
	}
	return strings.TrimRight(b.String(), " ")
}

// normMapped spells a cleanText for matching, and says for every character of
// the result which character of the input it came from — what lets a match
// found in the spelling be cut out of the text as written.
func normMapped(clean string) (string, []int32) {
	out := make([]rune, 0, len(clean))
	at := make([]int32, 0, len(clean))
	space := true
	i := int32(-1)
	for _, r := range clean {
		i++
		switch {
		case isApostrophe(r):
			continue
		case r == ' ':
			// Dropping an apostrophe can leave two spaces side by side.
			if space {
				continue
			}
			space = true
		default:
			r = unicode.ToLower(r)
			if r == 'ё' {
				r = 'е'
			}
			space = false
		}
		out = append(out, r)
		at = append(at, i)
	}
	if n := len(out); n > 0 && out[n-1] == ' ' {
		out, at = out[:n-1], at[:n-1]
	}
	return string(out), at
}

func isApostrophe(r rune) bool {
	return r == '\'' || r == '`' || r == '’' || r == 'ʼ'
}

// isPictograph approximates the client's emoji pattern: the pictograph
// planes, the dingbat and miscellaneous-symbol blocks, and the joiners and
// selectors that build emoji sequences.
func isPictograph(r rune) bool {
	switch {
	case r == 0xFE0F, r == 0x200D:
		return true
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	case r >= 0xE0020 && r <= 0xE007F:
		return true
	}
	return false
}

// contentBlock is one run of a document's text: a heading, a paragraph, a
// list item, a table row. A match never spans two blocks, and a snippet never
// leaves its block.
type contentBlock struct {
	text    string  // as shown: cleanText of the source
	norm    string  // normMapped(text)
	at      []int32 // at[i]: the character of text the i-th character of norm came from
	heading bool
}

type contentDoc struct {
	id     string
	title  string
	all    string // every block's norm, one per line
	blocks []contentBlock
}

// ContentIndex is the full-text index over the portal documents' content —
// immutable once built, published by SearchService through an atomic
// pointer and replaced whole on change, like wikigraph.Index.
//
// It holds closed documents too: who reads a hit is decided per request
// (Handler.Search) on the document's live access, never here. Nothing but
// that handler may read it — the knowledge graph and MCP take only what is
// open to all.
type ContentIndex struct {
	docs    []contentDoc
	BuiltAt time.Time
}

// BuildContentIndex indexes the sections of the given documents. Documents
// without text are left out.
func BuildContentIndex(docs []Document, builtAt time.Time) *ContentIndex {
	x := &ContentIndex{BuiltAt: builtAt, docs: make([]contentDoc, 0, len(docs))}
	for _, d := range docs {
		cd := contentDoc{id: d.ID, title: normText(d.Title)}
		var all strings.Builder
		for _, s := range d.Sections {
			heading := s.Type == SecH1 || s.Type == SecH2 || s.Type == SecH3
			for _, t := range sectionTexts(s) {
				text := cleanText(t)
				norm, at := normMapped(text)
				if norm == "" {
					continue
				}
				if all.Len() > 0 {
					all.WriteByte('\n')
				}
				all.WriteString(norm)
				cd.blocks = append(cd.blocks, contentBlock{text: text, norm: norm, at: at, heading: heading})
			}
		}
		if len(cd.blocks) == 0 {
			continue
		}
		cd.all = all.String()
		x.docs = append(x.docs, cd)
	}
	return x
}

// Len is the number of documents indexed.
func (x *ContentIndex) Len() int { return len(x.docs) }

// sectionTexts is what a section says, one block per entry: every text field,
// each list item, each table row with its cells side by side. Pictures, video
// and a diagram's source carry no text of their own.
func sectionTexts(s Section) []string {
	switch s.Type {
	case SecImage, SecVideo:
		return nil
	case SecDiagram:
		return []string{s.Title}
	}
	out := []string{s.Title, s.Text, s.Body, s.Label}
	out = append(out, s.Items...)
	for _, row := range s.Rows {
		cells := make([]string, 0, len(row))
		for _, c := range row {
			if c = strings.TrimSpace(c); c != "" {
				cells = append(cells, c)
			}
		}
		// The separator keeps a phrase from running on into the next cell.
		out = append(out, strings.Join(cells, " · "))
	}
	return out
}

// contentMatch is a document holding every word of a query.
type contentMatch struct {
	doc   *contentDoc
	score int
}

// match returns the documents whose content holds every word of q (a
// normText), best first: the whole phrase ahead of scattered words, a heading
// ahead of the body, then the more often the words occur.
func (x *ContentIndex) match(q string) []contentMatch {
	words := strings.Fields(q)
	if len(words) == 0 {
		return nil
	}
	var out []contentMatch
	for i := range x.docs {
		d := &x.docs[i]
		score := 0
		for _, w := range words {
			n := strings.Count(d.all, w)
			if n == 0 {
				score = -1
				break
			}
			score += n
		}
		if score < 0 {
			continue
		}
		score = min(score, 100)
		if strings.Contains(d.all, q) {
			score += 1000
		}
		for _, b := range d.blocks {
			if b.heading && strings.Contains(b.norm, q) {
				score += 200
				break
			}
		}
		out = append(out, contentMatch{doc: d, score: score})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.doc.title != b.doc.title {
			return a.doc.title < b.doc.title
		}
		return a.doc.id < b.doc.id
	})
	return out
}

// snippet is the passage that best shows q in the document: the block with
// the whole phrase, else the one with the most of its words, cut around the
// first match. marks are the [start, end) ranges of every word and phrase
// occurrence within it, in UTF-16 code units of the snippet — what a browser
// string slices by.
func (d *contentDoc) snippet(q string) (string, [][2]int) {
	words := strings.Fields(q)
	best, bestN := -1, 0
	for i, b := range d.blocks {
		if strings.Contains(b.norm, q) {
			best = i
			break
		}
		n := 0
		for _, w := range words {
			if strings.Contains(b.norm, w) {
				n++
			}
		}
		if n > bestN {
			best, bestN = i, n
		}
	}
	if best < 0 {
		return "", nil
	}
	b := d.blocks[best]

	// The anchor: the phrase, else the block's rarest word — the one that
	// says why this document came up — at its first occurrence.
	anchor, anchorLen := strings.Index(b.norm, q), len(q)
	if anchor < 0 {
		rarest := 0
		for _, w := range words {
			n := strings.Count(b.norm, w)
			if n == 0 {
				continue
			}
			i := strings.Index(b.norm, w)
			if anchor < 0 || n < rarest || (n == rarest && i < anchor) {
				anchor, anchorLen, rarest = i, len(w), n
			}
		}
	}
	from, to := b.span(anchor, anchorLen)

	text := []rune(b.text)
	start, end := 0, len(text)
	if from > snippetLead {
		start = from - snippetLead
		for i := start; i < from && i < start+snippetSnap; i++ {
			if text[i] == ' ' {
				start = i + 1
				break
			}
		}
	}
	if end-start > snippetLen {
		end = max(start+snippetLen, to)
		for i := end; i > to && i > end-snippetSnap; i-- {
			if text[i-1] == ' ' {
				end = i - 1
				break
			}
		}
	}

	lead := ""
	if start > 0 {
		lead = "…"
	}
	out := lead + string(text[start:end])
	if end < len(text) {
		out += "…"
	}

	// UTF-16 offset of every character of the cut, past the lead.
	u16 := make([]int, end-start+1)
	u16[0] = utf16.RuneLen('…') * utf8.RuneCountInString(lead)
	for i, r := range text[start:end] {
		u16[i+1] = u16[i] + utf16.RuneLen(r)
	}
	var marks [][2]int
	for _, w := range append(words[:len(words):len(words)], q) {
		for off := 0; ; {
			i := strings.Index(b.norm[off:], w)
			if i < 0 {
				break
			}
			f, t := b.span(off+i, len(w))
			off += i + len(w)
			f, t = max(f, start), min(t, end)
			if f < t {
				marks = append(marks, [2]int{u16[f-start], u16[t-start]})
			}
		}
	}
	return out, mergeMarks(marks)
}

// span is where a match at byte offset off, n bytes long, in the block's norm
// sits in its text, as [from, to) characters.
func (b contentBlock) span(off, n int) (int, int) {
	rs := utf8.RuneCountInString(b.norm[:off])
	re := rs + utf8.RuneCountInString(b.norm[off:off+n])
	return int(b.at[rs]), int(b.at[re-1]) + 1
}

// mergeMarks sorts the ranges and joins the ones that overlap.
func mergeMarks(m [][2]int) [][2]int {
	if len(m) == 0 {
		return nil
	}
	sort.Slice(m, func(i, j int) bool { return m[i][0] < m[j][0] || (m[i][0] == m[j][0] && m[i][1] > m[j][1]) })
	out := [][2]int{m[0]}
	for _, r := range m[1:] {
		last := &out[len(out)-1]
		if r[0] <= last[1] {
			last[1] = max(last[1], r[1])
			continue
		}
		out = append(out, r)
	}
	return out
}
