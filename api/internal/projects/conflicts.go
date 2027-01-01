package projects

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/analytics"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

const (
	reviewDays    = 3
	weeklyLimit   = 15
	workloadWeeks = 8
)

type workloadEmails func(context.Context, *httpx.Claims) (map[string]bool, error)

// WithWorkload supplies the analytics audience and the installation's calendar.
func (h *Handler) WithWorkload(people workloadEmails, loc *time.Location) *Handler {
	h.workload, h.loc = people, loc
	return h
}

type conflict struct {
	Kind         string   `json:"kind"`
	Severity     string   `json:"severity"`
	ProjectIDs   []string `json:"projectIds"`
	RelationID   string   `json:"relationId,omitempty"`
	MilestoneIDs []string `json:"milestoneIds,omitempty"`
	DecisionID   string   `json:"decisionId,omitempty"`
	TaskIDs      []string `json:"taskIds,omitempty"`
	Person       string   `json:"person,omitempty"`
	WeekStart    string   `json:"weekStart,omitempty"`
	Count        int      `json:"count,omitempty"`
	Missing      []string `json:"missing,omitempty"`
	date         string
	id           string
}

type conflictInput struct {
	scope
	relations []Relation
	decisions []Decision
	tasks     []tasks.Task
	people    map[string]bool
}

// Conflicts handles GET /projects/conflicts.
func (h *Handler) Conflicts(w http.ResponseWriter, r *http.Request) {
	if c, ok := httpx.FromContext(r.Context()); !ok || c == nil {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	s, ok := h.loadScope(w, r)
	if !ok {
		return
	}
	in, err := h.conflictData(r.Context(), s)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "conflict lookup failed", nil)
		return
	}
	now := time.Now().UTC()
	if h.loc != nil {
		now = now.In(h.loc)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": in.evaluate(now), "generatedAt": now.UTC()})
}

func (h *Handler) conflictData(ctx context.Context, s scope) (conflictInput, error) {
	in := conflictInput{scope: s}
	var err error
	if in.relations, err = h.repo.ListRelations(ctx); err != nil {
		return in, err
	}
	if in.decisions, err = h.repo.ListDecisions(ctx); err != nil {
		return in, err
	}
	if h.workload != nil {
		if in.people, err = h.workload(ctx, s.claims); err != nil {
			return in, err
		}
	}
	in.tasks, err = h.tasks.ConflictTasks(ctx, tasks.Query{Visibility: tasks.VisibilityFor(s.claims, h.tree)})
	return in, err
}

func (in conflictInput) evaluate(now time.Time) []conflict {
	day := func(t time.Time) string { return t.In(now.Location()).Format(time.DateOnly) }
	today := day(now)
	out := make([]conflict, 0)
	visible := make(map[string]*tasks.Task, len(in.tasks))
	for i := range in.tasks {
		t := &in.tasks[i]
		if t.LinkedProjectID != "" && !in.sees(t.LinkedProjectID) {
			continue
		}
		visible[t.ID] = t
		p := in.projects[t.LinkedProjectID]
		if p.Mode == ModeRetiring && p.RetireOn != nil && openAfter(t, *p.RetireOn, now.Location()) {
			out = append(out, conflict{Kind: "retiring_work", Severity: "medium", ProjectIDs: []string{p.ID}, TaskIDs: []string{t.ID}, date: day(*p.RetireOn), id: t.ID})
		}
	}
	for _, r := range in.scope.relations(in.relations) {
		if r.Type != RelationDependsOn {
			continue
		}
		a, okA := in.projects[r.From].milestone(r.FromMilestoneID)
		b, okB := in.projects[r.To].milestone(r.ToMilestoneID)
		if okA && okB && a.DoneAt == nil && b.DoneAt == nil && day(a.Date) < day(b.Date) {
			out = append(out, conflict{Kind: "milestone_order", Severity: "high", ProjectIDs: []string{r.From, r.To}, RelationID: r.ID, MilestoneIDs: []string{a.ID, b.ID}, date: day(a.Date), id: r.ID})
		}
	}
	for id, p := range in.projects {
		if !in.sees(id) {
			continue
		}
		future := false
		for _, m := range p.Milestones {
			date := day(m.Date)
			late := conflict{Kind: "milestone_late_task", Severity: "high", ProjectIDs: []string{id}, MilestoneIDs: []string{m.ID}, date: date, id: m.ID}
			if m.DoneAt == nil {
				if date < today {
					out = append(out, late)
				}
				if date > today {
					future = true
				}
			}
			for _, tid := range m.TaskIDs {
				if t, ok := visible[tid]; ok && openAfter(t, m.Date, now.Location()) {
					late.TaskIDs = []string{tid}
					late.id = m.ID + "/" + tid
					out = append(out, late)
				}
			}
		}
		if p.Status == StatusActive && p.Kind == KindInitiative && p.Mode != ModePaused {
			var missing []string
			if strings.TrimSpace(p.SuccessCriteria) == "" {
				missing = append(missing, "successCriteria")
			}
			if len(p.Responsible) == 0 {
				missing = append(missing, "responsible")
			}
			if !future {
				missing = append(missing, "milestone")
			}
			if len(missing) > 0 {
				out = append(out, conflict{Kind: "plan_gap", Severity: "low", ProjectIDs: []string{id}, Missing: missing, id: id})
			}
		}
	}
	cutoff := day(now.AddDate(0, 0, -reviewDays))
	for _, d := range in.decisions {
		if d.SupersededBy != "" || d.ReviewedAt != nil || day(d.Date) >= cutoff || !in.reads(d) {
			continue
		}
		var ids []string
		for _, id := range d.TaskIDs {
			if _, ok := visible[id]; ok {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			out = append(out, conflict{Kind: "decision_not_reviewed", Severity: "medium", ProjectIDs: d.ProjectIDs, DecisionID: d.ID, TaskIDs: ids, date: day(d.Date), id: d.ID})
		}
	}
	if len(in.people) > 0 {
		out = append(out, in.overloads(now, visible)...)
	}
	rank := map[string]int{"high": 0, "medium": 1, "low": 2}
	slices.SortFunc(out, func(a, b conflict) int {
		return cmp.Or(cmp.Compare(rank[a.Severity], rank[b.Severity]), strings.Compare(a.date, b.date), strings.Compare(a.id, b.id), strings.Compare(a.Kind, b.Kind))
	})
	return out
}

func openAfter(t *tasks.Task, date time.Time, loc *time.Location) bool {
	return t.Status != tasks.StatusClosed && t.Status != tasks.StatusArchived && t.Deadline != nil && t.Deadline.In(loc).Format(time.DateOnly) > date.In(loc).Format(time.DateOnly)
}

func monday(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d-(int(t.Weekday())+6)%7, 0, 0, 0, 0, t.Location())
}

func (in conflictInput) overloads(now time.Time, visible map[string]*tasks.Task) []conflict {
	start := monday(now)
	end := start.AddDate(0, 0, 7*workloadWeeks)
	type bucket struct{ person, week string }
	weeks := map[bucket][]string{}
	for _, t := range visible {
		if t.Deadline == nil || t.Deadline.Before(start) || !t.Deadline.Before(end) {
			continue
		}
		week := monday(t.Deadline.In(now.Location())).Format(time.DateOnly)
		for _, email := range analytics.WorkloadAssignees(t) {
			if in.people[email] {
				k := bucket{email, week}
				weeks[k] = append(weeks[k], t.ID)
			}
		}
	}
	var out []conflict
	for k, ids := range weeks {
		email, week := k.person, k.week
		if len(ids) <= weeklyLimit {
			continue
		}
		slices.Sort(ids)
		projects := []string{}
		for _, id := range ids {
			if p := visible[id].LinkedProjectID; p != "" {
				projects = append(projects, p)
			}
		}
		slices.Sort(projects)
		out = append(out, conflict{Kind: "overload", Severity: "medium", Person: email, WeekStart: week, Count: len(ids), TaskIDs: ids, ProjectIDs: slices.Compact(projects), date: week, id: email})
	}
	return out
}
