package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The profile's list is the person's own work — owner or responsible — cut to
// what the viewer may open, restricted tasks never, paged per half.
func TestPersonTasksPaged(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("opscore_test_analytics_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	ctx := context.Background()
	users := auth.NewRepo(db)
	if err := users.Insert(ctx, auth.User{ID: "U1", Email: "pat@x", Name: "Pat", OneCRef: "E1"}); err != nil {
		t.Fatal(err)
	}
	taskRepo := tasks.NewRepo(db)
	h := NewHandler(NewService(taskRepo, nil).WithOrgTree(unitOrg{"E1": "u1"}), users)
	now := time.Now().UTC()
	soon, later := now.Add(24*time.Hour), now.Add(72*time.Hour)
	pat := []tasks.Person{{Email: "Pat@x"}}
	for i, x := range []tasks.Task{
		{UnitID: "u1", Status: tasks.StatusInProgress, Responsible: pat, Deadline: &later},
		{UnitID: "u1", Status: tasks.StatusDraft, OwnerEmail: "pat@x", Deadline: &soon},
		{UnitID: "u1", Status: tasks.StatusInProgress, Watchers: pat},                      // not theirs to do
		{UnitID: "u1", Status: tasks.StatusInProgress, Responsible: pat, Restricted: true}, // never listed
		{UnitID: "u2", Status: tasks.StatusInProgress, Responsible: pat},                   // the viewer can't open it
		{UnitID: "u1", Status: tasks.StatusClosed, Responsible: pat},
	} {
		x.ID, x.Title = fmt.Sprintf("T%d", i), "t"
		x.CreatedAt, x.UpdatedAt = now, now
		if err := taskRepo.Insert(ctx, x); err != nil {
			t.Fatal(err)
		}
	}

	// A colleague from the department: the task Pat does in u2 is not theirs to open.
	viewer := &httpx.Claims{Email: "col@x", UnitID: "u1", Dept: []string{"u1"}}
	get := func(c *httpx.Claims, email, query string) (int, tasks.TaskPage[TaskBrief]) {
		t.Helper()
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("email", email)
		req := httptest.NewRequest("GET", "/?"+query, nil)
		req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), c), chi.RouteCtxKey, rctx))
		rec := httptest.NewRecorder()
		h.PersonTasks(rec, req)
		var page tasks.TaskPage[TaskBrief]
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, page
	}
	ids := func(p tasks.TaskPage[TaskBrief]) []string {
		var out []string
		for _, b := range p.Items {
			out = append(out, b.ID)
		}
		return out
	}

	code, page := get(viewer, "pat@x", "limit=1")
	if code != http.StatusOK || !slices.Equal(ids(page), []string{"T1"}) || page.Total != 2 {
		t.Errorf("active first page = %d %v of %d", code, ids(page), page.Total)
	}
	_, page = get(viewer, "pat@x", "limit=1&offset=1")
	if !slices.Equal(ids(page), []string{"T0"}) {
		t.Errorf("active second page = %v", ids(page))
	}
	_, page = get(viewer, "pat@x", "state=closed")
	if !slices.Equal(ids(page), []string{"T5"}) || page.Total != 1 || page.Items[0].DoneAt == nil {
		t.Errorf("closed = %+v", page)
	}
	_, page = get(viewer, "pat@x", "dueFrom="+now.Format(time.RFC3339)+"&dueBefore="+now.Add(48*time.Hour).Format(time.RFC3339))
	if !slices.Equal(ids(page), []string{"T1"}) {
		t.Errorf("due window = %v", ids(page))
	}
	if code, _ := get(viewer, "pat@x", "dueFrom=tomorrow"); code != http.StatusBadRequest {
		t.Errorf("bad date: %d", code)
	}
	if code, _ := get(&httpx.Claims{Email: "stranger@x", UnitID: "u9"}, "pat@x", ""); code != http.StatusNotFound {
		t.Errorf("stranger: %d", code)
	}
	if code, _ := get(viewer, "nobody@x", ""); code != http.StatusNotFound {
		t.Errorf("unknown person: %d", code)
	}
	// An admin reads the task in another unit, still not the restricted one.
	_, page = get(&httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}, "pat@x", "")
	got := ids(page)
	slices.Sort(got)
	if !slices.Equal(got, []string{"T0", "T1", "T4"}) {
		t.Errorf("admin = %v", got)
	}
}

// unitOrg places people (by 1C ref) in units and nothing more.
type unitOrg map[string]string

func (o unitOrg) CoversUnit(string, string) bool  { return false }
func (o unitOrg) UnitFor(ref string) string       { return o[ref] }
func (o unitOrg) HeadsAnyUnit(string) bool        { return false }
func (o unitOrg) LeadsUnit(string, string) bool   { return false }
func (o unitOrg) DepartmentFor(ref string) string { return o[ref] }
