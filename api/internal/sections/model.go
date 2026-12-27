package sections

import "time"

// Rule is who may open a section: everyone placed in one of UnitIDs or any
// unit beneath them, plus the people in UserIDs. The _id is the section key.
type Rule struct {
	Key       string    `bson:"_id"                  json:"key"`
	UnitIDs   []string  `bson:"unit_ids"             json:"unitIds"`
	UserIDs   []string  `bson:"user_ids"             json:"userIds"`
	UpdatedAt time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy string    `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// Change is one journal row: what an admin added to or removed from a rule.
// Rows are only ever added.
type Change struct {
	At           time.Time `bson:"at"                      json:"at"`
	Actor        string    `bson:"actor"                   json:"actor"`
	Section      string    `bson:"section"                 json:"section"`
	AddedUnits   []string  `bson:"added_units,omitempty"   json:"addedUnits,omitempty"`
	RemovedUnits []string  `bson:"removed_units,omitempty" json:"removedUnits,omitempty"`
	AddedUsers   []string  `bson:"added_users,omitempty"   json:"addedUsers,omitempty"`
	RemovedUsers []string  `bson:"removed_users,omitempty" json:"removedUsers,omitempty"`
}

// Empty reports whether the change changed nothing.
func (c Change) Empty() bool {
	return len(c.AddedUnits)+len(c.RemovedUnits)+len(c.AddedUsers)+len(c.RemovedUsers) == 0
}
