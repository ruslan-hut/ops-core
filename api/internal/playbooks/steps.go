package playbooks

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// stepValidationError carries a 422-shaped wire response for invalid step lists.
// The handler maps `code` and `msg` directly into the JSON error body.
type stepValidationError struct {
	code string
	msg  string
}

// resolveResponsible picks the right responsible[] for a step at instantiate
// time. Resolution order:
//
//  1. Per-launch assignments[step.roleKey()] — explicit override wins.
//  2. step.DefaultResponsible — the "saved template" attached to the
//     playbook step itself. Skipped when the role-keyed override above
//     was already keyed by the same role and won.
//  3. Run-wide fallback (defaultResponsible from the launch payload).
//  4. Empty slice — task is created with no responsible. The
//     chief over the step's unit sees it on their board and triages from
//     there. This is the "department only" path.
//
// Returns a fresh slice so the caller can mutate freely.
func resolveResponsible(step PlaybookStep, assignments map[string]tasks.Person, fallback *tasks.Person) []tasks.Person {
	if key := step.roleKey(); key != "" {
		if p, ok := assignments[key]; ok && p.Email != "" {
			return []tasks.Person{{Email: p.Email, Name: p.Name}}
		}
	}
	if step.DefaultResponsible != nil && step.DefaultResponsible.Email != "" {
		return []tasks.Person{*step.DefaultResponsible}
	}
	if fallback != nil && fallback.Email != "" {
		return []tasks.Person{{Email: fallback.Email, Name: fallback.Name}}
	}
	return []tasks.Person{}
}

// roleKey is what a step's per-launch assignment is keyed by: the 1C
// position when one is picked, else the legacy process-role code that steps
// written before positions still carry. The client builds its per-role
// picker off the same rule.
func (s PlaybookStep) roleKey() string {
	if s.OwnerUnitID != "" {
		return s.OwnerUnitID
	}
	return s.OwnerRole
}

// validateSteps normalises step IDs / priorities / order AND rejects:
//   - invalid Priority (not in tasks.ValidPriority)
//   - DependsOn referencing a step ID not present in this list (dangling)
//   - DependsOn cycles (DAG enforcement)
//
// Returns the normalised slice on success or a 422-shaped error.
func validateSteps(steps []PlaybookStep) ([]PlaybookStep, *stepValidationError) {
	out := make([]PlaybookStep, len(steps))
	ids := make(map[string]struct{}, len(steps))
	for i, s := range steps {
		if strings.TrimSpace(s.Title) == "" {
			return nil, &stepValidationError{code: "missing_step_title", msg: fmt.Sprintf("step %d needs a title", i+1)}
		}
		if s.OffsetDays < 0 || s.DurationDays < 0 {
			return nil, &stepValidationError{code: "invalid_step_days", msg: fmt.Sprintf("step %d needs non-negative days", i+1)}
		}
		if s.ID == "" {
			s.ID = "ps" + uuid.NewString()
		}
		if _, dup := ids[s.ID]; dup {
			return nil, &stepValidationError{
				code: "duplicate_step_id",
				msg:  fmt.Sprintf("duplicate step id %q", s.ID),
			}
		}
		ids[s.ID] = struct{}{}
		if s.Priority == "" {
			s.Priority = tasks.PriorityMedium
		} else if !tasks.ValidPriority(s.Priority) {
			return nil, &stepValidationError{
				code: "invalid_priority",
				msg:  fmt.Sprintf("step %q has invalid priority %q", s.ID, s.Priority),
			}
		}
		if s.DependsOn == nil {
			s.DependsOn = []string{}
		}
		s.OwnerRole = strings.TrimSpace(s.OwnerRole)
		s.OwnerUnitID = strings.TrimSpace(s.OwnerUnitID)
		s.Order = i
		out[i] = s
	}
	// Pass 2: dangling-ref check (needs the full ID set).
	for _, s := range out {
		for _, dep := range s.DependsOn {
			if _, ok := ids[dep]; !ok {
				return nil, &stepValidationError{
					code: "dangling_dependency",
					msg:  fmt.Sprintf("step %q depends on unknown step %q", s.ID, dep),
				}
			}
			if dep == s.ID {
				return nil, &stepValidationError{
					code: "self_dependency",
					msg:  fmt.Sprintf("step %q depends on itself", s.ID),
				}
			}
		}
	}
	// Pass 3: cycle detection (DFS with white/grey/black colouring).
	if cycle := findCycle(out); cycle != "" {
		return nil, &stepValidationError{
			code: "dependency_cycle",
			msg:  "dependency cycle detected involving step " + cycle,
		}
	}
	return out, nil
}

// findCycle returns the ID of a step participating in a cycle, or "".
func findCycle(steps []PlaybookStep) string {
	const (
		white = 0 // unvisited
		grey  = 1 // on current DFS stack
		black = 2 // fully explored
	)
	colour := make(map[string]int, len(steps))
	deps := make(map[string][]string, len(steps))
	for _, s := range steps {
		deps[s.ID] = s.DependsOn
		colour[s.ID] = white
	}
	var visit func(string) string
	visit = func(id string) string {
		switch colour[id] {
		case grey:
			return id
		case black:
			return ""
		}
		colour[id] = grey
		for _, dep := range deps[id] {
			if hit := visit(dep); hit != "" {
				return hit
			}
		}
		colour[id] = black
		return ""
	}
	for id := range deps {
		if hit := visit(id); hit != "" {
			return hit
		}
	}
	return ""
}
