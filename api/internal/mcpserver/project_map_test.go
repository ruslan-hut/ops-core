package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestProjectMapTools(t *testing.T) {
	ctx := callerCtx("owner@example.com", "Owner")
	ps := fakeProjects{{ID: "internal1", Slug: "platform", Name: "Platform", Direction: "Growth"}, {ID: "internal2", Slug: "launch", Name: "Release"}}
	w := &fakeProjectWriter{}
	fx := workFixture()
	const full = "Taaaaaaaa-1111-2222-3333-444444444444"
	fx.rows = append(fx.rows, tasks.Task{ID: full})
	fx.visible[full] = true
	var request string
	var denied bool
	replay := func(_ context.Context, c *httpx.Claims, method, path string, body any) ([]byte, error) {
		if c.Email != "owner@example.com" {
			t.Fatal(c)
		}
		if denied {
			return nil, &WriteError{Status: 403, Code: "forbidden"}
		}
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request = method + " " + path + " " + string(b)
		if method == "DELETE" {
			return nil, nil
		}
		return []byte(`{"id":"record"}`), nil
	}
	groups := Groups{WorkTasks: true, WorkTasksWrite: true}
	tl := fixtureTools().WithTasks(fx).WithTaskWriter(newFakeWriter(), nil).WithProjects(ps).WithProjectWriter(w).WithProjectMap(replay).WithGroups(func() Groups { return groups })
	guide := toolNames(tl.GraphOnly().Definitions())
	if !slices.Contains(guide, "project_map") {
		t.Fatal(guide)
	}
	for _, tc := range []struct{ name, args, want string }{
		{"add_milestone", `{"project":"Release","title":"Ship","date":"2027-01-03","taskIds":["Taaaaaaaa"]}`, `POST /projects/internal2/milestones {"date":"2027-01-03","doneAt":"","taskIds":["` + full + `"],"title":"Ship"}`},
		{"update_milestone", `{"project":"launch","id":"record","doneAt":"","taskIds":[]}`, `PATCH /projects/internal2/milestones/record {"doneAt":"","taskIds":[]}`},
		{"delete_milestone", `{"project":"launch","id":"record"}`, "DELETE /projects/internal2/milestones/record null"},
		{"link_projects", `{"from":"platform","to":"Release","type":"affects","note":"Scope","toMilestoneId":"m"}`, `POST /projects/relations {"from":"internal1","fromMilestoneId":"","note":"Scope","to":"internal2","toMilestoneId":"m","type":"affects"}`},
		{"update_project_link", `{"id":"record","fromMilestoneId":"","note":"Plan"}`, `PATCH /projects/relations/record {"fromMilestoneId":"","note":"Plan"}`},
		{"unlink_projects", `{"id":"record"}`, "DELETE /projects/relations/record null"},
		{"add_decision", `{"projects":["Platform","launch"],"title":"Plan","date":"2027-01-03","taskIds":["https://ops.example.com/task/Taaaaaaaa"]}`, `POST /projects/decisions {"date":"2027-01-03","projectIds":["internal1","internal2"],"taskIds":["` + full + `"],"text":"","title":"Plan"}`},
		{"update_decision", `{"id":"record","reviewed":true,"supersededBy":"next","taskIds":[]}`, `PATCH /projects/decisions/record {"reviewed":true,"supersededBy":"next","taskIds":[]}`},
		{"delete_decision", `{"id":"record"}`, "DELETE /projects/decisions/record null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if slices.Contains(guide, tc.name) {
				t.Fatal("write offered to guide")
			}
			e := tl.Call(ctx, tc.name, []byte(tc.args))
			if e.Error != "" || e.Key != "record" || request != tc.want {
				t.Fatalf("%+v request %s", e, request)
			}
			denied = true
			e = tl.Call(ctx, tc.name, []byte(tc.args))
			denied = false
			if e.Error != ErrForbidden {
				t.Fatal(e)
			}
		})
	}
	e := tl.Call(ctx, "update_project", []byte(`{"project":"launch","mode":"retiring","direction":"","retireOn":"2027-02-01"}`))
	if e.Error != "" || w.body["mode"] != "retiring" || w.body["direction"] != "" || w.body["retireOn"] != "2027-02-01" {
		t.Fatal(e, w.body)
	}
	groups.WorkTasksWrite = false
	if names := toolNames(tl.Definitions()); !slices.Contains(names, "project_map") || slices.Contains(names, "link_projects") {
		t.Fatal(names)
	}
	groups.WorkTasks = false
	if slices.Contains(toolNames(tl.Definitions()), "project_map") {
		t.Fatal("map offered while off")
	}
}

func TestProjectMapRead(t *testing.T) {
	ps := fakeProjects{{ID: "internal1", Slug: "core", Name: "Core", Direction: "Growth"}, {ID: "internal2", Slug: "release", Name: "Launch"}}
	rows := []map[string]any{
		{"id": "internal1", "name": "Core", "direction": "Growth", "description": "private brief", "why": "reason"},
		{"id": "internal2", "name": "Launch", "parentId": "internal1", "mode": "focus", "milestones": []any{map[string]any{"id": "ms1", "hiddenTasks": 2}}},
	}
	for i := 2; i < 50; i++ {
		id := fmt.Sprintf("internal-%d", i)
		ps = append(ps, Project{ID: id, Slug: fmt.Sprintf("p%d", i)})
		rows = append(rows, map[string]any{"id": id})
	}
	raw, err := json.Marshal(map[string]any{"projects": rows, "relations": []any{map[string]any{"id": "rel", "from": "internal1", "to": "internal2"}}, "decisions": []any{map[string]any{"id": "dec", "projectIds": []string{"internal2"}, "hiddenTasks": 1}}})
	if err != nil {
		t.Fatal(err)
	}
	tl := fixtureTools().WithTasks(workFixture()).WithProjects(ps).WithProjectMap(func(_ context.Context, _ *httpx.Claims, m, p string, _ any) ([]byte, error) {
		if m != "GET" || p != "/projects/map" {
			t.Fatal(m, p)
		}
		return raw, nil
	})
	ctx := callerCtx("owner@example.com", "Owner")
	e := tl.Call(ctx, "project_map", nil)
	b, _ := json.Marshal(e)
	if e.Error != "" || len(e.List) != 50 || strings.Contains(string(b), "internal") || strings.Contains(string(b), "description") || strings.Contains(string(b), "why") {
		t.Fatal(string(b))
	}
	e = tl.Call(ctx, "project_map", []byte(`{"direction":"growth","mode":"focus"}`))
	if len(e.List) != 1 || e.List[0]["slug"] != "release" || e.List[0]["product"] != "core" || e.List[0]["direction"] != "Growth" || len(e.Sections["relations"]) != 1 || len(e.Sections["decisions"]) != 1 {
		t.Fatal(e)
	}
	m := e.List[0]["milestones"].([]map[string]any)[0]
	r, d := e.Sections["relations"][0], e.Sections["decisions"][0]
	if m["id"] != "ms1" || m["hiddenTasks"] != float64(2) || r["id"] != "rel" || r["from"] != "core" || r["to"] != "release" || d["id"] != "dec" || d["projects"].([]string)[0] != "release" || d["hiddenTasks"] != float64(1) {
		t.Fatal(e)
	}
	e = tl.Call(ctx, "project_map", []byte(`{"direction":"other"}`))
	if len(e.List)+len(e.Sections["relations"])+len(e.Sections["decisions"]) != 0 {
		t.Fatal(e)
	}
	raw, err = json.Marshal(map[string]any{"projects": append(rows, rows[0])})
	if err != nil {
		t.Fatal(err)
	}
	e = tl.Call(ctx, "project_map", nil)
	if len(e.List) != MaxListRows || len(e.Sections["moreProjects"]) != 1 || e.Completeness.Total != 51 {
		t.Fatal(e)
	}
}

func TestWorkTaskDependencyHistory(t *testing.T) {
	fx := workFixture()
	fx.rows[0].FieldChanges = []tasks.FieldChange{{Field: tasks.FieldDependsOn, From: "ThiddenBefore, T3", To: "T3, ThiddenAfter"}}
	fx.visible["T3"] = true
	fx.rows = append(fx.rows, tasks.Task{ID: "T3"})
	e := fixtureTools().WithTasks(fx).GetWorkTask(callerCtx("owner@example.com", "Owner"), "T1")
	b, _ := json.Marshal(e)
	if strings.Contains(string(b), "Thidden") {
		t.Fatal(string(b))
	}
	for _, r := range e.List {
		if r["field"] == tasks.FieldDependsOn {
			if r["from"] != "T3" || r["to"] != "T3" || r["fromHidden"] != 1 || r["toHidden"] != 1 {
				t.Fatal(r)
			}
			return
		}
	}
	t.Fatal(e)
}
