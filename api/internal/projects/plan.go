package projects

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The project map: where each project is headed (direction, mode, milestones),
// how projects bear on each other (relations.go) and what was decided across
// them (decisions.go). Rights are worked out on every read and copied nowhere,
// so closing a project hides its part of the map at once.

// Mode* is how a project is being run — not its status.
const (
	ModeFocus    = "focus"
	ModePaused   = "paused"
	ModeRetiring = "retiring"
)

// ValidMode reports whether m is a project mode; empty is the ordinary one.
func ValidMode(m string) bool {
	return m == "" || m == ModeFocus || m == ModePaused || m == ModeRetiring
}

const (
	maxDirection     = 60
	maxTitle         = 200
	maxNote          = 500
	maxDecisionText  = 5000
	maxMilestones    = 30
	maxPlanTasks     = 50
	maxDecisionScope = 20
)

// RoutePlan registers the map's routes. Mount it ahead of /projects/{id}.
func (h *Handler) RoutePlan(r chi.Router) {
	r.Get("/projects/map", h.Map)
	r.Get("/projects/conflicts", h.Conflicts)
	r.Post("/projects/relations", h.CreateRelation)
	r.Patch("/projects/relations/{rid}", h.PatchRelation)
	r.Delete("/projects/relations/{rid}", h.DeleteRelation)
	r.Post("/projects/decisions", h.CreateDecision)
	r.Patch("/projects/decisions/{did}", h.PatchDecision)
	r.Delete("/projects/decisions/{did}", h.DeleteDecision)
	r.Post("/projects/{id}/milestones", h.CreateMilestone)
	r.Patch("/projects/{id}/milestones/{mid}", h.PatchMilestone)
	r.Delete("/projects/{id}/milestones/{mid}", h.DeleteMilestone)
}

// applyPlan lays a request's direction, mode and retirement date over cur,
// answering the request when one is refused. A nil field is left as it is.
func applyPlan(w http.ResponseWriter, cur Project, direction, mode, retireOn *string) (Project, bool) {
	if direction != nil {
		cur.Direction = strings.TrimSpace(*direction)
		if utf8.RuneCountInString(cur.Direction) > maxDirection {
			httpx.Error(w, http.StatusUnprocessableEntity, "direction_too_long", "direction: at most 60 characters", nil)
			return cur, false
		}
	}
	if mode != nil {
		if !ValidMode(*mode) {
			httpx.Error(w, http.StatusBadRequest, "invalid_mode", "mode must be empty, focus, paused or retiring", nil)
			return cur, false
		}
		cur.Mode = *mode
	}
	if retireOn != nil {
		at, err := parseProjectDate(*retireOn)
		if err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_retire_date", err.Error(), nil)
			return cur, false
		}
		if at != nil && cur.Mode != ModeRetiring {
			httpx.Error(w, http.StatusUnprocessableEntity, "retire_date_without_mode", "a retirement date needs the retiring mode", nil)
			return cur, false
		}
		cur.RetireOn = at
	}
	if cur.Mode != ModeRetiring {
		cur.RetireOn = nil
	}
	return cur, true
}

// ---------- Tasks named on milestones and decisions ----------

// taskSight is what the caller may know of a set of task ids.
type taskSight struct{ exists, visible map[string]bool }

func (h *Handler) sightOf(ctx context.Context, c *httpx.Claims, ids []string) (taskSight, error) {
	s := taskSight{exists: map[string]bool{}, visible: map[string]bool{}}
	if len(ids) == 0 {
		return s, nil
	}
	exists, err := h.tasks.MatchingIDs(ctx, tasks.Query{IDs: ids})
	if err != nil {
		return s, err
	}
	visible, err := h.tasks.MatchingIDs(ctx, tasks.Query{IDs: ids, Visibility: tasks.VisibilityFor(c, h.tree)})
	if err != nil {
		return s, err
	}
	for _, id := range exists {
		s.exists[id] = true
	}
	for _, id := range visible {
		s.visible[id] = true
	}
	return s, nil
}

// split parts stored ids into the ones the caller may open and the ones that
// exist out of their sight. A purged task is in neither.
func (s taskSight) split(ids []string) (visible, hidden []string) {
	for _, id := range ids {
		switch {
		case s.visible[id]:
			visible = append(visible, id)
		case s.exists[id]:
			hidden = append(hidden, id)
		}
	}
	return visible, hidden
}

// planTasks turns the task list a caller sent into the one to store: theirs,
// plus those already in had that they can't see. A task they can't open is
// refused like a missing one. changed compares what the caller sees before and
// after.
func (h *Handler) planTasks(w http.ResponseWriter, r *http.Request, c *httpx.Claims, sent, had []string) (stored []string, changed, ok bool) {
	ids := cleanIDs(sent)
	if len(ids) > maxPlanTasks {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_tasks", "at most 50 tasks", nil)
		return nil, false, false
	}
	sight, err := h.sightOf(r.Context(), c, slices.Concat(ids, had))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "task lookup failed", nil)
		return nil, false, false
	}
	for _, id := range ids {
		if !sight.visible[id] {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_task", "task not found", nil)
			return nil, false, false
		}
	}
	seen, hidden := sight.split(had)
	stored = slices.Concat(ids, hidden)
	if len(stored) > maxPlanTasks {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_tasks", "at most 50 tasks, the ones you can't see included", nil)
		return nil, false, false
	}
	return stored, !sameIDs(ids, seen), true
}

// ---------- Shared request checks ----------

// planTitle trims a title and answers the request when it is blank or too long.
func planTitle(w http.ResponseWriter, s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_title", "title required", nil)
		return "", false
	}
	if utf8.RuneCountInString(s) > maxTitle {
		httpx.Error(w, http.StatusUnprocessableEntity, "title_too_long", "title: at most 200 characters", nil)
		return "", false
	}
	return s, true
}

// planDate parses a required date.
func planDate(w http.ResponseWriter, s string) (time.Time, bool) {
	at, err := parseProjectDate(s)
	if err != nil || at == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_date", "date required: YYYY-MM-DD or RFC3339", nil)
		return time.Time{}, false
	}
	return *at, true
}

// cleanIDs trims, drops blanks and repeats, and keeps the order.
func cleanIDs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// sameIDs compares two lists without repeats, whatever their order.
func sameIDs(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(s string) bool { return !slices.Contains(b, s) })
}

// ---------- The caller's view of the projects ----------

// scope is every project, and which of them the caller may read.
type scope struct {
	claims   *httpx.Claims
	projects map[string]Project
}

func (h *Handler) scopeFor(ctx context.Context, c *httpx.Claims) (scope, error) {
	ps, err := h.repo.List(ctx)
	if err != nil {
		return scope{}, err
	}
	s := scope{claims: c, projects: make(map[string]Project, len(ps))}
	for _, p := range ps {
		s.projects[p.ID] = p
	}
	return s, nil
}

// sees reports whether the project exists and is open to the caller.
func (s scope) sees(id string) bool {
	p, ok := s.projects[id]
	return ok && CanView(s.claims, p)
}

// edits reports whether the caller may change the project.
func (s scope) edits(id string) bool {
	p, ok := s.projects[id]
	return ok && CanEdit(s.claims, p)
}

// loadScope is scopeFor for a request, answering it on failure.
func (h *Handler) loadScope(w http.ResponseWriter, r *http.Request) (scope, bool) {
	c, _ := httpx.FromContext(r.Context())
	s, err := h.scopeFor(r.Context(), c)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project list failed", nil)
		return scope{}, false
	}
	return s, true
}

// writeInvalidProject is the one answer for a project that is missing and for
// one closed to the caller.
func writeInvalidProject(w http.ResponseWriter) {
	httpx.Error(w, http.StatusUnprocessableEntity, "invalid_project", "project not found", nil)
}

func (h *Handler) broadcastMap() {
	if h.bus != nil {
		h.bus.Broadcast(EventProjectMap, nil)
	}
}

// ---------- Map ----------

// mapProject is an active project on the map, with its tasks summed up as the
// caller may read them.
type mapProject struct {
	Project
	Summary summary `json:"summary"`
}

type mapResponse struct {
	Projects  []mapProject `json:"projects"`
	Relations []Relation   `json:"relations"`
	Decisions []Decision   `json:"decisions"`
}

// Map handles GET /projects/map. Projects are the active ones; relations and
// decisions are all the caller may read, so the card of a completed project
// finds its own here too.
func (h *Handler) Map(w http.ResponseWriter, r *http.Request) {
	s, ok := h.loadScope(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	fail := func(what string) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", what+" failed", nil)
	}
	active := make([]Project, 0, len(s.projects))
	q := tasks.Query{Visibility: tasks.VisibilityFor(s.claims, h.tree)}
	for id, p := range s.projects {
		if p.Status == StatusActive && s.sees(id) {
			active = append(active, p)
			q.LinkedProjectIDs = append(q.LinkedProjectIDs, id)
		}
	}
	slices.SortFunc(active, func(a, b Project) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	active, err := h.withMilestones(ctx, s.claims, active)
	if err != nil {
		fail("milestone tasks")
		return
	}
	tallies := map[string]tasks.Tally{}
	if len(active) > 0 { // no ids would mean no filter
		if tallies, err = h.tasks.ProjectTallies(ctx, q, nowUTC()); err != nil {
			fail("project tally")
			return
		}
	}
	out := mapResponse{Projects: make([]mapProject, 0, len(active))}
	for _, p := range active {
		out.Projects = append(out.Projects, mapProject{Project: p, Summary: summaryOf(tallies[p.ID])})
	}
	rels, err := h.repo.ListRelations(ctx)
	if err != nil {
		fail("relation list")
		return
	}
	out.Relations = s.relations(rels)
	ds, err := h.repo.ListDecisions(ctx)
	if err != nil {
		fail("decision list")
		return
	}
	if out.Decisions, err = h.viewDecisions(ctx, s, ds, ds); err != nil {
		fail("decision tasks")
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// isAuthor reports whether the caller wrote the record.
func isAuthor(c *httpx.Claims, by string) bool {
	return c != nil && by != "" && strings.EqualFold(c.Email, by)
}

// isAdmin is auth.IsSystemAdmin for claims that may be absent.
func isAdmin(c *httpx.Claims) bool { return c != nil && auth.IsSystemAdmin(c) }
