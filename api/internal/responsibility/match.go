package responsibility

import (
	"sort"
	"strings"
)

// Match confidence levels, in decreasing order of certainty. They drive the
// wizard's cell colours: exact = green, fuzzy = yellow (pre-filled but
// flagged for review), ambiguous/none = red with a correction dropdown.
const (
	MatchExact     = "exact"
	MatchFuzzy     = "fuzzy"
	MatchAmbiguous = "ambiguous"
	MatchNone      = "none"
)

// MatchResult is the per-cell verdict shipped to the import preview. ID is a
// unit id for positions, an email for employees, a catalog node id for
// process/subprocess cells; empty when unresolved. Label is the resolved
// display name (with path context for positions) so the UI can show "what
// the file said" → "what we matched".
type MatchResult struct {
	Raw        string `json:"raw"`
	ID         string `json:"id,omitempty"`
	Label      string `json:"label,omitempty"`
	Confidence string `json:"confidence"`
	Reason     string `json:"reason,omitempty"` // "no_match" | "ambiguous" | "inactive_unit"
}

// UnitOption is a matchable 1C position; Path carries the department trail
// for display ("Маркетинг / Маркетолог").
type UnitOption struct {
	ID     string
	Name   string
	Path   string
	Active bool
}

// UserOption is a matchable OpsCore user.
type UserOption struct {
	Email  string
	Name   string
	Active bool
}

// Matcher resolves raw sheet cells against 1C positions and users. Build one
// per request — construction is a linear pass and requests are rare
// (imports), so no locking. Verdicts are memoized by normalized input:
// sheets repeat the same handful of names across thousands of rows, and the
// fuzzy fallback is a Levenshtein scan we don't want to re-run per cell.
type Matcher struct {
	units []UnitOption
	users []UserOption

	unitByName    map[string][]int // matchKey(Name) → indexes into units
	userByName    map[string][]int
	userByWordSet map[string][]int // sorted-words key → indexes
	userByEmail   map[string]int

	posMemo map[string]MatchResult // matchKey(raw) → verdict (Raw field unset)
	empMemo map[string]MatchResult
}

func NewMatcher(units []UnitOption, users []UserOption) *Matcher {
	m := &Matcher{
		units:         units,
		users:         users,
		unitByName:    make(map[string][]int, len(units)),
		userByName:    make(map[string][]int, len(users)),
		userByWordSet: make(map[string][]int, len(users)),
		userByEmail:   make(map[string]int, len(users)),
		posMemo:       make(map[string]MatchResult),
		empMemo:       make(map[string]MatchResult),
	}
	for i, u := range units {
		key := matchKey(u.Name)
		m.unitByName[key] = append(m.unitByName[key], i)
	}
	for i, u := range users {
		key := matchKey(u.Name)
		m.userByName[key] = append(m.userByName[key], i)
		if ws := wordSetKey(key); ws != "" {
			m.userByWordSet[ws] = append(m.userByWordSet[ws], i)
		}
		if e := strings.ToLower(strings.TrimSpace(u.Email)); e != "" {
			m.userByEmail[e] = i
		}
	}
	return m
}

// wordSetKey folds word order: "артеменко ксенія" and "ксенія артеменко" share a key.
func wordSetKey(normed string) string {
	words := strings.Fields(normed)
	if len(words) < 2 {
		return ""
	}
	sort.Strings(words)
	return strings.Join(words, " ")
}

// Position matches a raw cell against 1C positions.
func (m *Matcher) Position(raw string) MatchResult {
	res := MatchResult{Raw: strings.TrimSpace(raw), Confidence: MatchNone}
	key := matchKey(raw)
	if key == "" {
		return res
	}
	if hit, ok := m.posMemo[key]; ok {
		hit.Raw = res.Raw
		return hit
	}
	out := m.position(res, key)
	memo := out
	memo.Raw = ""
	m.posMemo[key] = memo
	return out
}

func (m *Matcher) position(res MatchResult, key string) MatchResult {
	if hits := m.unitByName[key]; len(hits) > 0 {
		return m.unitResult(res, pickActiveUnit(m.units, hits), MatchExact)
	}

	// Short names are codes (CMO, CFO, HR): one edit turns one into
	// another, so they match exactly or not at all.
	if len([]rune(key)) < minFuzzyLen {
		res.Reason = "no_match"
		return res
	}

	best, runnerUp := -1, -1
	bestDist := 0
	for i, u := range m.units {
		d, ok := levenshteinWithin(key, matchKey(u.Name), fuzzyCap(key))
		if !ok {
			continue
		}
		switch {
		case best == -1 || d < bestDist:
			best, bestDist, runnerUp = i, d, -1
		case d == bestDist:
			runnerUp = i
		}
	}
	if best == -1 {
		res.Reason = "no_match"
		return res
	}
	if runnerUp != -1 {
		res.Confidence = MatchAmbiguous
		res.Reason = "ambiguous"
		return res
	}
	return m.unitResult(res, best, MatchFuzzy)
}

func (m *Matcher) unitResult(res MatchResult, i int, confidence string) MatchResult {
	u := m.units[i]
	res.ID = u.ID
	res.Label = u.Path
	if res.Label == "" {
		res.Label = u.Name
	}
	res.Confidence = confidence
	if !u.Active {
		res.Reason = "inactive_unit"
	}
	return res
}

// pickActiveUnit prefers an active hit when the same name exists both live
// and soft-deleted (1C re-creates positions instead of reviving them).
func pickActiveUnit(units []UnitOption, hits []int) int {
	for _, i := range hits {
		if units[i].Active {
			return i
		}
	}
	return hits[0]
}

// Employee matches a raw cell against users: email, exact name, word-set
// (order-insensitive) name, then fuzzy.
func (m *Matcher) Employee(raw string) MatchResult {
	res := MatchResult{Raw: strings.TrimSpace(raw), Confidence: MatchNone}
	key := matchKey(raw)
	if key == "" {
		return res
	}
	if hit, ok := m.empMemo[key]; ok {
		hit.Raw = res.Raw
		return hit
	}
	out := m.employee(res, key)
	memo := out
	memo.Raw = ""
	m.empMemo[key] = memo
	return out
}

func (m *Matcher) employee(res MatchResult, key string) MatchResult {
	// Emails compare as typed (lowercased), never letter-folded.
	if i, ok := m.userByEmail[strings.ToLower(strings.TrimSpace(res.Raw))]; ok {
		return m.userResult(res, i, MatchExact)
	}
	if hits := m.userByName[key]; len(hits) > 0 {
		if len(hits) > 1 {
			res.Confidence = MatchAmbiguous
			res.Reason = "ambiguous"
			return res
		}
		return m.userResult(res, hits[0], MatchExact)
	}
	if ws := wordSetKey(key); ws != "" {
		if hits := m.userByWordSet[ws]; len(hits) == 1 {
			return m.userResult(res, hits[0], MatchExact)
		} else if len(hits) > 1 {
			res.Confidence = MatchAmbiguous
			res.Reason = "ambiguous"
			return res
		}
	}

	// Subset pass: the sheet often writes "Прізвище Ім'я" while the user row
	// carries the full "Прізвище Ім'я По-батькові" (or vice versa). Two or
	// more shared words and one side containing the other counts as fuzzy.
	if hit, unique := m.wordSubsetMatch(key); unique {
		return m.userResult(res, hit, MatchFuzzy)
	} else if hit == -2 {
		res.Confidence = MatchAmbiguous
		res.Reason = "ambiguous"
		return res
	}

	best, runnerUp := -1, -1
	bestDist := 0
	for i, u := range m.users {
		d, ok := levenshteinWithin(key, matchKey(u.Name), fuzzyCap(key))
		if !ok {
			continue
		}
		switch {
		case best == -1 || d < bestDist:
			best, bestDist, runnerUp = i, d, -1
		case d == bestDist:
			runnerUp = i
		}
	}
	if best == -1 {
		res.Reason = "no_match"
		return res
	}
	if runnerUp != -1 {
		res.Confidence = MatchAmbiguous
		res.Reason = "ambiguous"
		return res
	}
	return m.userResult(res, best, MatchFuzzy)
}

func (m *Matcher) userResult(res MatchResult, i int, confidence string) MatchResult {
	u := m.users[i]
	res.ID = u.Email
	res.Label = u.Name
	res.Confidence = confidence
	return res
}

// wordSubsetMatch returns (index, true) when exactly one user's name words
// are a superset or subset of the raw words (≥2 words overlap). (-2, false)
// signals more than one candidate — ambiguous; (-1, false) none.
func (m *Matcher) wordSubsetMatch(key string) (int, bool) {
	raw := strings.Fields(key)
	if len(raw) < 2 {
		return -1, false
	}
	rawSet := make(map[string]bool, len(raw))
	for _, w := range raw {
		rawSet[w] = true
	}
	found := -1
	for i, u := range m.users {
		words := strings.Fields(matchKey(u.Name))
		if len(words) < 2 {
			continue
		}
		shared := 0
		for _, w := range words {
			if rawSet[w] {
				shared++
			}
		}
		// One side must be fully contained in the other.
		if shared < 2 || (shared != len(words) && shared != len(raw)) {
			continue
		}
		if found != -1 {
			return -2, false
		}
		found = i
	}
	return found, found != -1
}

// FuzzyWithin reports the Levenshtein distance between two normalized
// strings when it is within the standard cap (fuzzyCap of the query) —
// the same tolerance rule the import matcher uses, exposed for the MCP
// resolver so both answer "is this close enough" identically.
func FuzzyWithin(query, candidate string) (int, bool) {
	return levenshteinWithin(query, candidate, fuzzyCap(query))
}

// fuzzyCap is the maximum Levenshtein distance accepted for a given input:
// 2 for short strings, 10% of length for long ones.
func fuzzyCap(s string) int {
	if c := len([]rune(s)) / 10; c > 2 {
		return c
	}
	return 2
}

// levenshteinWithin computes the edit distance between a and b, giving up
// (ok=false) as soon as it provably exceeds cap. Plain DP over two rows —
// inputs are short names, candidates a few hundred, so no need for anything
// smarter.
func levenshteinWithin(a, b string, limit int) (int, bool) {
	ra, rb := []rune(a), []rune(b)
	if diff := len(ra) - len(rb); diff > limit || -diff > limit {
		return 0, false
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
			if cur[j] < rowMin {
				rowMin = cur[j]
			}
		}
		if rowMin > limit {
			return 0, false
		}
		prev, cur = cur, prev
	}
	if prev[len(rb)] > limit {
		return 0, false
	}
	return prev[len(rb)], true
}

// minFuzzyLen is the shortest position name the fuzzy pass may guess at.
const minFuzzyLen = 6

// matchKey is normName with Latin look-alike letters folded onto their
// Cyrillic twins, so "CMO" typed in Latin finds the 1C post "СМО" and a
// name typed with a Latin "i" finds its Ukrainian spelling. Matching only —
// stored identities keep using normName.
func matchKey(s string) string {
	n := normName(s)
	var b strings.Builder
	b.Grow(len(n))
	for _, r := range n {
		if c, ok := homoglyphs[r]; ok {
			r = c
		}
		b.WriteRune(r)
	}
	return b.String()
}

// homoglyphs maps lowercase Latin letters to the Cyrillic letters they are
// typed for (as they look in upper or lower case).
var homoglyphs = map[rune]rune{
	'a': 'а', 'b': 'в', 'c': 'с', 'e': 'е', 'h': 'н', 'i': 'і', 'k': 'к',
	'm': 'м', 'o': 'о', 'p': 'р', 't': 'т', 'x': 'х', 'y': 'у',
}
