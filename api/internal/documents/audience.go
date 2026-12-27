package documents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Who has access to a document, as a list a person can read — the documents
// counterpart of auth.WhoSeesTask. It is derived from the gate readView.canRead
// takes, and audience_test.go checks one against the other for every kind of
// access, so the list can't promise what the server refuses or hide what it
// allows.

// audSection is the people of a restricted section: a section decides alone.
const audSection auth.AudienceKind = "section"

// Why a person is on a document's list.
const (
	audRoleReader = "reader" // named on a "people" document
)

// docAudience is one row before names are put on it.
type docAudience struct {
	Kind    auth.AudienceKind
	Right   auth.Right
	Email   string
	Roles   []string
	UnitID  string
	Section string
}

// whoSees lists who reads the document with this gate, widest group first,
// and who of them edits it.
func whoSees(g gate, v readView) []docAudience {
	if g.Section != "" {
		return []docAudience{{Kind: audSection, Right: auth.RightRead, Section: g.Section}}
	}
	var out []docAudience
	var ps []docAudience
	person := func(email, role string, right auth.Right) {
		email = strings.ToLower(strings.TrimSpace(email))
		if !strings.Contains(email, "@") {
			return
		}
		for i := range ps {
			if ps[i].Email == email {
				if !slices.Contains(ps[i].Roles, role) {
					ps[i].Roles = append(ps[i].Roles, role)
				}
				if right == auth.RightManage {
					ps[i].Right = right
				}
				return
			}
		}
		ps = append(ps, docAudience{Kind: auth.AudPerson, Right: right, Email: email, Roles: []string{role}})
	}
	access := normAccess(g.Access)
	if access != AccessProject {
		person(g.CreatedBy, auth.AudRoleCreator, auth.RightManage)
	}
	switch access {
	case "":
		out = append(out, docAudience{Kind: auth.AudEveryone, Right: auth.RightRead})
	case AccessChiefs:
		out = append(out, docAudience{Kind: auth.AudAllChiefs, Right: auth.RightRead})
	case AccessDepartment:
		if g.OwnerUnitID != "" {
			out = append(out,
				docAudience{Kind: auth.AudUnit, Right: auth.RightRead, UnitID: g.OwnerUnitID},
				docAudience{Kind: auth.AudUnitChiefs, Right: auth.RightRead, UnitID: g.OwnerUnitID})
		}
	case AccessPeople:
		for _, e := range g.Readers {
			person(e, audRoleReader, auth.RightRead)
		}
	case AccessProject:
		closed := slices.ContainsFunc(g.ProjectIDs, func(id string) bool {
			p, ok := v.projects[id]
			return ok && p.Restricted
		})
		for _, id := range g.ProjectIDs {
			p, ok := v.projects[id]
			if !ok || p.Restricted != closed {
				continue
			}
			for _, e := range p.Circle() {
				person(e, auth.AudRoleProject, auth.RightRead)
			}
			if !p.Restricted && p.UnitID != "" {
				out = append(out,
					docAudience{Kind: auth.AudUnit, Right: auth.RightRead, UnitID: p.UnitID},
					docAudience{Kind: auth.AudUnitChiefs, Right: auth.RightRead, UnitID: p.UnitID})
			}
		}
	}
	// Who edits a project's material: its projects' leads, and the managers of
	// the unit that keeps it — each only where they read it too.
	if len(g.ProjectIDs) > 0 {
		for _, id := range g.ProjectIDs {
			if p, ok := v.projects[id]; ok {
				for _, e := range p.Leads() {
					if v.canRead(&httpx.Claims{Email: e}, g) {
						person(e, auth.AudRoleProjectLead, auth.RightManage)
					}
				}
			}
		}
	}
	out = append(out, ps...)
	return append(out, docAudience{Kind: auth.AudAdmins, Right: auth.RightManage})
}

// AudienceNames gives people their names in the list.
type AudienceNames interface {
	NamesByEmail(ctx context.Context) (map[string]string, error)
}

// AudienceOrg names units in the list.
type AudienceOrg interface {
	UnitName(unitID string) string
	DepartmentOf(unitID string) string
	ChiefEmailForUnit(unitID string) string
}

// WithAudience supplies the names the "who sees" list is shown with. Without
// it the list carries emails and unit ids only.
func (h *Handler) WithAudience(names AudienceNames, org AudienceOrg) *Handler {
	h.audNames = names
	h.audOrg = org
	return h
}

// AudienceEntry is one row of the response, in the shape of the tasks' list.
type AudienceEntry struct {
	Kind      auth.AudienceKind `json:"kind"`
	Right     auth.Right        `json:"right"`
	Email     string            `json:"email,omitempty"`
	Name      string            `json:"name,omitempty"`
	Roles     []string          `json:"roles,omitempty"`
	UnitID    string            `json:"unitId,omitempty"`
	UnitName  string            `json:"unitName,omitempty"`
	ChiefName string            `json:"chiefName,omitempty"`
	Section   string            `json:"section,omitempty"`
}

func (h *Handler) writeAudience(w http.ResponseWriter, r *http.Request, g gate) {
	v, err := h.view(r.Context(), g)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return
	}
	names := map[string]string{}
	if h.audNames != nil {
		if names, err = h.audNames.NamesByEmail(r.Context()); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "people lookup failed", nil)
			return
		}
	}
	rows := whoSees(g, v)
	out := make([]AudienceEntry, 0, len(rows))
	for _, e := range rows {
		row := AudienceEntry{
			Kind: e.Kind, Right: e.Right, Email: e.Email, Roles: e.Roles, UnitID: e.UnitID, Section: e.Section,
			Name: names[e.Email],
		}
		if e.UnitID != "" && h.audOrg != nil {
			row.UnitName = h.audOrg.UnitName(e.UnitID)
			// "Everyone in the unit" is everyone in its department.
			if dept := h.audOrg.DepartmentOf(e.UnitID); e.Kind == auth.AudUnit && dept != "" {
				row.UnitName = h.audOrg.UnitName(dept)
			}
			if e.Kind == auth.AudUnitChiefs {
				row.ChiefName = names[strings.ToLower(h.audOrg.ChiefEmailForUnit(e.UnitID))]
			}
		}
		out = append(out, row)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entries": out})
}

// Audience handles GET /documents/{id}/audience: who reads the document and
// who edits it, for those who edit it — 404 to whoever does not read it, 403
// to a reader who does not edit it.
func (h *Handler) Audience(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	d, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, c, d) {
		return
	}
	if !h.canEdit(r.Context(), c, d) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only those who edit a document see who reads it", nil)
		return
	}
	h.writeAudience(w, r, d.gate())
}

// AudienceDraft handles POST /documents/audience: the list for a choice not
// saved yet — a new document (its author is the caller), or {id} with the
// change previewed on a document the caller edits.
func (h *Handler) AudienceDraft(w http.ResponseWriter, r *http.Request) {
	c, _ := httpx.FromContext(r.Context())
	var req struct {
		ID          string   `json:"id"`
		Access      string   `json:"access"`
		OwnerUnitID string   `json:"ownerUnitId"`
		Readers     []string `json:"readers"`
		// ProjectIDs: absent on a saved document keeps its own.
		ProjectIDs []string `json:"projectIds"`
		Section    string   `json:"section"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	access, ok := parseAccess(w, req.Access)
	if !ok {
		return
	}
	g := gate{Access: access, OwnerUnitID: strings.TrimSpace(req.OwnerUnitID), Section: req.Section, CreatedBy: callerEmail(c)}
	if req.ID != "" {
		d, err := h.repo.Get(r.Context(), req.ID)
		if httpx.LookupError(w, err, ErrNotFound, "document") {
			return
		}
		if !h.mayRead(w, r, c, d) {
			return
		}
		if !h.canEdit(r.Context(), c, d) {
			httpx.Error(w, http.StatusForbidden, "forbidden", "only those who edit a document see who reads it", nil)
			return
		}
		g.CreatedBy = d.CreatedBy
		if req.ProjectIDs == nil {
			g.ProjectIDs = d.ProjectIDs
		}
	}
	if access == AccessPeople {
		for _, e := range req.Readers {
			if e = strings.ToLower(strings.TrimSpace(e)); e != "" && !slices.Contains(g.Readers, e) {
				g.Readers = append(g.Readers, e)
			}
		}
	}
	// A project's people are shown only for projects the caller edits — or
	// those the document they edit already serves.
	for _, pid := range cleanIDs(req.ProjectIDs) {
		err := h.canEditProject(r.Context(), c, pid, true)
		if errors.Is(err, errProjectForbidden) || errors.Is(err, errProjectUnknown) {
			continue
		}
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
			return
		}
		g.ProjectIDs = append(g.ProjectIDs, pid)
	}
	h.writeAudience(w, r, g)
}
