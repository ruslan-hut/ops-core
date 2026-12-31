package projects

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

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The project card counts and pages only the tasks the caller may open, and a
// closed project's tasks are as hidden as the project.
func TestProjectTasksPaged(t *testing.T) {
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
	repo, taskRepo := NewRepo(db), tasks.NewRepo(db)
	h := NewHandler(repo, taskRepo, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, p := range []Project{
		{ID: "P1", Name: "open", Status: "active", OwnerUnitID: "u1", CreatedBy: "a@x", CreatedAt: now, UpdatedAt: now},
		{ID: "P2", Name: "closed", Status: "active", Restricted: true, Responsible: []Person{{Email: "lead@x"}}, CreatedBy: "lead@x", CreatedAt: now, UpdatedAt: now},
	} {
		if err := repo.Insert(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	past := now.Add(-time.Hour)
	for i, x := range []tasks.Task{
		{UnitID: "u1", Status: tasks.StatusInProgress, Deadline: &past},
		{UnitID: "u1", Status: tasks.StatusInProgress},
		{UnitID: "u1", Status: tasks.StatusClosed},
		{UnitID: "u2", Status: tasks.StatusBlocked},
	} {
		x.ID, x.Title, x.LinkedProjectID = fmt.Sprintf("T%d", i), "t", "P1"
		x.CreatedAt, x.UpdatedAt = now, now
		if err := taskRepo.Insert(ctx, x); err != nil {
			t.Fatal(err)
		}
	}

	call := func(handler http.HandlerFunc, c *httpx.Claims, id, query string, out any) int {
		t.Helper()
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id)
		req := httptest.NewRequest("GET", "/?"+query, nil)
		req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), c), chi.RouteCtxKey, rctx))
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code == http.StatusOK && out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code
	}
	member := &httpx.Claims{Email: "m@x", UnitID: "u1", Dept: []string{"u1"}}
	var cards []struct {
		ID            string  `json:"id"`
		CompletionPct float64 `json:"completionPct"`
	}
	if call(h.List, member, "", "progress=1", &cards) != 200 || len(cards) != 1 ||
		cards[0].ID != "P1" || cards[0].CompletionPct != 1.0/3 {
		t.Fatalf("unexpected visible project progress: %+v", cards)
	}

	var d struct {
		Tasks   json.RawMessage `json:"tasks"`
		Summary summary         `json:"summary"`
	}
	if code := call(h.Get, member, "P1", "", &d); code != http.StatusOK {
		t.Fatalf("get: %d", code)
	}
	if d.Tasks != nil {
		t.Error("detail still carries the tasks")
	}
	if s := d.Summary; s.Total != 3 || s.Done != 1 || s.Blocked != 0 || s.Overdue != 1 || s.NearestDeadline == nil {
		t.Errorf("summary = %+v", s)
	}

	ids := func(state string, limit int) ([]string, int64) {
		t.Helper()
		var page tasks.TaskPage[tasks.Task]
		if code := call(h.Tasks, member, "P1", fmt.Sprintf("state=%s&limit=%d", state, limit), &page); code != http.StatusOK {
			t.Fatalf("tasks %s: %d", state, code)
		}
		var out []string
		for _, x := range page.Items {
			out = append(out, x.ID)
		}
		return out, page.Total
	}
	if got, total := ids("active", 1); !slices.Equal(got, []string{"T0"}) || total != 2 {
		t.Errorf("active page = %v of %d", got, total)
	}
	if got, total := ids("closed", 10); !slices.Equal(got, []string{"T2"}) || total != 1 {
		t.Errorf("closed page = %v of %d", got, total)
	}
	if code := call(h.Tasks, member, "P1", "state=all", nil); code != http.StatusBadRequest {
		t.Errorf("bad state: %d", code)
	}
	if code := call(h.Tasks, member, "P2", "", nil); code != http.StatusNotFound {
		t.Errorf("closed project's tasks to a stranger: %d", code)
	}
	if code := call(h.Tasks, &httpx.Claims{Email: "lead@x"}, "P2", "", nil); code != http.StatusOK {
		t.Errorf("closed project's tasks to its lead: %d", code)
	}
}
