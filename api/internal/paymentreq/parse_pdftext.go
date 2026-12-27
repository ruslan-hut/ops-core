package paymentreq

import (
	"encoding/hex"
	"errors"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/ledongthuc/pdf"
)

// pageText is the page's text, one line per text object or line move. The
// walk is the library's interpreter; the decoding of a font's ToUnicode map
// is done here, because the library's adds a range offset to the last byte
// only: an identity range <0000> <FFFF> <0000> — what many generators write
// for a Unicode font — turns every Cyrillic letter into a control character.
func pageText(p pdf.Page, limit int) (text string, err error) {
	defer func() {
		if x := recover(); x != nil {
			text, err = "", errPDFText
		}
	}()
	if p.V.Key("Contents").Kind() == pdf.Null {
		return "", nil
	}
	decoders := map[string]func(string) string{}
	for _, name := range p.Fonts() {
		decoders[name] = fontDecoder(p.Font(name))
	}
	decode := func(s string) string { return s }
	var b strings.Builder
	// A browser prints a PDF one word to a text object, each placed on its
	// own: a break between them is a line break only when the line moves,
	// or "13 750,00" comes out as "13", "750,00" on lines of their own.
	// The line is where the text lands on the page: Chrome sets it with cm
	// and leaves every Tm at y 0, so the graphics matrix is followed too.
	var (
		y       float64
		haveY   bool
		pending string // what goes before the next text: a text object not yet placed
		ctm     = [6]float64{1, 0, 0, 1, 0, 0}
		saved   [][6]float64
	)
	place := func(tx, ty float64) {
		ny := ctm[1]*tx + ctm[3]*ty + ctm[5]
		if haveY && math.Abs(ny-y) < 1 {
			b.WriteString(" ")
		} else {
			b.WriteString("\n")
		}
		y, haveY, pending = ny, true, ""
	}
	show := func(text string) {
		b.WriteString(pending)
		pending = ""
		b.WriteString(text)
	}
	pdf.Interpret(p.V.Key("Contents"), func(stk *pdf.Stack, op string) {
		if b.Len() >= limit {
			for stk.Len() > 0 {
				stk.Pop()
			}
			return
		}
		args := make([]pdf.Value, stk.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = stk.Pop()
		}
		switch op {
		case "q":
			saved = append(saved, ctm)
		case "Q":
			if n := len(saved); n > 0 {
				ctm, saved = saved[n-1], saved[:n-1]
			}
		case "cm":
			if len(args) == 6 {
				var m [6]float64
				for i := range m {
					m[i] = args[i].Float64()
				}
				ctm = [6]float64{
					m[0]*ctm[0] + m[1]*ctm[2], m[0]*ctm[1] + m[1]*ctm[3],
					m[2]*ctm[0] + m[3]*ctm[2], m[2]*ctm[1] + m[3]*ctm[3],
					m[4]*ctm[0] + m[5]*ctm[2] + ctm[4], m[4]*ctm[1] + m[5]*ctm[3] + ctm[5],
				}
			}
		case "BT":
			pending = "\n"
		case "T*":
			b.WriteString("\n")
			haveY, pending = false, ""
		case "Tm":
			if len(args) == 6 {
				place(args[4].Float64(), args[5].Float64())
			} else {
				b.WriteString("\n")
				haveY, pending = false, ""
			}
		case "Td", "TD":
			switch {
			case len(args) != 2:
			case pending != "":
				// The first move in a text object starts from its origin.
				place(args[0].Float64(), args[1].Float64())
			case args[1].Float64() != 0:
				b.WriteString("\n")
				haveY = false
			default:
				b.WriteString(" ")
			}
		case "Tf":
			if len(args) == 2 {
				if d, ok := decoders[args[0].Name()]; ok {
					decode = d
				}
			}
		case "Tj":
			if len(args) == 1 {
				show(decode(args[0].RawString()))
			}
		case "'":
			if len(args) == 1 {
				show("\n" + decode(args[0].RawString()))
				haveY = false
			}
		case "\"":
			if len(args) == 3 {
				show("\n" + decode(args[2].RawString()))
				haveY = false
			}
		case "TJ":
			if len(args) != 1 {
				return
			}
			b.WriteString(pending)
			pending = ""
			for i := 0; i < args[0].Len(); i++ {
				x := args[0].Index(i)
				switch x.Kind() {
				case pdf.String:
					b.WriteString(decode(x.RawString()))
				case pdf.Integer, pdf.Real:
					// A wide negative kern is how a space is often set.
					if x.Float64() < -200 {
						b.WriteString(" ")
					}
				}
			}
		}
	})
	return b.String(), nil
}

var errPDFText = errors.New("pdf text unreadable")

// fontDecoder is the font's own ToUnicode map when it has one, else the
// library's encoding for it.
func fontDecoder(f pdf.Font) func(string) string {
	if tu := f.V.Key("ToUnicode"); tu.Kind() == pdf.Stream {
		if raw, err := io.ReadAll(io.LimitReader(tu.Reader(), 1<<20)); err == nil {
			if m := parseCMap(string(raw)); m != nil {
				return m.decode
			}
		}
	}
	enc := f.Encoder()
	return enc.Decode
}

// cmap is a parsed ToUnicode map.
type cmap struct {
	spaces []codeSpace
	single map[string]string
	ranges []cmapRange
}

// codeSpace is one codespace range: a code is the shortest prefix of the
// string that falls in one.
type codeSpace struct {
	lo, hi uint32
	n      int
}

// maxCMapEntries bounds a map's size; real ones have a few hundred.
const maxCMapEntries = 5000

type cmapRange struct {
	lo, hi uint32
	n      int
	dst    []uint16 // start of the target, UTF-16 units
	list   []string // or one target per code
}

var (
	cmapSectionRe = regexp.MustCompile(`(?s)begin(codespacerange|bfchar|bfrange)(.*?)end(?:codespacerange|bfchar|bfrange)`)
	cmapTokenRe   = regexp.MustCompile(`<[0-9A-Fa-f\s]*>|\[|\]`)
)

func parseCMap(s string) *cmap {
	m := &cmap{single: map[string]string{}}
	for _, sec := range cmapSectionRe.FindAllStringSubmatch(s, -1) {
		toks := cmapTokenRe.FindAllString(sec[2], -1)
		switch sec[1] {
		case "codespacerange":
			for i := 0; i+1 < len(toks); i += 2 {
				lo, hi := hexBytes(toks[i]), hexBytes(toks[i+1])
				if n := len(lo); n >= 1 && n <= 4 && len(hi) == n {
					m.spaces = append(m.spaces, codeSpace{lo: beUint(lo), hi: beUint(hi), n: n})
				}
			}
		case "bfchar":
			for i := 0; i+1 < len(toks); i += 2 {
				m.single[string(hexBytes(toks[i]))] = utf16Text(hexBytes(toks[i+1]))
			}
		case "bfrange":
			for i := 0; i+2 < len(toks); {
				lo, hi := hexBytes(toks[i]), hexBytes(toks[i+1])
				r := cmapRange{lo: beUint(lo), hi: beUint(hi), n: len(lo)}
				if toks[i+2] == "[" {
					j := i + 3
					for ; j < len(toks) && toks[j] != "]"; j++ {
						r.list = append(r.list, utf16Text(hexBytes(toks[j])))
					}
					i = j + 1
				} else {
					r.dst = utf16Units(hexBytes(toks[i+2]))
					i += 3
				}
				m.ranges = append(m.ranges, r)
			}
		}
	}
	if len(m.spaces) == 0 {
		m.spaces = []codeSpace{{lo: 0, hi: 0xffff, n: 2}}
	}
	sort.Slice(m.spaces, func(i, j int) bool { return m.spaces[i].n < m.spaces[j].n })
	sort.Slice(m.ranges, func(i, j int) bool { return m.ranges[i].lo < m.ranges[j].lo })
	if len(m.single) == 0 && len(m.ranges) == 0 || len(m.single)+len(m.ranges) > maxCMapEntries {
		return nil
	}
	return m
}

func (m *cmap) decode(raw string) string {
	var b strings.Builder
	for len(raw) > 0 {
		n := m.codeLen(raw)
		if t, ok := m.lookup(raw[:n]); ok {
			b.WriteString(t)
		}
		raw = raw[n:]
	}
	return b.String()
}

// codeLen is the length of the code at the start of raw by the codespace
// ranges; outside all of them, one byte is skipped.
func (m *cmap) codeLen(raw string) int {
	for _, sp := range m.spaces {
		if sp.n <= len(raw) {
			if c := beUint([]byte(raw[:sp.n])); c >= sp.lo && c <= sp.hi {
				return sp.n
			}
		}
	}
	return 1
}

func (m *cmap) lookup(code string) (string, bool) {
	if t, ok := m.single[code]; ok {
		return t, true
	}
	c := beUint([]byte(code))
	// The last range starting at or below c; ranges do not overlap.
	i := sort.Search(len(m.ranges), func(i int) bool { return m.ranges[i].lo > c }) - 1
	if i >= 0 {
		r := m.ranges[i]
		if r.n != len(code) || c > r.hi {
			return "", false
		}
		off := c - r.lo
		if r.list != nil {
			if int(off) < len(r.list) {
				return r.list[off], true
			}
			return "", false
		}
		if len(r.dst) == 0 {
			return "", false
		}
		if len(r.dst) == 1 {
			return string(utf16.Decode([]uint16{r.dst[0] + uint16(off)})), true
		}
		units := append([]uint16(nil), r.dst...)
		units[len(units)-1] += uint16(off)
		return string(utf16.Decode(units)), true
	}
	return "", false
}

func hexBytes(tok string) []byte {
	h := strings.Join(strings.Fields(strings.Trim(tok, "<>")), "")
	if len(h)%2 == 1 {
		h += "0"
	}
	b, _ := hex.DecodeString(h)
	return b
}

func beUint(b []byte) uint32 {
	var n uint32
	for _, c := range b {
		n = n<<8 | uint32(c)
	}
	return n
}

func utf16Units(b []byte) []uint16 {
	out := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		out = append(out, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return out
}

func utf16Text(b []byte) string { return string(utf16.Decode(utf16Units(b))) }
