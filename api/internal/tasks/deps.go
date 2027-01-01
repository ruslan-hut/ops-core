package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type expectedDependenciesKey struct{}

// WithExpectedDependencies makes a replayed PATCH conditional on the list
// used to merge hidden dependencies. A concurrent edit must trigger a retry.
func WithExpectedDependencies(ctx context.Context, ids []string) context.Context {
	return context.WithValue(ctx, expectedDependenciesKey{}, slices.Clone(ids))
}

// depWalkCap bounds the dep-graph traversal so a malformed cycle
// (shouldn't be possible after validation, but defence in depth)
// can't run the goroutine into a wall.
const depWalkCap = 500

// ErrDepCycle / ErrDepSelf / ErrDepMissing are the validation errors
// the handlers turn into 422 codes. Kept in this file so the
// validation logic is testable in isolation.
var (
	ErrDepCycle   = errors.New("dependency cycle")
	ErrDepSelf    = errors.New("task can't depend on itself")
	ErrDepMissing = errors.New("dependency task not found")
)

// cleanDepIDs normalises a raw list: trims, drops empties, dedupes,
// preserves order of first appearance. The pure-text pass; cycle /
// self-ref / existence checks live in validateDepGraph.
func cleanDepIDs(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// validateDepGraph rejects self-references, missing tasks, and any
// cycle that would close once newDeps becomes the dependsOn[] of the
// task identified by ownID. Missing tasks are an outright reject at
// write time — even though the runtime "satisfied if absent" rule is
// lenient, we don't want to let a typo persist. Returns the cleaned
// list (deduped, trimmed) on success.
func validateDepGraph(ctx context.Context, repo *Repo, ownID string, newDeps []string) ([]string, error) {
	cleaned := cleanDepIDs(newDeps)
	for _, dep := range cleaned {
		if dep == ownID {
			return nil, ErrDepSelf
		}
	}
	if len(cleaned) == 0 {
		return cleaned, nil
	}
	// Existence + cycle pass. For each new dep, walk its transitive
	// dependsOn chain; if we ever land on ownID, the new dep would
	// close a cycle. The walk is bounded by depWalkCap to defend
	// against pre-existing bad data.
	visited := map[string]bool{}
	queue := append([]string(nil), cleaned...)
	hops := 0
	for len(queue) > 0 && hops < depWalkCap {
		hops++
		next := queue[0]
		queue = queue[1:]
		if next == ownID {
			return nil, ErrDepCycle
		}
		if visited[next] {
			continue
		}
		visited[next] = true
		t, err := repo.Get(ctx, next)
		if err != nil {
			// A missing transitive dep is tolerated (mid-walk we may
			// hit a deleted task whose chain referenced a now-vanished
			// link). Only the direct-write deps must exist — check
			// that separately below.
			continue
		}
		for _, d := range t.DependsOn {
			if !visited[d] && d != "" {
				queue = append(queue, d)
			}
		}
	}
	// Direct-write existence check: each cleaned id must resolve to a
	// real task at write time. A vanished transitive dep is OK; a
	// vanished direct dep is a typo.
	for _, dep := range cleaned {
		if _, err := repo.Get(ctx, dep); err != nil {
			return nil, ErrDepMissing
		}
	}
	return cleaned, nil
}

// hidesNewDep reports whether a dependency being added points at a task the
// caller can't read. It then answers like a missing one, or the error would say
// which task ids exist. Links already on the task stay: someone may keep editing
// a task whose dependency they can't open.
func hidesNewDep(ctx context.Context, repo *Repo, c *httpx.Claims, deps, had []string) bool {
	for _, id := range deps {
		if slices.Contains(had, id) {
			continue
		}
		t, err := repo.Get(ctx, id)
		if err != nil || !CanView(c, t) {
			return true
		}
	}
	return false
}

// mapDepError translates a dep validation error into the
// (code, message) pair the HTTP handlers want for 422 responses. Lives
// here so the codes stay co-located with the errors that produce them.
func mapDepError(err error) (string, string) {
	switch {
	case errors.Is(err, ErrDepSelf):
		return "self_dependency", "a task can't depend on itself"
	case errors.Is(err, ErrDepCycle):
		return "dep_cycle", "adding this dependency would create a cycle"
	case errors.Is(err, ErrDepMissing):
		return "invalid_dependency", "dependency task not found"
	default:
		return "invalid_dependency", err.Error()
	}
}

// DepsSatisfied reports whether every dep in t.DependsOn is currently
// done|archived. Missing tasks (deleted) count as satisfied — same
// rule the model.go doc-comment promises. Used by the move-to-
// in_progress gate.
func DepsSatisfied(ctx context.Context, repo *Repo, t Task) bool {
	for _, id := range t.DependsOn {
		dep, err := repo.Get(ctx, id)
		if err != nil {
			continue // missing → satisfied
		}
		if dep.Status != StatusClosed && dep.Status != StatusArchived {
			return false
		}
	}
	return true
}
