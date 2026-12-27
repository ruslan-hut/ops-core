package dashboard

import (
	"context"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type Handler struct {
	svc *Service
	// org is nil-safe: with no tree wired the dashboard reads unscoped, which
	// is the same pre-1C default GET /tasks uses.
	org tasks.OrgTree
	// teamEmails names the people the caller heads, for scope=team.
	teamEmails func(ctx context.Context, c *httpx.Claims) ([]string, error)
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// WithOrgTree attaches the org structure used to scope the aggregate. Without
// it every caller saw company-wide totals, a per-unit breakdown of departments
// they have no access to, and six arbitrary task documents in full.
func (h *Handler) WithOrgTree(org tasks.OrgTree) *Handler {
	h.org = org
	return h
}

// WithTeam attaches the lookup behind scope=team.
func (h *Handler) WithTeam(teamEmails func(ctx context.Context, c *httpx.Claims) ([]string, error)) *Handler {
	h.teamEmails = teamEmails
	return h
}

// scopeMatcher narrows the tasks the caller may see to the lens they picked:
// the same Mine / My team / All as the Work screen. Anything else reads as all
// and an unknown value degrades rather than errors, the way GET /tasks treats
// its lens.
//
// "My team" is the caller's own units — work filed under one of them, or done
// by someone whose post sits in one (`team`, already narrowed to those units).
// The department is what "All" shows.
func scopeMatcher(scope, email string, team []string, c *httpx.Claims) func(tasks.Task) bool {
	switch scope {
	case "mine":
		return func(t tasks.Task) bool { return t.IsMine(email) }
	case "doing":
		return func(t tasks.Task) bool { return t.IsDoneBy(email) }
	case "team":
		set := make(map[string]bool, len(team))
		for _, e := range team {
			set[e] = true
		}
		return func(t tasks.Task) bool { return auth.InMyUnit(c, t.UnitID) || t.InTeam(set) }
	default:
		return func(tasks.Task) bool { return true }
	}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	// BP candidates are admin/manager-only — pass the flag through so the
	// service can short-circuit the candidate fetch for plain users.
	includeCandidates := auth.IsSystemAdmin(claims) || auth.IsChief(claims)
	scope := r.URL.Query().Get("scope")
	var email string
	if claims != nil {
		email = claims.Email
	}
	var team []string
	if scope == "team" && h.teamEmails != nil {
		var err error
		if team, err = h.teamEmails(r.Context(), claims); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "dashboard compute failed", nil)
			return
		}
	}
	d, err := h.svc.Compute(r.Context(), tasks.VisibilityFor(claims, h.org), scopeMatcher(scope, email, team, claims), includeCandidates)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "dashboard compute failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, d)
}
