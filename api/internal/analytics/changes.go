package analytics

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Change fields beyond tasks.Field*: the deadline and the people lists, which
// keep logs of their own (deadline_changes, people_changes).
const (
	ChangeDeadline = "deadline"
)

// TaskChanges is how much the tasks change after they are set: over the tasks
// the viewer can read that were alive in the period, every logged change in it
// — fields, deadline, people — counted by field, by the task's status at the
// time, by who made it and in which role, by week; the deadline's moves
// against the first commitment; and the changed tasks themselves to drill
// into. Computed from the tasks' own logs (field_changes, deadline_changes,
// people_changes), never stored.
type TaskChanges struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Tasks is the base: tasks alive in the period (created before its end,
	// not finished before its start). ChangedTasks had at least one change
	// in it; ChangedShare is the one over the other.
	Tasks        int     `json:"tasks"`
	ChangedTasks int     `json:"changedTasks"`
	ChangedShare float64 `json:"changedShare"`
	Changes      int     `json:"changes"`

	ByField  []ChangeCount  `json:"byField"`
	ByStatus []ChangeCount  `json:"byStatus"`
	ByRole   []ChangeCount  `json:"byRole"`
	ByPerson []ChangePerson `json:"byPerson"`
	Deadline DeadlineMoves  `json:"deadline"`
	Weeks    []ChangeWeek   `json:"weeks"`
	// List is the changed tasks, most changed first (at most ChangeListMax).
	List []ChangedTask `json:"list"`
}

// ChangeCount is one bar: a key (field, status or role; "" = not recorded,
// rows from before the status or role was logged) and how many changes.
type ChangeCount struct {
	Key     string `json:"key"`
	Changes int    `json:"changes"`
	Tasks   int    `json:"tasks"`
}

// ChangePerson is who made changes, and in which roles.
type ChangePerson struct {
	Email   string         `json:"email"`
	Name    string         `json:"name,omitempty"`
	Changes int            `json:"changes"`
	Tasks   int            `json:"tasks"`
	Roles   map[string]int `json:"roles"`
}

// DeadlineMoves is the deadline's part: moves in the period (an undone
// mis-click excluded, tasks.EffectiveMoves), the tasks moved and their share
// of the base, those moved twice or more in all, and how far on average a
// moved task's deadline now sits from its first one, in days.
type DeadlineMoves struct {
	Moves         int     `json:"moves"`
	TasksMoved    int     `json:"tasksMoved"`
	MovedShare    float64 `json:"movedShare"`
	MovedTwice    int     `json:"movedTwice"`
	AvgShiftDays  float64 `json:"avgShiftDays"`
	ShiftMeasured int     `json:"shiftMeasured"`
}

// ChangeWeek is one week (starting Monday, UTC) of the period.
type ChangeWeek struct {
	Week          time.Time `json:"week"`
	Changes       int       `json:"changes"`
	Tasks         int       `json:"tasks"`
	DeadlineMoves int       `json:"deadlineMoves"`
}

// ChangedTask is a row of the drill-down: the task, its changes in the period
// and which fields they touched.
type ChangedTask struct {
	TaskID           string     `json:"taskId"`
	Title            string     `json:"title"`
	Status           string     `json:"status"`
	UnitID           string     `json:"unitId,omitempty"`
	ProjectID        string     `json:"projectId,omitempty"`
	Changes          int        `json:"changes"`
	DeadlineMoves    int        `json:"deadlineMoves"`
	Fields           []string   `json:"fields"`
	Statuses         []string   `json:"statuses"`
	Roles            []string   `json:"roles"`
	Editors          []string   `json:"editors"`
	OriginalDeadline *time.Time `json:"originalDeadline,omitempty"`
	Deadline         *time.Time `json:"deadline,omitempty"`
	LastAt           time.Time  `json:"lastAt"`
}

// ChangeListMax caps the drill-down list.
const ChangeListMax = 300

// ChangeFilter narrows the base: tasks filed under a unit (its підрозділи
// included), of a project, or with a person among the responsible.
type ChangeFilter struct {
	UnitIDs   []string // the unit and everything under it; empty = any
	ProjectID string
	Person    string
}

// change is one row of any of the three logs, flattened.
type change struct {
	field, status, role, by, byName string
	at                              time.Time
}

func changesOf(t tasks.Task, from, to time.Time) []change {
	in := func(at time.Time) bool { return !at.Before(from) && at.Before(to) }
	var out []change
	for _, ch := range t.FieldChanges {
		if in(ch.At) {
			out = append(out, change{ch.Field, ch.Status, ch.Role, ch.By, ch.ByName, ch.At})
		}
	}
	for _, ch := range tasks.EffectiveMoves(t.DeadlineChanges) {
		if in(ch.At) {
			out = append(out, change{ChangeDeadline, ch.Status, ch.Role, ch.By, ch.ByName, ch.At})
		}
	}
	for _, ch := range t.PeopleChanges {
		if in(ch.At) {
			out = append(out, change{ch.Field, ch.Status, ch.Role, ch.By, ch.ByName, ch.At})
		}
	}
	return out
}

// aliveIn reports whether t counts in a period: created before it ended and
// not finished before it began.
func aliveIn(t tasks.Task, from, to time.Time) bool {
	if !t.CreatedAt.Before(to) {
		return false
	}
	if t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
		if at, ok := lastMoveTo(t, t.Status); ok && at.Before(from) {
			return false
		}
	}
	return true
}

func (f ChangeFilter) keeps(t tasks.Task) bool {
	if len(f.UnitIDs) > 0 && !slices.Contains(f.UnitIDs, t.UnitID) {
		return false
	}
	if f.ProjectID != "" && t.LinkedProjectID != f.ProjectID {
		return false
	}
	if f.Person != "" {
		found := false
		for _, p := range t.Responsible {
			if strings.EqualFold(strings.TrimSpace(p.Email), f.Person) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// weekOf is the Monday (UTC) starting the week of at.
func weekOf(at time.Time) time.Time {
	d := at.UTC().Truncate(24 * time.Hour)
	wd := (int(d.Weekday()) + 6) % 7
	return d.AddDate(0, 0, -wd)
}

// computeChanges is TaskChanges over the tasks given, which the caller has
// already narrowed to what the viewer may read.
func computeChanges(all []tasks.Task, f ChangeFilter, from, to time.Time) TaskChanges {
	out := TaskChanges{
		From: from, To: to,
		ByField: []ChangeCount{}, ByStatus: []ChangeCount{}, ByRole: []ChangeCount{},
		ByPerson: []ChangePerson{}, Weeks: []ChangeWeek{}, List: []ChangedTask{},
	}
	type tally struct {
		changes int
		tasks   map[string]bool
	}
	bump := func(m map[string]*tally, key, task string) {
		x := m[key]
		if x == nil {
			x = &tally{tasks: map[string]bool{}}
			m[key] = x
		}
		x.changes++
		x.tasks[task] = true
	}
	byField, byStatus, byRole := map[string]*tally{}, map[string]*tally{}, map[string]*tally{}
	people := map[string]*ChangePerson{}
	peopleTasks := map[string]map[string]bool{}
	weeks := map[time.Time]*ChangeWeek{}
	weekTasks := map[time.Time]map[string]bool{}
	for w := weekOf(from); w.Before(to); w = w.AddDate(0, 0, 7) {
		weeks[w] = &ChangeWeek{Week: w}
		weekTasks[w] = map[string]bool{}
	}
	var shiftSum float64

	for _, t := range all {
		if !f.keeps(t) || !aliveIn(t, from, to) {
			continue
		}
		out.Tasks++
		chs := changesOf(t, from, to)
		if len(chs) == 0 {
			continue
		}
		out.ChangedTasks++
		out.Changes += len(chs)
		row := ChangedTask{
			TaskID: t.ID, Title: t.Title, Status: t.Status, UnitID: t.UnitID, ProjectID: t.LinkedProjectID,
			Changes: len(chs), OriginalDeadline: t.OriginalDeadline, Deadline: t.Deadline,
			Fields: []string{}, Statuses: []string{}, Roles: []string{}, Editors: []string{},
		}
		for _, ch := range chs {
			bump(byField, ch.field, t.ID)
			bump(byStatus, ch.status, t.ID)
			bump(byRole, ch.role, t.ID)
			e := strings.ToLower(strings.TrimSpace(ch.by))
			p := people[e]
			if p == nil {
				p = &ChangePerson{Email: e, Name: ch.byName, Roles: map[string]int{}}
				people[e] = p
				peopleTasks[e] = map[string]bool{}
			}
			if p.Name == "" {
				p.Name = ch.byName
			}
			p.Changes++
			p.Roles[ch.role]++
			peopleTasks[e][t.ID] = true
			if w := weeks[weekOf(ch.at)]; w != nil {
				w.Changes++
				weekTasks[w.Week][t.ID] = true
				if ch.field == ChangeDeadline {
					w.DeadlineMoves++
				}
			}
			if ch.field == ChangeDeadline {
				row.DeadlineMoves++
			}
			row.Fields = addOnce(row.Fields, ch.field)
			row.Statuses = addOnce(row.Statuses, ch.status)
			row.Roles = addOnce(row.Roles, ch.role)
			row.Editors = addOnce(row.Editors, e)
			if ch.at.After(row.LastAt) {
				row.LastAt = ch.at
			}
		}
		if row.DeadlineMoves > 0 {
			out.Deadline.Moves += row.DeadlineMoves
			out.Deadline.TasksMoved++
			if len(tasks.EffectiveMoves(t.DeadlineChanges)) >= 2 {
				out.Deadline.MovedTwice++
			}
			if t.OriginalDeadline != nil && t.Deadline != nil {
				shiftSum += t.Deadline.Sub(*t.OriginalDeadline).Hours() / 24
				out.Deadline.ShiftMeasured++
			}
		}
		out.List = append(out.List, row)
	}

	if out.Tasks > 0 {
		out.ChangedShare = float64(out.ChangedTasks) / float64(out.Tasks)
		out.Deadline.MovedShare = float64(out.Deadline.TasksMoved) / float64(out.Tasks)
	}
	if out.Deadline.ShiftMeasured > 0 {
		out.Deadline.AvgShiftDays = shiftSum / float64(out.Deadline.ShiftMeasured)
	}
	counts := func(m map[string]*tally) []ChangeCount {
		res := make([]ChangeCount, 0, len(m))
		for k, x := range m {
			res = append(res, ChangeCount{Key: k, Changes: x.changes, Tasks: len(x.tasks)})
		}
		sort.Slice(res, func(i, j int) bool {
			if res[i].Changes != res[j].Changes {
				return res[i].Changes > res[j].Changes
			}
			return res[i].Key < res[j].Key
		})
		return res
	}
	out.ByField, out.ByStatus, out.ByRole = counts(byField), counts(byStatus), counts(byRole)
	for e, p := range people {
		p.Tasks = len(peopleTasks[e])
		out.ByPerson = append(out.ByPerson, *p)
	}
	sort.Slice(out.ByPerson, func(i, j int) bool {
		a, b := out.ByPerson[i], out.ByPerson[j]
		if a.Changes != b.Changes {
			return a.Changes > b.Changes
		}
		return a.Email < b.Email
	})
	for w, x := range weeks {
		x.Tasks = len(weekTasks[w])
		out.Weeks = append(out.Weeks, *x)
	}
	sort.Slice(out.Weeks, func(i, j int) bool { return out.Weeks[i].Week.Before(out.Weeks[j].Week) })
	sort.Slice(out.List, func(i, j int) bool {
		a, b := out.List[i], out.List[j]
		if a.Changes != b.Changes {
			return a.Changes > b.Changes
		}
		if !a.LastAt.Equal(b.LastAt) {
			return a.LastAt.After(b.LastAt)
		}
		return a.TaskID < b.TaskID
	})
	if len(out.List) > ChangeListMax {
		out.List = out.List[:ChangeListMax]
	}
	return out
}

func addOnce(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// TaskChanges reads the tasks the viewer can open — the same scope as the
// exec dashboard — and counts their changes in [from, to).
func (s *Service) TaskChanges(ctx context.Context, viewer *httpx.Claims, f ChangeFilter, from, to time.Time) (TaskChanges, error) {
	query := tasks.Query{ExcludeRestricted: true, LinkedProjectID: f.ProjectID}
	whole := s.SeesEverything(viewer)
	if !whole {
		query.UnitIDs = append([]string{}, viewer.Scope...)
	}
	all, err := s.tasks.List(ctx, query)
	if err != nil {
		return TaskChanges{}, err
	}
	visible := all
	if !whole {
		visible = make([]tasks.Task, 0, len(all))
		for _, t := range all {
			if viewer != nil && tasks.CanView(viewer, t) {
				visible = append(visible, t)
			}
		}
	}
	return computeChanges(visible, f, from, to), nil
}

// UnitSubtree is the unit and every unit under it, when the org tree is at
// hand; the unit alone otherwise.
func (s *Service) UnitSubtree(unitID string) []string {
	if unitID == "" {
		return nil
	}
	if r, ok := s.org.(interface{ Tree() *orgstructure.Tree }); ok && r != nil {
		if t := r.Tree(); t != nil {
			if ids := t.Closure(unitID); len(ids) > 0 {
				return ids
			}
		}
	}
	return []string{unitID}
}
