package workstations

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/notices"
)

// Notifier delivers notices. Satisfied by *notices.Service.
type Notifier interface {
	Deliver(ctx context.Context, events []notices.Event, dryRun bool) ([]notices.Outcome, error)
}

// Config is the check's schedule and threshold.
type Config struct {
	Calendar Calendar
	// SilentWorkdays — working days without a run before a PC is flagged.
	SilentWorkdays int
	// CheckHour, CheckMinute — when on a working day the check runs, local.
	CheckHour, CheckMinute int
	// Link is the page the notice points at; empty leaves it out.
	Link string
}

// Service reads the PCs' status and runs the daily check.
type Service struct {
	repo   *Repo
	notify Notifier
	cfg    Config
	now    func() time.Time
}

// NewService wires the service; notify may be nil (no notices go out).
func NewService(repo *Repo, notify Notifier, cfg Config) *Service {
	if cfg.Calendar.Loc == nil {
		cfg.Calendar = DefaultCalendar(nil)
	}
	if cfg.SilentWorkdays < 1 {
		cfg.SilentWorkdays = 2
	}
	return &Service{repo: repo, notify: notify, cfg: cfg, now: func() time.Time { return time.Now().UTC() }}
}

// Statuses evaluates every PC now.
func (s *Service) Statuses(ctx context.Context) ([]Status, error) {
	out, _, err := s.statuses(ctx)
	return out, err
}

// statuses is Statuses plus the runs it read, by PC.
func (s *Service) statuses(ctx context.Context) ([]Status, map[string][]Run, error) {
	now := s.now()
	pcs, err := s.repo.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	runs, err := s.repo.RunsSince(ctx, now.Add(-Window))
	if err != nil {
		return nil, nil, err
	}
	out := make([]Status, 0, len(pcs))
	for _, ws := range pcs {
		last, err := s.repo.LastRun(ctx, ws.Computer)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, Evaluate(ws, runs[ws.Computer], last, now, s.cfg.Calendar, s.cfg.SilentWorkdays))
	}
	return out, runs, nil
}

// Status evaluates one PC now.
func (s *Service) Status(ctx context.Context, computer string) (Status, error) {
	ws, err := s.repo.Get(ctx, computer)
	if err != nil {
		return Status{}, err
	}
	now := s.now()
	runs, err := s.repo.RunsSince(ctx, now.Add(-Window))
	if err != nil {
		return Status{}, err
	}
	last, err := s.repo.LastRun(ctx, computer)
	if err != nil {
		return Status{}, err
	}
	return Evaluate(ws, runs[computer], last, now, s.cfg.Calendar, s.cfg.SilentWorkdays), nil
}

// SilentWorkdays is the threshold in force, for the page.
func (s *Service) SilentWorkdays() int { return s.cfg.SilentWorkdays }

// Run checks every few minutes whether today's check is due — a working
// day, past the check time, not yet done — until ctx ends. The day is
// claimed in the store, so a restart neither repeats nor skips it.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		if _, err := s.CheckDue(ctx); err != nil {
			slog.Error("workstations.check_failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// CheckDue runs today's check if it is due; ran reports whether it did.
func (s *Service) CheckDue(ctx context.Context) (ran bool, err error) {
	now := s.now()
	local := now.In(s.cfg.Calendar.Loc)
	if !s.cfg.Calendar.IsWorkday(now) ||
		local.Hour()*60+local.Minute() < s.cfg.CheckHour*60+s.cfg.CheckMinute {
		return false, nil
	}
	day := local.Format(time.DateOnly)
	prev, ok, err := s.repo.claimDay(ctx, day, now)
	if err != nil || !ok {
		return false, err
	}
	n, err := s.check(ctx, day, prev.RanAt)
	if err != nil {
		if rerr := s.repo.releaseDay(context.WithoutCancel(ctx), prev); rerr != nil {
			slog.Error("workstations.release_day", "err", rerr)
		}
		return false, err
	}
	if err := s.repo.finishDay(ctx, prev.RanAt, n); err != nil {
		slog.Warn("workstations.finish_day", "err", err)
	}
	slog.Info("workstations.checked", "day", day, "findings", n)
	return true, nil
}

// check evaluates the active PCs and sends one notice naming each that has
// something: silence and the test mode while they last, skipped daily runs
// and runs with errors that came to light since the previous check (prevAt).
func (s *Service) check(ctx context.Context, day string, prevAt time.Time) (int, error) {
	sts, runs, err := s.statuses(ctx)
	if err != nil {
		return 0, err
	}
	var lines []string
	for _, st := range sts {
		if !st.Active {
			continue
		}
		if l := s.finding(st, runs[st.Computer], prevAt); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 || s.notify == nil {
		return len(lines), nil
	}
	ev := notices.Event{
		Type:     notices.TypeWorkstationCleanup,
		Subject:  fmt.Sprintf("Очищення робочих ПК: пропуски на %d ПК", len(lines)),
		Text:     strings.Join(lines, "\n"),
		URL:      s.cfg.Link,
		DedupKey: notices.TypeWorkstationCleanup + ":" + day,
	}
	out, err := s.notify.Deliver(ctx, []notices.Event{ev}, false)
	if err != nil {
		return 0, err
	}
	if len(out) == 1 && out[0].Status == notices.StatusNoRecipients {
		slog.Warn("workstations.no_recipients", "type", notices.TypeWorkstationCleanup, "findings", len(lines))
	}
	return len(lines), nil
}

// finding is a PC's line of the notice, or "" when there is nothing new.
func (s *Service) finding(st Status, runs []Run, prevAt time.Time) string {
	loc := s.cfg.Calendar.Loc
	var parts []string
	for _, f := range st.Flags {
		switch f.Code {
		case FlagSilent:
			p := fmt.Sprintf("немає звітів %d роб. дн.", f.Workdays)
			if st.LastRun != nil {
				p += " (останній " + st.LastRun.StartedAt.In(loc).Format("02.01 15:04") + ")"
			}
			parts = append(parts, p)
		case FlagDryRun:
			parts = append(parts, "DryRun замість Clean")
		}
	}
	var days []string
	for _, m := range st.missed {
		if m.decidedAt.After(prevAt) {
			days = append(days, m.day.Format("02.01"))
		}
	}
	if len(days) > 0 {
		parts = append(parts, "без щоденного запуску: "+strings.Join(days, ", "))
	}
	var errs, errRuns int64
	for _, r := range runs {
		if r.Errors > 0 && r.ReceivedAt.After(prevAt) {
			errs += r.Errors
			errRuns++
		}
	}
	if errRuns > 0 {
		parts = append(parts, fmt.Sprintf("помилки: %d у %d запуск.", errs, errRuns))
	}
	if len(parts) == 0 {
		return ""
	}
	return st.Computer + " — " + strings.Join(parts, "; ")
}
