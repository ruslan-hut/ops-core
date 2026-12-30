package wikigraph

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
)

type fakeVersions struct {
	sets [][]documents.VersionRef
	err  error
}

func (f fakeVersions) ReadableVersions(_ context.Context, ids []string) (map[string][]documents.VersionRef, error) {
	out := map[string][]documents.VersionRef{}
	for _, set := range f.sets {
		for _, v := range set {
			for _, id := range ids {
				if v.ID == id {
					for _, w := range set {
						out[w.ID] = set
					}
				}
			}
		}
	}
	return out, f.err
}

// versionMethods is an index over invented documents: three languages of one
// material and one document of its own.
func versionMethods(v VersionSource) *Methods {
	var docs []documents.Meta
	for _, d := range [][2]string{{"DCua", "Base Coat Card (UA)"}, {"DCen", "Base Coat Card (ENG)"}, {"DCpl", "Base Coat Card (PL)"}, {"DCother", "Base Coat Card for partners"}, {"DCsolo", "Storage Rules"}} {
		docs = append(docs, documents.Meta{ID: d[0], Title: d[1], Status: documents.StatusManual})
	}
	idx := Build(Input{BuiltAt: t0, BaseURL: "https://ops.test", Docs: docs})
	return NewMethods(NewStaticService(idx, nil).WithVersions(v))
}

func TestFindNamesVersions(t *testing.T) {
	stale := t0
	set := []documents.VersionRef{{ID: "DCua", Title: "Base Coat Card (UA)", Lang: "uk"}, {ID: "DCen", Title: "Base Coat Card (ENG)", Lang: "en", StaleSince: &stale}, {ID: "DCpl", Title: "Base Coat Card (PL)", Lang: "pl"}}
	m := versionMethods(fakeVersions{sets: [][]documents.VersionRef{set}})
	ctx := context.Background()

	// Two materials: a question stays a question, but the rows say what is one.
	e := m.Find(ctx, "Base Coat Card", TypeDocument)
	if len(e.List) != 4 || e.Meta["sameMaterial"] != "" {
		t.Fatalf("two materials: %+v", e)
	}
	of := map[any]any{}
	for _, r := range e.List {
		of[r["key"]] = r["versionOf"]
	}
	if of["DCua"] != "DCua" || of["DCen"] != "DCua" || of["DCpl"] != "DCua" || of["DCother"] != nil {
		t.Errorf("versionOf: %v", of)
	}

	// One material: nothing to ask, the main version is named.
	e = m.Find(ctx, "Base Coat Card (", TypeDocument)
	if len(e.List) != 3 || !strings.HasPrefix(e.Meta["sameMaterial"], "DCua: ") {
		t.Fatalf("one material: %+v", e)
	}
	// Even when only a translation matched.
	e = m.Find(ctx, "Base Coat Card (ENG)", TypeDocument)
	if len(e.List) != 1 || !strings.HasPrefix(e.Meta["sameMaterial"], "DCua: ") || e.List[0]["lang"] != "EN" || e.List[0]["translationStaleSince"] != t0.Format("02.01.2006") {
		t.Fatalf("a translation alone: %+v", e)
	}
	if v := e.List[0]["versions"].([]map[string]any); len(v) != 2 || v[0]["lang"] != "UA" || v[0]["url"] != "https://ops.test/wiki/doc/DCua" {
		t.Errorf("its other versions: %v", v)
	}
	if e = m.Find(ctx, "Storage", TypeDocument); e.Meta["sameMaterial"] != "" || e.List[0]["lang"] != nil {
		t.Errorf("a document without versions: %+v", e)
	}
}

func TestDocumentNamesVersions(t *testing.T) {
	stale := t0
	set := []documents.VersionRef{{ID: "DCua", Title: "Base Coat Card (UA)", Lang: "uk"}, {ID: "DCen", Title: "Base Coat Card (ENG)", Lang: "en", StaleSince: &stale}}
	ctx := context.Background()
	versions := func(e Envelope) (out []map[string]any) {
		for _, r := range e.List {
			if r["kind"] == "version" {
				out = append(out, r)
			}
		}
		return out
	}
	e := versionMethods(fakeVersions{sets: [][]documents.VersionRef{set}}).GetDocument(ctx, "DCen")
	if v := versions(e); len(v) != 1 || v[0]["key"] != "DCua" || v[0]["translationStaleSince"] != nil {
		t.Errorf("versions: %v", v)
	}
	if e.Meta["versionLang"] != "EN" || e.Meta["mainVersion"] != "DCua" || e.Meta["translationStaleSince"] != t0.Format("02.01.2006") {
		t.Errorf("meta: %v", e.Meta)
	}
	// Without the source, or when it fails, the document is answered as before.
	for _, m := range []*Methods{versionMethods(nil), versionMethods(fakeVersions{err: errors.New("down")})} {
		if e := m.GetDocument(ctx, "DCua"); e.Error != "" || len(versions(e)) != 0 || e.Meta["versionLang"] != "" {
			t.Errorf("no versions: %+v", e)
		}
	}
}
