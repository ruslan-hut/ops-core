package documents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

// gate is what decides who reads a document: the read rule (readView.canRead)
// and the list query (ListFilter.query) both work from it, and must agree.
type gate struct {
	Section     string
	Access      string
	OwnerUnitID string
	ProjectIDs  []string
	Readers     []string
	// CreatedBy is the author, who reads the document outside projects
	// whatever its access.
	CreatedBy string
}

func (d Document) gate() gate {
	return gate{
		Section: d.Section, Access: d.Access, OwnerUnitID: d.OwnerUnitID, ProjectIDs: d.ProjectIDs,
		Readers: d.Readers, CreatedBy: d.CreatedBy,
	}
}

func (g gate) equal(o gate) bool {
	return g.Section == o.Section && normAccess(g.Access) == normAccess(o.Access) &&
		g.OwnerUnitID == o.OwnerUnitID && slices.Equal(g.ProjectIDs, o.ProjectIDs) &&
		slices.Equal(g.Readers, o.Readers) && g.CreatedBy == o.CreatedBy
}

func (g gate) openToAll() bool { return g.Section == "" && normAccess(g.Access) == "" }

// OpenToAll reports whether every authenticated user reads the document's
// content. A closed one reaches the knowledge graph as its card only
// (Repo.ListCards); its content goes out through the content gate alone.
func (d Document) OpenToAll() bool { return d.gate().openToAll() }

// normAccess stores the whole company as "".
func normAccess(a string) string {
	if a == AccessCompany {
		return ""
	}
	return a
}

// readView is what the read rule needs besides the claims: the section rules
// and the projects a document may name. Built once per document, list or
// broadcast, so the rule itself stays a pure function.
type readView struct {
	sections SectionAccess
	projects map[string]auth.ProjectZone
}

// canRead reports whether the caller reads a document with this gate. A
// section decides alone, system admins included only when its rule names
// them. Otherwise a system admin reads everything, and the rest follows
// Access. Unknown projects (deleted ones) grant nothing.
func (v readView) canRead(c *httpx.Claims, g gate) bool {
	if c == nil {
		return false
	}
	if g.Section != "" {
		return v.sections != nil && v.sections.Allowed(c, g.Section)
	}
	if auth.IsSystemAdmin(c) {
		return true
	}
	access := normAccess(g.Access)
	if access != AccessProject && g.CreatedBy != "" && g.CreatedBy == callerEmail(c) {
		return true
	}
	switch access {
	case "":
		return true
	case AccessChiefs:
		return auth.IsChief(c)
	case AccessPeople:
		return slices.Contains(g.Readers, callerEmail(c))
	case AccessDepartment:
		return readsUnit(c, g.OwnerUnitID)
	case AccessProject:
		closed, inClosed, inOpen := false, false, false
		for _, id := range g.ProjectIDs {
			p, ok := v.projects[id]
			if !ok {
				continue
			}
			if p.Restricted {
				closed = true
				inClosed = inClosed || auth.InProjectCircle(c, p)
			} else if auth.InProjectCircle(c, p) || readsUnit(c, p.UnitID) {
				inOpen = true
			}
		}
		// A closed project's material is never wider than the project, whatever
		// open project it also serves.
		if closed {
			return inClosed
		}
		return inOpen
	}
	return false
}

// callerEmail is the caller's address as readers and authors are stored.
func callerEmail(c *httpx.Claims) string {
	return strings.ToLower(strings.TrimSpace(c.Email))
}

// readsUnit reports whether a unit is the caller's: in their department, or
// one they head or lead.
func readsUnit(c *httpx.Claims, unitID string) bool {
	return auth.InDepartment(c, unitID) || auth.ManagesUnit(c, unitID)
}

// callerUnits are the units readsUnit admits, as a list for the query.
func callerUnits(c *httpx.Claims) []string {
	var out []string
	add := func(id string) {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	add(c.UnitID)
	for _, list := range [][]string{c.Dept, c.Scope, c.Lead} {
		for _, id := range list {
			add(id)
		}
	}
	return out
}

// view loads what the read rule needs for one document: the projects of a
// project document.
func (h *Handler) view(ctx context.Context, g gate) (readView, error) {
	v := readView{sections: h.sections}
	if normAccess(g.Access) != AccessProject || h.projects == nil {
		return v, nil
	}
	v.projects = map[string]auth.ProjectZone{}
	for _, id := range g.ProjectIDs {
		p, err := h.projects.Get(ctx, id)
		if errors.Is(err, projects.ErrNotFound) {
			continue
		}
		if err != nil {
			return v, err
		}
		v.projects[id] = p.Zone()
	}
	return v, nil
}

// readable reports whether the caller reads the document.
func (h *Handler) readable(ctx context.Context, c *httpx.Claims, d Document) (bool, error) {
	g := d.gate()
	v, err := h.view(ctx, g)
	if err != nil {
		return false, err
	}
	return v.canRead(c, g), nil
}

// mayRead answers 404 for a document the caller does not read — it does not
// exist for them — and reports whether they do.
func (h *Handler) mayRead(w http.ResponseWriter, r *http.Request, c *httpx.Claims, d Document) bool {
	ok, err := h.readable(r.Context(), c, d)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return false
	}
	if !ok {
		httpx.Error(w, http.StatusNotFound, "not_found", "document not found", nil)
		return false
	}
	return true
}

// listFilter is the caller's reach for GET /documents: their sections, units
// and the projects whose materials they read.
func (h *Handler) listFilter(ctx context.Context, c *httpx.Claims) (ListFilter, error) {
	f := ListFilter{Sections: h.visibleSections(c)}
	if auth.IsSystemAdmin(c) {
		f.All = true
		return f, nil
	}
	f.Units = callerUnits(c)
	f.Email = callerEmail(c)
	f.Chief = auth.IsChief(c)
	if h.projects == nil {
		return f, nil
	}
	ps, err := h.projects.List(ctx)
	if err != nil {
		return f, err
	}
	for _, p := range ps {
		z := p.Zone()
		switch {
		case z.Restricted:
			f.ClosedProjects = append(f.ClosedProjects, p.ID)
			if auth.InProjectCircle(c, z) {
				f.ReadClosed = append(f.ReadClosed, p.ID)
			}
		case auth.InProjectCircle(c, z) || readsUnit(c, z.UnitID):
			f.ReadOpen = append(f.ReadOpen, p.ID)
		}
	}
	return f, nil
}

// canEdit reports whether the caller edits the document: a system admin
// always. A project's material: an editor of one of its projects, or whoever
// manages its owner unit. Any other document: its author — nobody edits what
// they did not write, whatever unit keeps it.
func (h *Handler) canEdit(ctx context.Context, c *httpx.Claims, d Document) bool {
	if auth.IsSystemAdmin(c) {
		return true
	}
	if len(d.ProjectIDs) > 0 {
		return h.editsAnyProject(ctx, c, d.ProjectIDs) || managesOwner(c, d.OwnerUnitID)
	}
	return isAuthor(c, d)
}

// isAuthor reports whether the caller wrote the document.
func isAuthor(c *httpx.Claims, d Document) bool {
	return c != nil && c.Email != "" && strings.EqualFold(d.CreatedBy, c.Email)
}

func managesOwner(c *httpx.Claims, unitID string) bool {
	return unitID != "" && auth.ManagesUnit(c, unitID)
}

// accessError checks the access a document is left with after a write. It
// writes the response and reports whether it did.
func accessError(w http.ResponseWriter, d Document) bool {
	switch normAccess(d.Access) {
	case AccessDepartment:
		if d.OwnerUnitID == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "owner_required", "a department document needs an owner unit", nil)
			return true
		}
	case AccessProject:
		if len(d.ProjectIDs) == 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "project_required", "a project document needs a project", nil)
			return true
		}
	}
	return false
}

// parseAccess validates a requested access value and returns it normalised.
func parseAccess(w http.ResponseWriter, a string) (string, bool) {
	if !validAccess[a] {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_access", "access is company, department or project", map[string]string{"access": a})
		return "", false
	}
	return normAccess(a), true
}

// ownerError checks an owner unit change: someone other than a system admin
// hands the document over only between units they manage. It writes the
// response and reports whether it did.
func ownerError(w http.ResponseWriter, c *httpx.Claims, from, to string) bool {
	if from == to || auth.IsSystemAdmin(c) {
		return false
	}
	if (from != "" && !auth.ManagesUnit(c, from)) || (to != "" && !auth.ManagesUnit(c, to)) {
		httpx.Error(w, http.StatusForbidden, "owner_forbidden", "you cannot hand this document to that unit", map[string]string{"ownerUnitId": to})
		return true
	}
	return false
}

// broadcastDoc sends a document event only to the people who read it.
// Every document write ends here, so it also marks the content index stale.
func (h *Handler) broadcastDoc(ctx context.Context, typ string, d Document, payload any) {
	h.searchStale()
	if h.bus == nil {
		return
	}
	g := d.gate()
	if g.openToAll() {
		h.bus.Broadcast(typ, payload)
		return
	}
	v, err := h.view(ctx, g)
	if err != nil {
		return
	}
	h.bus.BroadcastWhere(typ, payload, func(c *httpx.Claims) bool { return v.canRead(c, g) })
}

// broadcastGone tells whoever read the document before a write, and does not
// now, that it is gone for them.
func (h *Handler) broadcastGone(ctx context.Context, before, after Document) {
	gb, ga := before.gate(), after.gate()
	if h.bus == nil || gb.equal(ga) {
		return
	}
	vb, err := h.view(ctx, gb)
	if err != nil {
		return
	}
	va, err := h.view(ctx, ga)
	if err != nil {
		return
	}
	h.bus.BroadcastWhere(EventDocumentDeleted, map[string]string{"id": after.ID}, func(c *httpx.Claims) bool {
		return vb.canRead(c, gb) && !va.canRead(c, ga)
	})
}

// CanReadDocument is the files package's gate for a document's images: the
// document exists and the caller may read it.
func (h *Handler) CanReadDocument(ctx context.Context, c *httpx.Claims, id string) bool {
	d, err := h.repo.Get(ctx, id)
	if err != nil {
		return false
	}
	ok, err := h.readable(ctx, c, d)
	return err == nil && ok
}

// CanAttachToDocument is the files package's gate for uploading a document's
// images: whoever may edit the document (canEdit) and may read it.
func (h *Handler) CanAttachToDocument(ctx context.Context, c *httpx.Claims, id string) bool {
	d, err := h.repo.Get(ctx, id)
	if err != nil {
		return false
	}
	if ok, err := h.readable(ctx, c, d); err != nil || !ok {
		return false
	}
	return h.canEdit(ctx, c, d)
}
