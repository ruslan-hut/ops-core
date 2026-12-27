package admin

import (
	"context"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

// Access columns that are not sections. A section's column is its key.
const (
	ColAdmin        = "admin"
	ColGraphEditor  = "graph_editor"
	ColWikiEditor   = "wiki_editor"
	ColMatrixEditor = "matrix_editor"
)

// Ways into a column, beyond sections.Via (role, person, unit).
const (
	ViaGrant    = "grant"    // an admin's switch on the person's card
	ViaOneC     = "onec"     // 1C's role for payment requests
	ViaPosition = "position" // chief scope: the post or extra departments
	ViaApprover = "approver" // named approver on a live payment request
	ViaViewAll  = "view_all" // the admin's grant to read every request
)

// Cell is one person's access to one column: every way they have it, and for
// a section entered through a unit, which of the rule's units.
type Cell struct {
	Via  []string `json:"via"`
	Unit string   `json:"unit,omitempty"`
}

// PersonAccess is a row of the matrix: only the columns the person has, and
// the rights that come to them without anyone switching them on.
type PersonAccess struct {
	ID     string          `json:"id"`
	Access map[string]Cell `json:"access"`
	Auto   *Auto           `json:"auto,omitempty"`
}

// Auto is what a person holds by who they are rather than by a switch: the
// system role, the posts 1C gives them, and the departments an admin added to
// their chief scope on their card. Each is named at its source — the unit
// they head, not the subtree it flattens to — so the panel can say where it
// comes from and where it is changed.
type Auto struct {
	Admin      bool     `json:"admin,omitempty"`
	Heads      []string `json:"heads,omitempty"`
	Leads      []string `json:"leads,omitempty"`
	ExtraUnits []string `json:"extraUnits,omitempty"`
}

// OrgPosts names the units a person heads or leads directly in 1C.
type OrgPosts interface {
	HeadedUnits(onecRef string) []string
	LedUnits(onecRef string) []string
}

// SectionAccess decides section access the way the sections middleware does.
type SectionAccess interface {
	Grant(c *httpx.Claims, key string) (sections.Via, string)
}

// PaymentSources reads 1C's two payment-request sources for everyone at once.
type PaymentSources interface {
	OneCAccessRefs(ctx context.Context) ([]string, error)
	NamedApproverRefs(ctx context.Context) ([]string, error)
}

// UserLister lists every account.
type UserLister interface {
	List(ctx context.Context) ([]auth.User, error)
}

// AccessHandler serves GET /admin/access: who may open what, and why.
type AccessHandler struct {
	users    UserLister
	scopes   auth.ScopeResolver
	sections SectionAccess
	payments PaymentSources
	posts    OrgPosts
}

// WithPosts supplies the 1C posts behind each person's automatic rights.
// Without it the automatic block names only the role and the extra units.
func (h *AccessHandler) WithPosts(p OrgPosts) *AccessHandler {
	h.posts = p
	return h
}

// NewAccessHandler wires the access matrix.
func NewAccessHandler(users UserLister, scopes auth.ScopeResolver, secs SectionAccess, payments PaymentSources) *AccessHandler {
	return &AccessHandler{users: users, scopes: scopes, sections: secs, payments: payments}
}

// Access is GET /admin/access. Every person who can sign in, with each column
// they hold and every way they hold it. Computed with the same decisions the
// gates make — the person's claims as a fresh token would carry them — so the
// matrix cannot say "has access" where the server says no.
func (h *AccessHandler) Access(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	users, err := h.users.List(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "users read failed", nil)
		return
	}
	oneC, err := h.payments.OneCAccessRefs(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "payment access read failed", nil)
		return
	}
	named, err := h.payments.NamedApproverRefs(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "payment approvers read failed", nil)
		return
	}
	people := matrix(users, h.scopes, h.sections, set(oneC), set(named))
	byID := make(map[string]auth.User, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	for i := range people {
		people[i].Auto = autoOf(byID[people[i].ID], h.posts)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"columns": columns(),
		"people":  people,
	})
}

// columns is the matrix's column order: the admin role, the sections in menu
// order, then the two editor grants.
func columns() []string {
	out := []string{ColAdmin}
	for _, s := range sections.Registry {
		out = append(out, s.Key)
	}
	return append(out, ColGraphEditor, ColWikiEditor, ColMatrixEditor)
}

func matrix(users []auth.User, scopes auth.ScopeResolver, secs SectionAccess, oneC, named map[string]bool) []PersonAccess {
	out := make([]PersonAccess, 0, len(users))
	for _, u := range users {
		if !u.CanLogin() {
			continue
		}
		c := auth.ClaimsFor(u, scopes)
		row := PersonAccess{ID: u.ID, Access: map[string]Cell{}}
		if auth.IsSystemAdmin(&c) {
			row.Access[ColAdmin] = Cell{Via: []string{string(sections.ViaRole)}}
		}
		for _, s := range sections.Registry {
			if s.Key == sections.PaymentRequests {
				if cell, ok := paymentCell(u, c.Scope, oneC, named); ok {
					row.Access[s.Key] = cell
				}
				continue
			}
			if via, unit := secs.Grant(&c, s.Key); via != sections.ViaNone {
				row.Access[s.Key] = Cell{Via: []string{string(via)}, Unit: unit}
			}
		}
		if u.GraphEditor {
			row.Access[ColGraphEditor] = Cell{Via: []string{ViaGrant}}
		}
		if u.WikiEditor {
			row.Access[ColWikiEditor] = Cell{Via: []string{ViaGrant}}
		}
		if u.MatrixEditor {
			row.Access[ColMatrixEditor] = Cell{Via: []string{ViaGrant}}
		}
		out = append(out, row)
	}
	return out
}

// autoOf is the person's automatic rights, nil when they have none.
func autoOf(u auth.User, posts OrgPosts) *Auto {
	a := Auto{Admin: u.SystemRole == auth.SysAdmin, ExtraUnits: u.ExtraUnits}
	if posts != nil && u.OneCRef != "" {
		a.Heads = posts.HeadedUnits(u.OneCRef)
		a.Leads = posts.LedUnits(u.OneCRef)
	}
	if !a.Admin && len(a.Heads) == 0 && len(a.Leads) == 0 && len(a.ExtraUnits) == 0 {
		return nil
	}
	return &a
}

// paymentCell lists the sources that open payment requests, decided by the
// module's own Viewer.CanOpenSection.
func paymentCell(u auth.User, scope []string, oneC, named map[string]bool) (Cell, bool) {
	v := paymentreq.NewViewer(u, scope, oneC[u.OneCRef], named[u.OneCRef])
	if !v.CanOpenSection() {
		return Cell{}, false
	}
	var via []string
	if v.Granted {
		via = append(via, ViaGrant)
	}
	if v.FromOneC {
		via = append(via, ViaOneC)
	}
	if v.IsChief() {
		via = append(via, ViaPosition)
	}
	if v.NamedApprover {
		via = append(via, ViaApprover)
	}
	if v.ViewAll {
		via = append(via, ViaViewAll)
	}
	return Cell{Via: via}, true
}

func set(refs []string) map[string]bool {
	m := make(map[string]bool, len(refs))
	for _, r := range refs {
		if r != "" {
			m[r] = true
		}
	}
	return m
}
