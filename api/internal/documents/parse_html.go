package documents

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// ParseHTML walks an HTML document body into sections. Serves both the
// Google-Docs HTML export (fetch_google.go) and uploaded .html files.
// baseURL resolves relative image srcs; pass "" when there is no base.
//
// Google's export wraps everything in styled <span> soup — the walker
// therefore keys on block elements and flattens each one's text content,
// which is exactly what survives the trip into plain-text sections.
func ParseHTML(data []byte, baseURL string) ([]Section, []string, error) {
	doc, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		return nil, nil, err
	}
	var base *url.URL
	if baseURL != "" {
		base, _ = url.Parse(baseURL)
	}
	w := &htmlWalker{base: base}
	w.walk(findBody(doc))
	w.flushP()
	return w.sections, w.warnings, nil
}

type htmlWalker struct {
	base     *url.URL
	sections []Section
	warnings []string
	// pbuf accumulates inline text between block boundaries so bare text
	// nodes (and <br>-separated lines) still land in a paragraph.
	pbuf strings.Builder
}

func findBody(root *html.Node) *html.Node {
	var rec func(*html.Node) *html.Node
	rec = func(n *html.Node) *html.Node {
		if n.Type == html.ElementNode && n.Data == "body" {
			return n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if b := rec(c); b != nil {
				return b
			}
		}
		return nil
	}
	if b := rec(root); b != nil {
		return b
	}
	return root
}

func (w *htmlWalker) add(s Section) { w.sections = append(w.sections, s) }

func (w *htmlWalker) flushP() {
	text := collapseSpace(w.pbuf.String())
	w.pbuf.Reset()
	if text != "" {
		w.add(Section{Type: SecP, Text: text})
	}
}

func (w *htmlWalker) walk(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			w.pbuf.WriteString(c.Data)
			continue
		case html.ElementNode:
		default:
			continue
		}
		switch c.Data {
		case "script", "style", "head", "title", "nav", "footer":
			// skip
		case "h1":
			w.flushP()
			if t := textOf(c); t != "" {
				w.add(Section{Type: SecH1, Text: t})
			}
		case "h2":
			w.flushP()
			if t := textOf(c); t != "" {
				w.add(Section{Type: SecH2, Text: t})
			}
		case "h3", "h4", "h5", "h6":
			w.flushP()
			if t := textOf(c); t != "" {
				w.add(Section{Type: SecH3, Text: t})
			}
		case "p", "div", "section", "article", "main", "header":
			w.flushP()
			if c.Data == "p" {
				if t := textOf(c); t != "" {
					w.add(Section{Type: SecP, Text: t, Strong: soleStrongHTML(c)})
				}
				w.walkImagesOnly(c)
			} else {
				w.walk(c)
				w.flushP()
			}
		case "ul", "ol":
			w.flushP()
			var items []string
			for li := c.FirstChild; li != nil; li = li.NextSibling {
				if li.Type == html.ElementNode && li.Data == "li" {
					if t := textOf(li); t != "" {
						items = append(items, t)
					}
				}
			}
			if len(items) > 0 {
				w.add(Section{Type: SecList, Items: items, Ordered: c.Data == "ol"})
			}
		case "blockquote":
			w.flushP()
			if t := textOf(c); t != "" {
				w.add(Section{Type: SecQuote, Text: t})
			}
		case "pre":
			w.flushP()
			if t := strings.TrimSpace(rawTextOf(c)); t != "" {
				w.add(Section{Type: SecExample, Text: t})
			}
		case "table":
			w.flushP()
			if rows, header := tableOf(c); len(rows) > 0 {
				w.add(Section{Type: SecTable, Rows: rows, Header: header})
			}
		case "img":
			w.flushP()
			w.addImage(c)
		case "hr":
			w.flushP()
		case "br":
			w.pbuf.WriteString("\n")
			w.flushP()
		default:
			// Inline elements (span, a, b, i, …): recurse so their text
			// joins the current paragraph buffer.
			w.walk(c)
		}
	}
}

// walkImagesOnly pulls <img> out of an element whose text was already
// flattened (a <p> with an inline image keeps both).
func (w *htmlWalker) walkImagesOnly(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		if c.Data == "img" {
			w.addImage(c)
			continue
		}
		w.walkImagesOnly(c)
	}
}

func (w *htmlWalker) addImage(n *html.Node) {
	src, alt := attr(n, "src"), attr(n, "alt")
	if src == "" {
		return
	}
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") && !strings.HasPrefix(src, "data:") {
		if w.base == nil {
			w.warnings = append(w.warnings, "image skipped: unresolvable relative src")
			return
		}
		ref, err := url.Parse(src)
		if err != nil {
			w.warnings = append(w.warnings, "image skipped: bad src")
			return
		}
		src = w.base.ResolveReference(ref).String()
	}
	w.add(Section{Type: SecImage, Src: src, Alt: alt})
}

func tableOf(n *html.Node) (rows [][]string, header bool) {
	var walkRows func(*html.Node)
	walkRows = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.Data {
			case "tr":
				var row []string
				for td := c.FirstChild; td != nil; td = td.NextSibling {
					if td.Type == html.ElementNode && (td.Data == "td" || td.Data == "th") {
						row = append(row, textOf(td))
						if td.Data == "th" && len(rows) == 0 {
							header = true
						}
					}
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
			case "thead":
				header = true
				walkRows(c)
			case "tbody", "tfoot":
				walkRows(c)
			}
		}
	}
	walkRows(n)
	// Sections require rectangular tables; pad short rows.
	w := 0
	for _, r := range rows {
		if len(r) > w {
			w = len(r)
		}
	}
	for i, r := range rows {
		for len(r) < w {
			r = append(r, "")
		}
		rows[i] = r
	}
	return rows, header
}

// soleStrongHTML reports whether every non-whitespace text node of the
// element sits inside a <b>/<strong> — a fully bold paragraph keeps its
// lead-in weight after text flattening.
func soleStrongHTML(n *html.Node) bool {
	has, ok := false, true
	var rec func(*html.Node, bool)
	rec = func(x *html.Node, bold bool) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				if strings.TrimSpace(c.Data) != "" {
					if bold {
						has = true
					} else {
						ok = false
					}
				}
			case html.ElementNode:
				rec(c, bold || c.Data == "b" || c.Data == "strong")
			}
		}
	}
	rec(n, false)
	return ok && has
}

func textOf(n *html.Node) string { return collapseSpace(rawTextOf(n)) }

func rawTextOf(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "br" {
			b.WriteString("\n")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
