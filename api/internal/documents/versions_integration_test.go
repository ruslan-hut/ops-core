package documents

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type versionRig struct {
	*wikiRig
	bus *fakeBus
}

func newVersionRig(t *testing.T) *versionRig {
	g := newWikiRig(t)
	bus := &fakeBus{}
	g.h.bus = bus
	g.r.Get("/documents", g.h.List)
	g.r.Put("/documents/{id}/versions", g.h.SetVersions)
	return &versionRig{wikiRig: g, bus: bus}
}

var versionTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func (g *versionRig) insert(id, author, access string) {
	g.t.Helper()
	d := Document{ID: id, Title: "Title " + id, Kind: KindDocument, Lang: "uk", Status: StatusManual,
		Access: access, CreatedBy: author, CreatedAt: versionTime, UpdatedAt: versionTime}
	if err := g.repo.Insert(context.Background(), d); err != nil {
		g.t.Fatal(err)
	}
}

// set puts the versions given as "id:lang" pairs.
func (g *versionRig) set(c *httpx.Claims, id string, pairs ...string) int {
	g.t.Helper()
	var items []string
	for _, p := range pairs {
		vid, lang, _ := strings.Cut(p, ":")
		items = append(items, fmt.Sprintf(`{"id":%q,"lang":%q}`, vid, lang))
	}
	return g.call(c, http.MethodPut, "/documents/"+id+"/versions", `{"versions":[`+strings.Join(items, ",")+`]}`, nil)
}

// seen is what the caller's list says of a document's versions; ok is false
// when the list does not hold the document.
func (g *versionRig) seen(c *httpx.Claims, id string) (string, bool) {
	g.t.Helper()
	var metas []Meta
	if code := g.call(c, http.MethodGet, "/documents", "", &metas); code != http.StatusOK {
		g.t.Fatalf("list: %d", code)
	}
	for _, m := range metas {
		if m.ID == id {
			sort.Strings(m.VersionIDs)
			return strings.Join(m.VersionIDs, ","), true
		}
	}
	return "", false
}

func (g *versionRig) wantSeen(c *httpx.Claims, id, want string) {
	g.t.Helper()
	if got, ok := g.seen(c, id); !ok || got != want {
		g.t.Errorf("%s sees versions of %s: %q (listed %v), want %q", c.Email, id, got, ok, want)
	}
}

func TestSetVersions(t *testing.T) {
	g := newVersionRig(t)
	ctx := context.Background()
	for _, id := range []string{"ua", "en", "pl", "cs", "x", "y"} {
		g.insert(id, "root@x", "")
	}
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en", "pl:pl"); code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	g.wantSeen(salesRep, "ua", "en,pl")
	g.wantSeen(salesRep, "pl", "en,ua")
	if n := len(g.bus.sent); n != 1 || g.bus.sent[0].typ != EventVersionsChanged {
		t.Errorf("events = %+v, want one bare hint", g.bus.sent)
	}
	d, err := g.repo.Get(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	if d.Lang != "en" || d.Title != "Title en" || !d.UpdatedAt.Equal(versionTime) || len(d.History) != 1 || d.History[0].Action != "versions_changed" {
		t.Errorf("a linked document keeps its title and date and gains one history row: %+v", d)
	}

	// The same set again writes nothing.
	if code := g.set(rootAdmin, "en", "ua:uk", "en:en", "pl:pl"); code != http.StatusOK || len(g.bus.sent) != 1 {
		t.Errorf("repeat: %d, events %d", code, len(g.bus.sent))
	}
	// One comes in, one goes out.
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en", "cs:cs"); code != http.StatusOK {
		t.Fatalf("change: %d", code)
	}
	g.wantSeen(salesRep, "ua", "cs,en")
	g.wantSeen(salesRep, "pl", "")

	for _, tt := range []struct {
		name  string
		pairs []string
		want  int
	}{
		{"two documents of one language", []string{"ua:uk", "x:uk"}, 422},
		{"one document twice", []string{"ua:uk", "ua:en"}, 422},
		{"unknown language", []string{"ua:uk", "x:xx"}, 422},
		{"unknown document", []string{"ua:uk", "gone:en"}, 422},
		{"without itself", []string{"x:uk", "y:en"}, 422},
	} {
		if code := g.set(rootAdmin, "ua", tt.pairs...); code != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, code, tt.want)
		}
	}
	if code := g.set(rootAdmin, "x", "x:uk", "en:en"); code != http.StatusConflict {
		t.Errorf("a version of another material: %d, want 409", code)
	}
	// Its language changes with the set, not alone; a plain edit passes.
	if code := g.call(rootAdmin, http.MethodPatch, "/documents/en", `{"lang":"de"}`, nil); code != http.StatusConflict {
		t.Errorf("language of a version alone: %d, want 409", code)
	}
	if code := g.call(rootAdmin, http.MethodPatch, "/documents/en", `{"lang":"en","title":"New"}`, nil); code != http.StatusOK {
		t.Errorf("edit with the same language: %d", code)
	}

	if code := g.set(rootAdmin, "ua"); code != http.StatusOK {
		t.Fatalf("dissolve: %d", code)
	}
	for _, id := range []string{"ua", "en", "cs"} {
		g.wantSeen(rootAdmin, id, "")
	}
	// Freed documents can be linked again.
	if code := g.set(rootAdmin, "x", "x:uk", "en:en"); code != http.StatusOK {
		t.Errorf("link after dissolving: %d", code)
	}
}

// Linking takes the right to edit every version, those leaving included.
func TestSetVersionsRights(t *testing.T) {
	g := newVersionRig(t)
	g.insert("mine", "mk@x", "")
	g.insert("mine2", "mk@x", "")
	g.insert("foreign", "s@x", "")
	g.insert("hidden", "s@x", AccessPeople)

	if code := g.set(salesRep, "mine", "mine:uk", "foreign:en"); code != http.StatusForbidden {
		t.Errorf("from a document of another: %d, want 403", code)
	}
	if code := g.set(mktMember, "mine", "mine:uk", "foreign:en"); code != http.StatusForbidden {
		t.Errorf("to a document of another: %d, want 403", code)
	}
	if code := g.set(mktMember, "mine", "mine:uk", "hidden:en"); code != http.StatusUnprocessableEntity {
		t.Errorf("to a document they do not read: %d, want 422 as for a missing one", code)
	}
	if code := g.set(mktMember, "mine", "mine:uk", "mine2:en"); code != http.StatusOK {
		t.Errorf("the author of both: %d", code)
	}
	if code := g.set(rootAdmin, "mine", "mine:uk", "mine2:en", "foreign:pl"); code != http.StatusOK {
		t.Fatalf("admin: %d", code)
	}
	if code := g.set(mktMember, "mine", "mine:uk", "mine2:en"); code != http.StatusForbidden {
		t.Errorf("taking out a version of another: %d, want 403", code)
	}
}

// A version closed to a reader is not mentioned to them anywhere: its card,
// open to all, stays a document of its own.
func TestVersionsHideWhatIsClosed(t *testing.T) {
	g := newVersionRig(t)
	for _, id := range []string{"ua", "en"} {
		g.insert(id, "root@x", "")
	}
	g.insert("chiefs", "root@x", AccessChiefs)
	if code := g.set(rootAdmin, "ua", "ua:uk", "en:en", "chiefs:pl"); code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	g.wantSeen(mktChief, "ua", "chiefs,en")
	g.wantSeen(salesRep, "ua", "en")
	g.wantSeen(salesRep, "chiefs", "")

	// Opening it is news of its versions too; closing it to a project's
	// people takes even its card away.
	g.bus.sent = nil
	if code := g.call(rootAdmin, http.MethodPatch, "/documents/chiefs", `{"access":"company"}`, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if !slices.ContainsFunc(g.bus.sent, func(e sentEvent) bool { return e.typ == EventVersionsChanged }) {
		t.Error("a version opened to all sends the hint")
	}
	g.wantSeen(salesRep, "chiefs", "en,ua")
	if code := g.call(rootAdmin, http.MethodPatch, "/documents/chiefs", `{"access":"project","projectIds":["p-mkt"]}`, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if _, listed := g.seen(salesRep, "chiefs"); listed {
		t.Error("a project's material is not on a stranger's list")
	}
	g.wantSeen(salesRep, "en", "ua")

	// Alone with closed versions, a document looks like any other.
	if code := g.set(rootAdmin, "ua", "ua:uk", "chiefs:pl"); code != http.StatusOK {
		t.Fatal(code)
	}
	g.wantSeen(salesRep, "ua", "")
	var raw map[string]any
	if g.call(salesRep, http.MethodGet, "/documents/ua", "", &raw); raw["versionIds"] != nil || raw["langGroup"] != nil {
		t.Errorf("the document mentions versions: %v", raw)
	}
}
