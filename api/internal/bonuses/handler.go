package bonuses

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Handler exposes the manager / admin view of bonus records.
//
// Employees see their own monthly numbers via /me/dashboard's bonuses
// block; this endpoint is for "the company picture" — what's the total
// payout this month, who earned what, ranked.
type Handler struct {
	repo  *Repo
	users UserResolver
	org   auth.OrgLookup
	tasks TaskReader
}

func NewHandler(repo *Repo) *Handler { return &Handler{repo: repo} }

// TaskReader finds the task behind a record, to tell whether its title may show.
type TaskReader interface {
	Get(ctx context.Context, id string) (tasks.Task, error)
}

// WithAccess supplies what's needed to cut the report down to the viewer. Without
// it only admins and a person's own records get through.
func (h *Handler) WithAccess(users UserResolver, org auth.OrgLookup, t TaskReader) *Handler {
	h.users, h.org, h.tasks = users, org, t
	return h
}

// visibleTo keeps the records the viewer may see: an admin all, anyone else their
// own and those of people in the units they run.
func (h *Handler) visibleTo(ctx context.Context, c *httpx.Claims, all []Record) []Record {
	if auth.IsSystemAdmin(c) {
		return all
	}
	unitOf := map[string]string{}
	out := make([]Record, 0, len(all))
	for _, rec := range all {
		key := strings.ToLower(rec.UserEmail)
		if c != nil && strings.EqualFold(c.Email, rec.UserEmail) {
			out = append(out, rec)
			continue
		}
		unit, seen := unitOf[key]
		if !seen {
			if h.users != nil && h.org != nil {
				if u, err := h.users.FindByEmail(ctx, rec.UserEmail); err == nil && u.OneCRef != "" {
					unit = h.org.UnitFor(u.OneCRef)
				}
			}
			unitOf[key] = unit
		}
		if auth.InScope(c, unit) {
			out = append(out, rec)
		}
	}
	return out
}

// hideTitles blanks what a record snapshotted of a task the viewer can't open. The
// record stays: the payout is the viewer's to see, the closed task isn't.
func (h *Handler) hideTitles(ctx context.Context, c *httpx.Claims, recs []Record) []Record {
	if auth.IsSystemAdmin(c) {
		return recs
	}
	out := make([]Record, len(recs))
	for i, rec := range recs {
		out[i] = rec
		if h.tasks != nil {
			if t, err := h.tasks.Get(ctx, rec.TaskID); err == nil && tasks.CanView(c, t) {
				continue
			}
		}
		out[i].TaskID, out[i].TaskTitle = "", ""
	}
	return out
}

// PerUserSummary aggregates one user's payout for a period.
type PerUserSummary struct {
	UserEmail string  `json:"userEmail"`
	UserName  string  `json:"userName"`
	Total     float64 `json:"total"`
	Records   int     `json:"records"`
}

// PeriodSummary is the response shape for GET /bonuses?period=YYYY-MM.
// Two views in one response: a list of per-user totals (ranked desc by
// payout, drives the leaderboard table) plus the raw records (newest
// first, drives the recent-payouts feed).
type PeriodSummary struct {
	Period     string           `json:"period"`
	GrandTotal float64          `json:"grandTotal"`
	PerUser    []PerUserSummary `json:"perUser"`
	Recent     []Record         `json:"recent"` // newest 20
}

// Get handles GET /bonuses?period=YYYY-MM. Defaults period to current
// calendar month when omitted. The route takes an admin or a chief; a chief gets
// the people of the units they run, and the totals are of those people alone.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	if period == "" {
		period = PeriodOf(time.Now())
	}

	all, err := h.repo.ListByPeriod(r.Context(), period)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}

	claims, _ := httpx.FromContext(r.Context())
	all = h.visibleTo(r.Context(), claims, all)

	// Aggregate per-user. Map keyed by lowered email; preserves the
	// human-friendly name from whichever record we saw first.
	perUser := map[string]*PerUserSummary{}
	grand := 0.0
	for _, rec := range all {
		key := strings.ToLower(rec.UserEmail)
		s, ok := perUser[key]
		if !ok {
			s = &PerUserSummary{UserEmail: rec.UserEmail, UserName: rec.UserName}
			perUser[key] = s
		}
		s.Total += rec.Effective
		s.Records++
		grand += rec.Effective
	}

	// Sort users by total desc, then name asc for stability.
	rows := make([]PerUserSummary, 0, len(perUser))
	for _, s := range perUser {
		rows = append(rows, *s)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].UserName < rows[j].UserName
	})

	// Cap recent at 20 — the leaderboard above already has the totals;
	// the recent feed is just for "what just happened".
	recent := all
	if len(recent) > 20 {
		recent = recent[:20]
	}

	httpx.JSON(w, http.StatusOK, PeriodSummary{
		Period:     period,
		GrandTotal: grand,
		PerUser:    rows,
		Recent:     h.hideTitles(r.Context(), claims, recent),
	})
}
