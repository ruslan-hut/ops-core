package documents

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

func testDocRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("opscore_test_documents_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return NewRepo(db)
}

// The list and the read gate must agree: a document the list returns is one
// the caller may open, and one they may open is on their list. Every kind of
// access, against every kind of caller.
func TestListMatchesCanRead(t *testing.T) {
	repo := testDocRepo(t)
	ctx := context.Background()
	ps := fakeProjects{
		"open-mkt":   {ID: "open-mkt", CreatedBy: "mk@x", Participants: []projects.Person{{Email: "pm@x"}}, OwnerUnitID: "MKT"},
		"closed":     {ID: "closed", CreatedBy: "pm@x", OwnerUnitID: "MKT", Restricted: true},
		"open-sales": {ID: "open-sales", CreatedBy: "s@x", OwnerUnitID: "SALES"},
	}
	h := (&Handler{repo: repo}).WithProjects(ps).WithSections(itOnly{})

	gates := []gate{
		{},
		{Access: AccessCompany, OwnerUnitID: "MKT"},
		{ProjectIDs: []string{"closed"}},
		{Access: AccessDepartment, OwnerUnitID: "MKT"},
		{Access: AccessDepartment, OwnerUnitID: "SMM"},
		{Access: AccessDepartment, OwnerUnitID: "SALES"},
		{Access: AccessProject, ProjectIDs: []string{"open-mkt"}},
		{Access: AccessProject, ProjectIDs: []string{"open-sales"}},
		{Access: AccessProject, ProjectIDs: []string{"closed"}},
		{Access: AccessProject, ProjectIDs: []string{"closed", "open-mkt"}},
		{Access: AccessProject, ProjectIDs: []string{"open-mkt", "open-sales"}},
		{Access: AccessProject, ProjectIDs: []string{"gone"}},
		{Section: "review"},
		{Section: "review", Access: AccessDepartment, OwnerUnitID: "SALES"},
		{Access: AccessChiefs},
		{Access: AccessPeople, Readers: []string{"mk@x", "pm@x"}},
		{Access: AccessPeople},
		{Access: AccessDepartment, OwnerUnitID: "SALES", CreatedBy: "mk@x"},
		{Access: AccessChiefs, CreatedBy: "s@x"},
		{Access: AccessPeople, CreatedBy: "lead@x"},
		{Access: AccessProject, ProjectIDs: []string{"closed"}, CreatedBy: "mk@x"},
		{Section: "review", CreatedBy: "mk@x"},
	}
	now := time.Now().UTC()
	var docs []Document
	for i, g := range gates {
		if g.CreatedBy == "" {
			g.CreatedBy = "root@x"
		}
		d := Document{
			ID: fmt.Sprintf("DC%03d", i), Title: fmt.Sprintf("doc %03d", i), Kind: KindDocument, Lang: "uk",
			Status: StatusManual, Section: g.Section, Access: g.Access, OwnerUnitID: g.OwnerUnitID,
			ProjectIDs: g.ProjectIDs, Readers: g.Readers, CreatedBy: g.CreatedBy, CreatedAt: now, UpdatedAt: now,
		}
		if err := repo.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
		docs = append(docs, d)
	}
	zones := map[string]auth.ProjectZone{}
	for id, p := range ps {
		zones[id] = p.Zone()
	}
	all := readView{sections: itOnly{}, projects: zones}

	itMarketer := &httpx.Claims{Email: "it@x", UnitID: "IT", Dept: []string{"IT"}}
	callers := map[string]*httpx.Claims{
		"marketing member": mktMember, "smm lead": smmLead, "marketing chief": mktChief,
		"sales rep": salesRep, "ceo": ceo, "project outsider": outsider, "admin": rootAdmin,
		"it": itMarketer,
	}
	for name, c := range callers {
		f, err := h.listFilter(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		metas, err := repo.ListFiltered(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var got, want []string
		for _, m := range metas {
			got = append(got, m.ID)
		}
		for _, d := range docs {
			if all.canRead(c, d.gate()) {
				want = append(want, d.ID)
			}
		}
		sort.Strings(got)
		sort.Strings(want)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: list %v, canRead %v", name, got, want)
		}
	}

	// The company-wide indexes take what is open to all, and nothing else.
	metas, err := repo.ListMeta(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var open []string
	for _, m := range metas {
		open = append(open, m.ID)
	}
	if fmt.Sprint(open) != "[DC000 DC001 DC002]" {
		t.Errorf("ListMeta = %v", open)
	}
}

// The write paths keep what they promise against a real store: a project
// document keeps a project that exists, a graph document may be closed like
// any other (G107 — its card stays in the graph), and a unit's manager does
// not delete or edit what they did not write.
func TestAccessWrites(t *testing.T) {
	repo := testDocRepo(t)
	ctx := context.Background()
	ps := fakeProjects{"open-mkt": {ID: "open-mkt", CreatedBy: "mk@x", OwnerUnitID: "MKT"}}
	h := (&Handler{repo: repo}).WithProjects(ps).WithSections(itOnly{})
	now := time.Now().UTC()
	insert := func(d Document) {
		d.Title, d.Kind, d.Lang, d.Status, d.CreatedBy, d.CreatedAt, d.UpdatedAt = d.ID, KindDocument, "uk", StatusManual, "root@x", now, now
		if err := repo.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	insert(Document{ID: "DCP", Access: AccessProject, ProjectIDs: []string{"open-mkt", "gone"}})
	insert(Document{ID: "DCG", OwnerUnitID: "MKT", Graph: &GraphCard{DocType: "reg"}})
	insert(Document{ID: "DCH", OwnerUnitID: "MKT", Graph: &GraphCard{DocType: "reg"}})

	r := chi.NewRouter()
	r.Patch("/documents/{id}", h.Patch)
	r.Delete("/documents/{id}", h.Delete)
	r.Delete("/documents/{id}/projects/{projectId}", h.Unlink)
	call := func(c *httpx.Claims, method, path, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(httpx.WithClaims(ctx, c))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	if got := call(rootAdmin, http.MethodDelete, "/documents/DCP/projects/open-mkt", ""); got != http.StatusUnprocessableEntity {
		t.Errorf("unbinding the last existing project = %d, want 422", got)
	}
	if got := call(rootAdmin, http.MethodPatch, "/documents/DCG", `{"access":"department"}`); got != http.StatusOK {
		t.Errorf("closing a graph document to its department = %d, want 200", got)
	}
	itAdmin := &httpx.Claims{Email: "itroot@x", UnitID: "IT", SystemRole: auth.SysAdmin}
	if got := call(itAdmin, http.MethodPatch, "/documents/DCG", `{"section":"review"}`); got != http.StatusOK {
		t.Errorf("closing a graph document by a section = %d, want 200", got)
	}
	if got := call(mktChief, http.MethodDelete, "/documents/DCH", ""); got != http.StatusForbidden {
		t.Errorf("a unit's manager deletes a graph document = %d, want 403", got)
	}
	if got := call(mktMember, http.MethodPatch, "/documents/DCH", `{"title":"x"}`); got != http.StatusForbidden {
		t.Errorf("an employee edits a unit's document = %d, want 403", got)
	}
}
