// Package me serves the personal cabinet (/me) — a per-caller aggregate of
// "what's on me right now": header (profile + HR fields), metrics (open /
// done / overdue / unpack rate / check-ins), upcoming deadlines, kudos
// directed at me, my learning notes, my escalations, and (for managers)
// my-zone summary.
//
// Everything is computed in-process from the existing repos; no new
// collection. The handler is per-call cheap because the OpsCore data set
// is small (≪10k tasks). If that changes, switch to indexed Mongo
// pipelines.
package me

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/bonuses"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/playbooks"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
	"github.com/ruslan-hut/ops-core/api/internal/vacations"
)

type Handler struct {
	users     *auth.Repo
	tasks     *tasks.Repo
	playbooks *playbooks.Repo
	runs      *playbooks.RunRepo
	vacations *vacations.Repo     // nil-safe — when nil, used-this-year stays 0
	sicks     *vacations.SickRepo // nil-safe — when nil, sick balance reports zeros
	bonuses   *bonuses.Repo       // nil-safe — when nil, monthly bonus block stays empty
	loc       *time.Location      // configured TZ; falls back to UTC when nil so periods agree across endpoints
	org       auth.OrgLookup      // nil-safe — zone falls back to legacy process codes
}

// WithOrgTree attaches the org structure used to compute the manager-zone
// block. Nil-safe.
func (h *Handler) WithOrgTree(org auth.OrgLookup) *Handler {
	h.org = org
	return h
}

func NewHandler(users *auth.Repo, tasks *tasks.Repo, pb *playbooks.Repo, runs *playbooks.RunRepo, vac *vacations.Repo, sick *vacations.SickRepo, bn *bonuses.Repo, loc *time.Location) *Handler {
	if loc == nil {
		loc = time.UTC
	}
	return &Handler{users: users, tasks: tasks, playbooks: pb, runs: runs, vacations: vac, sicks: sick, bonuses: bn, loc: loc}
}

// Get assembles the dashboard for the authenticated caller.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, ok := httpx.FromContext(r.Context())
	if !ok || claims.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	ctx := r.Context()
	meEmail := strings.ToLower(claims.Email)

	// Self
	self, err := h.users.FindByEmail(ctx, claims.Email)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized", "user no longer exists", nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "load self", nil)
		return
	}

	// Users — needed for manager name resolution + zone employees + birthdays.
	allUsers, err := h.users.List(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list users", nil)
		return
	}
	usersByEmail := map[string]auth.User{}
	for _, u := range allUsers {
		usersByEmail[strings.ToLower(u.Email)] = u
	}

	// Tasks — full collection scan (small at current scale, keeps the
	// handler self-contained without bespoke per-section queries).
	allTasks, err := h.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list tasks", nil)
		return
	}

	// The caller's own restricted work counts towards their own badges —
	// counts shown to them alone. Nothing else on the page reads it.
	mine, err := h.tasks.List(ctx, tasks.Query{AttachedTo: meEmail})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list own tasks", nil)
		return
	}

	now := time.Now().In(h.loc)
	leaderboard := computeKudosLeaderboard(allTasks, allUsers, now)
	resp := MeDashboard{
		Profile:           buildProfile(self, usersByEmail, now),
		BirthdaysThisWeek: buildBirthdays(allUsers, now),
		Metrics:           buildMetrics(allTasks, meEmail, now),
		UpcomingDeadlines: buildUpcoming(allTasks, meEmail, now),
		RecentKudos:       buildKudos(allTasks, meEmail),
		MyLearnings:       buildLearnings(allTasks, meEmail),
		Escalations:       buildEscalations(allTasks, meEmail),
		Vacation:          vacations.ComputeBalance(self.HireDate, now, h.usedThisYear(ctx, self, now)),
		Sick:              h.sickBalance(ctx, self.Email, now),
		Achievements:      AchievementsForUser(self, withOwnRestricted(allTasks, mine), now),
		Bonuses:           h.bonusBlock(ctx, self.Email, now),
		MyKudos:           myKudosBlock(leaderboard, self.Email),
	}
	// Show the zone block to anyone with management reach: a legacy process
	// code, or a unit they head in the org tree. Keying off process roles
	// alone would have hidden it from every chief once the codes are dropped.
	if auth.UserIsChief(self, h.org) {
		zone := buildZone(allTasks, allUsers, self, h.org, now)
		resp.ManagerZone = &zone
	}
	myRuns, err := buildMyRuns(ctx, h.runs, allTasks, meEmail)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list runs", nil)
		return
	}
	resp.MyRuns = myRuns

	httpx.JSON(w, http.StatusOK, resp)
}

// sickBalance loads the calendar-year + calendar-quarter totals against
// the company sick-leave caps. nil-safe: when the repo isn't wired,
// returns the empty balance shape (limits set, used at 0) so the UI
// still renders the widget without errors.
func (h *Handler) sickBalance(ctx context.Context, email string, now time.Time) vacations.SickBalance {
	bal, err := vacations.ComputeSickBalance(ctx, h.sicks, email, now)
	if err != nil {
		return vacations.SickBalance{
			AnnualLimit:      vacations.SickAnnualLimit,
			QuarterLimit:     vacations.SickQuarterLimit,
			RemainingYear:    vacations.SickAnnualLimit,
			RemainingQuarter: vacations.SickQuarterLimit,
		}
	}
	return bal
}

// bonusBlock loads the current calendar month's bonus records for the
// caller. nil-safe: when the bonuses repo isn't wired (e.g. dev
// environment without the collection), returns an empty block — the UI
// hides the section.
func (h *Handler) bonusBlock(ctx context.Context, email string, now time.Time) BonusBlock {
	period := bonuses.PeriodOf(now)
	block := BonusBlock{Period: period, Entries: []bonuses.Record{}}
	if h.bonuses == nil {
		return block
	}
	entries, err := h.bonuses.ListByUserPeriod(ctx, email, period)
	if err != nil {
		return block
	}
	block.Entries = entries
	for _, r := range entries {
		block.Total += r.Effective
	}
	return block
}

// usedThisYear counts paid-leave days the user has booked (pending or
// approved) inside their current vacation year. Returns 0 when the
// vacations repo is unavailable or the user has no hire date — both are
// recoverable degradations: the balance widget just won't subtract used.
func (h *Handler) usedThisYear(ctx context.Context, self auth.User, now time.Time) int {
	if h.vacations == nil || self.HireDate == nil {
		return 0
	}
	hireDay := time.Date(self.HireDate.Year(), self.HireDate.Month(), self.HireDate.Day(), 0, 0, 0, 0, time.UTC)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	yearStart, yearEnd := vacations.VacationYearBounds(hireDay, today)
	used, err := h.vacations.CountUsedThisYear(ctx, self.Email, yearStart, yearEnd)
	if err != nil {
		return 0
	}
	return used
}

// Leaderboard handles GET /kudos/leaderboard — the company-wide ranked
// view of who got the most kudos this month. Route is gated to
// admin/manager via httpx.RequireSystemAdminOrManager. Period defaults
// to the current calendar month; pass `?period=YYYY-MM` for a back
// view (clamped to current calendar year client-side; we don't enforce
// here since picking older months is harmless).
func (h *Handler) Leaderboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	allUsers, err := h.users.List(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list users", nil)
		return
	}
	allTasks, err := h.tasks.List(ctx, tasks.Query{})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list tasks", nil)
		return
	}

	now := time.Now().In(h.loc)
	if p := strings.TrimSpace(r.URL.Query().Get("period")); p != "" {
		// Period is "YYYY-MM" anchored in the configured TZ, so the
		// month boundary matches /me/dashboard which uses time.Now().In(loc).
		parsed, err := time.ParseInLocation("2006-01", p, h.loc)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_period", "expected YYYY-MM", nil)
			return
		}
		now = parsed
	}

	httpx.JSON(w, http.StatusOK, computeKudosLeaderboard(allTasks, allUsers, now))
}

// withOwnRestricted adds the restricted ones among the caller's own tasks
// to the company list, which leaves every restricted task out.
func withOwnRestricted(all, mine []tasks.Task) []tasks.Task {
	out := all
	for _, t := range mine {
		if t.Closed() {
			if len(out) == len(all) {
				out = append(make([]tasks.Task, 0, len(all)+1), all...)
			}
			out = append(out, t)
		}
	}
	return out
}
