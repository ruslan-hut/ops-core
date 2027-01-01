package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func projectTestDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if testing.Short() || uri == "" {
		t.Skip("requires OPSCORE_TEST_MONGO_URI without -short")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("mcp_projects_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return db
}

func TestMCPProjectAndDependencies(t *testing.T) {
	db := projectTestDB(t)
	const email = "lead@example.com"
	ctx := httpx.WithClaims(context.Background(), &httpx.Claims{Email: email})
	pr, tr := projects.NewRepo(db), tasks.NewRepo(db)
	replay := newMCPProjectWriter(projects.NewHandler(pr, tr, nil))
	writer := newMCPTaskWriter(tasks.NewHandler(tr, nil, nil, nil, nil), nil)
	tl := mcpserver.NewTools(nil, "https://ops.example.com").
		WithProjects(mcpProjectAdapter{repo: pr, routes: replay.routes}).WithProjectWriter(replay).
		WithTasks(mcpTaskAdapter{repo: tr}).WithTaskWriter(writer, nil)
	for _, p := range []projects.Project{
		{ID: "p", Slug: "platform", Name: "Platform", Kind: "product", CreatedBy: email},
		{ID: "i", Slug: "release", Name: "Launch", Kind: "initiative", CreatedBy: email, Participants: []projects.Person{{Email: "dev@example.com"}}},
		{ID: "h", Slug: "private", Name: "Private", Kind: "initiative", Restricted: true, ParentID: "p", CreatedBy: "other@example.com"},
	} {
		p.Status = "active"
		if err := pr.Insert(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if e := tl.GetProject(ctx, "private"); e.Error != mcpserver.ErrNotFound {
		t.Fatalf("hidden: %+v", e)
	}
	for _, in := range []mcpserver.UpdateProjectIn{{StartDate: "2027-01-01"}, {EndDate: "2027-02-01"}, {SuccessCriteria: "Live"}, {Product: "platform"}} {
		in.Project = "platform"
		if e := tl.UpdateProject(ctx, in); e.Error != mcpserver.ErrRejected || !strings.Contains(e.Hint, "not_for_product") {
			t.Fatalf("product: %+v", e)
		}
	}
	if e := tl.UpdateProject(ctx, mcpserver.UpdateProjectIn{Project: "Launch", Name: "Next", Description: "Plan", Why: "Growth", SuccessCriteria: "Live", StartDate: "2027-01-01", EndDate: "2027-02-01", Product: "platform", Priority: "high", Tags: []string{"team"}, Links: []mcpserver.ProjectLink{{URL: "https://docs.example.com"}}}); e.Error != "" {
		t.Fatal(e)
	}
	e := tl.GetProject(ctx, "release")
	if e.Error != "" || e.Name != "Next" || e.Meta["product"] != "platform" || e.Meta["successCriteria"] != "Live" || !strings.HasPrefix(e.Meta["startDate"], "2027-01-01") || !strings.HasPrefix(e.Meta["endDate"], "2027-02-01") || len(e.Sections["participants"]) != 1 || len(e.Sections["links"]) != 1 || len(e.Sections["tags"]) != 1 {
		t.Fatalf("initiative: %+v", e)
	}
	const a = "Taaaaaaaa-1111-2222-3333-444444444444"
	const b = "Tbbbbbbbb-1111-2222-3333-444444444444"
	const hidden = "Tcccccccc-1111-2222-3333-444444444444"
	const visible = "Tdddddddd-1111-2222-3333-444444444444"
	for _, task := range []tasks.Task{
		{ID: a, CreatedBy: email, DependsOn: []string{hidden}, LinkedProjectID: "p"},
		{ID: b, CreatedBy: email, DependsOn: []string{a}},
		{ID: visible, CreatedBy: email},
		{ID: hidden, CreatedBy: "other@example.com", Restricted: true, LinkedProjectID: "p"},
	} {
		task.Status = tasks.StatusDraft
		task.Responsible = []tasks.Person{{Email: task.CreatedBy}}
		if err := tr.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	e = tl.GetProject(ctx, "platform")
	if e.Error != "" || len(e.List) != 1 || e.List[0]["key"] != "i" || e.Numbers["initiatives"] != 1 || e.Completeness.Total != 1 || e.Sections["summary"][0]["total"] != float64(1) {
		t.Fatalf("product visibility: %+v", e)
	}
	claims, _ := httpx.FromContext(ctx)
	_, err := writer.Do(tasks.WithExpectedDependencies(ctx, nil), claims, "PATCH", "/tasks/"+a, map[string]any{"dependsOn": []string{}})
	var we *mcpserver.WriteError
	if !errors.As(err, &we) || we.Status != 409 || we.Code != "dependencies_changed" {
		t.Fatalf("stale replacement: %v", err)
	}
	patch := func(refs ...string) mcpserver.Envelope {
		return tl.UpdateWorkTask(ctx, mcpserver.UpdateWorkTaskIn{ID: a, DependsOn: refs})
	}
	if e := patch("https://ops.example.com/task/Tbbbbbbbb"); e.Error != mcpserver.ErrRejected || !strings.Contains(e.Hint, "dep_cycle") {
		t.Fatalf("cycle: %+v", e)
	}
	if e := patch(hidden); e.Error != mcpserver.ErrNotFound {
		t.Fatalf("hidden: %+v", e)
	}
	if e := patch(visible); e.Error != "" {
		t.Fatal(e)
	}
	e = tl.GetWorkTask(ctx, a)
	if e.Error != "" || len(e.List) != 1 || e.List[0]["field"] != tasks.FieldDependsOn ||
		e.List[0]["from"] != "" || e.List[0]["to"] != visible ||
		e.List[0]["fromHidden"] != 1 || e.List[0]["toHidden"] != 1 {
		t.Fatalf("dependency history: %+v", e)
	}
	if e := patch([]string{}...); e.Error != "" || e.Numbers["hiddenDependenciesPreserved"] != 1 || e.Meta["dependsOn"] != "" {
		t.Fatalf("clear: %+v", e)
	}
	if got, err := tr.Get(ctx, a); err != nil || !slices.Equal(got.DependsOn, []string{hidden}) {
		t.Fatalf("stored: %v %v", got.DependsOn, err)
	}
}
