package mcpserver

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type fakeProjects []Project

func (f fakeProjects) ListProjects(context.Context) ([]Project, error) { return f, nil }

func projectFixture() fakeProjects {
	return fakeProjects{
		{ID: "pj1", Name: "Pick", Kind: "product", Status: "active"},
		{ID: "pj2", Name: "Табель", Kind: "initiative", ParentID: "pj1", Status: "active"},
		{ID: "pj3", Name: "Old", Kind: "initiative", Status: "archived"},
	}
}

func TestListProjects(t *testing.T) {
	e := NewTools(fixtureService(), "https://ops.test").WithProjects(projectFixture()).ListProjects(callerCtx("ops@example.com", "Ops"))
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if len(e.List) != 2 {
		t.Fatalf("archived must be left out, got %v", e.List)
	}
	if e.List[0]["name"] != "Pick" || e.List[1]["product"] != "Pick" {
		t.Fatalf("products first, initiatives name their product: %v", e.List)
	}
	if e := NewTools(fixtureService(), "https://ops.test").ListProjects(callerCtx("ops@example.com", "Ops")); e.Error != ErrUnavailable {
		t.Fatalf("no source → unavailable, got %q", e.Error)
	}
}

func TestResolveProject(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithProjects(projectFixture())
	ctx := context.Background()
	if id, err := tl.resolveProject(ctx, " pick "); err != nil || id != "pj1" {
		t.Fatalf("case-insensitive name: %q %v", id, err)
	}
	if id, err := tl.resolveProject(ctx, "None"); err != nil || id != "" {
		t.Fatalf("none detaches: %q %v", id, err)
	}
	if _, err := tl.resolveProject(ctx, "Old"); err == nil {
		t.Fatal("archived projects don't resolve")
	}
	_, err := tl.resolveProject(ctx, "nope")
	if err == nil || !strings.Contains(err.Error(), "projects: Pick, Табель") {
		t.Fatalf("a miss lists the names, got %v", err)
	}
	dup := append(projectFixture(), Project{ID: "pj4", Name: "pick", Kind: "initiative", Status: "active"})
	if _, err := NewTools(fixtureService(), "https://ops.test").WithProjects(dup).resolveProject(ctx, "Pick"); err == nil {
		t.Fatal("an ambiguous name must fail")
	}
}

func TestProjectInWorkTasks(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	src := workFixture()
	src.rows[0].LinkedProjectID = "pj2"
	tl := NewTools(fixtureService(), "https://ops.test").WithTasks(src).WithProjects(projectFixture())

	e := tl.ListWorkTasks(ctx, WorkTaskFilter{Project: "табель"})
	if e.Error != "" || src.got.LinkedProjectID != "pj2" {
		t.Fatalf("filter resolves the name: err %q, query %q", e.Error, src.got.LinkedProjectID)
	}
	if e.List[0]["project"] != "Табель" {
		t.Fatalf("rows carry the project name: %v", e.List[0])
	}
	if e := tl.ListWorkTasks(ctx, WorkTaskFilter{Project: "none"}); e.Error != "" || !src.got.NoProject || src.got.LinkedProjectID != "" {
		t.Fatalf("none filters tasks outside any project: err %q, query %+v", e.Error, src.got)
	}
	if g := tl.GetWorkTask(ctx, "T1"); g.Meta["project"] != "Табель" || g.Meta["projectId"] != "pj2" {
		t.Fatalf("get carries name and id: %v", g.Meta)
	}

	w := newFakeWriter()
	wt := writeTools(w).WithProjects(projectFixture())
	if e := wt.CreateWorkTask(ctx, CreateWorkTaskIn{Title: "x", Tags: []string{"ops"}, Project: "Pick"}); e.Error != "" || w.body["linkedProjectId"] != "pj1" {
		t.Fatalf("create sets the project: %q %v", e.Error, w.body)
	}
	if e := wt.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", Project: "none"}); e.Error != "" || w.body["linkedProjectId"] != "" {
		t.Fatalf("update none detaches: %q %v", e.Error, w.body)
	}
	if e := wt.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", Project: "nope"}); e.Error != ErrBadInput {
		t.Fatalf("unknown project is bad input, got %q", e.Error)
	}
}

type fakeProjectWriter struct {
	body map[string]any
	id   string
	err  error
}

func (f *fakeProjectWriter) CreateProject(_ context.Context, _ *httpx.Claims, body map[string]any) (Project, error) {
	f.body = body
	if f.err != nil {
		return Project{}, f.err
	}
	parent, _ := body["parentId"].(string)
	return Project{ID: "pjN", Slug: body["slug"].(string), Name: body["name"].(string), Kind: body["kind"].(string), ParentID: parent, Status: "active"}, nil
}

func (f *fakeProjectWriter) UpdateProject(_ context.Context, _ *httpx.Claims, id string, body map[string]any) (Project, error) {
	f.body, f.id = body, id
	if f.err != nil {
		return Project{}, f.err
	}
	status, _ := body["status"].(string)
	return Project{ID: id, Slug: "pick", Name: "Pick", Kind: "product", Status: status}, nil
}

func TestCreateProjectPeopleAndPriority(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := &fakeProjectWriter{}
	tl := writeTools(newFakeWriter()).WithProjects(fakeProjects{}).WithProjectWriter(w)
	e := tl.CreateProject(ctx, CreateProjectIn{Kind: "product", Slug: "mkt", Priority: "high",
		Responsible: []string{"DEV@example.com"}, Participants: []string{"ops@example.com"}})
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	resp, _ := w.body["responsible"].([]tasks.Person)
	part, _ := w.body["participants"].([]tasks.Person)
	if w.body["priority"] != "high" || len(resp) != 1 || resp[0].Email != "dev@example.com" || len(part) != 1 {
		t.Fatalf("people and priority reach the API: %v", w.body)
	}
	if e := tl.CreateProject(ctx, CreateProjectIn{Kind: "product", Slug: "x", Responsible: []string{"nobody@example.com"}}); e.Error != ErrBadInput {
		t.Fatalf("an unknown person is bad input, got %q", e.Error)
	}
	if _, ok := w.body["responsible"]; ok && w.body["slug"] == "x" {
		t.Fatalf("a refused person must not reach the API")
	}
}

func TestUpdateProject(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := &fakeProjectWriter{}
	ps := fakeProjects{{ID: "pj1", Slug: "pick", Name: "Pick", Kind: "product", Status: "active"}}
	tl := writeTools(newFakeWriter()).WithProjects(ps).WithProjectWriter(w)

	e := tl.UpdateProject(ctx, UpdateProjectIn{Project: "PICK", Status: "completed", Responsible: []string{"dev@example.com"}})
	if e.Error != "" || w.id != "pj1" || w.body["status"] != "completed" || e.Meta["status"] != "completed" {
		t.Fatalf("status by slug: %q %v %v", e.Error, w.body, e.Meta)
	}
	if _, ok := w.body["priority"]; ok {
		t.Fatalf("fields not given stay out of the patch: %v", w.body)
	}
	if e := tl.UpdateProject(ctx, UpdateProjectIn{Project: "pick"}); e.Error != ErrBadInput {
		t.Fatalf("an empty patch is bad input, got %q", e.Error)
	}
	if e := tl.UpdateProject(ctx, UpdateProjectIn{Project: "nope", Status: "completed"}); e.Error != ErrBadInput {
		t.Fatalf("an unknown project is bad input, got %q", e.Error)
	}
	w.err = &WriteError{Status: 403, Code: "forbidden", Message: "no"}
	if e := tl.UpdateProject(ctx, UpdateProjectIn{Project: "pick", Status: "archived"}); e.Error != ErrForbidden {
		t.Fatalf("a 403 is forbidden, got %q", e.Error)
	}
}

func TestResolveProjectBySlug(t *testing.T) {
	ps := fakeProjects{
		{ID: "pj1", Slug: "PickApp", Name: "Pick terminal", Kind: "product", Status: "active"},
		{ID: "pj2", Slug: "pick", Name: "PickApp", Kind: "product", Status: "active"},
	}
	tl := NewTools(fixtureService(), "https://ops.test").WithProjects(ps)
	// The slug wins over another project's identical name.
	if id, err := tl.resolveProject(context.Background(), "pickapp"); err != nil || id != "pj1" {
		t.Fatalf("slug first: %q %v", id, err)
	}
	if id, err := tl.resolveProject(context.Background(), "Pick terminal"); err != nil || id != "pj1" {
		t.Fatalf("name as fallback: %q %v", id, err)
	}
	if _, err := tl.resolveProject(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "PickApp, pick") {
		t.Fatalf("a miss lists slugs, got %v", err)
	}
}

func TestCreateProject(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := &fakeProjectWriter{}
	ps := fakeProjects{{ID: "pj1", Slug: "pick", Name: "Pick", Kind: "product", Status: "active"}}
	tl := NewTools(fixtureService(), "https://ops.test").WithProjects(ps).WithProjectWriter(w)

	e := tl.CreateProject(ctx, CreateProjectIn{Kind: "initiative", Slug: "pick-tabel", Name: "Табель", Product: "PICK",
		Links: []ProjectLink{{Label: "plan", URL: "https://x.io"}}})
	if e.Error != "" || w.body["parentId"] != "pj1" || w.body["slug"] != "pick-tabel" || e.Meta["product"] != "pick" {
		t.Fatalf("initiative in a product: %q %v %v", e.Error, w.body, e.Meta)
	}
	if e := tl.CreateProject(ctx, CreateProjectIn{Kind: "product", Slug: "wfsync"}); e.Error != "" || w.body["name"] != "wfsync" {
		t.Fatalf("name defaults to the slug: %q %v", e.Error, w.body)
	}
	if e := tl.CreateProject(ctx, CreateProjectIn{Kind: "initiative", Slug: "x", Product: "none"}); e.Error != ErrBadInput {
		t.Fatalf("none is not a product, got %q", e.Error)
	}
	w.err = &WriteError{Status: 409, Code: "slug_taken", Message: "taken"}
	if e := tl.CreateProject(ctx, CreateProjectIn{Kind: "product", Slug: "pick"}); e.Error != ErrRejected {
		t.Fatalf("a REST refusal is rejected, got %q", e.Error)
	}
	if e := NewTools(fixtureService(), "https://ops.test").CreateProject(ctx, CreateProjectIn{Slug: "x"}); e.Error != ErrUnavailable {
		t.Fatalf("no writer → unavailable, got %q", e.Error)
	}
}

func (f fakeProjects) GetProject(_ context.Context, _ *httpx.Claims, id string) (ProjectDetail, error) {
	for _, p := range f {
		if p.ID == id {
			return ProjectDetail{Project: p}, nil
		}
	}
	return ProjectDetail{}, &WriteError{Status: 404}
}

type detailSource struct {
	fakeProjects
	detail ProjectDetail
}

func (s detailSource) GetProject(_ context.Context, c *httpx.Claims, id string) (ProjectDetail, error) {
	if id != s.detail.ID || c.Email != "ops@example.com" {
		return ProjectDetail{}, &WriteError{Status: 404}
	}
	return s.detail, nil
}

func TestProjectDetailAndPatch(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	item := Project{ID: "i", Slug: "launch", Name: "Release", Kind: "initiative", ParentID: "p"}
	src := detailSource{fakeProjects{item, {ID: "p", Kind: "product", Slug: "platform"}}, ProjectDetail{
		Project: item, Description: "Plan", Why: "Growth", SuccessCriteria: "Live", StartDate: "2027-01-02", EndDate: "2027-02-01", Priority: "high",
		Links: []map[string]any{{"url": "https://docs.example.com"}}, Tags: []string{"team"},
		Responsible: []map[string]any{{"email": "ops@example.com"}}, Participants: []map[string]any{{"email": "dev@example.com"}}, Summary: map[string]any{"total": 2},
	}}
	w := &fakeProjectWriter{}
	tl := writeTools(newFakeWriter()).WithProjects(src).WithProjectWriter(w)
	for _, ref := range []string{"LAUNCH", "Release"} {
		e := tl.GetProject(ctx, ref)
		if e.Error != "" || e.Key != "i" || e.Name != "Release" {
			t.Fatalf("read: %+v", e)
		}
		for k, v := range map[string]string{"product": "platform", "parentId": "p", "priority": "high", "description": "Plan", "why": "Growth", "successCriteria": "Live", "startDate": "2027-01-02", "endDate": "2027-02-01"} {
			if e.Meta[k] != v {
				t.Errorf("%s = %q", k, e.Meta[k])
			}
		}
		if e.Sections["summary"][0]["total"] != 2 || e.Sections["responsible"][0]["email"] != "ops@example.com" || e.Sections["participants"][0]["email"] != "dev@example.com" || e.Sections["links"][0]["url"] != "https://docs.example.com" || e.Sections["tags"][0]["tag"] != "team" {
			t.Errorf("sections: %v", e.Sections)
		}
	}
	src.fakeProjects = src.fakeProjects[:1]
	e := tl.WithProjects(src).GetProject(ctx, "launch")
	if _, ok := e.Meta["parentId"]; ok || e.Meta["product"] != "" || tl.GetProject(ctx, "platform").Error != ErrNotFound {
		t.Fatalf("hidden parent: %+v", e)
	}
	src.fakeProjects = src.fakeProjects[:2]
	in := UpdateProjectIn{Project: "launch", Name: "New", Description: "Plan", Why: "Growth", SuccessCriteria: "Live", StartDate: "2027-01-02", EndDate: "2027-02-01", Product: "platform", Tags: []string{"team"}, Links: []ProjectLink{{URL: "https://docs.example.com"}}}
	want := map[string]any{"name": "New", "description": "Plan", "why": "Growth", "successCriteria": "Live", "startDate": "2027-01-02", "endDate": "2027-02-01", "parentId": "p", "tags": in.Tags, "links": in.Links}
	if e := tl.WithProjects(src).UpdateProject(ctx, in); e.Error != "" || !reflect.DeepEqual(w.body, want) {
		t.Fatalf("patch: %v %v", e, w.body)
	}
	clear := UpdateProjectIn{Project: "launch", Description: "none", Why: "none", SuccessCriteria: "none", StartDate: "none", EndDate: "none", Product: "none", Tags: []string{}, Links: []ProjectLink{}}
	want = map[string]any{"description": "", "why": "", "successCriteria": "", "startDate": "", "endDate": "", "parentId": "", "tags": []string{}, "links": []ProjectLink{}}
	if e := tl.UpdateProject(ctx, clear); e.Error != "" || !reflect.DeepEqual(w.body, want) {
		t.Fatalf("clear: %v %v", e, w.body)
	}
}
