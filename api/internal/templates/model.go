package templates

import "time"

// Template mirrors the legacy `templates` shape so a task can be cloned from
// a saved template on the create-task form.
type Template struct {
	ID           string `bson:"_id"           json:"id"`
	Name         string `bson:"name"          json:"name"`
	ProcessName  string `bson:"process_name"  json:"processName,omitempty"`
	ProcessMacro string `bson:"process_macro" json:"processMacro,omitempty"`
	OwnerRole    string `bson:"owner_role"    json:"ownerRole,omitempty"`
	// OwnerUnitID — org unit backfilled from OwnerRole (or from the macro
	// owner when the template carries only a macro) by the role migration.
	OwnerUnitID string    `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	Priority    string    `bson:"priority"      json:"priority"`
	Description string    `bson:"description"   json:"description,omitempty"`
	Steps       []string  `bson:"steps"         json:"steps"`
	CreatedBy   string    `bson:"created_by"    json:"createdBy"`
	CreatedAt   time.Time `bson:"created_at"    json:"createdAt"`
}

// normalize fills the slices a client iterates. Templates saved without steps
// were stored as BSON null, and `"steps": null` crashed the Library table.
func (t *Template) normalize() {
	if t.Steps == nil {
		t.Steps = []string{}
	}
}
