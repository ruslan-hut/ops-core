package wikigraph

import (
	"sort"
	"strings"
	"unicode"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// How a task was found by its text. A row says it, so that the reader is
// told when the match is a guess.
const (
	MatchName     = "name"     // the query stands in the name as typed
	MatchSpelling = "spelling" // the same phrase, spelled differently: a typo or the other alphabet
	MatchWords    = "words"    // every word of the query, in any order and form
	MatchPartial  = "partial"  // every word but one
)

// TaskHit is one task found by its text.
type TaskHit struct {
	Key     string
	Match   string
	Missing string // the query's word the name does not have; MatchPartial only
}

const (
	typoMinLen    = 6 // shorter words are matched as they are
	partialMinLen = 3 // words a query needs before one of them may be missing
)

// taskText is a task name prepared for matching: folded spelling, by word.
type taskText struct {
	entry int
	words []string
}

// FindTasks finds matrix tasks by the words of their names (G178, G179).
// The phrase as typed comes first, then the same phrase in another spelling.
// Other word forms and another order count only when no name has the phrase:
// added to it, they would bury the exact matches under everything that shares
// a common word. When no name has every word, one of three or more may be
// missing. A query that is a whole task name finds that name alone.
func (s *SearchIndex) FindTasks(query string) []TaskHit {
	q := searchNorm(query)
	if q == "" {
		return nil
	}
	var exact, phrase []int
	seen := map[int]bool{}
	for _, i := range s.byKind[TypeTask] {
		for _, n := range s.entries[i].Norms {
			if n == q {
				exact = append(exact, i)
				break
			}
			if strings.Contains(n, q) {
				phrase = append(phrase, i)
				seen[i] = true
				break
			}
		}
	}
	if len(exact) > 0 {
		return s.taskHits(nil, exact, MatchName)
	}
	s.shorterFirst(phrase)
	hits := s.taskHits(nil, phrase, MatchName)

	words := foldWords(q)
	var spelling []int
	for _, t := range s.tasks {
		if !seen[t.entry] && t.hasPhrase(words) {
			spelling = append(spelling, t.entry)
			seen[t.entry] = true
		}
	}
	s.shorterFirst(spelling)
	hits = s.taskHits(hits, spelling, MatchSpelling)
	if len(hits) > 0 {
		return hits
	}

	var whole []int
	for _, i := range s.byKind[TypeTask] {
		if seen[i] {
			continue
		}
		for _, n := range s.entries[i].Norms {
			if _, ok := responsibility.FuzzyWithin(q, n); ok {
				whole = append(whole, i)
				seen[i] = true
				break
			}
		}
	}
	hits = s.taskHits(hits, whole, MatchSpelling)

	// The words as typed name the missing one in the answer.
	typed := meaningful(splitWords(q))
	if len(typed) == 0 {
		return hits
	}
	var all, partial []int
	missing := map[int]string{}
	for _, t := range s.tasks {
		if seen[t.entry] {
			continue
		}
		switch lacks := t.lacks(typed); {
		case len(lacks) == 0:
			all = append(all, t.entry)
		case len(lacks) == 1:
			partial = append(partial, t.entry)
			missing[t.entry] = lacks[0]
		}
	}
	s.shorterFirst(all)
	hits = s.taskHits(hits, all, MatchWords)
	if len(hits) > 0 || len(typed) < partialMinLen {
		return hits
	}
	s.shorterFirst(partial)
	hits = s.taskHits(hits, partial, MatchPartial)
	for i, e := range partial {
		hits[i].Missing = missing[e]
	}
	return hits
}

func (s *SearchIndex) taskHits(hits []TaskHit, entries []int, match string) []TaskHit {
	for _, i := range entries {
		hits = append(hits, TaskHit{Key: s.entries[i].Key, Match: match})
	}
	return hits
}

func (s *SearchIndex) shorterFirst(entries []int) {
	sort.SliceStable(entries, func(a, b int) bool {
		na, nb := s.entries[entries[a]].Name, s.entries[entries[b]].Name
		if la, lb := len([]rune(na)), len([]rune(nb)); la != lb {
			return la < lb
		}
		return na < nb
	})
}

func (s *SearchIndex) buildTaskTexts() {
	for _, i := range s.byKind[TypeTask] {
		s.tasks = append(s.tasks, taskText{entry: i, words: foldWords(searchNorm(s.entries[i].Name))})
	}
}

// hasPhrase reports whether the folded words stand in the name side by side,
// each with at most one typo. The last one may have an ending in the
// name, as it may when the phrase is matched as typed.
func (t taskText) hasPhrase(words []string) bool {
	if len(words) == 0 {
		return false
	}
	last := len(words) - 1
	for from := 0; from+len(words) <= len(t.words); from++ {
		ok := true
		for i, w := range words {
			n := t.words[from+i]
			if !sameSpelling(w, n) && (i < last || !longerForm(w, n)) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// longerForm reports whether the name's word is the query's one with an
// ending added. Short words are left out: they begin unrelated ones.
func longerForm(q, w string) bool {
	lq, lw := len([]rune(q)), len([]rune(w))
	return lq >= 8 && lw-lq <= 3 && strings.HasPrefix(w, q)
}

// lacks lists the typed words the name has in no form.
func (t taskText) lacks(typed []string) []string {
	var out []string
	for _, raw := range typed {
		w, found := foldWord(raw), false
		for _, n := range t.words {
			if sameWord(w, n) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, raw)
		}
	}
	return out
}

// sameSpelling: equal once folded, or one typo apart. A different first
// letter makes another word, and a difference in the last two letters is an
// ending, not a typo.
func sameSpelling(a, b string) bool {
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) > len(rb) {
		ra, rb = rb, ra
	}
	if len(ra) < typoMinLen || len(rb)-len(ra) > 1 || hasDigit(a) || hasDigit(b) {
		return false
	}
	p := commonPrefix(ra, rb)
	return p > 0 && p < len(ra)-2 && oneTypo(ra, rb)
}

// oneTypo: a letter changed, missed, added, or two neighbours swapped.
// a is no longer than b.
func oneTypo(a, b []rune) bool {
	p := commonPrefix(a, b)
	switch {
	case len(b)-len(a) > 1:
		return false
	case len(b) > len(a):
		return string(a[p:]) == string(b[p+1:])
	case p == len(a):
		return true
	case string(a[p+1:]) == string(b[p+1:]):
		return true
	}
	return p+1 < len(a) && a[p] == b[p+1] && a[p+1] == b[p] && string(a[p+2:]) == string(b[p+2:])
}

// sameWord adds the word's other forms: the query's word begins the name's
// one, or they share a stem — a long one with at most one typo — and differ in
// a short ending.
func sameWord(q, w string) bool {
	if sameSpelling(q, w) {
		return true
	}
	rq, rw := []rune(q), []rune(w)
	if len(rq) < 4 || hasDigit(q) {
		return false
	}
	short, long := min(len(rq), len(rw)), max(len(rq), len(rw))
	stem := commonPrefix(rq, rw)
	if stem == len(rq) || (short >= 5 && stem >= max(4, short-2) && long-stem <= 3) {
		return true
	}
	cut := short - 2
	return cut >= typoMinLen && long-short <= 3 && stem > 0 && oneTypo(rq[:cut], rw[:cut])
}

func commonPrefix(a, b []rune) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func hasDigit(s string) bool { return strings.ContainsFunc(s, unicode.IsDigit) }

func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}

// smallWords carry no meaning of their own in a query.
var smallWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("а або але без в від до для з за зі і из или й к ко на о об от по под при про с со та у чи the a an of for in on to and or") {
		m[w] = true
	}
	return m
}()

func meaningful(words []string) []string {
	var out []string
	for _, w := range words {
		if !smallWords[w] {
			out = append(out, w)
		}
	}
	return out
}

func foldWords(s string) []string {
	var out []string
	for _, w := range splitWords(s) {
		if f := foldWord(w); f != "" {
			out = append(out, f)
		}
	}
	return out
}

var (
	latinPairs = strings.NewReplacer("shch", "щ", "sch", "щ", "ch", "ч", "sh", "ш", "kh", "х", "zh", "ж", "ts", "ц", "ph", "ф", "ya", "я", "yu", "ю")
	latinOne   = map[rune]string{
		'a': "а", 'b': "б", 'c': "к", 'd': "д", 'e': "е", 'f': "ф", 'g': "г", 'h': "х", 'i': "и", 'j': "ж",
		'k': "к", 'l': "л", 'm': "м", 'n': "н", 'o': "о", 'p': "п", 'q': "к", 'r': "р", 's': "с", 't': "т",
		'u': "у", 'v': "в", 'w': "в", 'x': "кс", 'y': "и", 'z': "з",
	}
	// Latin letters typed for the Cyrillic ones they look like: «1C», «cайт».
	lookalike = map[rune]string{
		'a': "а", 'b': "в", 'c': "с", 'e': "е", 'h': "н", 'i': "и", 'k': "к", 'm': "м", 'o': "о", 'p': "р", 't': "т", 'x': "х", 'y': "у",
	}
	cyrillicOne = map[rune]string{
		'і': "и", 'ї': "и", 'ы': "и", 'є': "е", 'э': "е", 'ё': "е", 'ґ': "г", 'ь': "", 'ъ': "", '\'': "",
	}
)

// foldWord brings the spellings of one word together: Latin letters to
// Cyrillic, the letters Ukrainian and Russian write differently to one, a
// doubled consonant to a single one (a doubled vowel is an ending). It compares spellings and translates
// nothing: the two languages' own words for a thing stay different words.
func foldWord(w string) string {
	latin, other := false, false
	for _, r := range w {
		switch {
		case r >= 'a' && r <= 'z':
			latin = true
		case r != '\'':
			other = true
		}
	}
	letters := cyrillicOne
	switch {
	case latin && other:
		letters = lookalike
	case latin:
		w, letters = latinPairs.Replace(w), latinOne
	}
	runes := []rune(w)
	var b strings.Builder
	var last rune
	for i, r := range runes {
		if r == 'ь' && i == len(runes)-1 {
			b.WriteRune(r) // «контроль» and «контроля» are two endings
			break
		}
		to, ok := letters[r]
		if !ok {
			if to, ok = cyrillicOne[r]; !ok {
				to = string(r)
			}
		}
		for _, c := range to {
			if c == last && len(runes) > 3 && unicode.IsLetter(c) && !strings.ContainsRune("аеиоуюя", c) {
				continue
			}
			b.WriteRune(c)
			last = c
		}
	}
	return b.String()
}
