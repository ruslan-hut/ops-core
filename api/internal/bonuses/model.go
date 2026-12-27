// Package bonuses records cross-functional bonus payouts that fire when a
// task with `kpi_bonus > 0` reaches `done`. Modelled after the Meta-style
// "cross-functional impact" multiplier: a task touched by multiple
// process-role zones earns a higher payout per responsible than a
// single-zone task, recognising the coordination tax of cross-team work.
//
// Multiplier table:
//
//	1 distinct zone  → ×1.0
//	2 distinct zones → ×1.25
//	3+ zones         → ×1.5
//
// "Distinct zone" = unique `processRoles` set across the task's
// `responsible[]`. People without a process role contribute zero to the
// zone count (they're employees, not zone owners).
//
// Per-person effective bonus = (task.kpiBonus / len(responsible)) × multiplier.
// Splitting the base prevents the company's payout from scaling with team
// size while still rewarding each contributor for the cross-team work.
//
// Records are written once per (task, responsible person) at close-time
// and never updated — re-opening + re-closing a task creates a new
// snapshot.
package bonuses

import "time"

// Record is one row in the `bonus_records` collection. Each represents
// "person X earned $Y for closing task Z on date D".
type Record struct {
	ID string `bson:"_id" json:"id"`

	// TaskID + TaskTitle — back-reference + snapshot for display.
	TaskID    string `bson:"task_id"    json:"taskId"`
	TaskTitle string `bson:"task_title" json:"taskTitle"`

	// UserEmail / UserName — recipient. Snapshotted so the records list
	// renders without joining users on every read.
	UserEmail string `bson:"user_email" json:"userEmail"`
	UserName  string `bson:"user_name"  json:"userName"`

	// BaseBonus — the value of `task.kpi_bonus` at the time of close.
	// SharedAmong — len(responsible) at close-time. Effective per person
	// is (BaseBonus / SharedAmong) × Multiplier.
	BaseBonus   float64 `bson:"base_bonus"   json:"baseBonus"`
	SharedAmong int     `bson:"shared_among" json:"sharedAmong"`

	// Multiplier — 1.0 / 1.25 / 1.5 (see package doc).
	Multiplier float64 `bson:"multiplier" json:"multiplier"`

	// Effective — actual payout for this person. Always
	// floor((BaseBonus / SharedAmong) × Multiplier × 100) / 100 so the
	// stored amount is whole-cent precision; the breakdown view sums
	// them without floating-point drift.
	Effective float64 `bson:"effective" json:"effective"`

	// Zones — sorted list of distinct process-role codes that drove the
	// multiplier. Empty when no responsible had a process role (multiplier
	// stays 1.0). Useful for the breakdown UI.
	Zones []string `bson:"zones" json:"zones"`

	// Period — "YYYY-MM" of EarnedAt. Pre-computed so the index can do
	// {user_email, period} prefix lookup for the monthly view.
	Period   string    `bson:"period"    json:"period"`
	EarnedAt time.Time `bson:"earned_at" json:"earnedAt"`
}

// Multiplier maps a distinct-zone count to the cross-functional multiplier
// per the table in the package doc. Exposed so analytics / tests can
// re-use the same constants without duplicating the policy.
func Multiplier(distinctZones int) float64 {
	switch {
	case distinctZones >= 3:
		return 1.5
	case distinctZones == 2:
		return 1.25
	default:
		return 1.0
	}
}
