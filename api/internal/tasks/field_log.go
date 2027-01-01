package tasks

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Which field a FieldChange is about. The names are the API's.
const (
	FieldTitle           = "title"
	FieldDescription     = "description"
	FieldWhy             = "why"
	FieldSuccessCriteria = "successCriteria"
	FieldPriority        = "priority"
	FieldStartDate       = "startDate"
	FieldTags            = "tags"
	FieldProject         = "project"
	FieldUnit            = "unitId"
	FieldBP              = "linkedBpId"
	FieldDependsOn       = "dependsOn"
)

// FieldTextMax is where the long texts are cut in the log: it records that
// they changed and roughly how, not a second copy of the document.
const FieldTextMax = 500

// loggedFields maps each logged field to its key in a Patch $set and how its
// value reads as text, in the order the rows of one edit are logged.
var loggedFields = []struct {
	field, key string
	long       bool
	text       func(t Task) string
}{
	{FieldTitle, "title", false, func(t Task) string { return t.Title }},
	{FieldDescription, "description", true, func(t Task) string { return t.Description }},
	{FieldWhy, "why", true, func(t Task) string { return t.Why }},
	{FieldSuccessCriteria, "success_criteria", true, func(t Task) string { return t.SuccessCriteria }},
	{FieldPriority, "priority", false, func(t Task) string { return t.Priority }},
	{FieldStartDate, "start_date", false, func(t Task) string { return timeText(t.StartDate) }},
	{FieldTags, "tags", false, func(t Task) string { return strings.Join(t.Tags, ", ") }},
	{FieldProject, "linked_project_id", false, func(t Task) string { return t.LinkedProjectID }},
	{FieldUnit, "unit_id", false, func(t Task) string { return t.UnitID }},
	{FieldBP, "linked_bp_id", false, func(t Task) string { return t.LinkedBpID }},
	{FieldDependsOn, "depends_on", false, func(t Task) string { return dependencyText(t.DependsOn) }},
}

func dependencyText(ids []string) string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return strings.Join(slices.Compact(ids), ", ")
}

// MarshalJSON keeps historical dependency IDs out of shared task payloads.
// Only a caller-scoped read can disclose them.
func (ch FieldChange) MarshalJSON() ([]byte, error) {
	type change FieldChange
	if ch.Field == FieldDependsOn {
		ch.From, ch.To = "", ""
	}
	return json.Marshal(change(ch))
}

// fieldChanges lists what a pending patch does to the logged fields of t — one
// row per field whose value moves. A value sent back the same (a whole form
// saved) is no row.
func fieldChanges(t Task, set map[string]any, c *httpx.Claims, now time.Time) []FieldChange {
	status, role := changeStamp(c, t)
	var out []FieldChange
	for _, f := range loggedFields {
		v, ok := set[f.key]
		if !ok {
			continue
		}
		from, to := f.text(t), setText(v)
		if f.field == FieldDependsOn {
			ids, _ := v.([]string)
			to = dependencyText(ids)
		}
		if from == to {
			continue
		}
		if f.long {
			from, to = cut(from, FieldTextMax), cut(to, FieldTextMax)
		}
		ch := FieldChange{Field: f.field, From: from, To: to, At: now, Status: status, Role: role}
		if c != nil {
			ch.By, ch.ByName = c.Email, c.Name
		}
		out = append(out, ch)
	}
	return out
}

// changeStamp is what every log row of a change carries besides the change:
// the task's status at the time and the capacity the caller acted in.
func changeStamp(c *httpx.Claims, t Task) (status, role string) {
	return t.Status, auth.EditRole(c, taskZone(t))
}

// setText reads a $set value the way loggedFields reads the stored one.
func setText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []string:
		return strings.Join(x, ", ")
	case time.Time:
		return timeText(&x)
	case *time.Time:
		return timeText(x)
	}
	return ""
}

func timeText(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// cut shortens s to at most n runes, marking the cut.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
