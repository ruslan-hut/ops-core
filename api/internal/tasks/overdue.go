package tasks

import (
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// workCalendar is the zone and the weekdays a working day is counted in.
type workCalendar struct {
	loc  *time.Location
	days [7]bool // indexed by time.Weekday
}

var calendar atomic.Pointer[workCalendar]

// UseWorkCalendar sets OpsCore's zone and its working weekdays (the time
// report's, time_report.work_days). Unset, or with no working day at all, it is
// Monday to Friday in UTC.
func UseWorkCalendar(loc *time.Location, days [7]bool) {
	if loc == nil {
		loc = time.UTC
	}
	if days == ([7]bool{}) {
		days = weekdays
	}
	calendar.Store(&workCalendar{loc: loc, days: days})
}

var weekdays = [7]bool{time.Monday: true, time.Tuesday: true, time.Wednesday: true, time.Thursday: true, time.Friday: true}

func currentCalendar() workCalendar {
	if c := calendar.Load(); c != nil {
		return *c
	}
	return workCalendar{loc: time.UTC, days: weekdays}
}

// AddWorkday is the same wall-clock time on the next working day in OpsCore's
// zone: with Monday to Friday, Friday 15:00 gives Monday 15:00, and so does
// Saturday 15:00.
func AddWorkday(t time.Time) time.Time {
	c := currentCalendar()
	d := t.In(c.loc)
	for i := 0; i < 7; i++ {
		d = d.AddDate(0, 0, 1)
		if c.days[d.Weekday()] {
			break
		}
	}
	return d.UTC()
}

// DeadlineOnDoer reports whether the deadline is the doers' to keep right now:
// the task is open and not waiting on its reviewer. Work handed in for review is
// no longer late on the doer's side, whatever the date says.
func (t Task) DeadlineOnDoer() bool {
	switch t.Status {
	case StatusClosed, StatusArchived, StatusAwaitingReview:
		return false
	}
	return true
}

// OverdueForDoer reports whether the task is late for the people doing it: its
// deadline has passed while the work is still theirs (DeadlineOnDoer). The one
// answer to "is it overdue" for the doer, their counters and their lists;
// DoerOverdueFilter is the same rule for Mongo.
func (t Task) OverdueForDoer(now time.Time) bool {
	return t.Deadline != nil && t.Deadline.Before(now) && t.DeadlineOnDoer()
}

// DoerOverdueFilter is OverdueForDoer as a Mongo filter.
func DoerOverdueFilter(now time.Time) bson.M {
	return bson.M{
		"deadline": bson.M{"$ne": nil, "$lt": now},
		"status":   bson.M{"$nin": []string{StatusClosed, StatusArchived, StatusAwaitingReview}},
	}
}

// ReviewDueAt is when the review of work handed in becomes late:
// max(deadline, handed in + one working day), so work handed in an hour before
// the deadline does not light up at the reviewer at once. ok is false when the
// task is not in review or has no deadline. A task in review from before the
// hand-in time was recorded counts from its deadline.
func (t Task) ReviewDueAt() (time.Time, bool) {
	if t.Status != StatusAwaitingReview || t.Deadline == nil {
		return time.Time{}, false
	}
	due := *t.Deadline
	if t.ReviewRequestedAt != nil {
		if grace := AddWorkday(*t.ReviewRequestedAt); grace.After(due) {
			due = grace
		}
	}
	return due, true
}

// ReviewOverdue reports whether the review has waited past ReviewDueAt — the
// reviewer's lateness, never the doer's.
func (t Task) ReviewOverdue(now time.Time) bool {
	due, ok := t.ReviewDueAt()
	return ok && now.After(due)
}

// DeadlineAfterReturn is the deadline work sent back from review gets: the
// time the doer had left when they handed it in, counted again from the
// return, and at least one working day — never earlier than the deadline it
// had. submitted is when it was handed in, nil when unknown (counted as no time
// left). ok is false when the deadline stays as it is.
func DeadlineAfterReturn(deadline time.Time, submitted *time.Time, returned time.Time) (time.Time, bool) {
	var left time.Duration
	if submitted != nil {
		left = deadline.Sub(*submitted)
	}
	next := returned.Add(left)
	if floor := AddWorkday(returned); floor.After(next) {
		next = floor
	}
	if !next.After(deadline) {
		return deadline, false
	}
	return next.UTC(), true
}

// reviewMoveFields is what a move into or out of review writes beside the
// status: the hand-in time on a move into awaiting_review, and on sending work
// back (awaiting_review → awaiting_start) the deadline DeadlineAfterReturn
// gives, with its row for deadline_changes. at is the time of the move. The
// inbox deadline stamps are re-armed with the new deadline, as an escalation
// resolved with a new date does; last_missed_at needs nothing, the sweeper
// compares it with the deadline.
func reviewMoveFields(t Task, to string, at time.Time, c *httpx.Claims) (bson.M, *DeadlineChange) {
	set := bson.M{}
	switch {
	case to == StatusAwaitingReview:
		// A reopen of closed work counts as a hand-in too: the review starts
		// over, and a return gives the doer the working-day floor.
		set["review_requested_at"] = at
	case t.Status == StatusAwaitingReview && to == StatusAwaitingStart && t.Deadline != nil:
		next, ok := DeadlineAfterReturn(*t.Deadline, t.ReviewRequestedAt, at)
		if !ok {
			break
		}
		ch, moved := newDeadlineChange(t.Deadline, next, DeadlineViaReviewReturn, "", c, at)
		if !moved {
			break
		}
		ch.Status, ch.Role = changeStamp(c, t)
		set["deadline"] = next
		set["inbox_deadline_soon_at"] = nil
		set["inbox_deadline_passed_at"] = nil
		return set, &ch
	}
	return set, nil
}

// LastHandIn is the time of the last move into awaiting_review in a task's
// history, nil when there is none.
func LastHandIn(history []HistoryItem) *time.Time {
	for i := len(history) - 1; i >= 0; i-- {
		if h := history[i]; h.To == StatusAwaitingReview && h.From != StatusAwaitingReview {
			at := h.At
			return &at
		}
	}
	return nil
}
