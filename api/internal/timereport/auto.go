package timereport

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The automatic count: how long a task was in progress, read from its status
// history rather than typed in. Only in_progress counts — blocked and waiting
// for review are waiting, not work — and only within working hours, less the
// time the task was deferred («Відкласти до…»). A person with several tasks
// in progress at once has each working minute shared between them, so their
// total never runs past the working hours of the period.

// WorkDay is the working time the count runs in, in the OpsCore time zone.
type WorkDay struct {
	Start time.Duration // since midnight
	End   time.Duration // since midnight, after Start
	Days  [7]bool       // indexed by time.Weekday
}

// defaultWorkDay is Monday to Friday, 9:00 to 18:00.
func defaultWorkDay() WorkDay {
	return WorkDay{Start: 9 * time.Hour, End: 18 * time.Hour,
		Days: [7]bool{time.Monday: true, time.Tuesday: true, time.Wednesday: true, time.Thursday: true, time.Friday: true}}
}

// ParseWorkDay reads "HH:MM" bounds and ISO weekdays (1 = Monday … 7 = Sunday).
func ParseWorkDay(start, end string, days []int) (WorkDay, error) {
	var w WorkDay
	var err error
	if w.Start, err = clock(start); err != nil {
		return WorkDay{}, err
	}
	if w.End, err = clock(end); err != nil {
		return WorkDay{}, err
	}
	if w.End <= w.Start {
		return WorkDay{}, fmt.Errorf("work day ends at %s, not after it starts at %s", end, start)
	}
	if len(days) == 0 {
		return WorkDay{}, fmt.Errorf("no working days")
	}
	for _, d := range days {
		if d < 1 || d > 7 {
			return WorkDay{}, fmt.Errorf("working day %d is not 1 (Monday) to 7 (Sunday)", d)
		}
		w.Days[d%7] = true
	}
	return w, nil
}

func clock(s string) (time.Duration, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("time %q is not HH:MM", s)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}

// span is [from, to).
type span struct{ from, to time.Time }

// inProgressSpans are the stretches a task spent in in_progress: from a move
// into it to the next move out, the last one open until now.
func inProgressSpans(t tasks.Task, now time.Time) []span {
	hist := append([]tasks.HistoryItem(nil), t.History...)
	sort.SliceStable(hist, func(a, b int) bool { return hist[a].At.Before(hist[b].At) })
	var out []span
	var open *time.Time
	for i := range hist {
		h := hist[i]
		switch {
		case h.To == tasks.StatusInProgress && open == nil:
			at := h.At
			open = &at
		case h.To != tasks.StatusInProgress && open != nil:
			out = append(out, span{*open, h.At})
			open = nil
		}
	}
	if open != nil {
		out = append(out, span{*open, now})
	}
	return normalize(out)
}

// snoozedSpans are the stretches a task was deferred: from each deferral to
// the date it was deferred to, cut short by a cancellation or a new deferral.
// The end is the date itself, not when the sweeper got round to it.
func snoozedSpans(t tasks.Task, now time.Time) []span {
	log := append([]tasks.SnoozeEvent(nil), t.SnoozeLog...)
	sort.SliceStable(log, func(a, b int) bool { return log[a].At.Before(log[b].At) })
	var out []span
	for i, ev := range log {
		if ev.Via != tasks.SnoozeViaSet || ev.Until == nil {
			continue
		}
		end := *ev.Until
		for _, next := range log[i+1:] {
			if next.Via == tasks.SnoozeViaSet || next.Via == tasks.SnoozeViaCancel {
				if next.At.Before(end) {
					end = next.At
				}
				break
			}
		}
		if end.After(now) {
			end = now
		}
		out = append(out, span{ev.At, end})
	}
	return normalize(out)
}

// normalize sorts spans, drops empty ones and merges overlaps.
func normalize(in []span) []span {
	sort.Slice(in, func(a, b int) bool { return in[a].from.Before(in[b].from) })
	var out []span
	for _, s := range in {
		if !s.to.After(s.from) {
			continue
		}
		if n := len(out); n > 0 && !s.from.After(out[n-1].to) {
			if s.to.After(out[n-1].to) {
				out[n-1].to = s.to
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

// subtract removes b from a; both normalized.
func subtract(a, b []span) []span {
	var out []span
	for _, s := range a {
		cur := s
		for _, cut := range b {
			if !cut.to.After(cur.from) || !cut.from.Before(cur.to) {
				continue
			}
			if cut.from.After(cur.from) {
				out = append(out, span{cur.from, cut.from})
			}
			cur.from = cut.to
			if !cur.to.After(cur.from) {
				break
			}
		}
		if cur.to.After(cur.from) {
			out = append(out, cur)
		}
	}
	return out
}

// intersect keeps the parts of a inside b; both normalized.
func intersect(a, b []span) []span {
	var out []span
	for _, s := range a {
		for _, w := range b {
			from, to := later(s.from, w.from), earlier(s.to, w.to)
			if to.After(from) {
				out = append(out, span{from, to})
			}
		}
	}
	return normalize(out)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// windows are the working hours of each working day in the period.
func (w WorkDay) windows(p Period, loc *time.Location) []span {
	var out []span
	for d := p.From; d.Before(p.To); d = d.AddDate(0, 0, 1) {
		day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		if !w.Days[day.Weekday()] {
			continue
		}
		// Hours and minutes on the wall clock, so a daylight-saving day
		// still opens at 9:00.
		at := func(off time.Duration) time.Time {
			return time.Date(day.Year(), day.Month(), day.Day(), int(off/time.Hour), int(off%time.Hour/time.Minute), 0, 0, loc)
		}
		out = append(out, span{at(w.Start), at(w.End)})
	}
	return out
}

// workingSpans is a task's countable time within the period: in progress, not
// deferred, inside working hours.
func workingSpans(t tasks.Task, windows []span, now time.Time) []span {
	return intersect(subtract(inProgressSpans(t, now), snoozedSpans(t, now)), windows)
}

// share splits one person's time between their tasks: each stretch goes to
// the tasks in progress during it, in equal parts. Keyed by task id, seconds.
func share(byTask map[string][]span) map[string]float64 {
	type edge struct {
		at   time.Time
		task string
		in   bool
	}
	var edges []edge
	for id, ss := range byTask {
		for _, s := range ss {
			edges = append(edges, edge{s.from, id, true}, edge{s.to, id, false})
		}
	}
	sort.Slice(edges, func(a, b int) bool {
		if !edges[a].at.Equal(edges[b].at) {
			return edges[a].at.Before(edges[b].at)
		}
		return !edges[a].in && edges[b].in // close before open at the same instant
	})
	out := make(map[string]float64, len(byTask))
	active := map[string]bool{}
	var last time.Time
	for _, e := range edges {
		if n := len(active); n > 0 {
			part := e.at.Sub(last).Seconds() / float64(n)
			for id := range active {
				out[id] += part
			}
		}
		last = e.at
		if e.in {
			active[e.task] = true
		} else {
			delete(active, e.task)
		}
	}
	return out
}

// toMinutes turns a person's seconds per task into whole minutes that add up
// to their rounded total: floor each, then hand the minutes left over to the
// largest remainders. A plain round per task could push the person's sum past
// the working minutes it was cut from.
func toMinutes(secs map[string]float64) map[string]int {
	type part struct {
		id   string
		rest float64
	}
	var total float64
	out := make(map[string]int, len(secs))
	parts := make([]part, 0, len(secs))
	sum := 0
	for id, s := range secs {
		m := s / 60
		total += m
		out[id] = int(math.Floor(m))
		sum += out[id]
		parts = append(parts, part{id, m - math.Floor(m)})
	}
	sort.Slice(parts, func(a, b int) bool {
		if parts[a].rest != parts[b].rest {
			return parts[a].rest > parts[b].rest
		}
		return parts[a].id < parts[b].id
	})
	for i := 0; i < int(math.Round(total))-sum && i < len(parts); i++ {
		out[parts[i].id]++
	}
	for id, m := range out {
		if m == 0 {
			delete(out, id)
		}
	}
	return out
}

// autoShare is one person's automatic time on one task within the period.
type autoShare struct {
	Hidden    bool
	TaskID    string
	TaskTitle string
	Status    string
	ProjectID string
	Author    string
	Minutes   int
}

// autoTime counts each person's in-progress time on the tasks they are
// responsible for now — the history does not say who was on a task at the
// time of a move, so today's people carry it.
func autoTime(ts []tasks.Task, people map[string]bool, p Period, w WorkDay, loc *time.Location, now time.Time, canView func(tasks.Task) bool) []autoShare {
	windows := w.windows(p, loc)
	if len(windows) == 0 {
		return nil
	}
	byID := make(map[string]tasks.Task, len(ts))
	perPerson := map[string]map[string][]span{}
	for _, t := range ts {
		ss := workingSpans(t, windows, now)
		if len(ss) == 0 {
			continue
		}
		byID[t.ID] = t
		for _, r := range t.Responsible {
			who := strings.ToLower(r.Email)
			if !people[who] {
				continue
			}
			if perPerson[who] == nil {
				perPerson[who] = map[string][]span{}
			}
			perPerson[who][t.ID] = ss
		}
	}
	var out []autoShare
	for who, spans := range perPerson {
		for id, m := range toMinutes(share(spans)) {
			t := byID[id]
			a := autoShare{Author: who, Minutes: m, Hidden: !canView(t)}
			if !a.Hidden {
				a.TaskID, a.TaskTitle, a.Status, a.ProjectID = t.ID, t.Title, t.Status, t.LinkedProjectID
			}
			out = append(out, a)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Author != out[b].Author {
			return out[a].Author < out[b].Author
		}
		return out[a].TaskID < out[b].TaskID
	})
	return out
}
