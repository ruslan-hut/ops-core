package responsibility

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// normName canonicalizes a display name for matching and merge keys: NFC,
// lowercase, collapsed whitespace, BOM/NBSP stripped, apostrophe variants
// unified, Russian ё folded to е. Ukrainian і/є/ї are deliberately NOT
// folded — they are distinct letters, and folding them would let the exact
// pass conflate different words; Russian/Ukrainian spelling drift is the
// fuzzy pass's job.
// NormName exposes the canonical name normalization for read-side
// consumers (the MCP index) so resolver identity matches import identity
// byte-for-byte.
func NormName(s string) string { return normName(s) }

func normName(s string) string {
	s = norm.NFC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch r {
		case 0xFEFF: // byte-order mark
			continue
		case 0x00A0, 0x202F: // no-break spaces → regular space
			r = ' '
		case '’', 'ʼ', '‘', '`': // apostrophe variants → '
			r = '\''
		case 'ё':
			r = 'е'
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
