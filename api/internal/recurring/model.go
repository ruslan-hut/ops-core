package recurring

import (
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Recurring is a recipe that spawns a task on a schedule.
// `LastCreated` stores YYYY-MM-DD of the most recent fire and is compared
// against "today" in the configured TZ to dedupe firings.
type Recurring struct {
	ID              string `bson:"_id"              json:"id"`
	Title           string `bson:"title"            json:"title"`
	Why             string `bson:"why"              json:"why,omitempty"`
	SuccessCriteria string `bson:"success_criteria" json:"successCriteria,omitempty"`
	Description     string `bson:"description"      json:"description,omitempty"`
	ProcessName     string `bson:"process_name"     json:"processName,omitempty"`
	ProcessMacro    string `bson:"process_macro"    json:"processMacro,omitempty"`
	OwnerRole       string `bson:"owner_role"       json:"ownerRole,omitempty"`
	// OwnerUnitID — org unit backfilled from OwnerRole (or the macro owner)
	// by the role migration.
	OwnerUnitID string         `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	OwnerEmail  string         `bson:"owner_email"      json:"ownerEmail,omitempty"`
	Responsible []tasks.Person `bson:"responsible"      json:"responsible"`
	Priority    string         `bson:"priority"         json:"priority"`

	Schedule string `bson:"schedule" json:"schedule"` // daily | weekdays | weekly
	Weekday  int    `bson:"weekday"  json:"weekday"`  // 0=Sunday..6=Saturday (only meaningful when schedule=weekly)
	Time     string `bson:"time"     json:"time"`     // HH:MM, used for new task's deadline

	Steps       []string  `bson:"steps"        json:"steps"`
	Active      bool      `bson:"active"       json:"active"`
	LastCreated string    `bson:"last_created" json:"lastCreated,omitempty"`
	CreatedBy   string    `bson:"created_by"   json:"createdBy"`
	CreatedAt   time.Time `bson:"created_at"   json:"createdAt"`
}

const (
	ScheduleDaily    = "daily"
	ScheduleWeekdays = "weekdays"
	ScheduleWeekly   = "weekly"
)

func ValidSchedule(s string) bool {
	switch s {
	case ScheduleDaily, ScheduleWeekdays, ScheduleWeekly:
		return true
	}
	return false
}

// FiresOn reports whether a recurring should generate a task on the given
// weekday (Go's time.Weekday, 0=Sunday..6=Saturday).
func FiresOn(r Recurring, wd time.Weekday) bool {
	switch r.Schedule {
	case ScheduleDaily:
		return true
	case ScheduleWeekdays:
		return wd != time.Saturday && wd != time.Sunday
	case ScheduleWeekly:
		return int(wd) == r.Weekday
	}
	return false
}
