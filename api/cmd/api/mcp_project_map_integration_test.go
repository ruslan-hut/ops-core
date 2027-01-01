package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestMCPProjectMapVisibility(t *testing.T) {
	db := projectTestDB(t)
	const email = "lead@example.com"
	owner := httpx.WithClaims(context.Background(), &httpx.Claims{Email: email})
	other := httpx.WithClaims(context.Background(), &httpx.Claims{Email: "other@example.com"})
	pr, tr := projects.NewRepo(db), tasks.NewRepo(db)
	replay := newMCPProjectWriter(projects.NewHandler(pr, tr, nil))
	tl := mcpserver.NewTools(nil, "https://ops.example.com").
		WithProjects(mcpProjectAdapter{repo: pr, routes: replay.routes}).WithProjectWriter(replay).WithProjectMap(replay.plan).
		WithTasks(mcpTaskAdapter{repo: tr}).WithTaskWriter(newMCPTaskWriter(tasks.NewHandler(tr, nil, nil, nil, nil), nil), nil)
	for _, slug := range []string{"platform", "private"} {
		if err := pr.Insert(owner, projects.Project{ID: "internal-" + slug, Slug: slug, Name: strings.ToUpper(slug), Kind: "product", Status: "active", CreatedBy: email}); err != nil {
			t.Fatal(err)
		}
	}
	const hidden = "Taaaaaaaa-1111-2222-3333-444444444444"
	if err := tr.Insert(owner, tasks.Task{ID: hidden, CreatedBy: email, Responsible: []tasks.Person{{Email: email}}, Restricted: true, Status: tasks.StatusDraft}); err != nil {
		t.Fatal(err)
	}
	call := func(ctx context.Context, name, args string) mcpserver.Envelope {
		t.Helper()
		e := tl.Call(ctx, name, []byte(args))
		if e.Error != "" {
			t.Fatalf("%s: %+v", name, e)
		}
		return e
	}
	const milestone = `{"project":"platform","title":"Ship","date":"2027-03-01","taskIds":["Taaaaaaaa"]}`
	if e := tl.Call(other, "add_milestone", []byte(`{"project":"platform","title":"Ship","date":"2027-03-01"}`)); e.Error != mcpserver.ErrForbidden {
		t.Fatal(e)
	}
	ms := call(owner, "add_milestone", milestone).Key
	call(owner, "update_milestone", `{"project":"platform","id":"`+ms+`","doneAt":"2027-03-01"}`)
	link := call(owner, "link_projects", `{"from":"platform","to":"private","type":"affects","note":"Scope"}`).Key
	call(owner, "update_project_link", `{"id":"`+link+`","fromMilestoneId":"`+ms+`"}`)
	decision := call(owner, "add_decision", `{"projects":["platform","private"],"title":"Plan","date":"2027-03-01"}`).Key
	call(owner, "update_decision", `{"id":"`+decision+`","reviewed":true}`)
	before := call(other, "project_map", "{}")
	if len(before.List) != 2 || len(before.Sections["relations"]) != 1 || len(before.Sections["decisions"]) != 1 || before.Sections["decisions"][0]["reviewedBy"] != email {
		t.Fatal(before)
	}
	call(owner, "update_project", `{"project":"private","restricted":true,"mode":"focus","direction":"Growth"}`)
	after := call(other, "project_map", "{}")
	b, err := json.Marshal(after)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private", "PRIVATE", "internal-", hidden, link, decision, "Growth"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("leaked %q in %s", secret, b)
		}
	}
	if len(after.List) != 1 || after.Completeness.Total != 1 || len(after.Sections["relations"])+len(after.Sections["decisions"]) != 0 || !strings.Contains(string(b), `"hiddenTasks":1`) {
		t.Fatal(string(b))
	}
	call(owner, "delete_decision", `{"id":"`+decision+`"}`)
	call(owner, "unlink_projects", `{"id":"`+link+`"}`)
	call(owner, "delete_milestone", `{"project":"platform","id":"`+ms+`"}`)
}
