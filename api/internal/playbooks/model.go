package playbooks

import (
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Playbook is a reusable multi-step project template. Steps carry relative
// offsets so the same template can be instantiated against any start date.
type Playbook struct {
	ID          string         `bson:"_id"         json:"id"`
	Name        string         `bson:"name"        json:"name"`
	Description string         `bson:"description" json:"description,omitempty"`
	Steps       []PlaybookStep `bson:"steps"       json:"steps"`
	Archived    bool           `bson:"archived"    json:"archived"`
	CreatedBy   string         `bson:"created_by"  json:"createdBy"`
	CreatedAt   time.Time      `bson:"created_at"  json:"createdAt"`
	UpdatedAt   time.Time      `bson:"updated_at"  json:"updatedAt"`
}

// PlaybookStep is one work item within a Playbook. Deadlines are derived from
// PlaybookRun.StartDate: deadline = startDate + OffsetDays + DurationDays.
// DurationDays == 0 means a milestone (point-in-time, not a span).
//
// DefaultResponsible is the "saved assignment template" — the person who
// usually does this step. At instantiate time it's used as the responsible
// for the spawned task unless the launcher overrides via the
// per-role assignments map. Editing the playbook later doesn't touch
// already-launched runs.
type PlaybookStep struct {
	ID                 string        `bson:"id"                  json:"id"`
	Title              string        `bson:"title"               json:"title"`
	Description        string        `bson:"description"         json:"description,omitempty"`
	OffsetDays         int           `bson:"offset_days"         json:"offsetDays"`
	DurationDays       int           `bson:"duration_days"       json:"durationDays"`
	OwnerRole          string        `bson:"owner_role"          json:"ownerRole,omitempty"`
	OwnerUnitID        string        `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	DefaultResponsible *tasks.Person `bson:"default_responsible,omitempty" json:"defaultResponsible,omitempty"`
	Priority           string        `bson:"priority"            json:"priority"`
	DependsOn          []string      `bson:"depends_on"          json:"dependsOn,omitempty"` // step IDs
	Order              int           `bson:"order"               json:"order"`
}

// PlaybookRun is an active execution of a Playbook. One run → N tasks (one per step).
type PlaybookRun struct {
	// Internal launch definition, never include it in list or broadcast payloads.
	LaunchSteps  []LaunchStep `bson:"launch_steps,omitempty" json:"-"`
	ID           string       `bson:"_id"           json:"id"`
	PlaybookID   string       `bson:"playbook_id"   json:"playbookId"`
	PlaybookName string       `bson:"playbook_name" json:"playbookName"` // snapshot at instantiate
	Name         string       `bson:"name"          json:"name"`
	StartDate    time.Time    `bson:"start_date"    json:"startDate"`
	Status       string       `bson:"status"        json:"status"`
	TaskCount    int          `bson:"task_count"    json:"taskCount"`
	CreatedBy    string       `bson:"created_by"    json:"createdBy"`
	CreatedAt    time.Time    `bson:"created_at"    json:"createdAt"`
	UpdatedAt    time.Time    `bson:"updated_at"    json:"updatedAt"`
}

const (
	RunStatusActive    = "active"
	RunStatusCompleted = "completed"
	RunStatusCancelled = "cancelled"
)

// LaunchStep stores only the template fields needed for the run, without
// descriptions or default assignees. Live task data still requires CanView.
type LaunchStep struct {
	ID           string   `bson:"id"`
	Title        string   `bson:"title"`
	OffsetDays   int      `bson:"offset_days"`
	DurationDays int      `bson:"duration_days"`
	OwnerRole    string   `bson:"owner_role,omitempty"`
	OwnerUnitID  string   `bson:"owner_unit_id,omitempty"`
	DependsOn    []string `bson:"depends_on,omitempty"`
}
