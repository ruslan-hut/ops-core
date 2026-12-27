package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

// A closed document never comes back from a search to someone it is closed
// to, and no response carries a word of it: the hits agree with the read rule
// for every caller, on the access as stored now rather than as indexed.
func TestSearchKeepsClosedDocumentsClosed(t *testing.T) {
	repo := testDocRepo(t)
	ctx := context.Background()
	ps := fakeProjects{
		"open-mkt": {ID: "open-mkt", CreatedBy: "mk@x", Participants: []projects.Person{{Email: "pm@x"}}, OwnerUnitID: "MKT"},
		"closed":   {ID: "closed", CreatedBy: "pm@x", OwnerUnitID: "MKT", Restricted: true},
	}
	svc := NewSearchService(repo)
	h := (&Handler{repo: repo}).WithProjects(ps).WithSections(itOnly{}).WithSearch(svc)

	// Every document says "формула знижки", and a word of its own that nobody
	// who doesn't read it may see.
	type seed struct {
		id   string
		g    gate
		word string
	}
	seeds := []seed{
		{"DCOPEN", gate{}, "загальнаставка"},
		{"DCDEPT", gate{Access: AccessDepartment, OwnerUnitID: "MKT"}, "коефіцієнтмаркетингу"},
		{"DCSMM", gate{Access: AccessDepartment, OwnerUnitID: "SMM"}, "коефіцієнтсмм"},
		{"DCPROJ", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt"}}, "бюджетпроєкту"},
		{"DCCLOSED", gate{Access: AccessProject, ProjectIDs: []string{"closed", "open-mkt"}}, "таємницяпроєкту"},
		{"DCGONE", gate{Access: AccessProject, ProjectIDs: []string{"gone"}}, "покинутийпроєкт"},
		{"DCREVIEW", gate{Section: "review"}, "вразливістьсервера"},
	}
	now := time.Now().UTC()
	for _, s := range seeds {
		d := Document{
			ID: s.id, Title: "Знижки " + s.id, Kind: KindDocument, Lang: "uk", Status: StatusManual,
			Section: s.g.Section, Access: s.g.Access, OwnerUnitID: s.g.OwnerUnitID, ProjectIDs: s.g.ProjectIDs,
			Sections: []Section{
				{Type: SecH2, Text: "Розрахунок"},
				{Type: SecP, Text: "Формула знижки: базова ставка плюс " + s.word + "."},
			},
			CreatedBy: "root@x", CreatedAt: now, UpdatedAt: now,
		}
		if err := repo.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	// One without content is never a hit.
	if err := repo.Insert(ctx, Document{ID: "DCLINK", Title: "Формула знижки", Kind: KindDocument, Lang: "uk",
		Status: StatusLinkOnly, CreatedBy: "root@x", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Get("/documents/search", h.Search)
	r.Patch("/documents/{id}", h.Patch)
	search := func(c *httpx.Claims, q string) (int, []SearchHit, string) {
		req := httptest.NewRequest(http.MethodGet, "/documents/search?q="+url.QueryEscape(q), nil).
			WithContext(httpx.WithClaims(ctx, c))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var hits []SearchHit
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &hits); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, hits, rec.Body.String()
	}

	if code, _, _ := search(salesRep, "формула"); code != http.StatusServiceUnavailable {
		t.Errorf("before the first build = %d, want 503", code)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := search(salesRep, " ф’ "); code != http.StatusUnprocessableEntity {
		t.Errorf("a one-letter query = %d, want 422", code)
	}

	zones := map[string]auth.ProjectZone{}
	for id, p := range ps {
		zones[id] = p.Zone()
	}
	rule := readView{sections: itOnly{}, projects: zones}
	itMember := &httpx.Claims{Email: "it@x", UnitID: "IT", Dept: []string{"IT"}}
	callers := map[string]*httpx.Claims{
		"marketing member": mktMember, "smm lead": smmLead, "marketing chief": mktChief,
		"sales rep": salesRep, "ceo": ceo, "project outsider": outsider, "admin": rootAdmin, "it": itMember,
	}
	check := func(stage string) {
		t.Helper()
		for name, c := range callers {
			code, hits, body := search(c, "Формула ЗНИЖКИ")
			if code != http.StatusOK {
				t.Fatalf("%s %s: %d %s", stage, name, code, body)
			}
			var got, want []string
			for _, hit := range hits {
				got = append(got, hit.ID)
				if !strings.Contains(strings.ToLower(hit.Snippet), "формула знижки") {
					t.Errorf("%s %s: snippet %q does not show the match", stage, name, hit.Snippet)
				}
			}
			stored, err := repo.Gates(ctx, []string{"DCOPEN", "DCDEPT", "DCSMM", "DCPROJ", "DCCLOSED", "DCGONE", "DCREVIEW"})
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range seeds {
				g, ok := stored[s.id]
				if ok && rule.canRead(c, g) {
					want = append(want, s.id)
					continue
				}
				if strings.Contains(body, s.word) {
					t.Errorf("%s %s: the answer carries %s's closed text", stage, name, s.id)
				}
			}
			sort.Strings(got)
			sort.Strings(want)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%s %s: hits %v, canRead %v", stage, name, got, want)
			}
		}
	}
	check("as indexed")

	// Someone from another department reads exactly the open document, and
	// its marks fall on the match.
	_, hits, _ := search(salesRep, "формула знижки")
	if len(hits) != 1 || hits[0].ID != "DCOPEN" {
		t.Fatalf("sales rep hits = %+v, want only DCOPEN", hits)
	}
	if got := marked(hits[0].Snippet, hits[0].Marks); fmt.Sprint(got) != "[Формула знижки]" {
		t.Errorf("sales rep marks = %q", got)
	}

	// Access changes take effect at once — the index is not rebuilt between
	// these writes and the searches. A document closed after the build is
	// gone, one opened is there, one deleted is not.
	if err := repo.Update(ctx, "DCOPEN", bson.M{"access": AccessDepartment, "owner_unit_id": "MKT"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(ctx, "DCSMM", bson.M{"access": ""}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, "DCPROJ"); err != nil {
		t.Fatal(err)
	}
	check("after access changes, before a rebuild")
	if _, hits, body := search(salesRep, "формула знижки"); len(hits) != 1 || hits[0].ID != "DCSMM" || strings.Contains(body, "DCOPEN") {
		t.Errorf("sales rep after closing DCOPEN: %s", body)
	}

	// A write through the handler marks the index for a rebuild.
	req := httptest.NewRequest(http.MethodPatch, "/documents/DCSMM", strings.NewReader(`{"title":"Знижки СММ"}`)).
		WithContext(httpx.WithClaims(ctx, rootAdmin))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body.String())
	}
	if !svc.stale.Load() {
		t.Error("a document write did not mark the content index stale")
	}
}
