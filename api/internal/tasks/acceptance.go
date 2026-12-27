package tasks

import (
	"reflect"
	"strings"
	"time"
)

// Acceptance — the handover of a task from its author to the people who will
// do it.
//
// The author writes a draft and sends it (draft → awaiting_acceptance). Each
// person named responsible, other than the author and the sender, then either
// accepts it or sends it back with a reason. One return takes the whole task
// back to draft and to its author, who reworks it and sends it again — a new
// round. When the last of them accepts, the task moves on to awaiting_start
// and from then on it is theirs. Until then the author holds it
// (auth.CanManageTask) and the responsible only decide (auth.CanAcceptTask).
//
// A task nobody else is named on skips the step: the author, or a responsible
// sending it themselves, goes straight to awaiting_start as before.
//
// The log is flat and append-only: a round is the run of events after its
// "sent", so no nested array ever needs a positional update.

// AcceptanceEvent is one entry of Task.Acceptance.
type AcceptanceEvent struct {
	Kind   string    `bson:"kind"              json:"kind"`
	Round  int       `bson:"round"             json:"round"`
	By     string    `bson:"by"                json:"by"`
	ByName string    `bson:"by_name,omitempty" json:"byName,omitempty"`
	At     time.Time `bson:"at"                json:"at"`
	// Edited lists what the author changed, on a "sent" that a change in
	// substance opened after someone had already accepted (EditedFields):
	// those acceptances were of a task that no longer exists.
	Edited []string `bson:"edited,omitempty" json:"edited,omitempty"`
	// Reason is one of the Return* codes, on a return only.
	Reason string `bson:"reason,omitempty" json:"reason,omitempty"`
	Note   string `bson:"note,omitempty"   json:"note,omitempty"`
}

// Kinds of AcceptanceEvent.
const (
	AcceptanceSent     = "sent"     // the author handed the task over; opens a round
	AcceptanceAccepted = "accepted" // one person took it
	AcceptanceReturned = "returned" // one person sent it back; closes the round
	AcceptanceRecalled = "recalled" // the author took it back; closes the round
)

// Why a task is sent back. Codes, so the statistics can group them; the
// client labels them.
const (
	ReturnUnclear     = "unclear"      // what is to be done is not clear
	ReturnMissingData = "missing_data" // data, access or materials are missing
	ReturnNoCriteria  = "no_criteria"  // no way to tell the work is done
	ReturnDeadline    = "deadline"     // the deadline can't be met
	ReturnNotMine     = "not_mine"     // not this person's work
	ReturnOther       = "other"
)

// ReturnReasons lists the valid codes in display order.
var ReturnReasons = []string{ReturnUnclear, ReturnMissingData, ReturnNoCriteria, ReturnDeadline, ReturnNotMine, ReturnOther}

// ValidReturnReason reports whether code is one of ReturnReasons.
func ValidReturnReason(code string) bool { return contains(ReturnReasons, code) }

// AcceptanceRound is the number of the latest round, 0 when the task was never
// sent for acceptance.
func (t Task) AcceptanceRound() int {
	n := 0
	for _, e := range t.Acceptance {
		if e.Kind == AcceptanceSent && e.Round > n {
			n = e.Round
		}
	}
	return n
}

// roundSender is who opened the given round.
func (t Task) roundSender(round int) string {
	for _, e := range t.Acceptance {
		if e.Kind == AcceptanceSent && e.Round == round {
			return e.By
		}
	}
	return ""
}

// Acceptors are the people a task sent by sender has to wait for: everyone
// named responsible except its author and the sender, who both stand behind it
// already. Lower-cased, deduplicated, in the order they are named.
func (t Task) Acceptors(sender string) []string {
	skip := map[string]bool{
		strings.ToLower(strings.TrimSpace(t.CreatedBy)): true,
		strings.ToLower(strings.TrimSpace(sender)):      true,
	}
	var out []string
	for _, p := range t.Responsible {
		e := strings.ToLower(strings.TrimSpace(p.Email))
		if e == "" || skip[e] {
			continue
		}
		skip[e] = true
		out = append(out, e)
	}
	return out
}

// NeedsAcceptance reports whether releasing the draft as sender has to go
// through acceptance.
func (t Task) NeedsAcceptance(sender string) bool { return len(t.Acceptors(sender)) > 0 }

// PendingAcceptors are the people the task still waits for in its current
// round: its acceptors, against the responsible named now, minus whoever has
// already accepted. Empty unless the task is awaiting acceptance.
func (t Task) PendingAcceptors() []string {
	if t.Status != StatusAwaitingAcceptance {
		return nil
	}
	round := t.AcceptanceRound()
	accepted := map[string]bool{}
	for _, e := range t.Acceptance {
		if e.Kind == AcceptanceAccepted && e.Round == round {
			accepted[strings.ToLower(e.By)] = true
		}
	}
	var out []string
	for _, e := range t.Acceptors(t.roundSender(round)) {
		if !accepted[e] {
			out = append(out, e)
		}
	}
	return out
}

// AwaitsAcceptanceBy reports whether the task waits for this person to accept
// it. me is a normalized address.
func (t Task) AwaitsAcceptanceBy(me string) bool {
	return me != "" && contains(t.PendingAcceptors(), me)
}

// LastReturn is the return that sent the task back to draft, when the task
// sits in draft because of one — nil once it was sent again or recalled, and
// for a draft that was never sent.
func (t Task) LastReturn() *AcceptanceEvent {
	if t.Status != StatusDraft || len(t.Acceptance) == 0 {
		return nil
	}
	last := t.Acceptance[len(t.Acceptance)-1]
	if last.Kind != AcceptanceReturned {
		return nil
	}
	return &last
}

// ReturnedTo reports whether the task is a draft sent back to this person, its
// author, and so waits for them to rework it. me is a normalized address.
func (t Task) ReturnedTo(me string) bool {
	return me != "" && t.LastReturn() != nil && strings.EqualFold(t.CreatedBy, me)
}

// EditedFields lists what changed between two versions of a task in substance —
// what the people accepting it agreed to: its wording, dates, priority, the
// unpacked how-to and the measures of done. Tags, visibility, colour and the
// like are not the task they took. Field names as the API spells them.
func EditedFields(before, after Task) []string {
	var out []string
	str := func(name, a, b string) {
		if a != b {
			out = append(out, name)
		}
	}
	str("title", before.Title, after.Title)
	str("description", before.Description, after.Description)
	str("why", before.Why, after.Why)
	str("successCriteria", before.SuccessCriteria, after.SuccessCriteria)
	str("priority", before.Priority, after.Priority)
	if !sameTime(before.Deadline, after.Deadline) {
		out = append(out, "deadline")
	}
	if !sameTime(before.StartDate, after.StartDate) {
		out = append(out, "startDate")
	}
	str("howTo", before.HowTo, after.HowTo)
	str("resources", before.Resources, after.Resources)
	str("reportTo", before.ReportTo, after.ReportTo)
	if !reflect.DeepEqual(nonEmpty(before.TargetMetrics), nonEmpty(after.TargetMetrics)) {
		out = append(out, "targetMetrics")
	}
	if !sameCheckpoints(before.Checkpoints, after.Checkpoints) {
		out = append(out, "checkpoints")
	}
	if before.KPIBonus != after.KPIBonus {
		out = append(out, "kpiBonus")
	}
	return out
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func nonEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

// sameCheckpoints compares what was committed to — what and when — not
// whether a checkpoint has been ticked off.
func sameCheckpoints(a, b []Checkpoint) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].What != b[i].What || !a[i].Date.Equal(b[i].Date) {
			return false
		}
	}
	return true
}
