package documents

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func newStaleRig(t *testing.T) *versionRig {
	g := newVersionRig(t)
	g.r.Post("/documents/{id}/translation-confirmed", g.h.ConfirmTranslation)
	return g
}

func (g *versionRig) patch(c *httpx.Claims, id, body string) {
	g.t.Helper()
	if code := g.call(c, http.MethodPatch, "/documents/"+id, body, nil); code != http.StatusOK {
		g.t.Fatalf("patch %s: %d", id, code)
	}
}

func (g *versionRig) confirm(c *httpx.Claims, id string) int {
	g.t.Helper()
	return g.call(c, http.MethodPost, "/documents/"+id+"/translation-confirmed", "", nil)
}

// mark is what the caller's list says of a translation; nil when unmarked.
func (g *versionRig) mark(c *httpx.Claims, id string) *time.Time {
	g.t.Helper()
	var metas []Meta
	if code := g.call(c, http.MethodGet, "/documents", "", &metas); code != http.StatusOK {
		g.t.Fatalf("list: %d", code)
	}
	for _, m := range metas {
		if m.ID == id {
			return m.TranslationStaleSince
		}
	}
	return nil
}

func (g *versionRig) wantMarked(c *httpx.Claims, want ...string) {
	g.t.Helper()
	for _, id := range []string{"ua", "en", "pl", "x"} {
		if got := g.mark(c, id) != nil; got != slices.Contains(want, id) {
			g.t.Errorf("%s sees %s marked: %v", c.Email, id, got)
		}
	}
}

func TestStaleTranslations(t *testing.T) {
	g := newStaleRig(t)
	for _, id := range []string{"ua", "en", "pl", "x"} {
		g.insert(id, "root@x", "")
		g.patch(rootAdmin, id, `{"markdown":"First text"}`)
	}
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en", "pl:pl"); code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	g.wantMarked(salesRep) // what was written before linking does not count

	// Only the text counts.
	g.patch(rootAdmin, "ua", `{"title":"Renamed","summary":"New","markdown":"First   text"}`)
	g.wantMarked(salesRep)

	g.bus.sent = nil
	g.patch(rootAdmin, "ua", `{"markdown":"Second text"}`)
	g.wantMarked(salesRep, "en", "pl")
	if !slices.ContainsFunc(g.bus.sent, func(e sentEvent) bool { return e.typ == EventVersionsChanged }) {
		t.Error("new marks send the hint")
	}

	// A later change keeps the first day.
	first := g.mark(salesRep, "en")
	time.Sleep(5 * time.Millisecond)
	g.patch(rootAdmin, "ua", `{"markdown":"Third text"}`)
	if again := g.mark(salesRep, "en"); first == nil || again == nil || !again.Equal(*first) {
		t.Errorf("the day moved: %v → %v", first, again)
	}

	// A new title is no new translation; a new text is.
	g.patch(rootAdmin, "en", `{"title":"Renamed"}`)
	g.wantMarked(salesRep, "en", "pl")
	g.patch(rootAdmin, "en", `{"markdown":"Third text, translated"}`)
	g.wantMarked(salesRep, "pl")

	// The editor's word: only theirs, and only where there is a mark.
	if code := g.confirm(salesRep, "pl"); code != http.StatusForbidden {
		t.Errorf("a reader confirms: %d, want 403", code)
	}
	if code := g.confirm(rootAdmin, "pl"); code != http.StatusNoContent {
		t.Errorf("confirm: %d", code)
	}
	g.wantMarked(salesRep)
	if code := g.confirm(rootAdmin, "pl"); code != http.StatusConflict {
		t.Errorf("nothing to confirm: %d, want 409", code)
	}
	d, err := g.repo.Get(context.Background(), "pl")
	if err != nil {
		t.Fatal(err)
	}
	if last := d.History[len(d.History)-1]; last.Action != "translation_confirmed" || last.By != "root@x" {
		t.Errorf("history: %+v", last)
	}

	// A translation's change marks nobody; leaving the material drops the mark.
	g.patch(rootAdmin, "en", `{"markdown":"Another"}`)
	g.wantMarked(salesRep)
	g.patch(rootAdmin, "ua", `{"markdown":"Fourth text"}`)
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en"); code != http.StatusOK {
		t.Fatal(code)
	}
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en", "pl:pl"); code != http.StatusOK {
		t.Fatal(code)
	}
	g.wantMarked(salesRep, "en")
}

// Whoever does not read the Ukrainian version is told nothing of it: neither by
// a mark nor by the answer to confirming.
func TestStaleHidesClosedOriginal(t *testing.T) {
	g := newStaleRig(t)
	g.insert("ua", "root@x", AccessPeople)
	g.insert("en", "mk@x", "")
	g.insert("pl", "root@x", "")
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en", "pl:pl"); code != http.StatusOK {
		t.Fatal(code)
	}
	g.patch(rootAdmin, "ua", `{"markdown":"New text"}`)
	g.wantMarked(rootAdmin, "en", "pl")
	g.wantMarked(mktMember)
	if code := g.confirm(mktMember, "en"); code != http.StatusConflict {
		t.Errorf("the author without the original: %d, want 409 as for no mark", code)
	}

	ctx := func(c *httpx.Claims) context.Context { return httpx.WithClaims(context.Background(), c) }
	refs, err := g.h.ReadableVersions(ctx(mktMember), []string{"en", "ua", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	if set := refs["en"]; len(refs) != 2 || len(set) != 2 || set[0].ID != "en" || set[1].ID != "pl" || set[0].StaleSince != nil {
		t.Errorf("a reader without the original: %+v", refs)
	}
	refs, err = g.h.ReadableVersions(ctx(rootAdmin), []string{"en"})
	if err != nil {
		t.Fatal(err)
	}
	if set := refs["en"]; len(set) != 3 || set[0].ID != "ua" || set[0].StaleSince != nil || set[1].StaleSince == nil {
		t.Errorf("a reader of all: %+v", refs)
	}
}

// Importing the source again counts when it brings another text.
func TestStaleOnReimport(t *testing.T) {
	g := newStaleRig(t)
	g.r.Post("/documents/import", g.h.Import)
	push := func(text string) string {
		t.Helper()
		var res struct {
			Document Document `json:"document"`
		}
		code := g.call(rootAdmin, http.MethodPost, "/documents/import",
			`{"sourceUrl":"https://docs.example.com/safety","format":"markdown","title":"Safety","content":"`+text+`"}`, &res)
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("import: %d", code)
		}
		return res.Document.ID
	}
	id := push("First text")
	g.insert("en", "root@x", "")
	if code := g.set(rootAdmin, id, id+":uk", "en:en"); code != http.StatusOK {
		t.Fatal(code)
	}
	push("First text")
	g.wantMarked(salesRep)
	push("Second text")
	g.wantMarked(salesRep, "en")
}
