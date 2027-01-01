package mcpserver

import (
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"

	"github.com/ruslan-hut/ops-core/api/internal/legacygraph"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// Tools is the tool set behind the MCP endpoint and the guide engine: the
// 16 graph methods (delegated to wikigraph.Methods), the gated live
// document read, and the opt-in work-task tools.
type Tools struct {
	svc     *wikigraph.Service
	m       *wikigraph.Methods
	baseURL string
	// legacy is the first schema's engine (legacy_tools.go); nil leaves
	// those tools out (tests of the graph tools alone).
	legacy *legacygraph.Tools

	tasks       TaskSource
	taskWriter  TaskWriter
	graphWriter GraphWriter
	projects    ProjectSource
	// projectWriter creates projects (create_project); nil = not offered.
	projectWriter ProjectWriter
	projectMap    projectMapReplay
	// files attaches and lists files (attach_file, list_files); nil = not
	// offered.
	files FileStore
	// directory is the staff directory (find_people, names in person
	// fields); nil = not offered.
	directory PeopleDirectory
	// employees is the 1C employee register (list_employees); nil = not
	// offered.
	employees EmployeeRegister
	// timeReports reads the time report as the caller (time_report); nil =
	// not offered.
	timeReports TimeReports
	// materials reads portal documents (list_materials, get_material);
	// materialWriter writes them. nil = not offered.
	materials      MaterialSource
	materialWriter MaterialWriter
	// audit replays the «Аудит 1С» routes (audit_*); auditAllowed admits a
	// caller to the section. nil audit = not offered.
	audit        AuditBackend
	auditAllowed func(*httpx.Claims) bool
	location     *time.Location // OpsCore time zone for bare-date input
	// groups switches the opt-in tool groups on and off at runtime, read on
	// every listing; nil = every wired group is on.
	groups func() Groups
}

// Groups are the opt-in tool groups an admin switches at runtime. A group
// is offered only when it is both wired and on; a write group only with its
// read group.
type Groups struct {
	WorkTasks      bool
	WorkTasksWrite bool
	Materials      bool
	MaterialsWrite bool
	GraphWrite     bool
}

// WithGroups reads the group switches on every listing, so a change applies
// to the next request.
func (t *Tools) WithGroups(f func() Groups) *Tools {
	t.groups = f
	return t
}

// on returns the switches in force, every group on when none are wired.
func (t *Tools) on() Groups {
	if t.groups == nil {
		return Groups{WorkTasks: true, WorkTasksWrite: true, Materials: true, MaterialsWrite: true, GraphWrite: true}
	}
	g := t.groups()
	g.WorkTasksWrite = g.WorkTasksWrite && g.WorkTasks
	g.MaterialsWrite = g.MaterialsWrite && g.Materials
	return g
}

// workTasksOn / materialsOn: the group is wired and switched on.
func (t *Tools) workTasksOn() bool { return t.tasks != nil && t.on().WorkTasks }
func (t *Tools) materialsOn() bool { return t.materials != nil && t.on().Materials }

// NewTools wires the graph methods over svc. baseURL is the OpsCore origin
// for in-app links in work-task rows.
func NewTools(svc *wikigraph.Service, baseURL string) *Tools {
	return &Tools{svc: svc, m: wikigraph.NewMethods(svc), baseURL: baseURL}
}

// Methods exposes the graph methods (the guide engine's whoami path).
func (t *Tools) Methods() *wikigraph.Methods { return t.m }

// WithTasks enables list_work_tasks / get_work_task. Nil leaves them
// unregistered.
func (t *Tools) WithTasks(src TaskSource) *Tools {
	t.tasks = src
	return t
}

// WithTaskWriter enables the work-task write tools; loc is the OpsCore time
// zone a bare YYYY-MM-DD date is read in. Nil w leaves them unregistered.
func (t *Tools) WithTaskWriter(w TaskWriter, loc *time.Location) *Tools {
	t.taskWriter = w
	t.location = loc
	return t
}
