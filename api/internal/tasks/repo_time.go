package tasks

import (
	"context"
	"errors"
	"regexp"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Time-tracking sentinels. The handler maps each onto a status code, so the
// "is a timer already running" question is answered by the same atomic write
// that would have started one — not by a read the caller could race.
var (
	// ErrTimerAlreadyRunning — this person already has a stopwatch on this
	// task. Returned by StartTimer when the guarded update matches nothing.
	ErrTimerAlreadyRunning = errors.New("timer already running")
	// ErrNoTimer — stop was called with no stopwatch to stop.
	ErrNoTimer = errors.New("no running timer")
	// ErrNoTimeEntry — the entry id isn't on the task (already deleted).
	ErrNoTimeEntry = errors.New("time entry not found")
)

// FindRunningTimer returns the task on which `author` currently has a
// stopwatch, or ErrNotFound when they have none.
//
// Used to refuse a second concurrent timer: two running clocks mean the same
// hour gets billed twice, and the person is only ever doing one of them.
func (r *Repo) FindRunningTimer(ctx context.Context, author string) (Task, error) {
	var t Task
	err := r.coll.FindOne(ctx, bson.M{"time_timers.author": author}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Task{}, ErrNotFound
	}
	return t, err
}

// FindRunningTimers returns every task with a clock running on it.
func (r *Repo) FindRunningTimers(ctx context.Context) ([]Task, error) {
	cur, err := r.coll.Find(ctx, bson.M{"time_timers.0": bson.M{"$exists": true}})
	if err != nil {
		return nil, err
	}
	var out []Task
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// StartTimer pushes a stopwatch onto the task, refusing a duplicate for the
// same author.
//
// The `$ne` in the filter is what makes it safe: a double-click can't produce
// two timers, because the second update matches no document rather than
// racing a preceding read.
func (r *Repo) StartTimer(ctx context.Context, id string, tm TimeTimer) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "time_timers.author": bson.M{"$ne": tm.Author}},
		bson.M{
			"$push": bson.M{"time_timers": tm},
			"$set":  bson.M{"updated_at": nowUTC()},
		})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrTimerAlreadyRunning
	}
	return nil
}

// StopTimer removes the author's stopwatch and appends the finished entry in
// a single update, so there is no window in which the span is both recorded
// and still running. Returns ErrNoTimer when there was nothing to stop.
//
// `$pull` and `$push` target different arrays, which is the only reason they
// may share one update document.
//
// The filter names the clock by its start too, so a stop planned against one
// clock never lands on another the owner started since.
func (r *Repo) StopTimer(ctx context.Context, id, author string, startedAt time.Time, e TimeEntry) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "time_timers": bson.M{"$elemMatch": bson.M{"author": author, "started_at": startedAt}}},
		bson.M{
			"$pull": bson.M{"time_timers": bson.M{"author": author}},
			"$push": bson.M{"time_entries": e},
			"$inc":  bson.M{"time_spent_minutes": e.Minutes},
			"$set":  bson.M{"updated_at": e.At},
		})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNoTimer
	}
	return nil
}

// CancelTimer discards a running stopwatch without recording anything.
func (r *Repo) CancelTimer(ctx context.Context, id, author string) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "time_timers.author": author},
		bson.M{
			"$pull": bson.M{"time_timers": bson.M{"author": author}},
			"$set":  bson.M{"updated_at": nowUTC()},
		})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNoTimer
	}
	return nil
}

// AddTimeEntry appends a hand-entered amount and advances the denormalised
// total in the same write.
func (r *Repo) AddTimeEntry(ctx context.Context, id string, e TimeEntry) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id},
		bson.M{
			"$push": bson.M{"time_entries": e},
			"$inc":  bson.M{"time_spent_minutes": e.Minutes},
			"$set":  bson.M{"updated_at": e.At},
		})
	return err
}

// UpdateTimeEntryComment rewrites one entry's note in place.
//
// Only the comment. The minutes are deliberately not editable: the total on
// the task is denormalised from them, and a log whose amounts can be revised
// after the fact stops being evidence of anything. Wrong amount → delete the
// row and log it again, which leaves the correction visible.
//
// The positional `$` needs the array element matched in the filter, which is
// also what makes a stale entry id return ErrNoTimeEntry rather than writing
// nothing and reporting success.
func (r *Repo) UpdateTimeEntryComment(ctx context.Context, id, entryID, comment string) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "time_entries.id": entryID},
		bson.M{"$set": bson.M{
			"time_entries.$.comment": comment,
			"updated_at":             nowUTC(),
		}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNoTimeEntry
	}
	return nil
}

// DeleteTimeEntry pulls one entry and subtracts its minutes from the total.
//
// The filter requires the entry to still be present, so a repeated delete
// returns ErrNoTimeEntry instead of decrementing the total twice.
func (r *Repo) DeleteTimeEntry(ctx context.Context, id, entryID string, minutes int) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "time_entries.id": entryID},
		bson.M{
			"$pull": bson.M{"time_entries": bson.M{"id": entryID}},
			"$inc":  bson.M{"time_spent_minutes": -minutes},
			"$set":  bson.M{"updated_at": nowUTC()},
		})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNoTimeEntry
	}
	return nil
}

// WithTimeIn returns the tasks holding at least one time entry by one of
// authors dated within [from, to): by its StartedAt when it has one, else by
// At — the day a report files it under. Every status counts, closed and
// archived included. Authors match case-insensitively, the way the address
// was typed when the entry was written. The discussion arrays are left out:
// a time report reads none of them.
func (r *Repo) WithTimeIn(ctx context.Context, authors []string, from, to time.Time) ([]Task, error) {
	if len(authors) == 0 {
		return nil, nil
	}
	who := emailsFold(authors)
	window := bson.M{"$gte": from, "$lt": to}
	filter := bson.M{"time_entries": bson.M{"$elemMatch": bson.M{
		"author": bson.M{"$in": who},
		"$or": bson.A{
			bson.M{"started_at": window},
			bson.M{"started_at": nil, "at": window},
		},
	}}}
	opts := options.Find().SetProjection(bson.M{
		"comments": 0, "history": 0, "checkins": 0, "escalations": 0,
	})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var out []Task
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// InProgressDuring returns the tasks one of people is responsible for now
// that were in progress at some point of [from, to): moved to in_progress
// before to, and either in progress still or changed since from (a move out
// stamps updated_at). A superset the caller cuts exactly from the history.
// Logged time and the discussion are left out; the history and the snooze
// log are what the automatic count reads.
func (r *Repo) InProgressDuring(ctx context.Context, people []string, from, to time.Time) ([]Task, error) {
	if len(people) == 0 {
		return nil, nil
	}
	filter := bson.M{
		"responsible.email": bson.M{"$in": emailsFold(people)},
		"history":           bson.M{"$elemMatch": bson.M{"to": StatusInProgress, "at": bson.M{"$lt": to}}},
		"$or": bson.A{
			bson.M{"status": StatusInProgress},
			bson.M{"updated_at": bson.M{"$gte": from}},
		},
	}
	opts := options.Find().SetProjection(bson.M{
		"comments": 0, "checkins": 0, "escalations": 0, "time_entries": 0,
	})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var out []Task
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// emailsFold matches each address case-insensitively, the way it was typed
// wherever it was stored.
func emailsFold(emails []string) bson.A {
	out := make(bson.A, 0, len(emails))
	for _, e := range emails {
		out = append(out, bson.Regex{Pattern: "^" + regexp.QuoteMeta(e) + "$", Options: "i"})
	}
	return out
}
