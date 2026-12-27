package analytics

import (
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// PersonAcceptance is how well a person hands work over and how they take it:
// the quality of their task statements as an author, and their decisions on
// tasks handed to them.
type PersonAcceptance struct {
	AsAuthor AcceptanceAsAuthor `json:"asAuthor"`
	AsDoer   AcceptanceAsDoer   `json:"asDoer"`
}

// AcceptanceAsAuthor covers the tasks the person wrote.
type AcceptanceAsAuthor struct {
	// Accepted — their tasks taken by everyone named on them in the window.
	Accepted int `json:"accepted"`
	// FirstPass — of those, accepted in the first round, without a return.
	FirstPass int `json:"firstPass"`
	// Returns — times their tasks were sent back in the window, and why.
	Returns  int            `json:"returns"`
	ByReason map[string]int `json:"byReason"`
}

// AcceptanceAsDoer covers the tasks handed to the person.
type AcceptanceAsDoer struct {
	Accepted int `json:"accepted"` // tasks they accepted in the window
	Returned int `json:"returned"` // tasks they sent back in the window
	// MedianDecisionHours — from a task reaching them to their decision; nil
	// with no decision in the window.
	MedianDecisionHours *float64 `json:"medianDecisionHours,omitempty"`
	// Pending — tasks waiting for their decision right now.
	Pending int `json:"pending"`
}

// acceptanceStats computes PersonAcceptance over all tasks for one person,
// counting events after cutoff.
func acceptanceStats(all []tasks.Task, email string, cutoff time.Time) PersonAcceptance {
	me := strings.ToLower(strings.TrimSpace(email))
	out := PersonAcceptance{AsAuthor: AcceptanceAsAuthor{ByReason: map[string]int{}}}
	var waits []float64
	for _, t := range all {
		if t.AwaitsAcceptanceBy(me) {
			out.AsDoer.Pending++
		}
		if len(t.Acceptance) == 0 {
			continue
		}
		author := strings.EqualFold(t.CreatedBy, me)
		if author && t.AcceptedAt != nil && t.AcceptedAt.After(cutoff) {
			out.AsAuthor.Accepted++
			if t.AcceptanceRound() == 1 {
				out.AsAuthor.FirstPass++
			}
		}
		sent := map[int]time.Time{}
		for _, e := range t.Acceptance {
			if e.Kind == tasks.AcceptanceSent {
				sent[e.Round] = e.At
				continue
			}
			if !e.At.After(cutoff) {
				continue
			}
			if author && e.Kind == tasks.AcceptanceReturned {
				out.AsAuthor.Returns++
				out.AsAuthor.ByReason[e.Reason]++
			}
			if !strings.EqualFold(e.By, me) || (e.Kind != tasks.AcceptanceAccepted && e.Kind != tasks.AcceptanceReturned) {
				continue
			}
			if e.Kind == tasks.AcceptanceAccepted {
				out.AsDoer.Accepted++
			} else {
				out.AsDoer.Returned++
			}
			if at, ok := sent[e.Round]; ok && !e.At.Before(at) {
				waits = append(waits, e.At.Sub(at).Hours())
			}
		}
	}
	if len(waits) > 0 {
		sort.Float64s(waits)
		m := waits[len(waits)/2]
		if len(waits)%2 == 0 {
			m = (waits[len(waits)/2-1] + waits[len(waits)/2]) / 2
		}
		out.AsDoer.MedianDecisionHours = &m
	}
	return out
}
