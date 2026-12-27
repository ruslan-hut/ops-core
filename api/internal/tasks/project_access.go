package tasks

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// namedOnTask lists everyone a task names: the people the rights in
// auth.TaskZone attach to and notifications go to.
func namedOnTask(t Task) []string {
	out := []string{t.CreatedBy, t.OwnerEmail}
	for _, list := range [][]Person{t.Responsible, t.Participants, t.Watchers} {
		out = append(out, personEmails(list)...)
	}
	if t.Reviewer != nil {
		out = append(out, t.Reviewer.Email)
	}
	return out
}

// addedPeople lists who a pending patch newly puts on the task.
func addedPeople(t Task, set map[string]any) []string {
	var out []string
	add := func(before, after []Person) {
		for _, p := range after {
			if !isAmong(p.Email, before) {
				out = append(out, p.Email)
			}
		}
	}
	add(t.Responsible, effectiveResponsible(t, set))
	if next, ok := set["participants"].([]Person); ok {
		add(t.Participants, next)
	}
	if rev := effectiveReviewer(t, set); rev != nil && (t.Reviewer == nil || !strings.EqualFold(t.Reviewer.Email, rev.Email)) {
		out = append(out, rev.Email)
	}
	return out
}

// peopleOutsideCircle returns those of named beyond a project's circle, sorted
// and lower-cased. A system admin acting on the task doesn't count: they reach
// it anyway. Names that aren't addresses ("system" on imported rows) are skipped.
func peopleOutsideCircle(c *httpx.Claims, named, circle []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range named {
		e := strings.ToLower(strings.TrimSpace(raw))
		if !strings.Contains(e, "@") || seen[e] || slices.Contains(circle, e) {
			continue
		}
		if auth.IsSystemAdmin(c) && strings.EqualFold(e, c.Email) {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	slices.Sort(out)
	return out
}

// PeopleOutsideCircle lists who the project's live tasks name beyond its circle.
// Closing a project, or taking someone out of a closed one's circle, is refused
// while it isn't empty: those people would keep getting notifications about work
// they can no longer open. Finished work doesn't count, nothing pings about it,
// and a person long gone from a closed task shouldn't hold a project open.
func PeopleOutsideCircle(ts []Task, circle []string) []string {
	var named []string
	for _, t := range ts {
		if t.Status != StatusClosed && t.Status != StatusArchived {
			named = append(named, namedOnTask(t)...)
		}
	}
	return peopleOutsideCircle(nil, named, circle)
}

// WritePeopleOutside answers 422 people_outside_project, naming them.
func WritePeopleOutside(w http.ResponseWriter, people []string) { writePeopleOutside(w, people) }

func writePeopleOutside(w http.ResponseWriter, people []string) {
	httpx.Error(w, http.StatusUnprocessableEntity, "people_outside_project",
		"not in the closed project's circle: "+strings.Join(people, ", "),
		map[string]any{"people": people})
}

// canLeaveProject reports whether the caller may take t out of its closed
// project: those who edit that project. A project that is gone holds nothing.
func (h *Handler) canLeaveProject(ctx context.Context, c *httpx.Claims, t Task) bool {
	if auth.IsSystemAdmin(c) {
		return true
	}
	if h.projects == nil {
		return false
	}
	ref, err := h.projects.ProjectRef(ctx, t.LinkedProjectID)
	if errors.Is(err, ErrNotFound) {
		return true
	}
	return err == nil && auth.CanEditProject(c, ref.Zone)
}
