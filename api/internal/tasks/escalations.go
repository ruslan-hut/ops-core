package tasks

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// SystemInitiator is the synthetic email stamped on auto-created escalations.
// Picked so the audit log can distinguish ladder-driven entries from
// human-issued ones (which always carry a real user email).
const SystemInitiator = "system"

// SystemInitiatorName is the display name paired with SystemInitiator. Kept
// short so it fits a chip cleanly in the UI.
const SystemInitiatorName = "Auto-escalation"

// systemResolver stands for the system as the one who resolved an escalation
// when no person did: the boot-time backfills.
var systemResolver = Person{Email: SystemInitiator, Name: SystemInitiatorName}

// AddEscalation appends an escalation entry to a task and bumps its
// updated_at. Used by both the human-driven HTTP handler and the sweeper.
// Returns the persisted escalation (with ID and CreatedAt populated).
func (r *Repo) AddEscalation(ctx context.Context, taskID string, level int, reason, initiator, initiatorName string) (Escalation, error) {
	e := Escalation{
		ID:            "e" + uuid.NewString(),
		Level:         level,
		Reason:        reason,
		Initiator:     initiator,
		InitiatorName: initiatorName,
		CreatedAt:     nowUTC(),
	}
	err := r.Update(ctx, taskID,
		bson.M{"updated_at": e.CreatedAt},
		bson.M{"escalations": e})
	return e, err
}

// MarkMissed records that a task's current deadline has passed unmet:
// increments missed_deadline_count and stamps last_missed_at = now.
// Returns the new count so callers can pick the ladder level.
func (r *Repo) MarkMissed(ctx context.Context, taskID string) (int, error) {
	now := nowUTC()
	res := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": taskID},
		bson.M{
			"$inc": bson.M{"missed_deadline_count": 1},
			"$set": bson.M{"last_missed_at": now, "updated_at": now},
		},
		// Return the document AFTER the update so we can read the new count.
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	)
	var t Task
	if err := res.Decode(&t); err != nil {
		return 0, err
	}
	return t.MissedDeadlineCount, nil
}

// ErrEscalationNotFound is returned by ResolveEscalation when the inner
// $-positional update finds no matching unresolved entry.
var ErrEscalationNotFound = errors.New("escalation not found or already resolved")

// ResolveEscalation marks an escalation resolved with the supplied resolution
// text, by whoever resolved it. If newDeadline is non-nil it also writes the
// task's deadline (used by L1/L2 resolutions where the team commits to a new
// target). Caller has already validated permissions and per-level field
// requirements.
func (r *Repo) ResolveEscalation(ctx context.Context, taskID, escID, resolution string, by Person, newDeadline *time.Time, now time.Time) error {
	set := bson.M{
		"escalations.$.resolution":       resolution,
		"escalations.$.resolved_at":      now,
		"escalations.$.resolved_by":      by.Email,
		"escalations.$.resolved_by_name": by.Name,
		"updated_at":                     now,
	}
	if newDeadline != nil {
		set["deadline"] = newDeadline
		// Reset the missed marker so the sweeper sees the new deadline as fresh.
		// Counter intentionally stays — it's a record of how many times *this
		// task* has slipped, not how many times the *current* deadline has.
		set["last_missed_at"] = nil
		// Same logic for the inbox-deadline dedupe stamps: a new deadline
		// re-arms both deadline_soon and deadline_passed so the responsible
		// list sees a fresh pair of inbox rows on the new schedule. Without
		// this, a task whose L1 was resolved with a future deadline would
		// silently skip the soon ping (stamp from the previous cycle is
		// still set).
		set["inbox_deadline_soon_at"] = nil
		set["inbox_deadline_passed_at"] = nil
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID, "escalations.id": escID, "escalations.resolved_at": nil},
		bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrEscalationNotFound
	}
	return nil
}

// closingResolution is the resolution stamped on the escalations a task still
// had open when it finished. Stored as data in the team's language, like the
// sweeper's auto-escalation reasons. Empty for a status that doesn't finish
// the task — reopening leaves escalations alone.
func closingResolution(status string) string {
	switch status {
	case StatusClosed:
		return "Задачу закрито"
	case StatusArchived:
		return "Задачу архівовано"
	}
	return ""
}

// resolveOpen marks every unresolved escalation resolved, in place — the
// in-memory twin of ResolveOpenEscalations, for a handler that broadcasts the
// copy it already holds.
func resolveOpen(escs []Escalation, resolution string, by Person, at time.Time) {
	for i := range escs {
		if escs[i].ResolvedAt == nil {
			escs[i].ResolvedAt = &at
			escs[i].Resolution = resolution
			escs[i].ResolvedBy, escs[i].ResolvedByName = by.Email, by.Name
		}
	}
}

// ResolveOpenEscalations resolves every open escalation on the tasks matching
// filter. A finished task has nothing left to escalate, and an entry left open
// keeps counting in dashboards, reports and the digest long after the work is
// done. One UpdateMany with an array filter, so an escalation pushed between
// the caller's read and this write is resolved too rather than overwritten.
// Returns the number of tasks touched.
func (r *Repo) ResolveOpenEscalations(ctx context.Context, filter bson.M, resolution string, by Person) (int64, error) {
	f := bson.M{"escalations": bson.M{"$elemMatch": bson.M{"resolved_at": nil}}}
	for k, v := range filter {
		f[k] = v
	}
	res, err := r.coll.UpdateMany(ctx, f,
		bson.M{"$set": bson.M{
			"escalations.$[e].resolved_at":      nowUTC(),
			"escalations.$[e].resolution":       resolution,
			"escalations.$[e].resolved_by":      by.Email,
			"escalations.$[e].resolved_by_name": by.Name,
		}},
		options.UpdateMany().SetArrayFilters([]any{bson.M{"e.resolved_at": nil}}))
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// ResolveEscalationsOfFinished is the backfill for tasks that finished before
// Move started resolving escalations on close (and the safety net if that
// best-effort step ever fails). Idempotent and cheap when there is nothing to
// do, so it runs on every boot.
func (r *Repo) ResolveEscalationsOfFinished(ctx context.Context) (int64, error) {
	var total int64
	for _, status := range []string{StatusClosed, StatusArchived} {
		n, err := r.ResolveOpenEscalations(ctx, bson.M{"status": status}, closingResolution(status), systemResolver)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
