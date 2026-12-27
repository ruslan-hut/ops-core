package tg

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// linkSymbol is what a bare address shows as: a long URL in the middle of a
// sentence buries the sentence, and the link works the same behind one symbol.
const linkSymbol = "🔗"

// linkPattern finds a markdown link (groups 1 and 2) or a bare address.
var linkPattern = regexp.MustCompile(`\[([^\[\]]+)\]\((https?://[^\s()]+)\)|https?://[^\s<>"]+`)

// linkedHTML renders plain text as Telegram HTML with its links hidden: a bare
// address becomes the link symbol, a markdown link keeps its label. "(address)"
// loses the brackets, which would otherwise hold only the symbol.
//
// limit counts what the reader sees, so hidden addresses don't use it up, and a
// cut can never land inside an address and leave a broken link. Past the limit
// the text ends in "…".
func linkedHTML(text string, limit int) string {
	var sb strings.Builder
	left := limit
	writeText := func(s string) bool {
		n := utf8.RuneCountInString(s)
		if n > left {
			sb.WriteString(escape(string([]rune(s)[:left])) + "…")
			return false
		}
		sb.WriteString(escape(s))
		left -= n
		return true
	}

	pos := 0
	for _, m := range linkPattern.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		var label, href string
		if m[2] >= 0 {
			label, href = text[m[2]:m[3]], text[m[4]:m[5]]
		} else {
			href = trimAddress(text[start:end])
			end = start + len(href)
		}
		if !validAddress(href) {
			continue // stays in the text before the next link
		}

		before := text[pos:start]
		if label == "" && strings.HasSuffix(before, "(") && end < len(text) && text[end] == ')' {
			before = strings.TrimSuffix(before, "(")
			end++
		}
		if !writeText(before) {
			return sb.String()
		}
		pos = end

		if label == "" {
			label = linkSymbol
		}
		n := utf8.RuneCountInString(label)
		if n > left {
			sb.WriteString("…")
			return sb.String()
		}
		fmt.Fprintf(&sb, `<a href="%s">%s</a>`, escape(href), escape(label))
		left -= n
	}
	writeText(text[pos:])
	return sb.String()
}

// trimAddress drops what belongs to the sentence rather than the address: the
// closing punctuation, and a ")" that has no "(" inside the address.
func trimAddress(s string) string {
	for s != "" {
		trimmed := strings.TrimRight(s, `.,;:!?…»"'”’]`)
		if strings.HasSuffix(trimmed, ")") && strings.Count(trimmed, ")") > strings.Count(trimmed, "(") {
			trimmed = strings.TrimSuffix(trimmed, ")")
		}
		if trimmed == s {
			break
		}
		s = trimmed
	}
	return s
}

func validAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Host != ""
}
