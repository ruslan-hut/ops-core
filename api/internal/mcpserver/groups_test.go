package mcpserver

import (
	"context"
	"slices"
	"testing"
)

func toolNames(defs []ToolDef) []string {
	out := make([]string, 0, len(defs))
	for _, d := range defs {
		out = append(out, d.Name)
	}
	return out
}

// Every group is wired; the switches decide what is offered and callable.
func TestGroupsSwitchToolsAtRuntime(t *testing.T) {
	g := Groups{}
	tl := fixtureTools().WithTasks(workFixture()).WithTaskWriter(newFakeWriter(), nil).
		WithGraphWriter(&fakeGraphWriter{}).
		WithGroups(func() Groups { return g })

	tests := []struct {
		name    string
		groups  Groups
		want    []string
		notWant []string
	}{
		{"all off: the graph tools only", Groups{}, []string{"graph_whoami"}, []string{"list_work_tasks", "create_work_task", "link_document"}},
		{"reads without writes", Groups{WorkTasks: true}, []string{"list_work_tasks"}, []string{"create_work_task"}},
		{"a write switch alone gives nothing", Groups{WorkTasksWrite: true}, nil, []string{"list_work_tasks", "create_work_task"}},
		{"reads and writes", Groups{WorkTasks: true, WorkTasksWrite: true, GraphWrite: true}, []string{"list_work_tasks", "create_work_task", "link_document"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g = tt.groups
			names := toolNames(tl.Definitions())
			for _, n := range tt.want {
				if !slices.Contains(names, n) {
					t.Errorf("%s not offered: %v", n, names)
				}
			}
			for _, n := range tt.notWant {
				if slices.Contains(names, n) {
					t.Errorf("%s offered while off", n)
				}
			}
		})
	}

	g = Groups{}
	if e := tl.Call(context.Background(), "list_work_tasks", nil); e.Error != ErrBadInput {
		t.Fatalf("a switched-off tool was callable: %+v", e)
	}
}

// Materials switched off are gone everywhere: no tools, and no material
// counts in the rows of other tools.
func TestMaterialsSwitch(t *testing.T) {
	g := Groups{WorkTasks: true}
	tl := fixtureTools().WithProjects(projectFixture()).WithMaterials(materialFixture()).WithMaterialWriter(materialFixture()).
		WithGroups(func() Groups { return g })
	ctx := callerCtx("ops@example.com", "Ops")

	names := toolNames(tl.Definitions())
	if slices.Contains(names, "list_materials") || slices.Contains(names, "create_material") {
		t.Fatalf("material tools offered while off: %v", names)
	}
	if counts := tl.projectMaterialCounts(ctx); counts != nil {
		t.Fatalf("material counts read while off: %v", counts)
	}

	g = Groups{Materials: true}
	names = toolNames(tl.Definitions())
	if !slices.Contains(names, "list_materials") || slices.Contains(names, "create_material") {
		t.Fatalf("reads on, writes off: %v", names)
	}
	if counts := tl.projectMaterialCounts(ctx); counts == nil {
		t.Fatal("material counts missing while on")
	}
}

// The guide answers with the asker's rights over text other people wrote, so
// it reads work tasks but never gets a write tool, whatever the switches say.
func TestGuideGetsNoWriteTools(t *testing.T) {
	tl := fixtureTools().WithTasks(workFixture()).WithTaskWriter(newFakeWriter(), nil).
		WithGraphWriter(&fakeGraphWriter{}).
		WithGroups(func() Groups { return Groups{WorkTasks: true, WorkTasksWrite: true, GraphWrite: true} })
	guide := toolNames(tl.GraphOnly().Definitions())
	if !slices.Contains(guide, "list_work_tasks") || !slices.Contains(guide, "get_work_task") {
		t.Errorf("guide lost the work-task reads: %v", guide)
	}
	for _, n := range []string{"create_work_task", "update_work_task", "move_work_task", "comment_work_task", "delete_comment_work_task", "link_document", "set_document_fields"} {
		if slices.Contains(guide, n) {
			t.Errorf("guide offered write tool %s", n)
		}
	}
	if e := tl.GraphOnly().Call(context.Background(), "move_work_task", nil); e.Error != ErrBadInput {
		t.Errorf("guide could call move_work_task: %+v", e)
	}
	if !slices.Contains(toolNames(tl.Definitions()), "move_work_task") {
		t.Error("MCP clients lost move_work_task")
	}
}
