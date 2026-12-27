package analytics

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type Handler struct {
	svc   *Service
	users *auth.Repo
}

func NewHandler(svc *Service, users *auth.Repo) *Handler { return &Handler{svc: svc, users: users} }

func (h *Handler) ExecDashboard(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	d, err := h.svc.ExecDashboard(r.Context(), claims)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	httpx.JSON(w, http.StatusOK, d)
}

func (h *Handler) ManagementHealth(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	d, err := h.svc.ManagementHealth(r.Context(), users)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	httpx.JSON(w, http.StatusOK, d)
}

// Workload handles GET /analytics/workload — per-person current load
// snapshot for the cockpit heatmap. Visibility is enforced inside the
// service via auth.CanViewPerson, so the handler itself just needs the
// claims and a user list.
func (h *Handler) Workload(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	users, err := h.users.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list users", nil)
		return
	}
	rows, err := h.svc.CockpitWorkload(r.Context(), claims, users)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "compute workload", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"rows":           rows,
		"seesEverything": h.svc.SeesEverything(claims),
	})
}

// Person handles GET /analytics/person/{email} — full drill-down for
// one person. Email comes URL-encoded; we decode and lowercase for the
// lookup. Visibility goes through auth.CanViewPerson; missing or
// hidden targets return 404 (we deliberately don't leak "exists but
// you can't see them" — that's an information channel).
func (h *Handler) Person(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	target, ok := h.person(w, r, claims)
	if !ok {
		return
	}

	// Best-effort manager lookup for the header. A missing manager just
	// means ManagerName stays empty — not a failure.
	var manager *auth.User
	if target.ManagerEmail != "" {
		if m, err := h.users.FindByEmail(r.Context(), target.ManagerEmail); err == nil {
			manager = &m
		}
	}

	windowDays := 0
	if s := r.URL.Query().Get("window"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.Error(w, http.StatusBadRequest, "invalid_window",
				"window must be a positive integer (days)", nil)
			return
		}
		windowDays = n
	}

	profile, err := h.svc.PersonProfile(r.Context(), claims, target, manager, windowDays)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "compute profile", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, profile)
}

// person resolves the {email} of the path to a user the caller may look at;
// missing and hidden both answer 404, so existence can't be probed.
func (h *Handler) person(w http.ResponseWriter, r *http.Request, claims *httpx.Claims) (auth.User, bool) {
	email, err := url.PathUnescape(chi.URLParam(r, "email"))
	email = strings.TrimSpace(email)
	if err != nil || email == "" {
		httpx.Error(w, http.StatusBadRequest, "invalid_email", "missing or unparseable email", nil)
		return auth.User{}, false
	}
	target, err := h.users.FindByEmail(r.Context(), email)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpx.Error(w, http.StatusNotFound, "not_found", "person not found", nil)
			return auth.User{}, false
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "load person", nil)
		return auth.User{}, false
	}
	if !auth.CanViewPerson(claims, h.svc.personZone(target)) {
		httpx.Error(w, http.StatusNotFound, "not_found", "person not found", nil)
		return auth.User{}, false
	}
	return target, true
}

// PersonTasks handles GET /analytics/person/{email}/tasks?state=active|closed
// &offset=&limit=[&dueFrom=&dueBefore=] — one page of the person's work the
// caller may open, and the total of that half (Service.PersonTasks).
func (h *Handler) PersonTasks(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	pg, err := tasks.ParseListPage(r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_page", err.Error(), nil)
		return
	}
	var due [2]*time.Time
	for i, key := range []string{"dueFrom", "dueBefore"} {
		s := r.URL.Query().Get(key)
		if s == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_date", key+" must be RFC 3339", nil)
			return
		}
		due[i] = &at
	}
	target, ok := h.person(w, r, claims)
	if !ok {
		return
	}
	page, err := h.svc.PersonTasks(r.Context(), claims, target.Email, pg, due[0], due[1])
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list tasks", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

// Trends handles GET /analytics/trends?months=<n>. Returns 6 monthly
// buckets by default (max 12), each carrying closures, on-time rate,
// avg close, escalations, and reopened counts. Visibility filtering
// reuses the workload/performance rule — top execs see everyone,
// managers see their zone.
func (h *Handler) Trends(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	months := 0
	if s := r.URL.Query().Get("months"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.Error(w, http.StatusBadRequest, "invalid_months",
				"months must be a positive integer", nil)
			return
		}
		months = n
	}
	users, err := h.users.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list users", nil)
		return
	}
	t, err := h.svc.Trends(r.Context(), claims, users, months)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "compute trends", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

// Performance handles GET /analytics/performance?window=<days>. Window
// defaults to CockpitDefaultWindow and is clamped to CockpitMaxWindow.
// Visibility identical to /workload.
func (h *Handler) Performance(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	windowDays := 0
	if s := r.URL.Query().Get("window"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.Error(w, http.StatusBadRequest, "invalid_window",
				"window must be a positive integer (days)", nil)
			return
		}
		windowDays = n
	}
	users, err := h.users.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list users", nil)
		return
	}
	rows, used, err := h.svc.CockpitPerformance(r.Context(), claims, users, windowDays)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "compute performance", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"rows":           rows,
		"windowDays":     used,
		"seesEverything": h.svc.SeesEverything(claims),
	})
}

// changesMaxDays caps the period of GET /analytics/task-changes.
const changesMaxDays = 366

// TaskChanges handles GET /analytics/task-changes?from=&to=&unit=&project=&person=:
// how much the tasks the viewer can read changed in [from, to] (YYYY-MM-DD,
// both days included; default the last 30 days to today), narrowed to a unit
// and everything under it, a project, or a person among the responsible.
func (h *Handler) TaskChanges(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	q := r.URL.Query()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	to := today.AddDate(0, 0, 1)
	if s := q.Get("to"); s != "" {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_period", "to must be YYYY-MM-DD", nil)
			return
		}
		to = d.AddDate(0, 0, 1)
	}
	from := to.AddDate(0, 0, -30)
	if s := q.Get("from"); s != "" {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_period", "from must be YYYY-MM-DD", nil)
			return
		}
		from = d
	}
	if !from.Before(to) || to.Sub(from) > changesMaxDays*24*time.Hour {
		httpx.Error(w, http.StatusBadRequest, "invalid_period", "from must be before to, at most a year apart", nil)
		return
	}
	f := ChangeFilter{
		UnitIDs:   h.svc.UnitSubtree(strings.TrimSpace(q.Get("unit"))),
		ProjectID: strings.TrimSpace(q.Get("project")),
		Person:    strings.ToLower(strings.TrimSpace(q.Get("person"))),
	}
	out, err := h.svc.TaskChanges(r.Context(), claims, f, from, to)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "compute task changes", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
