package workstations

import (
	"sort"
	"time"
)

// Flag codes: what a PC is missing.
const (
	// FlagSilent — no run for SilentWorkdays working days.
	FlagSilent = "silent"
	// FlagMissedScheduled — the PC was switched on that day (a Startup run
	// or a boot time in it), and no Scheduled run came that day nor at the
	// next start, when the task catches up a run it missed.
	FlagMissedScheduled = "missed_scheduled"
	// FlagDryRun — the last run was DryRun on a PC that should Clean.
	FlagDryRun = "dry_run"
	// FlagErrors — the last run had errors.
	FlagErrors = "errors"
)

const (
	// Window is how far back the page reads runs: errors are counted over it.
	Window = 30 * 24 * time.Hour
	// missedLookback is how many past days are checked for a skipped
	// Scheduled run.
	missedLookback = 14
	// catchUpGrace is how long after the next start a Scheduled run still
	// counts as the catch-up of a missed one (the task starts it once the
	// PC is up, after the script's warning).
	catchUpGrace = 3 * time.Hour
)

// Calendar says which days are working days, in the company's time zone.
type Calendar struct {
	Loc      *time.Location
	WorkDays [7]bool // indexed by time.Weekday
}

// DefaultCalendar is Monday to Friday in loc.
func DefaultCalendar(loc *time.Location) Calendar {
	if loc == nil {
		loc = time.UTC
	}
	return Calendar{Loc: loc, WorkDays: [7]bool{time.Monday: true, time.Tuesday: true,
		time.Wednesday: true, time.Thursday: true, time.Friday: true}}
}

// dayStart is local midnight of t's day.
func (c Calendar) dayStart(t time.Time) time.Time {
	l := t.In(c.Loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, c.Loc)
}

// IsWorkday reports whether t falls on a working day.
func (c Calendar) IsWorkday(t time.Time) bool { return c.WorkDays[t.In(c.Loc).Weekday()] }

// silentCutoff is the start of the n-th working day before now's day: a PC
// whose last run started before it has not reported on n working days.
func (c Calendar) silentCutoff(now time.Time, n int) time.Time {
	d := c.dayStart(now)
	if n < 1 || !c.anyWorkday() {
		return d
	}
	for found := 0; found < n; {
		d = d.AddDate(0, 0, -1)
		if c.WorkDays[d.Weekday()] {
			found++
		}
	}
	return d
}

func (c Calendar) anyWorkday() bool {
	for _, w := range c.WorkDays {
		if w {
			return true
		}
	}
	return false
}

// workdaysBetween counts the working days after from's day and before to's.
func (c Calendar) workdaysBetween(from, to time.Time) int {
	n := 0
	end := c.dayStart(to)
	for d := c.dayStart(from).AddDate(0, 0, 1); d.Before(end); d = d.AddDate(0, 0, 1) {
		if c.WorkDays[d.Weekday()] {
			n++
		}
	}
	return n
}

// Flag is one thing a PC is missing.
type Flag struct {
	Code string `json:"code"`
	// Workdays — silent: working days without a run.
	Workdays int `json:"workdays,omitempty"`
	// Days — missed_scheduled: the local days (YYYY-MM-DD), oldest first.
	Days []string `json:"days,omitempty"`
	// Errors — errors: how many the last run had.
	Errors int64 `json:"errors,omitempty"`
}

// Status is a PC as the page shows it.
type Status struct {
	Workstation
	LastRun       *Run            `json:"lastRun,omitempty"`
	LastByTrigger map[string]*Run `json:"lastByTrigger"`
	LastReportAt  *time.Time      `json:"lastReportAt,omitempty"`
	Runs30d       int             `json:"runs30d"`
	Errors30d     int64           `json:"errors30d"`
	Flags         []Flag          `json:"flags"`

	missed []missedDay
}

// missedDay is a day without its Scheduled run, and when OpsCore could
// first tell: the arrival of the report that showed the next start.
type missedDay struct {
	day       time.Time
	decidedAt time.Time
}

// Evaluate builds a PC's status from its runs within Window (any order) and
// its last run ever. A retired PC carries no flags.
func Evaluate(ws Workstation, runs []Run, last *Run, now time.Time, cal Calendar, silentWorkdays int) Status {
	st := Status{Workstation: ws, LastRun: last, LastByTrigger: map[string]*Run{}, Flags: []Flag{}}
	since := now.Add(-Window)
	for i := range runs {
		r := &runs[i]
		if cur := st.LastByTrigger[r.Trigger]; cur == nil || r.StartedAt.After(cur.StartedAt) {
			st.LastByTrigger[r.Trigger] = r
		}
		if st.LastReportAt == nil || r.ReceivedAt.After(*st.LastReportAt) {
			t := r.ReceivedAt
			st.LastReportAt = &t
		}
		if !r.StartedAt.Before(since) {
			st.Runs30d++
			st.Errors30d += r.Errors
		}
	}
	if last != nil && (st.LastReportAt == nil || last.ReceivedAt.After(*st.LastReportAt)) {
		t := last.ReceivedAt
		st.LastReportAt = &t
	}
	if !ws.Active {
		return st
	}
	if last == nil || last.StartedAt.Before(cal.silentCutoff(now, silentWorkdays)) {
		f := Flag{Code: FlagSilent, Workdays: silentWorkdays}
		if last != nil {
			f.Workdays = cal.workdaysBetween(last.StartedAt, now)
		}
		st.Flags = append(st.Flags, f)
	}
	st.missed = missedScheduled(runs, now, cal)
	if len(st.missed) > 0 {
		f := Flag{Code: FlagMissedScheduled}
		for _, m := range st.missed {
			f.Days = append(f.Days, m.day.Format(time.DateOnly))
		}
		st.Flags = append(st.Flags, f)
	}
	if last != nil && ws.ExpectedMode == ModeClean && last.Mode == ModeDryRun {
		st.Flags = append(st.Flags, Flag{Code: FlagDryRun})
	}
	if last != nil && last.Errors > 0 {
		st.Flags = append(st.Flags, Flag{Code: FlagErrors, Errors: last.Errors})
	}
	return st
}

type boot struct {
	at, receivedAt time.Time
}

// missedScheduled finds the days of the last missedLookback (yesterday
// back) on which the PC started — a Startup run or a run's boot time in the
// day — and no Scheduled run answers for it: none from the day's start to
// shortly after the next start. Each Scheduled run answers for one day, so
// a catch-up run the morning after can't also stand for that morning's own
// day. A day with no start after it yet is not decided.
func missedScheduled(runs []Run, now time.Time, cal Calendar) []missedDay {
	var boots []boot
	var sched []time.Time
	for _, r := range runs {
		if r.BootTime != nil {
			boots = append(boots, boot{*r.BootTime, r.ReceivedAt})
		}
		switch r.Trigger {
		case TriggerStartup:
			boots = append(boots, boot{r.StartedAt, r.ReceivedAt})
		case TriggerScheduled:
			sched = append(sched, r.StartedAt)
		}
	}
	if len(boots) == 0 {
		return nil
	}
	sort.Slice(boots, func(i, j int) bool { return boots[i].at.Before(boots[j].at) })
	sort.Slice(sched, func(i, j int) bool { return sched[i].Before(sched[j]) })
	used := make([]bool, len(sched))

	var out []missedDay
	today := cal.dayStart(now)
	for back := missedLookback; back >= 1; back-- {
		start := today.AddDate(0, 0, -back)
		end := start.AddDate(0, 0, 1)
		on := false
		var next *boot
		for i := range boots {
			b := &boots[i]
			if !b.at.Before(start) && b.at.Before(end) {
				on = true
			}
			if !b.at.Before(end) {
				if next == nil || b.at.Before(next.at) {
					next = b
				}
			}
		}
		if !on || next == nil {
			continue
		}
		decided := next.receivedAt
		for _, b := range boots {
			if !b.at.Before(end) && b.receivedAt.Before(decided) {
				decided = b.receivedAt
			}
		}
		limit := next.at.Add(catchUpGrace)
		found := false
		for i, s := range sched {
			if used[i] || s.Before(start) {
				continue
			}
			if s.After(limit) {
				break
			}
			used[i], found = true, true
			break
		}
		if !found {
			out = append(out, missedDay{day: start, decidedAt: decided})
		}
	}
	return out
}
