package mcpserver

import (
	"context"
	"slices"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type conflictFixture struct{ fakeProjects }

func (f conflictFixture) ProjectConflicts(_ context.Context, c *httpx.Claims) ([]map[string]any, string, error) {
	return []map[string]any{{"kind": "plan_gap"}, {"person": c.Email}}, "2027-01-02T00:00:00Z", nil
}

func TestProjectConflictsTool(t *testing.T) {
	g := Groups{}
	tl := fixtureTools().WithTasks(workFixture()).WithProjects(conflictFixture{projectFixture()}).WithGroups(func() Groups { return g })
	if slices.Contains(toolNames(tl.Definitions()), "project_conflicts") {
		t.Fatal("available without work tasks")
	}
	g.WorkTasks = true
	if got := tl.Call(context.Background(), "project_conflicts", nil); got.Error != ErrUnavailable {
		t.Fatal(got)
	}
	got := tl.Call(callerCtx("reader@example.com", "Reader"), "project_conflicts", []byte(`{"offset":1}`))
	if got.Error != "" || got.Meta["generatedAt"] != "2027-01-02T00:00:00Z" || got.Completeness.Total != 2 || len(got.List) != 1 || got.List[0]["person"] != "reader@example.com" {
		t.Fatal(got)
	}
}
