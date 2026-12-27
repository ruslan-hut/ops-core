package responsibility

import (
	"regexp"
	"strings"
)

// LinkRef is one tools/regulations entry split for consumption: a display
// label plus the URL when the entry carries one. Imports write linked cells
// as markdown-style "[Назва](https://…)" (splitLinked); bare URLs and
// free-text names pass through unchanged.
//
// Mirrors parseLinkEntry in web/src/app/state/resp-matrix.store.ts — keep
// the two in sync.
type LinkRef struct {
	Label string
	URL   string // "" = plain text entry, no link
}

var mdLink = regexp.MustCompile(`^\[(.+)\]\((https?://\S+)\)$`)

// ParseLinkEntry splits one stored tools/regulations entry into label + URL.
func ParseLinkEntry(entry string) LinkRef {
	s := strings.TrimSpace(entry)
	if m := mdLink.FindStringSubmatch(s); m != nil {
		return LinkRef{Label: m[1], URL: m[2]}
	}
	if isHTTPURL(s) && !strings.ContainsAny(s, " \t") {
		return LinkRef{Label: s, URL: s}
	}
	return LinkRef{Label: s}
}

// RowLink is one URL-bearing entry of a matrix row, tagged with the field it
// came from ("tools" | "regulations" | "flowchart").
type RowLink struct {
	LinkRef
	Field string
}

// RowLinkRefs returns every entry of the row that carries a URL: tools,
// regulations and flowchart_url. Plain-text entries (no URL) are skipped —
// the caller wants links, not tool names.
func RowLinkRefs(r Row) []RowLink {
	var out []RowLink
	add := func(field string, entries ...string) {
		for _, e := range entries {
			ref := ParseLinkEntry(e)
			if ref.URL == "" {
				continue
			}
			out = append(out, RowLink{LinkRef: ref, Field: field})
		}
	}
	add("tools", r.Tools...)
	add("regulations", r.Regulations...)
	if u := strings.TrimSpace(r.FlowchartURL); u != "" && isHTTPURL(u) {
		out = append(out, RowLink{LinkRef: LinkRef{Label: u, URL: u}, Field: "flowchart"})
	}
	return out
}
