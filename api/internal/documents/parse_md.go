package documents

import (
	"net/url"
	"path"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ParseMarkdown converts Markdown (GFM: tables, strikethrough, autolinks)
// into sections. This is also the paste path — the wizard posts pasted
// text as a .md part.
func ParseMarkdown(data []byte) ([]Section, []string, error) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	root := md.Parser().Parse(text.NewReader(data))
	c := &mdConv{src: data}
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		c.block(n)
	}
	return c.sections, c.warnings, nil
}

type mdConv struct {
	src      []byte
	sections []Section
	warnings []string
}

func (c *mdConv) add(s Section) { c.sections = append(c.sections, s) }

func (c *mdConv) block(n ast.Node) {
	switch v := n.(type) {
	case *ast.Heading:
		t := c.inline(n)
		if t == "" {
			return
		}
		switch {
		case v.Level <= 1:
			c.add(Section{Type: SecH1, Text: t})
		case v.Level == 2:
			c.add(Section{Type: SecH2, Text: t})
		default:
			// h3+ stays a sub-heading inside its h2 group — only h2
			// starts a toggle block in the reader.
			c.add(Section{Type: SecH3, Text: t})
		}
	case *ast.Paragraph, *ast.TextBlock:
		// A paragraph that is exactly one image becomes an image section;
		// exactly one link becomes a link section (so URLs survive — inline
		// flattening keeps only the text).
		if img := c.soleImage(n); img != nil {
			c.addImage(img)
			return
		}
		if l := c.soleLink(n); l != nil {
			c.add(*l)
			return
		}
		if lead, rest := c.leadStrong(n); lead != nil {
			c.add(Section{Type: SecP, Text: c.inline(lead), Strong: true})
			if t := c.inlineFrom(rest); t != "" {
				c.add(Section{Type: SecP, Text: t})
			}
		} else if t := c.inline(n); t != "" {
			c.add(Section{Type: SecP, Text: t, Strong: c.soleStrong(n)})
		}
		c.inlineImages(n)
	case *ast.List:
		// A list whose every item is exactly one link is a "related pages"
		// block — emit one link section per item so the URLs survive.
		if links := c.linkList(n); links != nil {
			for _, s := range links {
				c.add(s)
			}
			return
		}
		var items []string
		var checks []bool
		allChecks := true
		for li := n.FirstChild(); li != nil; li = li.NextSibling() {
			var parts []string
			for b := li.FirstChild(); b != nil; b = b.NextSibling() {
				switch b.(type) {
				case *ast.List:
					// Nested list: flatten its items with a dash prefix.
					for nested := b.FirstChild(); nested != nil; nested = nested.NextSibling() {
						if t := c.inline(nested); t != "" {
							parts = append(parts, "— "+t)
						}
					}
				default:
					if t := c.inline(b); t != "" {
						parts = append(parts, t)
					}
				}
			}
			if len(parts) > 0 {
				items = append(items, strings.Join(parts, " "))
				if box := taskCheck(li); box != nil {
					checks = append(checks, box.IsChecked)
				} else {
					allChecks = false
				}
			}
		}
		if len(items) > 0 {
			s := Section{Type: SecList, Items: items, Ordered: v.IsOrdered()}
			// Preserve a non-1 start so a numbered list resuming after an
			// interleaved image keeps its step numbers.
			if s.Ordered && v.Start > 1 {
				s.Start = v.Start
			}
			// A homogeneous GFM task list keeps its checkbox states; a
			// mixed list renders as plain items.
			if allChecks && len(checks) == len(items) {
				s.Checked = checks
			}
			c.add(s)
		}
	case *ast.Blockquote:
		var parts []string
		for b := n.FirstChild(); b != nil; b = b.NextSibling() {
			if t := c.inline(b); t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) == 0 {
			return
		}
		text := strings.Join(parts, "\n")
		if tone, rest, ok := admonition(text); ok {
			c.add(Section{Type: SecCallout, Tone: tone, Text: rest})
			return
		}
		c.add(Section{Type: SecQuote, Text: text})
	case *ast.FencedCodeBlock:
		if t := codeText(n, c.src); t != "" {
			// A mermaid fence is a diagram, not a code sample.
			lang := strings.ToLower(string(v.Language(c.src)))
			if lang == "mermaid" {
				c.add(Section{Type: SecDiagram, Format: DiagramMermaid, Source: t})
				return
			}
			// A fence that names its language is a listing; a bare fence
			// stays an example, as documents imported before code sections
			// already have it.
			if validCodeLang(lang) {
				c.add(Section{Type: SecCode, Lang: lang, Text: t})
				return
			}
			c.add(Section{Type: SecExample, Text: t})
		}
	case *ast.CodeBlock:
		if t := codeText(n, c.src); t != "" {
			c.add(Section{Type: SecExample, Text: t})
		}
	case *ast.ThematicBreak, *ast.HTMLBlock:
		// dividers dropped; raw HTML blocks are not representable
		if _, ok := n.(*ast.HTMLBlock); ok {
			c.warnings = append(c.warnings, "raw html block skipped")
		}
	case *east.Table:
		c.table(v)
	default:
		if t := c.inline(n); t != "" {
			c.add(Section{Type: SecP, Text: t})
		}
	}
}

func (c *mdConv) table(t *east.Table) {
	var rows [][]string
	header := false
	width := 0
	for r := t.FirstChild(); r != nil; r = r.NextSibling() {
		var row []string
		switch r.(type) {
		case *east.TableHeader:
			header = true
		case *east.TableRow:
		default:
			continue
		}
		for cell := r.FirstChild(); cell != nil; cell = cell.NextSibling() {
			row = append(row, c.inline(cell))
		}
		if len(row) > width {
			width = len(row)
		}
		rows = append(rows, row)
	}
	for i, r := range rows {
		for len(r) < width {
			r = append(r, "")
		}
		rows[i] = r
	}
	if len(rows) > 0 {
		c.add(Section{Type: SecTable, Rows: rows, Header: header})
	}
}

// codeText joins a code block's lines, trailing newline trimmed.
func codeText(n ast.Node, src []byte) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(src))
	}
	return strings.TrimRight(b.String(), "\n")
}

// taskCheck returns the GFM task checkbox of a list item, nil when absent.
func taskCheck(li ast.Node) *east.TaskCheckBox {
	b := li.FirstChild()
	if b == nil {
		return nil
	}
	if cb, ok := b.FirstChild().(*east.TaskCheckBox); ok {
		return cb
	}
	return nil
}

// admonitionTones maps GitHub-style blockquote alerts onto callout tones.
var admonitionTones = map[string]string{
	"NOTE": "info", "TIP": "info", "IMPORTANT": "warning",
	"WARNING": "warning", "CAUTION": "danger",
}

// admonition recognises a blockquote whose text starts with "[!NOTE]" /
// "[!WARNING]" / … and returns the callout tone plus the remaining text.
func admonition(text string) (tone, rest string, ok bool) {
	if !strings.HasPrefix(text, "[!") {
		return "", "", false
	}
	end := strings.Index(text, "]")
	if end < 0 {
		return "", "", false
	}
	tone, ok = admonitionTones[strings.ToUpper(text[2:end])]
	if !ok {
		return "", "", false
	}
	return tone, strings.TrimSpace(text[end+1:]), true
}

// soleLink returns a ready link section when the block's only meaningful
// child is a single http(s) link (or autolink); nil otherwise.
func (c *mdConv) soleLink(n ast.Node) *Section {
	var section *Section
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		switch v := ch.(type) {
		case *ast.Link:
			if section != nil {
				return nil
			}
			url := string(v.Destination)
			if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
				return nil
			}
			section = &Section{Type: SecLink, URL: url, Label: c.inline(v)}
		case *ast.AutoLink:
			if section != nil {
				return nil
			}
			url := string(v.URL(c.src))
			if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
				return nil
			}
			section = &Section{Type: SecLink, URL: url}
		case *ast.Text:
			if len(strings.TrimSpace(string(v.Segment.Value(c.src)))) > 0 {
				return nil
			}
		default:
			return nil
		}
	}
	return section
}

// linkList returns one link section per item when every item of the list
// is exactly one link; nil otherwise (the list renders as plain items).
func (c *mdConv) linkList(n ast.Node) []Section {
	var out []Section
	for li := n.FirstChild(); li != nil; li = li.NextSibling() {
		b := li.FirstChild()
		if b == nil || b.NextSibling() != nil {
			return nil
		}
		switch b.(type) {
		case *ast.Paragraph, *ast.TextBlock:
		default:
			return nil
		}
		l := c.soleLink(b)
		if l == nil {
			return nil
		}
		out = append(out, *l)
	}
	return out
}

// soleStrong reports whether the block's only meaningful children are
// strong-emphasis nodes — a fully bold paragraph keeps its lead-in weight
// (inline() flattens the markup away, so the flag carries it instead).
func (c *mdConv) soleStrong(n ast.Node) bool {
	has := false
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		switch v := ch.(type) {
		case *ast.Emphasis:
			if v.Level < 2 {
				return false
			}
			has = true
		case *ast.Text:
			if len(strings.TrimSpace(string(v.Segment.Value(c.src)))) > 0 {
				return false
			}
		default:
			return false
		}
	}
	return has
}

// leadStrong finds a bold line that opens a paragraph and is followed by more
// text on the next line — "**2.1. Title**\nbody" — and returns the bold node and
// the first node after it. Flattening would glue the title onto the body and
// drop the bold; split, the title keeps its weight. Nil when the paragraph
// doesn't start that way.
func (c *mdConv) leadStrong(n ast.Node) (lead, rest ast.Node) {
	em, ok := n.FirstChild().(*ast.Emphasis)
	if !ok || em.Level < 2 {
		return nil, nil
	}
	broke := false
	for r := em.NextSibling(); r != nil; r = r.NextSibling() {
		t, isText := r.(*ast.Text)
		if isText && strings.TrimSpace(string(t.Segment.Value(c.src))) == "" {
			broke = broke || t.SoftLineBreak() || t.HardLineBreak()
			continue
		}
		if !broke || c.inlineFrom(r) == "" {
			return nil, nil
		}
		return em, r
	}
	return nil, nil
}

// inlineFrom flattens n and every sibling after it, as inline() does a block.
func (c *mdConv) inlineFrom(n ast.Node) string {
	var b strings.Builder
	for ; n != nil; n = n.NextSibling() {
		b.WriteString(c.rawInline(n))
	}
	return collapseSpace(b.String())
}

// soleImage returns the image node when the block's only meaningful child
// is a single image.
func (c *mdConv) soleImage(n ast.Node) *ast.Image {
	var img *ast.Image
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		switch v := ch.(type) {
		case *ast.Image:
			if img != nil {
				return nil
			}
			img = v
		case *ast.Text:
			if len(strings.TrimSpace(string(v.Segment.Value(c.src)))) > 0 {
				return nil
			}
		default:
			return nil
		}
	}
	return img
}

func (c *mdConv) addImage(img *ast.Image) {
	src := string(img.Destination)
	if src == "" {
		return
	}
	// Alt text lives in the image's children; inline() skips Image nodes,
	// so walk the children directly.
	var alt strings.Builder
	for ch := img.FirstChild(); ch != nil; ch = ch.NextSibling() {
		if t, ok := ch.(*ast.Text); ok {
			alt.Write(util.UnescapePunctuations(t.Segment.Value(c.src)))
		}
	}
	// A reference to our own stored-file endpoint (manual uploads — the
	// video path). Kept as-is for the materialiser, which adopts the
	// section type from the stored MIME at commit time.
	if ownFileID(src) != "" {
		c.add(Section{Type: SecImage, Src: src, Alt: collapseSpace(alt.String())})
		return
	}
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") && !strings.HasPrefix(src, "data:") {
		c.warnings = append(c.warnings, "image skipped: relative src in markdown")
		return
	}
	typ := SecImage
	if isVideoURL(src) {
		typ = SecVideo
	}
	c.add(Section{Type: typ, Src: src, Alt: collapseSpace(alt.String())})
}

// isVideoURL reports whether the URL's path carries a video extension —
// the query string (signed-URL noise) is ignored.
func isVideoURL(src string) bool {
	u, err := url.Parse(src)
	if err != nil {
		return false
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".mp4", ".webm", ".mov":
		return true
	}
	return false
}

// inlineImages emits image sections for images embedded mid-paragraph.
func (c *mdConv) inlineImages(n ast.Node) {
	if c.soleImage(n) != nil {
		return // already emitted by the caller
	}
	_ = ast.Walk(n, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if img, ok := node.(*ast.Image); ok {
			c.addImage(img)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
}

// inline flattens a node's inline content to plain text: link text kept,
// code spans verbatim, images skipped (emitted separately).
func (c *mdConv) inline(n ast.Node) string {
	return collapseSpace(c.rawInline(n))
}

// rawInline is inline() before the whitespace is collapsed.
func (c *mdConv) rawInline(n ast.Node) string {
	var b strings.Builder
	_ = ast.Walk(n, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := node.(type) {
		case *ast.Text:
			// Backslash escapes (\* \[ \#) are markup, not text.
			b.Write(util.UnescapePunctuations(v.Segment.Value(c.src)))
			if v.SoftLineBreak() || v.HardLineBreak() {
				b.WriteString(" ")
			}
		case *ast.CodeSpan:
			for ch := v.FirstChild(); ch != nil; ch = ch.NextSibling() {
				if t, ok := ch.(*ast.Text); ok {
					b.Write(t.Segment.Value(c.src))
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.AutoLink:
			b.Write(v.URL(c.src))
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// ParseText converts plain text: a short first line becomes the title
// heading, blank-line-separated blocks become paragraphs.
func ParseText(data []byte) ([]Section, []string, error) {
	var sections []Section
	blocks := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n\n")
	first := true
	for _, blk := range blocks {
		t := collapseSpace(blk)
		if t == "" {
			continue
		}
		if first && len([]rune(t)) <= 120 && !strings.Contains(strings.TrimSpace(blk), "\n") {
			sections = append(sections, Section{Type: SecH1, Text: t})
			first = false
			continue
		}
		first = false
		sections = append(sections, Section{Type: SecP, Text: t})
	}
	return sections, nil, nil
}
