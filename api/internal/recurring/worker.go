package recurring

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// WorkerBroadcaster is the realtime hub hook; optional.
type WorkerBroadcaster interface {
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

// OrgTree is the slice of the org resolver the worker needs: where a person
// sits, so a spawned task lands in a unit somebody is accountable for.
type OrgTree interface {
	UnitOfEmail(email string) string
}

// Worker is a goroutine-driven cron that scans the `recurring` collection
// every minute and spawns a task for each recipe that's active, due today,
// and hasn't yet fired today. Atomicity of "fire once per day" is guaranteed
// by ClaimForToday: we only insert the task if we won the UpdateOne race.
type Worker struct {
	repo     *Repo
	taskRepo *tasks.Repo
	loc      *time.Location
	interval time.Duration
	bus      WorkerBroadcaster
	org      OrgTree
}

func NewWorker(repo *Repo, taskRepo *tasks.Repo, tz string, bus WorkerBroadcaster) *Worker {
	loc, err := time.LoadLocation(tz)
	if err != nil || loc == nil {
		loc = time.UTC
	}
	return &Worker{repo: repo, taskRepo: taskRepo, loc: loc, interval: time.Minute, bus: bus}
}

// WithOrgTree attaches the org structure used to route spawned tasks.
func (w *Worker) WithOrgTree(org OrgTree) *Worker {
	w.org = org
	return w
}

// Run blocks until ctx is cancelled. Typically started as `go w.Run(ctx)`.
func (w *Worker) Run(ctx context.Context) {
	slog.Info("recurring worker started", "tz", w.loc.String())
	// fire once immediately so tasks show up without waiting a minute
	w.tick(ctx)

	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("recurring worker stopped")
			return
		case <-t.C:
			w.tick(ctx)
		}
	}
}

func (w *Worker) tick(ctx context.Context) {
	now := time.Now().In(w.loc)
	today := now.Format("2006-01-02")

	due, err := w.repo.Due(ctx, today)
	if err != nil {
		slog.Error("recurring.due", "err", err)
		return
	}
	for _, rec := range due {
		if !FiresOn(rec, now.Weekday()) {
			continue
		}
		deadline, err := parseDeadline(rec.Time, now, w.loc)
		if err != nil {
			slog.Error("recurring.parseTime", "rec", rec.ID, "err", err)
			continue
		}
		if now.Before(deadline.Add(-5 * time.Minute)) {
			continue
		}

		claimed, err := w.repo.ClaimForToday(ctx, rec.ID, rec.LastCreated, today)
		if err != nil {
			slog.Error("recurring.claim", "rec", rec.ID, "err", err)
			continue
		}
		if !claimed {
			continue
		}

		t := buildTask(rec, deadline, w.unitFor(rec), w.reviewerOrg(rec.CreatedBy))
		t.ID = w.taskRepo.NewID(ctx)
		if err := w.taskRepo.Insert(ctx, t); err != nil {
			slog.Error("recurring.insertTask", "rec", rec.ID, "err", err)
			continue
		}
		if w.bus != nil {
			w.bus.BroadcastWhere(realtime.EventTaskCreated, t, func(c *httpx.Claims) bool { return tasks.CanView(c, t) })
		}
		slog.Info("recurring fired", "rec", rec.ID, "task", t.ID)
	}
}

// parseDeadline resolves rec.Time ("HH:MM") against `now`'s date in `loc`.
func parseDeadline(hhmm string, now time.Time, loc *time.Location) (time.Time, error) {
	parsed, err := time.ParseInLocation("15:04", hhmm, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("time %q: %w", hhmm, err)
	}
	return time.Date(now.Year(), now.Month(), now.Day(),
		parsed.Hour(), parsed.Minute(), 0, 0, loc), nil
}

// unitFor routes a spawned task the way POST /tasks routes a new one: the
// unit backfilled onto the spec if any, else the first responsible person's
// unit, else the author's. An unrouted task is manageable only by admins and
// its creator, so leaving it empty stranded routine work nobody could close.
func (w *Worker) unitFor(rec Recurring) string {
	if rec.OwnerUnitID != "" || w.org == nil {
		return rec.OwnerUnitID
	}
	for _, p := range rec.Responsible {
		if unit := w.org.UnitOfEmail(p.Email); unit != "" {
			return unit
		}
	}
	return w.org.UnitOfEmail(rec.CreatedBy)
}

// reviewerOrg is the routine author's tasks.ReviewerOrg. Empty without a tree
// that can answer — nobody is then the default reviewer.
func (w *Worker) reviewerOrg(author string) tasks.ReviewerOrg {
	if w.org == nil {
		return tasks.ReviewerOrg{}
	}
	return tasks.RecordReviewerOrg(w.org, author)
}

// buildTask spawns one occurrence. The routine's author is the task's
// creator, exactly as if they had created it by hand: they sign it off when
// they manage the work of whoever does it, else the doer's team lead does
// (tasks.DefaultReviewer).
// Specs with no recorded author fall back to "system".
func buildTask(rec Recurring, deadline time.Time, unitID string, org tasks.ReviewerOrg) tasks.Task {
	nowUTC := time.Now().UTC()

	steps := make([]tasks.Step, 0, len(rec.Steps))
	for _, s := range rec.Steps {
		if s == "" {
			continue
		}
		steps = append(steps, tasks.Step{ID: "s" + uuid.NewString(), Title: s})
	}
	createdBy := rec.CreatedBy
	if createdBy == "" {
		createdBy = "system"
	}
	resp := rec.Responsible
	if resp == nil {
		resp = []tasks.Person{}
	}

	return tasks.Task{
		ID:              "T" + uuid.NewString(),
		Title:           rec.Title,
		Why:             rec.Why,
		SuccessCriteria: rec.SuccessCriteria,
		Description:     rec.Description,
		Status:          tasks.StatusDraft,
		Priority:        rec.Priority,
		Deadline:        &deadline,
		ProcessName:     rec.ProcessName,
		ProcessMacro:    rec.ProcessMacro,
		UnitID:          unitID,
		OwnerEmail:      rec.OwnerEmail,
		Responsible:     resp,
		Watchers:        []tasks.Person{},
		Reviewer:        tasks.DefaultReviewer(createdBy, "", nil, resp, org),
		Steps:           steps,
		Checkins:        []tasks.Checkin{},
		Escalations:     []tasks.Escalation{},
		Comments:        []tasks.Comment{},
		History:         []tasks.HistoryItem{{To: tasks.StatusDraft, By: "system", At: nowUTC}},
		RecurringID:     rec.ID,
		CreatedBy:       createdBy,
		CreatedAt:       nowUTC,
		UpdatedAt:       nowUTC,
	}
}
