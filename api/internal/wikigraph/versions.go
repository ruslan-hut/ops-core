package wikigraph

import (
	"context"
	"log/slog"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
)

// VersionSource answers which language versions of a document the caller in
// ctx reads (documents.Handler). The graph itself knows nothing of versions:
// they are read live, per question, and never enter the index or graph.json.
type VersionSource interface {
	ReadableVersions(ctx context.Context, ids []string) (map[string][]documents.VersionRef, error)
}

// WithVersions attaches the language versions to graph_find and
// graph_document (G148). Call it while wiring, before requests are served.
func (s *Service) WithVersions(v VersionSource) *Service {
	s.versions = v
	return s
}

// versionMarks are the languages as the portal's buttons name them (G146).
var versionMarks = map[string]string{"uk": "UA", "en": "EN", "pl": "PL", "cs": "CZ", "de": "DE", "ru": "RU"}

func versionMark(lang string) string {
	if m := versionMarks[lang]; m != "" {
		return m
	}
	return strings.ToUpper(lang)
}

const versionDate = "02.01.2006"

func (m *Methods) versionsOf(ctx context.Context, ids ...string) map[string][]documents.VersionRef {
	if m.svc.versions == nil || len(ids) == 0 {
		return nil
	}
	out, err := m.svc.versions.ReadableVersions(ctx, ids)
	if err != nil {
		// The answer stands without them; which versions exist is an extra.
		slog.Warn("wikigraph.versions", "err", err)
		return nil
	}
	return out
}

// otherVersions lists the versions of id besides itself.
func otherVersions(idx *Index, set []documents.VersionRef, id string) []map[string]any {
	var rows []map[string]any
	for _, v := range set {
		if v.ID == id {
			continue
		}
		row := map[string]any{"lang": versionMark(v.Lang), "key": v.ID, "name": v.Title}
		if d := idx.Docs[v.ID]; d != nil && d.Link != "" {
			row["url"] = d.Link
		} else if idx.BaseURL != "" {
			row["url"] = idx.BaseURL + "/wiki/doc/" + v.ID
		}
		if v.StaleSince != nil {
			row["translationStaleSince"] = v.StaleSince.Format(versionDate)
		}
		rows = append(rows, row)
	}
	return rows
}

// nameVersions puts the language versions on found documents: each says its
// language and its material's main version (versionOf), so candidates are
// counted by material. When all of them are one material, the first row lists
// the rest of its versions and meta.sameMaterial names the main one: there is
// nothing to ask about (G182). It reports whether that is so.
func (m *Methods) nameVersions(ctx context.Context, idx *Index, e *Envelope, cands []Candidate, rows []map[string]any) bool {
	var ids []string
	for _, c := range cands {
		if c.Type == TypeDocument {
			ids = append(ids, c.Key)
		}
	}
	sets := m.versionsOf(ctx, ids...)
	if len(sets) == 0 {
		return false
	}
	same, main := true, ""
	for i, c := range cands {
		set := sets[c.Key]
		if c.Type != TypeDocument || len(set) == 0 {
			same = false
			continue
		}
		if main == "" {
			main = set[0].ID
		}
		same = same && set[0].ID == main
		for _, v := range set {
			if v.ID != c.Key {
				continue
			}
			rows[i]["lang"] = versionMark(v.Lang)
			rows[i]["versionOf"] = set[0].ID
			if v.StaleSince != nil {
				rows[i]["translationStaleSince"] = v.StaleSince.Format(versionDate)
			}
		}
	}
	if !same {
		return false
	}
	rows[0]["versions"] = otherVersions(idx, sets[cands[0].Key], cands[0].Key)
	e.Meta["sameMaterial"] = main + ": every candidate is a language version of one material — do not ask which; answer with this one, or with the language the question names"
	return true
}
