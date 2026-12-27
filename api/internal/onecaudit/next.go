package onecaudit

import (
	"cmp"
	"slices"
	"strconv"
)

// Step kinds the agent is sent to do.
const (
	StepCheck       = "check"
	StepConclusions = "stage6"
	StepIdle        = "idle"
)

// StageStep names the step that writes the report of a stage 0–4.
func StageStep(stage int) string { return "stage" + strconv.Itoa(stage) }

// Step is the next piece of work.
type Step struct {
	Kind     string `json:"kind"`
	ObjectID string `json:"objectId,omitempty"`
	Object   string `json:"object,omitempty"` // the object's key
	CheckID  string `json:"checkId,omitempty"`
}

// QueueItem is an object with the checks NextStep weighs: the approved ones
// not yet run.
type QueueItem struct {
	Object  Object
	Pending []Check
}

// NextStep picks the next piece of work, in this order:
//
//  1. an approved check not yet run, of an object in checking — highest
//     owner priority first, then the agent's, then the plan's order;
//  2. the conclusions of an object in checking with no such check left;
//  3. the next stage 0–3 of an object being studied, or its plan (stage 4)
//     once 0–3 are written;
//  4. stage 0 of the next object in the queue.
//
// Objects are taken by queue priority, then age. An object waiting for the
// owner (plan or conclusions) is passed over, so the agent studies the next
// one meanwhile.
func NextStep(items []QueueItem) Step {
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b QueueItem) int {
		return cmp.Or(cmp.Compare(a.Object.Priority, b.Object.Priority),
			a.Object.CreatedAt.Compare(b.Object.CreatedAt), cmp.Compare(a.Object.Key, b.Object.Key))
	})
	step := func(o Object, kind string) Step {
		return Step{Kind: kind, ObjectID: o.ID, Object: o.Key}
	}
	for _, it := range items {
		if it.Object.Status != StatusChecking {
			continue
		}
		var best *Check
		for i := range it.Pending {
			c := &it.Pending[i]
			if c.Status != CheckApproved {
				continue
			}
			if best == nil || cmp.Or(
				cmp.Compare(c.EffectivePriority(), best.EffectivePriority()),
				cmp.Compare(agentRank(*c), agentRank(*best)),
				cmp.Compare(c.N, best.N)) < 0 {
				best = c
			}
		}
		if best != nil {
			s := step(it.Object, StepCheck)
			s.CheckID = best.ID
			return s
		}
	}
	for _, it := range items {
		if it.Object.Status == StatusChecking {
			return step(it.Object, StepConclusions)
		}
	}
	for _, it := range items {
		if it.Object.Status != StatusStudying {
			continue
		}
		for stage := StageMakeUp; stage <= StagePlan; stage++ {
			if !it.Object.HasStage(stage) {
				return step(it.Object, StageStep(stage))
			}
		}
		// Every report is written but no check was proposed: the plan step
		// is what proposes them.
		return step(it.Object, StageStep(StagePlan))
	}
	for _, it := range items {
		if it.Object.Status == StatusQueued {
			return step(it.Object, StageStep(StageMakeUp))
		}
	}
	return Step{Kind: StepIdle}
}

// agentRank orders the agent's own priority, unset last.
func agentRank(c Check) int {
	if c.AgentPriority <= 0 {
		return 1 << 30
	}
	return c.AgentPriority
}
