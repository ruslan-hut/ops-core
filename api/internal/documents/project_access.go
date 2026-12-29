package documents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

// ProjectLookup is the narrow view of the projects repo the portal needs to
// bind documents to projects, to judge who may do it and who reads a
// project's materials.
type ProjectLookup interface {
	Get(ctx context.Context, id string) (projects.Project, error)
	List(ctx context.Context) ([]projects.Project, error)
}

// WithProjects supplies the project lookup. Without it a document cannot be
// bound to a project and only admins write documents, as before.
func (h *Handler) WithProjects(p ProjectLookup) *Handler {
	h.projects = p
	return h
}

// errProjectForbidden marks a project the caller may not bind documents to.
var errProjectForbidden = errors.New("documents: project not editable by caller")

// errProjectUnknown marks a project id that does not exist.
var errProjectUnknown = errors.New("documents: unknown project")

// canEditProject reports whether the caller may change the project: its
// responsible, an admin, or the chief over its department. mustExist is false
// when only unbinding: a deleted project can always be dropped from a document.
func (h *Handler) canEditProject(ctx context.Context, c *httpx.Claims, id string, mustExist bool) error {
	if h.projects == nil {
		if auth.IsSystemAdmin(c) {
			return nil
		}
		return errProjectForbidden
	}
	p, err := h.projects.Get(ctx, id)
	if errors.Is(err, projects.ErrNotFound) {
		if mustExist {
			return errProjectUnknown
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !projects.CanEdit(c, p) {
		return errProjectForbidden
	}
	return nil
}

// editsAnyProject reports whether the caller may edit at least one of the
// document's projects.
func (h *Handler) editsAnyProject(ctx context.Context, c *httpx.Claims, ids []string) bool {
	for _, id := range ids {
		if h.canEditProject(ctx, c, id, true) == nil {
			return true
		}
	}
	return false
}

// editsAllProjects reports whether every project of the document is the
// caller's to edit (a document with none is nobody's but an admin's).
func (h *Handler) editsAllProjects(ctx context.Context, c *httpx.Claims, ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if h.canEditProject(ctx, c, id, true) != nil {
			return false
		}
	}
	return true
}

// projectError writes the response for a failed project check and reports
// whether it did.
func projectError(w http.ResponseWriter, err error, id string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errProjectUnknown):
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_project", "project does not exist", map[string]string{"id": id})
	case errors.Is(err, errProjectForbidden):
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot edit this project", map[string]string{"id": id})
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
	}
	return true
}

// cleanIDs trims, drops blanks and de-duplicates, keeping order.
func cleanIDs(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, id := range in {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// diffIDs returns the ids in want that are not in have.
func diffIDs(want, have []string) []string {
	in := map[string]bool{}
	for _, id := range have {
		in[id] = true
	}
	var out []string
	for _, id := range want {
		if !in[id] {
			out = append(out, id)
		}
	}
	return out
}

// Link handles POST /documents/{id}/projects {projectId}: binds the document to
// a project the caller can edit. Binding again is a no-op.
func (h *Handler) Link(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	var req struct {
		ProjectID string `json:"projectId"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	pid := strings.TrimSpace(req.ProjectID)
	if pid == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_project", "projectId required", nil)
		return
	}
	doc, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, doc) {
		return
	}
	// Binding is how a document becomes the project's to edit, so it needs a
	// claim on the document first: its author or whoever edits it already.
	// Otherwise any project editor could take over a portal document by binding
	// it to their own project.
	if !strings.EqualFold(doc.CreatedBy, claims.Email) && !h.canEdit(r.Context(), claims, doc) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot bind this document", nil)
		return
	}
	if projectError(w, h.canEditProject(r.Context(), claims, pid, true), pid) {
		return
	}
	h.rebind(w, r, claims, doc, func(now time.Time) error {
		return h.repo.AddProject(r.Context(), id, pid, now, claims.Email)
	}, "linked")
}

// Unlink handles DELETE /documents/{id}/projects/{projectId}.
func (h *Handler) Unlink(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	pid := httpx.PathParam(r, "projectId")
	doc, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, doc) {
		return
	}
	if projectError(w, h.canEditProject(r.Context(), claims, pid, false), pid) {
		return
	}
	// A project document keeps a project that exists: without one nobody but
	// an admin would read it.
	if normAccess(doc.Access) == AccessProject {
		rest := gate{Access: AccessProject, ProjectIDs: slices.DeleteFunc(slices.Clone(doc.ProjectIDs), func(p string) bool { return p == pid })}
		v, err := h.view(r.Context(), rest)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
			return
		}
		if len(v.projects) == 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "project_required", "a project document needs a project — change who reads it first", nil)
			return
		}
	}
	h.rebind(w, r, claims, doc, func(now time.Time) error {
		return h.repo.RemoveProject(r.Context(), id, pid, now, claims.Email)
	}, "unlinked")
}

func (h *Handler) rebind(w http.ResponseWriter, r *http.Request, claims *httpx.Claims, before Document, apply func(time.Time) error, action string) {
	id := before.ID
	now := time.Now().UTC()
	if err := apply(now); err != nil {
		if httpx.LookupError(w, err, ErrNotFound, "document") {
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	_ = h.repo.AppendHistory(r.Context(), id, History{At: now, By: claims.Email, Action: action})
	doc, err := h.repo.Get(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	h.broadcastGone(r.Context(), before, doc)
	h.broadcastDoc(r.Context(), EventDocumentUpdated, doc, MetaOf(doc))
	h.versionReadersChanged(before, doc)
	httpx.JSON(w, http.StatusOK, map[string]any{"document": doc})
}
