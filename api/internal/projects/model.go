// Package projects implements the "manual playbook-run" — a user-built
// container that groups several tasks under one umbrella without a
// pre-baked playbook template. Tasks land here either by explicitly
// picking a project at create time or by being patched into one
// later; deleting a project clears the back-references but does not
// delete the tasks.
//
// This sits next to playbooks/ on purpose: Playbooks are reusable
// step templates that fan out into PlaybookRuns at instantiate time,
// while Projects are ad-hoc collections — same UX shape, different
// authoring path. Future Gantt / dependency work lives across both.
package projects

import (
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Project is a user-built grouping of tasks. Stage-1 keeps it
// deliberately minimal: name + optional description + optional
// start/end span + status. No steps schema; no defaults inherited by
// linked tasks. Editing the project later doesn't touch the
// already-linked tasks (matches PlaybookRun's "snapshot" semantics), with one
// exception: its access, which its tasks follow (Access, Restricted).
type Project struct {
	ID string `bson:"_id" json:"id"`
	// Slug is the project's stable handle — the repository name for a
	// product — that tasks and tools link by. Set at create, never changed
	// (a rename would break every reference to it); unique regardless of
	// case through SlugKey. Name is free text for people and may change.
	Slug    string `bson:"slug,omitempty"     json:"slug,omitempty"`
	SlugKey string `bson:"slug_key,omitempty" json:"-"`
	Name    string `bson:"name"               json:"name"`
	// Kind splits projects in two (KindProduct / KindInitiative). A product
	// is a standing system — a service, an app — that never completes: it
	// has no dates, success criteria, KPI or target metrics, and its status
	// is active or archived. An initiative is a piece of work with a goal
	// and an end, optionally inside a product (ParentID). Projects written
	// before the split are initiatives (MigrateKind).
	Kind string `bson:"kind" json:"kind"`
	// ParentID is the product an initiative belongs to. Empty for products
	// and for initiatives that stand alone.
	ParentID string `bson:"parent_id,omitempty" json:"parentId,omitempty"`
	// Links — where the thing lives: repository, production, docs. Any
	// project may carry them; they matter most for a product.
	Links       []Link `bson:"links,omitempty" json:"links,omitempty"`
	Description string `bson:"description,omitempty" json:"description,omitempty"`
	// Why / SuccessCriteria mirror the task fields — a project states
	// its purpose and definition-of-done the same way a task does
	// (COO spec: Навіщо / Критерій успіху on the project form).
	Why             string `bson:"why,omitempty"              json:"why,omitempty"`
	SuccessCriteria string `bson:"success_criteria,omitempty" json:"successCriteria,omitempty"`
	// Responsible / Participants — same shape as on tasks. Responsible
	// leads the project; participants are involved/visibility-only.
	Responsible  []Person `bson:"responsible,omitempty" json:"responsible,omitempty"`
	Participants []Person `bson:"participants,omitempty" json:"participants,omitempty"`
	// Tags — free-text grouping labels, same as tasks.
	Tags []string `bson:"tags,omitempty" json:"tags,omitempty"`
	// KPIBonus — optional bonus tied to project completion, mirrors
	// tasks.KPIBonus. Currency-agnostic; payout policy lives elsewhere.
	KPIBonus float64 `bson:"kpi_bonus,omitempty" json:"kpiBonus,omitempty"`
	// TargetMetrics — zero or more quantitative goals for the project
	// (e.g. "Conversion rate" 5.2 "%", "AOV" 1200 "UAH"). Mirrors
	// tasks.TargetMetric; multi-KPI per COO spec. Legacy single
	// `target_metric` documents are lifted into this array at boot by
	// mongox.MigrateTargetMetrics.
	TargetMetrics []TargetMetric `bson:"target_metrics,omitempty" json:"targetMetrics,omitempty"`
	// Color marks the project with one of tasks.Colors, and every task filed
	// under it wears the same mark (the client resolves it from the project —
	// nothing is denormalised onto the tasks, since no gate reads it). Empty
	// is unmarked.
	Color string `bson:"color,omitempty" json:"color,omitempty"`
	// Priority mirrors tasks.Priority (low|medium|high|critical). Optional
	// planning hint on the project itself; defaults to medium on create.
	Priority string `bson:"priority,omitempty" json:"priority,omitempty"`
	// ProcessMacro / ProcessName place the project in the process map
	// (COO spec: a project states which Процес it belongs to). These are
	// descriptive labels only — unlike tasks, projects don't drive
	// zone-permission checks off them (project authority stays
	// creator/admin), so we store the chosen codes without resolving an
	// OwnerMacroRole.
	ProcessMacro string `bson:"process_macro,omitempty" json:"processMacro,omitempty"`
	ProcessName  string `bson:"process_name,omitempty"  json:"processName,omitempty"`
	// OwnerUnitID is the project's department in the 1C org structure: its
	// chief edits the project (CanEdit), and tasks filed under it inherit it.
	// Chosen in the form by an admin or a chief (tasks.CanRouteTo), else the
	// unit of the first responsible or the author (tasks.DefaultUnit). Older
	// projects got it from ProcessMacro (role migration) or from the free-text
	// Department (MigrateDepartmentUnits).
	OwnerUnitID string `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	// Visibility is the widest its tasks may read at: "chiefs" or "all"
	// (auth.Visibility*), empty for the department rule. A task with no level
	// of its own inherits it and may narrow it, never exceed it
	// (auth.EffectiveVisibility). Copied onto the tasks as
	// tasks.Task.ProjectVisibility. Only the creator or an admin may change it.
	Visibility string `bson:"visibility,omitempty" json:"visibility,omitempty"`
	// Restricted closes the project to its circle (auth.ProjectZone.Circle) and
	// system admins: everyone else gets 404, and its tasks read by the circle
	// alone, whatever a task says of itself. Only the creator or an admin may
	// change it. An initiative under a closed product is closed too.
	Restricted bool `bson:"restricted,omitempty" json:"restricted,omitempty"`
	// StartDate / EndDate are optional planning hints — the calendar
	// and Gantt views read them when present, but the tasks within a
	// project keep their own independent deadlines.
	StartDate *time.Time `bson:"start_date,omitempty" json:"startDate,omitempty"`
	EndDate   *time.Time `bson:"end_date,omitempty"   json:"endDate,omitempty"`
	// Direction is a free label saying where the project is headed, up to
	// maxDirection characters. An initiative without one shows its product's —
	// resolved by whoever displays it, never copied. Not a knowledge-graph
	// direction (graph_directions).
	Direction string `bson:"direction,omitempty" json:"direction,omitempty"`
	// Mode is how the project is being run (Mode*), beside its status. Empty is
	// the ordinary mode.
	Mode string `bson:"mode,omitempty" json:"mode,omitempty"`
	// RetireOn is when a retiring project goes away. Only with ModeRetiring;
	// leaving that mode clears it.
	RetireOn *time.Time `bson:"retire_on,omitempty" json:"retireOn,omitempty"`
	// Milestones change only through their own routes (milestones.go), one
	// element at a time.
	Milestones []Milestone `bson:"milestones,omitempty" json:"milestones,omitempty"`
	// Department — legacy free-text label, superseded by OwnerUnitID (the
	// list filters by unit now). Kept so values MigrateDepartmentUnits could
	// not match to a unit stay visible; still written by the Notion import.
	Department string `bson:"department,omitempty" json:"department,omitempty"`
	// Status mirrors PlaybookRun semantics so the UI can reuse the
	// run-detail header pattern verbatim.
	Status    string    `bson:"status"     json:"status"`
	CreatedBy string    `bson:"created_by" json:"createdBy"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// Zone is the project's access surface for the auth helpers.
func (p Project) Zone() auth.ProjectZone {
	return auth.ProjectZone{
		CreatedBy:    p.CreatedBy,
		Responsible:  personEmails(p.Responsible),
		Participants: personEmails(p.Participants),
		UnitID:       p.OwnerUnitID,
		Restricted:   p.Restricted,
	}
}

// Access is what the project's tasks copy from it.
func (p Project) Access() tasks.ProjectAccess {
	z := p.Zone()
	return tasks.ProjectAccess{Visibility: p.Visibility, Restricted: p.Restricted, People: z.Circle(), Leads: z.Leads()}
}

func personEmails(ps []Person) []string {
	out := make([]string, 0, len(ps))
	for _, person := range ps {
		out = append(out, person.Email)
	}
	return out
}

// Link is one labelled URL on a project.
type Link struct {
	Label string `bson:"label" json:"label"`
	URL   string `bson:"url"   json:"url"`
}

const (
	KindProduct    = "product"
	KindInitiative = "initiative"
)

// ValidKind reports whether k is one of the two project kinds.
func ValidKind(k string) bool { return k == KindProduct || k == KindInitiative }

// Person is a {email, name} pair, mirroring tasks.Person without
// importing the tasks package (keeps the model dependency-free).
type Person struct {
	Email string `bson:"email" json:"email"`
	Name  string `bson:"name"  json:"name,omitempty"`
}

// TargetMetric is the project-level quantitative goal — mirrors
// tasks.TargetMetric but lives here so the projects package stays
// dependency-free.
type TargetMetric struct {
	Name  string  `bson:"name"  json:"name"`
	Value float64 `bson:"value" json:"value"`
	Unit  string  `bson:"unit"  json:"unit"`
}

const (
	StatusActive    = "active"
	StatusCompleted = "completed"
	StatusArchived  = "archived"
)

// ValidStatus reports whether s is one of the three project-status
// values. Used by create + patch to reject malformed clients.
func ValidStatus(s string) bool {
	return s == StatusActive || s == StatusCompleted || s == StatusArchived
}

// ValidStatusFor narrows ValidStatus by kind: a product never completes.
func ValidStatusFor(kind, s string) bool {
	if kind == KindProduct && s == StatusCompleted {
		return false
	}
	return ValidStatus(s)
}

// Priority values mirror tasks.Priority so the client can reuse the
// same chip palette and display table.
const (
	PriorityLow      = "low"
	PriorityMedium   = "medium"
	PriorityHigh     = "high"
	PriorityCritical = "critical"
)

// ValidPriority reports whether s is one of the four priority values.
func ValidPriority(s string) bool {
	switch s {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
		return true
	}
	return false
}
