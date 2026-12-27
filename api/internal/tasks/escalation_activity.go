package tasks

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// What was done on a task, as named in the resolution of the auto-escalation it
// cleared. Data in the team's language, like the sweeper's reasons.
const (
	activityComment    = "коментар"
	activityCheckin    = "чекін"
	activityStatus     = "зміна статусу"
	activityDeadline   = "перенесення дедлайну"
	activityStep       = "відмітка кроку"
	activityCheckpoint = "відмітка контрольної точки"
)

// activity is one thing someone did on a task. An auto-escalation says the task
// went quiet past its deadline; anything done on it after that answers it.
type activity struct {
	Kind  string
	By    string // display name, the email when there is none; empty when unknown
	Email string // empty when unknown
	At    time.Time
}

func newActivity(kind, name, email string, at time.Time) activity {
	return activity{Kind: kind, By: activityBy(name, email), Email: email, At: at}
}

// resolver is who resolved the auto-escalation this activity cleared: its
// author, the system when the record doesn't say who it was.
func (a activity) resolver() Person {
	if a.Email == "" {
		return systemResolver
	}
	return Person{Email: a.Email, Name: a.By}
}

func activityBy(name, email string) string {
	if n := strings.TrimSpace(name); n != "" {
		return n
	}
	return email
}

// activityResolution is the resolution stamped on an auto-escalation the
// activity cleared. The date is the company's calendar day.
func activityResolution(a activity, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	who := ""
	if a.By != "" {
		who = a.By + ", "
	}
	return "Знято автоматично: активність по задачі (" + a.Kind + ", " + who +
		a.At.In(loc).Format("02.01.2006") + ")"
}

// openAutoBefore is the condition on an escalation the activity clears: raised
// by the sweeper, still open, raised before it. A person's escalation is theirs
// to resolve and never matches. A late review (EscalationKindReview) is the
// reviewer's: only a status move — their sign-off or return — answers it, not a
// comment or a check-in from the doer.
func openAutoBefore(a activity) bson.M {
	cond := bson.M{"initiator": SystemInitiator, "resolved_at": nil, "created_at": bson.M{"$lt": a.At}}
	if a.Kind != activityStatus {
		cond["kind"] = bson.M{"$ne": EscalationKindReview}
	}
	return cond
}

// clears reports whether the activity answers this escalation (openAutoBefore).
func (a activity) clears(e Escalation) bool {
	return e.Initiator == SystemInitiator && e.ResolvedAt == nil && e.CreatedAt.Before(a.At) &&
		(e.Kind != EscalationKindReview || a.Kind == activityStatus)
}

func hasOpenAutoBefore(escs []Escalation, a activity) bool {
	for _, e := range escs {
		if a.clears(e) {
			return true
		}
	}
	return false
}

// ResolveAutoEscalations resolves the task's open auto-escalations raised before
// the activity. The miss counter and last_missed_at stay: the next missed
// deadline escalates again, one level up. Reports whether any was resolved.
func (r *Repo) ResolveAutoEscalations(ctx context.Context, taskID string, a activity, loc *time.Location) (bool, error) {
	cond := openAutoBefore(a)
	elem := bson.M{}
	for k, v := range cond {
		elem["e."+k] = v
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID, "escalations": bson.M{"$elemMatch": cond}},
		bson.M{"$set": bson.M{
			"escalations.$[e].resolved_at":      a.At,
			"escalations.$[e].resolution":       activityResolution(a, loc),
			"escalations.$[e].resolved_by":      a.resolver().Email,
			"escalations.$[e].resolved_by_name": a.resolver().Name,
		}},
		options.UpdateOne().SetArrayFilters([]any{elem}))
	if err != nil {
		return false, err
	}
	return res.ModifiedCount > 0, nil
}

// clearAutoEscalations is the handlers' call after an activity is written and
// before the task is re-read for the broadcast, so the form leaves every open
// screen with it. t is the copy read before the write: without an open
// auto-escalation on it there is nothing to write. The activity is recorded
// already, so a failure is logged and left to the boot-time backfill.
func (h *Handler) clearAutoEscalations(ctx context.Context, t Task, a activity) {
	if !hasOpenAutoBefore(t.Escalations, a) {
		return
	}
	if _, err := h.repo.ResolveAutoEscalations(ctx, t.ID, a, h.loc); err != nil {
		slog.Warn("resolve auto escalations on activity failed", "task", t.ID, "kind", a.Kind, "err", err)
	}
}

// activitiesOf lists what was done on a task as its record keeps it, oldest
// first: comments, check-ins, status moves, deadline moves, ticked steps and
// checkpoints.
func activitiesOf(t Task) []activity {
	var out []activity
	for _, c := range t.Comments {
		out = append(out, newActivity(activityComment, c.Name, c.Author, c.At))
	}
	for _, c := range t.Checkins {
		out = append(out, newActivity(activityCheckin, c.Name, c.Author, c.At))
	}
	for _, h := range t.History {
		// From == To is a blocked task's reason being reworded, not a move.
		if h.From != "" && h.From != h.To {
			out = append(out, newActivity(activityStatus, h.ByName, h.By, h.At))
		}
	}
	for _, d := range t.DeadlineChanges {
		out = append(out, newActivity(activityDeadline, d.ByName, d.By, d.At))
	}
	for _, s := range t.Steps {
		if s.Done && s.DoneAt != nil {
			out = append(out, newActivity(activityStep, personName(t, s.DoneBy), s.DoneBy, *s.DoneAt))
		}
	}
	for _, c := range t.Checkpoints {
		if c.DoneAt != nil {
			out = append(out, newActivity(activityCheckpoint, c.DoneByName, c.DoneBy, *c.DoneAt))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// personName is the name the task knows an email by, "" when it doesn't.
func personName(t Task, email string) string {
	for _, list := range [][]Person{t.Responsible, t.Participants, t.Watchers} {
		for _, p := range list {
			if strings.EqualFold(p.Email, email) {
				return p.Name
			}
		}
	}
	if t.Reviewer != nil && strings.EqualFold(t.Reviewer.Email, email) {
		return t.Reviewer.Name
	}
	return ""
}

// firstActivityAfter is the first thing done on the task that answers e
// (activity.clears).
func firstActivityAfter(acts []activity, e Escalation) (activity, bool) {
	for _, a := range acts {
		if a.clears(e) {
			return a, true
		}
	}
	return activity{}, false
}

// ResolveAutoEscalationsWithActivity is the backfill for auto-escalations left
// open on tasks that saw activity before activity started resolving them (and
// the safety net when a handler's best-effort resolve failed). Each is resolved
// by the first activity after it, stamped with that activity's time. Finished
// tasks are ResolveEscalationsOfFinished's. Idempotent; runs on every boot.
// Returns the number of escalations resolved.
func (r *Repo) ResolveAutoEscalationsWithActivity(ctx context.Context, loc *time.Location) (int, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"status": bson.M{"$nin": []string{StatusClosed, StatusArchived}},
		"escalations": bson.M{"$elemMatch": bson.M{
			"initiator": SystemInitiator, "resolved_at": nil,
		}},
	})
	if err != nil {
		return 0, err
	}
	var open []Task
	if err := cur.All(ctx, &open); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range open {
		acts := activitiesOf(t)
		for _, e := range t.Escalations {
			if e.Initiator != SystemInitiator || e.ResolvedAt != nil {
				continue
			}
			a, ok := firstActivityAfter(acts, e)
			if !ok {
				continue
			}
			res, err := r.coll.UpdateOne(ctx,
				bson.M{"_id": t.ID, "escalations": bson.M{"$elemMatch": bson.M{"id": e.ID, "resolved_at": nil}}},
				bson.M{"$set": bson.M{
					"escalations.$.resolved_at":      a.At,
					"escalations.$.resolution":       activityResolution(a, loc),
					"escalations.$.resolved_by":      a.resolver().Email,
					"escalations.$.resolved_by_name": a.resolver().Name,
				}})
			if err != nil {
				return n, err
			}
			n += int(res.ModifiedCount)
		}
	}
	return n, nil
}
