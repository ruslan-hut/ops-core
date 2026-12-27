package tasks

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// DefaultTimerCapMinutes is the longest span a stopwatch records when the
// config names none: 10 hours.
const DefaultTimerCapMinutes = 10 * 60

// TimerPolicy is what bounds a stopwatch span: the cap on one entry, and the
// working day whose end stops every clock started during it. One working day
// for everybody (time_report in the config), in Loc.
type TimerPolicy struct {
	CapMinutes int
	WorkEnd    time.Duration  // since midnight
	WorkDays   [7]bool        // indexed by time.Weekday
	Loc        *time.Location // nil means UTC
}

// WithTimerPolicy sets the cap and the working day the clocks run in. Without
// it a stop is capped at DefaultTimerCapMinutes and nothing stops at day end.
func (h *Handler) WithTimerPolicy(p TimerPolicy) *Handler {
	h.timers = p
	return h
}

func (h *Handler) timerCap() int {
	if h.timers.CapMinutes > 0 {
		return h.timers.CapMinutes
	}
	return DefaultTimerCapMinutes
}

// dayEndStop says when the end of the working day stops a clock started at
// start, as of now: at the end of the day it was started on, when that is a
// working day, it started before the day ended, and the end has passed. A
// clock started after hours or on a day off is overtime and is left running —
// the cap bounds it when it stops.
func (p TimerPolicy) dayEndStop(start, now time.Time) (time.Time, bool) {
	loc := p.Loc
	if loc == nil {
		loc = time.UTC
	}
	if p.WorkEnd <= 0 {
		return time.Time{}, false
	}
	s := start.In(loc)
	if !p.WorkDays[s.Weekday()] {
		return time.Time{}, false
	}
	y, m, d := s.Date()
	// Wall-clock hour and minute, not midnight + duration: on a day the
	// clocks change the two differ by an hour.
	end := time.Date(y, m, d, int(p.WorkEnd/time.Hour), int(p.WorkEnd%time.Hour/time.Minute), 0, 0, loc)
	if !s.Before(end) || now.Before(end) {
		return time.Time{}, false
	}
	return end.UTC(), true
}

// timerEntry builds the entry a stopped clock records: the span from start to
// end, rounded to the minute (at least 1), cut to capMinutes when it ran
// longer — then Truncated, with what the clock measured kept beside it.
func timerEntry(author, name, comment string, start, end, at time.Time, capMinutes int) TimeEntry {
	minutes := elapsedMinutes(start, end)
	e := TimeEntry{
		ID: "tm" + uuid.NewString(), Author: author, Name: name,
		Minutes: minutes, Comment: strings.TrimSpace(comment), Source: TimeSourceTimer,
		At: at,
	}
	if capMinutes > 0 && minutes > capMinutes {
		e.Minutes, e.Truncated, e.MeasuredMinutes = capMinutes, true, minutes
		end = start.Add(time.Duration(capMinutes) * time.Minute)
	}
	s, f := start, end
	e.StartedAt, e.EndedAt = &s, &f
	return e
}

// TimerStopNotifier is the Telegram half of telling someone the end of the
// working day stopped their clock. Satisfied by *tg.Bot; optional.
type TimerStopNotifier interface {
	NotifyTimerAutoStopped(ctx context.Context, t Task, e TimeEntry, recipient string)
}

// StopTimersAtDayEnd stops every clock the end of the working day has caught
// (TimerPolicy.dayEndStop): the entry ends at the end of the day, carries
// AutoStopped and the cap, and its owner is told in the inbox and Telegram.
// Run by the scheduler at the end of the working day and once at start, so a
// restart over the end of the day loses nothing. Returns how many it stopped.
func (h *Handler) StopTimersAtDayEnd(ctx context.Context, now time.Time) int {
	running, err := h.repo.FindRunningTimers(ctx)
	if err != nil {
		slog.Error("timers.day_end.find", "err", err)
		return 0
	}
	stopped := 0
	for _, t := range running {
		for _, tm := range t.TimeTimers {
			end, ok := h.timers.dayEndStop(tm.StartedAt, now)
			if !ok {
				continue
			}
			e := timerEntry(tm.Author, tm.Name, "", tm.StartedAt, end, now.UTC(), h.timerCap())
			e.AutoStopped = TimerStopEndOfDay
			if err := h.repo.StopTimer(ctx, t.ID, tm.Author, tm.StartedAt, e); err != nil {
				// ErrNoTimer: its owner stopped it meanwhile — nothing to do.
				if !errors.Is(err, ErrNoTimer) {
					slog.Error("timers.day_end.stop", "task", t.ID, "author", tm.Author, "err", err)
				}
				continue
			}
			stopped++
			updated, err := h.repo.Get(ctx, t.ID)
			if err != nil {
				slog.Warn("timers.day_end.reload", "task", t.ID, "err", err)
				updated = t
			} else {
				h.broadcastTask(realtime.EventTaskUpdated, updated)
			}
			h.notifyTimerAutoStopped(ctx, updated, e)
		}
	}
	if stopped > 0 {
		slog.Info("timers.day_end", "stopped", stopped)
	}
	return stopped
}

// notifyTimerAutoStopped tells the clock's owner it was stopped and how much
// was recorded, so they add the rest by hand if they kept working.
func (h *Handler) notifyTimerAutoStopped(ctx context.Context, t Task, e TimeEntry) {
	loc := h.timers.Loc
	if loc == nil {
		loc = time.UTC
	}
	if h.mentions != nil {
		args := map[string]string{
			"time":    e.EndedAt.In(loc).Format("15:04"),
			"minutes": strconv.Itoa(e.Minutes),
		}
		if err := h.mentions.WriteChanged(ctx, t.ID, t.Title, "", "", changeTimerAutoStopped, args, []string{e.Author}); err != nil {
			slog.Warn("timers.day_end.inbox", "task", t.ID, "err", err)
		}
	}
	if n, ok := h.tg.(TimerStopNotifier); ok && n != nil {
		n.NotifyTimerAutoStopped(ctx, t, e, e.Author)
	}
}
