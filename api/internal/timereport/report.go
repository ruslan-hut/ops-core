// Package timereport sums the time people logged on tasks over a period: a
// person's own report (by project, by task, every entry) and a lead's report
// over their team, with an .xlsx of each list.
//
// The only input is tasks.TimeEntry. Task.TimeSpentMinutes is the same sum
// kept on the task, so a report over all time and every author agrees with it
// by construction; nothing here writes.
package timereport

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// maxPeriodDays caps a period. A year covers every report anyone asked for;
// past it a typo in a year would read the whole collection.
const maxPeriodDays = 366

// errBadPeriod — the from/to pair doesn't parse or doesn't make a period.
var errBadPeriod = errors.New("bad period")

// Period is a run of whole days in the OpsCore time zone: From is the first
// day's midnight, To the midnight after the last day.
type Period struct {
	From time.Time
	To   time.Time
}

// parsePeriod reads YYYY-MM-DD bounds, both inclusive. An empty to is today,
// an empty from the 1st of to's month.
func parsePeriod(from, to string, now time.Time, loc *time.Location) (Period, error) {
	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	end := today
	var err error
	if to != "" {
		if end, err = time.ParseInLocation(time.DateOnly, to, loc); err != nil {
			return Period{}, errBadPeriod
		}
	}
	// Without a first day the period starts on the 1st of the last day's
	// month: this month to today by default, a whole earlier month to its
	// given end.
	start := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, loc)
	if from != "" {
		if start, err = time.ParseInLocation(time.DateOnly, from, loc); err != nil {
			return Period{}, errBadPeriod
		}
	}
	if end.Before(start) || dayCount(start, end) > maxPeriodDays {
		return Period{}, errBadPeriod
	}
	return Period{From: start, To: end.AddDate(0, 0, 1)}, nil
}

// dayCount counts the days first..last inclusive; the rounding absorbs a
// daylight-saving hour.
func dayCount(first, last time.Time) int {
	return int(last.Sub(first).Round(24*time.Hour)/(24*time.Hour)) + 1
}

// FromDay is the first day, YYYY-MM-DD.
func (p Period) FromDay() string { return p.From.Format(time.DateOnly) }

// ToDay is the last day, inclusive, YYYY-MM-DD.
func (p Period) ToDay() string { return p.To.AddDate(0, 0, -1).Format(time.DateOnly) }

// PeriodJSON is the period as the answers carry it.
type PeriodJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// JSON is the period as the answers carry it.
func (p Period) JSON() PeriodJSON { return PeriodJSON{From: p.FromDay(), To: p.ToDay()} }

// LongEntryMinutes: a timer entry longer than this is flagged in the reports
// (10 hours, the default cap on one entry; older entries predate the cap).
const LongEntryMinutes = 10 * 60

// Why an entry is flagged in a report (Record.Flag).
const (
	FlagTruncated   = "truncated"
	FlagAutoStopped = "autoStopped"
	FlagLong        = "long"
)

// entryFlag says why an entry deserves a second look, "" when it doesn't: the
// server cut it to the cap, the end of the working day stopped it, or it is a
// timer entry longer than LongEntryMinutes.
func entryFlag(e tasks.TimeEntry) string {
	switch {
	case e.Truncated:
		return FlagTruncated
	case e.AutoStopped != "":
		return FlagAutoStopped
	case e.Source == tasks.TimeSourceTimer && e.Minutes > LongEntryMinutes:
		return FlagLong
	}
	return ""
}

// flaggedCount is how many of the rows are flagged.
func flaggedCount(rows []Row) int {
	n := 0
	for _, r := range rows {
		if entryFlag(r.Entry) != "" {
			n++
		}
	}
	return n
}

// Row is one entry inside the period, with the task it was logged on.
type Row struct {
	// Hidden: the viewer may not read the task, so its id, title and project
	// are left out. The minutes still count — the total must not depend on
	// who looks.
	Hidden    bool
	TaskID    string
	TaskTitle string
	Status    string
	ProjectID string
	Author    string
	Name      string
	Day       time.Time
	Entry     tasks.TimeEntry
}

// entryDay is the day an entry belongs to: its StartedAt when it has one (a
// timer span, or a back-dated manual amount), else when it was written.
func entryDay(e tasks.TimeEntry, loc *time.Location) time.Time {
	at := e.At
	if e.StartedAt != nil {
		at = *e.StartedAt
	}
	at = at.In(loc)
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)
}

// collect picks the entries of the given authors (lower-cased addresses)
// dated within the period. canView decides, per task, whether the viewer may
// see what it is.
func collect(ts []tasks.Task, authors map[string]bool, p Period, loc *time.Location, canView func(tasks.Task) bool) []Row {
	var out []Row
	for _, t := range ts {
		visible := canView(t)
		for _, e := range t.TimeEntries {
			author := strings.ToLower(e.Author)
			if !authors[author] {
				continue
			}
			day := entryDay(e, loc)
			if day.Before(p.From) || !day.Before(p.To) {
				continue
			}
			r := Row{Hidden: !visible, Author: author, Name: e.Name, Day: day, Entry: e}
			if visible {
				r.TaskID, r.TaskTitle, r.Status, r.ProjectID = t.ID, t.Title, t.Status, t.LinkedProjectID
			} else {
				r.Entry.Comment = ""
			}
			out = append(out, r)
		}
	}
	return out
}

// ProjectLine is a project's share of the period. An empty ProjectID is work
// outside any project; Hidden collects the tasks the viewer may not read.
type ProjectLine struct {
	ProjectID string `json:"projectId,omitempty"`
	Name      string `json:"name,omitempty"`
	Hidden    bool   `json:"hidden,omitempty"`
	Minutes   int    `json:"minutes"`
	Entries   int    `json:"entries"`
	// AutoMinutes is the automatic count: time in progress, in working
	// hours, shared between parallel tasks (auto.go).
	AutoMinutes int `json:"autoMinutes"`
}

// TaskLine is one task's share. Every task the viewer may not read is folded
// into a single Hidden line, so not even their number shows.
type TaskLine struct {
	TaskID      string `json:"taskId,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
	Minutes     int    `json:"minutes"`
	Entries     int    `json:"entries"`
	AutoMinutes int    `json:"autoMinutes"`
	// Flagged counts the entries entryFlag marks.
	Flagged int `json:"flagged,omitempty"`
}

// Record is one entry.
type Record struct {
	ID          string     `json:"id"`
	Date        string     `json:"date"`
	TaskID      string     `json:"taskId,omitempty"`
	TaskTitle   string     `json:"taskTitle,omitempty"`
	ProjectID   string     `json:"projectId,omitempty"`
	ProjectName string     `json:"projectName,omitempty"`
	Hidden      bool       `json:"hidden,omitempty"`
	Author      string     `json:"author"`
	Name        string     `json:"name"`
	Minutes     int        `json:"minutes"`
	Comment     string     `json:"comment,omitempty"`
	Source      string     `json:"source"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	At          time.Time  `json:"at"`
	// Flag is entryFlag: truncated, autoStopped or long; MeasuredMinutes is
	// what the clock measured on a truncated entry.
	Flag            string `json:"flag,omitempty"`
	MeasuredMinutes int    `json:"measuredMinutes,omitempty"`
	day             time.Time
}

// totals sums rows.
func totals(rows []Row) (minutes, entries int) {
	for _, r := range rows {
		minutes += r.Entry.Minutes
	}
	return minutes, len(rows)
}

// piece is one contribution to a line: a logged entry, or a person's
// automatic minutes on a task.
type piece struct {
	hidden                                   bool
	taskID, title, status, projectID, author string
	minutes, entries, auto, flagged          int
}

func pieces(rows []Row, autos []autoShare) []piece {
	out := make([]piece, 0, len(rows)+len(autos))
	for _, r := range rows {
		p := piece{hidden: r.Hidden, taskID: r.TaskID, title: r.TaskTitle, status: r.Status,
			projectID: r.ProjectID, author: r.Author, minutes: r.Entry.Minutes, entries: 1}
		if entryFlag(r.Entry) != "" {
			p.flagged = 1
		}
		out = append(out, p)
	}
	for _, a := range autos {
		out = append(out, piece{hidden: a.Hidden, taskID: a.TaskID, title: a.TaskTitle, status: a.Status,
			projectID: a.ProjectID, author: a.Author, auto: a.Minutes})
	}
	return out
}

// taskKey folds every task the viewer can't read into one key.
func (p piece) taskKey() string {
	if p.hidden {
		return "\x00hidden"
	}
	return p.taskID
}

// byProject groups the pieces by project, most time first. names resolves ids.
func byProject(ps []piece, names map[string]string) []ProjectLine {
	type key struct {
		id     string
		hidden bool
	}
	idx := map[key]int{}
	var out []ProjectLine
	for _, p := range ps {
		k := key{p.projectID, p.hidden}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, ProjectLine{ProjectID: p.projectID, Name: names[p.projectID], Hidden: p.hidden})
		}
		out[i].Minutes += p.minutes
		out[i].Entries += p.entries
		out[i].AutoMinutes += p.auto
	}
	sort.SliceStable(out, func(a, b int) bool {
		return lessLine(most(out[a].Minutes, out[a].AutoMinutes), most(out[b].Minutes, out[b].AutoMinutes), out[a].Name, out[b].Name)
	})
	return out
}

// byTask groups the pieces by task, most time first.
func byTask(ps []piece, names map[string]string) []TaskLine {
	idx := map[string]int{}
	var out []TaskLine
	for _, p := range ps {
		k := p.taskKey()
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, TaskLine{
				TaskID: p.taskID, Title: p.title, Status: p.status,
				ProjectID: p.projectID, ProjectName: names[p.projectID], Hidden: p.hidden,
			})
		}
		out[i].Minutes += p.minutes
		out[i].Entries += p.entries
		out[i].AutoMinutes += p.auto
		out[i].Flagged += p.flagged
	}
	sort.SliceStable(out, func(a, b int) bool {
		return lessLine(most(out[a].Minutes, out[a].AutoMinutes), most(out[b].Minutes, out[b].AutoMinutes), out[a].Title, out[b].Title)
	})
	return out
}

// most is the larger of the two counts: what a line is ordered by, so a task
// nobody logged time on still ranks by how long it was in progress.
func most(a, b int) int { return max(a, b) }

// records lists the entries, newest day first.
func records(rows []Row, names map[string]string) []Record {
	out := make([]Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, Record{
			ID: r.Entry.ID, Date: r.Day.Format(time.DateOnly),
			TaskID: r.TaskID, TaskTitle: r.TaskTitle,
			ProjectID: r.ProjectID, ProjectName: names[r.ProjectID], Hidden: r.Hidden,
			Author: r.Author, Name: r.Name,
			Minutes: r.Entry.Minutes, Comment: r.Entry.Comment, Source: r.Entry.Source,
			StartedAt: r.Entry.StartedAt, At: r.Entry.At, day: r.Day,
			Flag: entryFlag(r.Entry), MeasuredMinutes: r.Entry.MeasuredMinutes,
		})
	}
	sort.SliceStable(out, func(a, b int) bool {
		if !out[a].day.Equal(out[b].day) {
			return out[a].day.After(out[b].day)
		}
		return out[a].At.After(out[b].At)
	})
	return out
}

// lessLine orders by minutes descending, then by name.
func lessLine(ma, mb int, na, nb string) bool {
	if ma != mb {
		return ma > mb
	}
	return strings.ToLower(na) < strings.ToLower(nb)
}

// filterProject keeps the rows of one project; "-" keeps work outside any
// project. Hidden rows never match a project: the viewer doesn't know it.
func filterProject(rows []Row, project string) []Row {
	return keepProject(rows, project, func(r Row) (string, bool) { return r.ProjectID, r.Hidden })
}

// filterPieces is filterProject for pieces.
func filterPieces(ps []piece, project string) []piece {
	return keepProject(ps, project, func(p piece) (string, bool) { return p.projectID, p.hidden })
}

func keepProject[T any](in []T, project string, of func(T) (string, bool)) []T {
	if project == "" {
		return in
	}
	want := project
	if project == "-" {
		want = ""
	}
	var out []T
	for _, v := range in {
		if id, hidden := of(v); !hidden && id == want {
			out = append(out, v)
		}
	}
	return out
}

// projectIDs is the distinct project ids of the visible pieces.
func projectIDs(ps []piece) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range ps {
		if p.hidden || p.projectID == "" || seen[p.projectID] {
			continue
		}
		seen[p.projectID] = true
		out = append(out, p.projectID)
	}
	return out
}

// autoTotal sums the automatic minutes.
func autoTotal(autos []autoShare) int {
	n := 0
	for _, a := range autos {
		n += a.Minutes
	}
	return n
}
