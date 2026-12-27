package dashboard

import (
	"github.com/ruslan-hut/ops-core/api/internal/bp"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Dashboard is the single bundle returned by GET /api/v1/dashboard.
// Shape is tuned for a 1–2 screen landing page rather than deep analytics.
type Dashboard struct {
	Totals            Totals               `json:"totals"`
	CompletionRate    float64              `json:"completionRate"`    // 0..1
	UpcomingDeadlines []tasks.Task         `json:"upcomingDeadlines"` // up to 6
	ByUnit            []UnitCount          `json:"byUnit"`
	BPsNeedingReview  []bp.BusinessProcess `json:"bpsNeedingReview"` // up to 6, soonest-overdue first
	RecentLearnings   []LearningEntry      `json:"recentLearnings"`  // up to 5, newest-first (Phase L3)
	BPCandidates      []bp.Candidate       `json:"bpCandidates"`     // up to 5, newest-first (Phase L4); only populated for admin/manager
}

// LearningEntry is one row in the "lessons from closed work" feed surfaced on
// the dashboard. Sourced from Task.LearningNote captured at close time.
type LearningEntry struct {
	TaskID    string `json:"taskId"`
	TaskTitle string `json:"taskTitle"`
	Note      string `json:"note"`
	By        string `json:"by"`
	At        string `json:"at"` // RFC3339; using string so the JSON shape is stable when learning_at is missing
}

type Totals struct {
	Total    int `json:"total"` // non-archived
	Done     int `json:"done"`
	Overdue  int `json:"overdue"`
	Blocked  int `json:"blocked"`
	InReview int `json:"inReview"`
	Backlog  int `json:"backlog"`
}

// UnitCount is the per-department workload breakdown. UnitID rather than a
// name: the client already loads the unit list (GET /org/units) to label ids it
// gets elsewhere, and an empty id is the "no owning department" bucket.
type UnitCount struct {
	UnitID  string `json:"unitId"`
	Open    int    `json:"open"` // non-done, non-archived
	Done    int    `json:"done"`
	Overdue int    `json:"overdue"`
}
