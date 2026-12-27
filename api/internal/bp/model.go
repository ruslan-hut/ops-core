package bp

import "time"

// BusinessProcess mirrors the legacy BP shape. Score is computed server-side
// as the count of non-empty "7-point checklist" fields and a BP cannot move
// to "done" until score == 7.
type BusinessProcess struct {
	ID          string `bson:"_id"           json:"id"`
	Title       string `bson:"title"         json:"title"`
	Description string `bson:"description"   json:"description"`
	Trigger     string `bson:"trigger"       json:"trigger"`
	Steps       string `bson:"steps"         json:"steps"`
	// OwnerUnitIDs are the org units that own this process, backfilled by the
	// role-migration apply step.
	//
	// A list, not a single id: real processes cross departments (pricing is
	// owned jointly by product and finance), and recording one owner where
	// there are two makes the map lie about who to ask. Every listed unit's
	// chief has full authority — there's no primary for permission purposes.
	OwnerUnitIDs  []string  `bson:"owner_unit_ids,omitempty" json:"ownerUnitIds,omitempty"`
	ControlMethod string    `bson:"control_method" json:"controlMethod"`
	Consequences  string    `bson:"consequences"  json:"consequences"`
	ArtifactURL   string    `bson:"artifact_url"  json:"artifactUrl"`
	Status        string    `bson:"status"        json:"status"`
	Score         int       `bson:"score"         json:"score"`
	MacroProcess  string    `bson:"macro_process" json:"macroProcess,omitempty"`
	CreatedBy     string    `bson:"created_by"    json:"createdBy"`
	CreatedAt     time.Time `bson:"created_at"    json:"createdAt"`
	UpdatedAt     time.Time `bson:"updated_at"    json:"updatedAt"`

	// Liveness review (TZ §3.2.2). Populated when the BP transitions to
	// "done"; cleared if it leaves "done". `next_review_at` drives the
	// daily cron and the dashboard widget.
	LastReviewAt     *time.Time `bson:"last_review_at,omitempty"     json:"lastReviewAt,omitempty"`
	NextReviewAt     *time.Time `bson:"next_review_at,omitempty"     json:"nextReviewAt,omitempty"`
	NotifiedReviewAt *time.Time `bson:"notified_review_at,omitempty" json:"-"`
}

// ReviewInterval is how long a BP marked "done" stays green before we ask
// the owner to re-confirm it's still in use.
const ReviewInterval = 30 * 24 * time.Hour

// Review is one row in the bp_reviews collection — an audit trail of every
// 30-day liveness check and what the reviewer answered.
type Review struct {
	ID         string    `bson:"_id"          json:"id"`
	BpID       string    `bson:"bp_id"        json:"bpId"`
	IsAlive    bool      `bson:"is_alive"     json:"isAlive"`
	Notes      string    `bson:"notes"        json:"notes"`
	ReviewedBy string    `bson:"reviewed_by"  json:"reviewedBy"`
	ReviewedAt time.Time `bson:"reviewed_at"  json:"reviewedAt"`
}

const (
	StatusDraft      = "draft"
	StatusInProgress = "in_progress"
	StatusDone       = "done"
	StatusArchived   = "archived"
)

// ComputeScore returns the number of non-empty 7-point checklist fields.
// Must be kept in sync with the checklist displayed in the UI.
func ComputeScore(b BusinessProcess) int {
	n := 0
	if b.Description != "" {
		n++
	}
	if b.Trigger != "" {
		n++
	}
	if b.Steps != "" {
		n++
	}
	// "Who owns this" is one of the seven points. It used to be satisfied by a
	// process-role code; now by at least one owning unit — the same question,
	// answered against the real org chart instead of a functional label.
	if len(b.OwnerUnitIDs) > 0 {
		n++
	}
	if b.ControlMethod != "" {
		n++
	}
	if b.Consequences != "" {
		n++
	}
	if b.ArtifactURL != "" {
		n++
	}
	return n
}

var transitions = map[string][]string{
	StatusDraft:      {StatusInProgress, StatusArchived},
	StatusInProgress: {StatusDraft, StatusDone, StatusArchived},
	StatusDone:       {StatusInProgress, StatusArchived},
	StatusArchived:   {StatusDraft},
}

func ValidStatus(s string) bool {
	_, ok := transitions[s]
	return ok
}

func CanMove(from, to string) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}
