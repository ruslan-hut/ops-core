package legacygraph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Candidate is one resolver hit — enough for the agent to pick a key and
// call the target method.
type Candidate struct {
	Key  string `json:"key"`
	Type string `json:"type"`
	Name string `json:"name"`
	// Info is the one distinguishing fact the spec asks for: task count
	// for processes/positions, presence for documents, the owning process
	// for tasks.
	Info string `json:"info,omitempty"`
}

type searchEntry struct {
	Kind string
	Key  string
	Name string
	Norm string
	Info string
}

// SearchIndex is the flat resolver space behind find, search_tasks and
// list_keys. Entries are name-sorted at build time so list_keys pages are
// stable.
type SearchIndex struct {
	entries []searchEntry
}

func buildSearch(idx *Index) *SearchIndex {
	s := &SearchIndex{}
	add := func(kind, key, name, info string) {
		norm := responsibility.NormName(name)
		if key == "" || norm == "" {
			return
		}
		s.entries = append(s.entries, searchEntry{Kind: kind, Key: key, Name: name, Norm: norm, Info: info})
	}

	for _, n := range idx.Processes {
		add(n.Kind, n.ID, n.Name, fmt.Sprintf("%d tasks", n.TaskTotal))
	}
	for _, p := range idx.Positions {
		add(TypePosition, p.Key, p.Name, fmt.Sprintf("%d tasks", p.TaskTotal))
	}
	for _, w := range idx.Workers {
		add(TypeWorker, w.Key, w.Name, fmt.Sprintf("%d tasks", w.TaskTotal))
	}
	for _, d := range idx.Documents {
		add(TypeDocument, d.Key, d.Title, d.Presence)
	}
	for _, t := range idx.Tasks {
		info := t.ProcessName
		if t.SubprocessName != "" {
			info += " / " + t.SubprocessName
		}
		add(TypeTask, t.ID, t.Name, info)
	}

	sort.SliceStable(s.entries, func(i, j int) bool {
		if s.entries[i].Norm != s.entries[j].Norm {
			return s.entries[i].Norm < s.entries[j].Norm
		}
		return s.entries[i].Key < s.entries[j].Key
	})
	return s
}

// Find resolves free text to candidates in tiers: exact normalized match,
// then substring containment, then fuzzy (import-matcher tolerance). The
// first non-empty tier wins — an exact hit never competes with fuzzy
// noise. kinds narrows the space; empty means all kinds.
func (s *SearchIndex) Find(query string, kinds ...string) []Candidate {
	norm := responsibility.NormName(query)
	if norm == "" {
		return nil
	}
	match := func(pred func(searchEntry) (int, bool)) []Candidate {
		type scored struct {
			c    Candidate
			rank int
		}
		var hits []scored
		for _, e := range s.entries {
			if !kindAllowed(e.Kind, kinds) {
				continue
			}
			if rank, ok := pred(e); ok {
				hits = append(hits, scored{Candidate{Key: e.Key, Type: e.Kind, Name: e.Name, Info: e.Info}, rank})
			}
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].rank < hits[j].rank })
		out := make([]Candidate, len(hits))
		for i, h := range hits {
			out[i] = h.c
		}
		return out
	}

	if hits := match(func(e searchEntry) (int, bool) {
		return 0, e.Norm == norm
	}); len(hits) > 0 {
		return hits
	}
	if hits := match(func(e searchEntry) (int, bool) {
		// Shorter containing names rank first — "виставка бренд" beats a
		// long task name that merely mentions the word.
		return len(e.Norm), strings.Contains(e.Norm, norm)
	}); len(hits) > 0 {
		return hits
	}
	return match(func(e searchEntry) (int, bool) {
		return responsibility.FuzzyWithin(norm, e.Norm)
	})
}

// ListKeys enumerates the value space of one node type, optionally
// narrowed by a substring/fuzzy query — the key-recovery path when Find's
// top candidates miss. Returns the page and the total before paging.
func (s *SearchIndex) ListKeys(kind, query string, offset, limit int) (page []Candidate, total int) {
	norm := responsibility.NormName(query)
	var all []Candidate
	for _, e := range s.entries {
		if e.Kind != kind {
			continue
		}
		if norm != "" && !strings.Contains(e.Norm, norm) {
			if _, ok := responsibility.FuzzyWithin(norm, e.Norm); !ok {
				continue
			}
		}
		all = append(all, Candidate{Key: e.Key, Type: e.Kind, Name: e.Name, Info: e.Info})
	}
	total = len(all)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return nil, total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return all[offset:end], total
}

func kindAllowed(kind string, kinds []string) bool {
	if len(kinds) == 0 {
		return true
	}
	for _, k := range kinds {
		if k == kind {
			return true
		}
	}
	return false
}
