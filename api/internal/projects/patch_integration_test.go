package projects

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// A chief over the project's department edits it, but who leads it and who is in
// it stay with its leads: those are rights over other departments' tasks too.
func TestPatchPeopleTakesALead(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("opscore_test_projects_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	repo := NewRepo(db)
	h := NewHandler(repo, tasks.NewRepo(db), nil)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := repo.Insert(ctx, Project{ID: "P1", Name: "p", Status: "active", OwnerUnitID: "u1", CreatedBy: "author@x",
		Responsible: []Person{{Email: "lead@x", Name: "L"}}, Participants: []Person{{Email: "part@x", Name: "P"}},
		CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	patch := func(c *httpx.Claims, body string) int {
		t.Helper()
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "P1")
		req := httptest.NewRequest("PATCH", "/", strings.NewReader(body))
		req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), c), chi.RouteCtxKey, rctx))
		rec := httptest.NewRecorder()
		h.Patch(rec, req)
		return rec.Code
	}
	chief := &httpx.Claims{Email: "chief@x", Scope: []string{"u1"}}
	lead := &httpx.Claims{Email: "lead@x"}
	same := `"responsible":[{"email":"LEAD@x","name":"L"}],"participants":[{"email":"part@x","name":"P"}]`

	if got := patch(chief, `{"responsible":[{"email":"lead@x"},{"email":"chief@x"}]}`); got != http.StatusForbidden {
		t.Errorf("chief made themselves a lead: %d", got)
	}
	if got := patch(chief, `{"responsible":[{"email":"chief@x"}]}`); got != http.StatusForbidden {
		t.Errorf("chief replaced the lead: %d", got)
	}
	if got := patch(chief, `{"participants":[{"email":"part@x"},{"email":"chief@x"}]}`); got != http.StatusForbidden {
		t.Errorf("chief joined the circle: %d", got)
	}
	if got := patch(chief, `{"name":"renamed",`+same+`}`); got != http.StatusOK {
		t.Errorf("chief's edit with the people unchanged: %d", got)
	}
	if got := patch(&httpx.Claims{Email: "author@x"}, `{"name":"x"}`); got != http.StatusForbidden {
		t.Errorf("author edited: %d", got)
	}
	if got := patch(lead, `{"participants":[{"email":"part@x"},{"email":"new@x"}]}`); got != http.StatusOK {
		t.Errorf("lead changed participants: %d", got)
	}
	if got := patch(&httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}, `{"participants":[]}`); got != http.StatusOK {
		t.Errorf("admin changed participants: %d", got)
	}
	p, err := repo.Get(ctx, "P1")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Responsible) != 1 || p.Responsible[0].Email != "lead@x" || p.Name != "renamed" {
		t.Errorf("project after: %+v", p)
	}
}
