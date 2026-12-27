package vacations

import "time"

// Request is one vacation request stored in the `vacation_requests`
// collection. The shape covers paid annual leave (default), unpaid leave
// (`AtOwnExpense=true`), and — once H2.3 lands — short sick days, which
// reuse the same approval pipeline with a different quota.
//
// Lifecycle:
//
//	pending  → approved   (approver clicks accept)
//	pending  → rejected   (approver clicks reject)
//	pending  → cancelled  (author cancels their own request)
//	approved → cancelled  (rare; only if start date is still in the future)
//
// Approved + cancelled-future-dated requests count against the balance
// (used-this-year) so two overlapping requests can't slip through.
type Request struct {
	ID string `bson:"_id" json:"id"`

	// UserEmail / UserName — who's going on vacation. Snapshotted so the
	// list view doesn't have to join against `users` for every row, and
	// rows survive an email change without re-stitching.
	UserEmail string `bson:"user_email" json:"userEmail"`
	UserName  string `bson:"user_name"  json:"userName"`

	// StartDate / EndDate — first and last day, inclusive. Day-precision
	// (UTC midnight). Days counts both endpoints (a one-day vacation has
	// Start == End and Days == 1).
	StartDate time.Time `bson:"start_date" json:"startDate"`
	EndDate   time.Time `bson:"end_date"   json:"endDate"`
	Days      int       `bson:"days"       json:"days"`

	// AtOwnExpense — unpaid leave quota (10 working days/year). Doesn't draw from the paid
	// balance; doesn't need the 6-month gate.
	AtOwnExpense bool `bson:"at_own_expense" json:"atOwnExpense"`

	// Notes — employee's free-text reason / context. Optional.
	Notes string `bson:"notes,omitempty" json:"notes,omitempty"`

	// Status — see lifecycle above.
	Status string `bson:"status" json:"status"`

	// ApproverEmail — who's expected to decide. Defaults to the user's
	// `manager_email`; system admin can act as approver for anyone.
	ApproverEmail string     `bson:"approver_email,omitempty" json:"approverEmail,omitempty"`
	ApproverName  string     `bson:"approver_name,omitempty"  json:"approverName,omitempty"`
	DecidedAt     *time.Time `bson:"decided_at,omitempty"     json:"decidedAt,omitempty"`
	DecisionNote  string     `bson:"decision_note,omitempty"  json:"decisionNote,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// Lifecycle status values.
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"
)

// ValidStatus reports whether s is one of the known status strings.
func ValidStatus(s string) bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// CountsAgainstBalance reports whether a request in this status should
// reduce the user's available days. Approved is the obvious yes; pending
// also counts so two overlapping submissions can't both fit. Rejected and
// cancelled don't.
func CountsAgainstBalance(status string) bool {
	return status == StatusPending || status == StatusApproved
}

// CountsAsPaid reports whether a request consumes the paid annual quota
// (vs. the unpaid 10-day quota or sick days). H2.3 will add a sick-day
// type; for now it's the inverse of AtOwnExpense.
func (r Request) CountsAsPaid() bool { return !r.AtOwnExpense }

// CalendarDays counts inclusive calendar days between start and end. Both
// endpoints are stored at UTC midnight, so the difference plus one gives
// the human-natural count (a Mon-Wed vacation is 3 days, not 2).
func CalendarDays(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	endDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	return int(endDay.Sub(startDay)/(24*time.Hour)) + 1
}
