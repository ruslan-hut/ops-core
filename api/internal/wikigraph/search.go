package wikigraph

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Candidate is one find / list_keys hit.
type Candidate struct {
	Key     string   `json:"key"`
	GraphID string   `json:"graphId,omitempty"`
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Info    string   `json:"info"`
}

type searchEntry struct {
	Kind    string
	Key     string
	GraphID string
	Name    string
	Aliases []string
	Norms   []string // normalised name + aliases
	Info    string
}

// SearchIndex is the name-resolution slice (Contract §4.11): one entry per
// node with every spelling the sources use. No translation — the
// Ukrainian and Russian spellings coexist as aliases.
type SearchIndex struct {
	entries []searchEntry
	byKind  map[string][]int
	tasks   []taskText // FindTasks
}

// searchNorm is NormName plus emoji stripping, so «🖤 Dark Event — …»
// matches "dark event".
func searchNorm(s string) string {
	s = responsibility.NormName(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) || r == '‍' || r == '️' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func buildSearch(x *Index) *SearchIndex {
	s := &SearchIndex{byKind: map[string][]int{}}
	add := func(kind, key, gid, name string, aliases []string, info string) {
		e := searchEntry{Kind: kind, Key: key, GraphID: gid, Name: name, Aliases: aliases, Info: info}
		seen := map[string]bool{}
		for _, n := range append([]string{name}, aliases...) {
			nn := searchNorm(n)
			if nn != "" && !seen[nn] {
				seen[nn] = true
				e.Norms = append(e.Norms, nn)
			}
		}
		s.byKind[kind] = append(s.byKind[kind], len(s.entries))
		s.entries = append(s.entries, e)
	}
	for _, p := range x.Procs {
		owner := "owner not set"
		if p.OwnerSet {
			owner = "owner " + p.OwnerName
		}
		add(TypeProcess, p.ID, p.GraphID, p.Name, nil, fmt.Sprintf("%d tasks; %s", p.Tasks, owner))
	}
	for _, sub := range x.Subs {
		procs := make([]string, 0, len(sub.ProcIDs))
		for _, pid := range sub.ProcIDs {
			if p := x.Procs[pid]; p != nil {
				procs = append(procs, p.Name)
			}
		}
		add(TypeSubprocess, sub.ID, sub.GraphID, sub.Name, nil, fmt.Sprintf("%d tasks; in %s", sub.Tasks, strings.Join(procs, " · ")))
	}
	for _, pos := range x.Positions {
		info := fmt.Sprintf("%d tasks", pos.Tasks)
		if !pos.Linked {
			info += "; not linked to 1C"
		}
		add(TypePosition, pos.Key, pos.GraphID, pos.Name, nil, info)
	}
	for _, emp := range x.Employees {
		add(TypeEmployee, emp.Key, emp.GraphID, emp.Name, nil, fmt.Sprintf("%d tasks", len(emp.TaskKeys)))
	}
	for _, d := range x.Docs {
		aliases := append([]string{}, d.Aliases...)
		if d.CatTitle != "" && searchNorm(d.CatTitle) != searchNorm(d.Title) {
			aliases = append(aliases, d.CatTitle)
		}
		add(TypeDocument, d.ID, d.GraphID, d.Title, aliases, fmt.Sprintf("%s; %s; %d tasks", d.Type, d.Presence, d.TasksEff))
	}
	for _, dir := range x.Dirs {
		add(TypeDirection, dir.ID, dir.GraphID, dir.Name, nil, fmt.Sprintf("%d materials", len(dir.Docs)))
	}
	for _, c := range x.Concepts {
		add(TypeConcept, c.ID, c.GraphID, c.Name, c.Aliases, fmt.Sprintf("%s; defined by %d, assumed by %d", c.Kind, len(c.DefinedBy), len(c.AssumedBy)))
	}
	for _, t := range x.Tasks {
		proc := ""
		if len(t.Procs) > 0 {
			proc = t.Procs[0].Name
		}
		add(TypeTask, t.Key, t.GraphID, t.Name, nil, fmt.Sprintf("%s; %s", t.PositionName, proc))
	}
	sort.SliceStable(s.entries, func(i, j int) bool {
		if s.entries[i].Name != s.entries[j].Name {
			return s.entries[i].Name < s.entries[j].Name
		}
		return s.entries[i].Key < s.entries[j].Key
	})
	s.byKind = map[string][]int{}
	for i, e := range s.entries {
		s.byKind[e.Kind] = append(s.byKind[e.Kind], i)
	}
	s.buildTaskTexts()
	return s
}

func (e searchEntry) candidate() Candidate {
	return Candidate{Key: e.Key, GraphID: e.GraphID, Type: e.Kind, Name: e.Name, Aliases: e.Aliases, Info: e.Info}
}

// Find resolves free text in tiers — exact normalised match, substring
// anywhere in the name or an alias (shorter names first), then fuzzy — and
// returns the first tier that hits. kinds narrows the search.
func (s *SearchIndex) Find(query string, kinds ...string) []Candidate {
	q := searchNorm(query)
	if q == "" {
		return nil
	}
	idxs := s.indexes(kinds)
	var exact, sub, fuzzy []int
	for _, i := range idxs {
		e := s.entries[i]
		hit := 0
		for _, n := range e.Norms {
			switch {
			case n == q:
				hit = 3
			case strings.Contains(n, q):
				if hit < 2 {
					hit = 2
				}
			case hit == 0:
				if _, ok := responsibility.FuzzyWithin(q, n); ok {
					hit = 1
				}
			}
			if hit == 3 {
				break
			}
		}
		switch hit {
		case 3:
			exact = append(exact, i)
		case 2:
			sub = append(sub, i)
		case 1:
			fuzzy = append(fuzzy, i)
		}
	}
	pick := exact
	if len(pick) == 0 {
		pick = sub
		sort.SliceStable(pick, func(a, b int) bool {
			la, lb := len([]rune(s.entries[pick[a]].Name)), len([]rune(s.entries[pick[b]].Name))
			if la != lb {
				return la < lb
			}
			return s.entries[pick[a]].Name < s.entries[pick[b]].Name
		})
	}
	if len(pick) == 0 {
		pick = fuzzy
	}
	out := make([]Candidate, 0, len(pick))
	for _, i := range pick {
		out = append(out, s.entries[i].candidate())
	}
	return out
}

func (s *SearchIndex) indexes(kinds []string) []int {
	if len(kinds) == 0 {
		all := make([]int, len(s.entries))
		for i := range s.entries {
			all[i] = i
		}
		return all
	}
	var out []int
	for _, k := range kinds {
		out = append(out, s.byKind[k]...)
	}
	sort.Ints(out)
	return out
}

// ListKeys enumerates one kind, optionally narrowed by substring/fuzzy, in
// stable pages of limit rows.
func (s *SearchIndex) ListKeys(kind, query string, offset, limit int) ([]Candidate, int) {
	q := searchNorm(query)
	var hits []int
	for _, i := range s.byKind[kind] {
		if q == "" {
			hits = append(hits, i)
			continue
		}
		for _, n := range s.entries[i].Norms {
			if strings.Contains(n, q) {
				hits = append(hits, i)
				break
			}
			if _, ok := responsibility.FuzzyWithin(q, n); ok {
				hits = append(hits, i)
				break
			}
		}
	}
	total := len(hits)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []Candidate{}, total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	out := make([]Candidate, 0, end-offset)
	for _, i := range hits[offset:end] {
		out = append(out, s.entries[i].candidate())
	}
	return out, total
}
