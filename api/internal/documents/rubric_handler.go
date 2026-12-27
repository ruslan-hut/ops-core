package documents

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ListRubrics handles GET /wiki/rubrics — the whole tree, for everyone who
// reads the wiki.
func (h *Handler) ListRubrics(w http.ResponseWriter, r *http.Request) {
	if h.rubrics == nil {
		httpx.JSON(w, http.StatusOK, []Rubric{})
		return
	}
	list, err := h.rubrics.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, list)
}

// rubricActor answers who the caller is to the tree, or writes the response
// and reports false.
func (h *Handler) rubricActor(w http.ResponseWriter, r *http.Request) (wikiActor, bool) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return wikiActor{}, false
	}
	if h.rubrics == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "wiki_unavailable", "wiki sections are not set up", nil)
		return wikiActor{}, false
	}
	a, err := h.actor(r.Context(), c)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "user lookup failed", nil)
		return wikiActor{}, false
	}
	return a, true
}

// rubricTitle cleans a title. It writes the response and reports false when
// the title is refused.
func rubricTitle(w http.ResponseWriter, s string) (string, bool) {
	t := strings.Join(strings.Fields(s), " ")
	if t == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_title", "title required", nil)
		return "", false
	}
	if len([]rune(t)) > MaxRubricLen {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_rubric", "rubric name is too long", map[string]int{"max": MaxRubricLen})
		return "", false
	}
	return t, true
}

// rubricParent loads the parent a rubric goes under: it must exist and be
// top-level, the tree being two levels deep. "" is the top level itself. It
// writes the response and reports false when refused.
func (h *Handler) rubricParent(ctx context.Context, w http.ResponseWriter, id string) (*Rubric, bool) {
	if id == "" {
		return nil, true
	}
	p, err := h.rubrics.Get(ctx, id)
	if errors.Is(err, ErrRubricNotFound) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_rubric", "parent section does not exist", map[string]string{"id": id})
		return nil, false
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return nil, false
	}
	if p.ParentID != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "rubric_too_deep", "a subsection cannot hold subsections", nil)
		return nil, false
	}
	return &p, true
}

// duplicateTitle reports whether another rubric under parent already takes
// the title; it writes the response when it does.
func (h *Handler) duplicateTitle(ctx context.Context, w http.ResponseWriter, parent, title, self string) bool {
	sibs, err := h.rubrics.Siblings(ctx, parent)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return true
	}
	key := rubricKey(title)
	for _, s := range sibs {
		if s.ID != self && rubricKey(s.Title) == key {
			httpx.Error(w, http.StatusConflict, "duplicate_rubric", "a section with this name is already there", map[string]string{"id": s.ID})
			return true
		}
	}
	return false
}

// CreateRubric handles POST /wiki/rubrics {title, parentId}: an admin
// anywhere; a wiki editor a top-level section, or a subsection of their own.
func (h *Handler) CreateRubric(w http.ResponseWriter, r *http.Request) {
	a, ok := h.rubricActor(w, r)
	if !ok {
		return
	}
	var req struct {
		Title    string `json:"title"`
		ParentID string `json:"parentId"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	title, ok := rubricTitle(w, req.Title)
	if !ok {
		return
	}
	ctx := r.Context()
	h.rubricMu.Lock()
	defer h.rubricMu.Unlock()
	parent, ok := h.rubricParent(ctx, w, strings.TrimSpace(req.ParentID))
	if !ok {
		return
	}
	if !a.canCreateRubric(parent) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot add a section here", nil)
		return
	}
	parentID := ""
	if parent != nil {
		parentID = parent.ID
	}
	if h.duplicateTitle(ctx, w, parentID, title, "") {
		return
	}
	last, err := h.rubrics.MaxOrder(ctx, parentID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	now := time.Now().UTC()
	rb := Rubric{
		ID: "WR" + uuid.NewString(), Title: title, ParentID: parentID, Order: math.Floor(last) + 1,
		CreatedBy: a.Email, CreatedAt: now, UpdatedAt: now,
	}
	if err := h.rubrics.Insert(ctx, rb); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcastRubric(EventRubricCreated, rb)
	httpx.JSON(w, http.StatusCreated, rb)
}

// PatchRubric handles PATCH /wiki/rubrics/{id} {title, order, parentId}:
// renaming, sorting and moving — an admin any rubric, an editor their own,
// and only under a section of their own.
func (h *Handler) PatchRubric(w http.ResponseWriter, r *http.Request) {
	a, ok := h.rubricActor(w, r)
	if !ok {
		return
	}
	var req struct {
		Title    *string  `json:"title"`
		Order    *float64 `json:"order"`
		ParentID *string  `json:"parentId"`
		// Access, OwnerUnitID and Readers are the default a new document of the
		// section starts with; they close nothing themselves.
		Access      *string   `json:"access"`
		OwnerUnitID *string   `json:"ownerUnitId"`
		Readers     *[]string `json:"readers"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	ctx := r.Context()
	h.rubricMu.Lock()
	defer h.rubricMu.Unlock()
	rb, err := h.rubrics.Get(ctx, httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrRubricNotFound, "rubric") {
		return
	}
	if !a.canEditRubric(rb) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot change this section", nil)
		return
	}
	now := time.Now().UTC()
	set := bson.M{"updated_at": now, "updated_by": a.Email}
	if req.ParentID != nil && strings.TrimSpace(*req.ParentID) != rb.ParentID {
		to := strings.TrimSpace(*req.ParentID)
		if to == rb.ID {
			httpx.Error(w, http.StatusUnprocessableEntity, "rubric_too_deep", "a section cannot go under itself", nil)
			return
		}
		parent, ok := h.rubricParent(ctx, w, to)
		if !ok {
			return
		}
		if parent != nil {
			children, _, err := h.rubrics.Contents(ctx, rb.ID)
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
				return
			}
			if children > 0 {
				httpx.Error(w, http.StatusUnprocessableEntity, "rubric_too_deep", "a section with subsections stays on top", nil)
				return
			}
		}
		if !a.canCreateRubric(parent) {
			httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot move a section there", nil)
			return
		}
		last, err := h.rubrics.MaxOrder(ctx, to)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
			return
		}
		rb.ParentID = to
		rb.Order = math.Floor(last) + 1
		set["parent_id"] = to
		set["order"] = rb.Order
	}
	if req.Title != nil {
		title, ok := rubricTitle(w, *req.Title)
		if !ok {
			return
		}
		rb.Title = title
		set["title"] = title
	}
	if req.Title != nil || set["parent_id"] != nil {
		if h.duplicateTitle(ctx, w, rb.ParentID, rb.Title, rb.ID) {
			return
		}
	}
	if req.Access != nil || req.OwnerUnitID != nil || req.Readers != nil {
		if !h.rubricDefault(ctx, w, r, &rb, req.Access, req.OwnerUnitID, req.Readers) {
			return
		}
		set["access"], set["owner_unit_id"], set["readers"] = rb.Access, rb.OwnerUnitID, rb.Readers
	}
	if req.Order != nil {
		if math.IsNaN(*req.Order) || math.IsInf(*req.Order, 0) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_order", "order is a finite number", nil)
			return
		}
		rb.Order = *req.Order
		set["order"] = rb.Order
	}
	if err := h.rubrics.Update(ctx, rb.ID, set); err != nil {
		if httpx.LookupError(w, err, ErrRubricNotFound, "rubric") {
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	rb.UpdatedAt, rb.UpdatedBy = now, a.Email
	h.broadcastRubric(EventRubricUpdated, rb)
	httpx.JSON(w, http.StatusOK, rb)
}

// DeleteRubric handles DELETE /wiki/rubrics/{id}: whoever may edit the rubric,
// and only an empty one — no subsections, no documents, closed ones counted.
func (h *Handler) DeleteRubric(w http.ResponseWriter, r *http.Request) {
	a, ok := h.rubricActor(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	h.rubricMu.Lock()
	defer h.rubricMu.Unlock()
	rb, err := h.rubrics.Get(ctx, httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrRubricNotFound, "rubric") {
		return
	}
	if !a.canEditRubric(rb) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot delete this section", nil)
		return
	}
	children, docs, err := h.rubrics.Contents(ctx, rb.ID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if children > 0 || docs > 0 {
		httpx.Error(w, http.StatusConflict, "rubric_not_empty", "only an empty section is deleted",
			map[string]int64{"subsections": children, "documents": docs})
		return
	}
	if err := h.rubrics.Delete(ctx, rb.ID); err != nil {
		if httpx.LookupError(w, err, ErrRubricNotFound, "rubric") {
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcastRubric(EventRubricDeleted, map[string]string{"id": rb.ID})
	w.WriteHeader(http.StatusNoContent)
}

// rubricDefault applies a change of the section's default access: company,
// chiefs, a department (of a unit the caller manages, any for an admin) or
// named people — never a project. The owner unit is kept only for a
// department, the readers only for people. It writes the response and reports
// false when refused.
func (h *Handler) rubricDefault(ctx context.Context, w http.ResponseWriter, r *http.Request, rb *Rubric, access, owner *string, readers *[]string) bool {
	c, _ := httpx.FromContext(r.Context())
	if access != nil {
		a, ok := parseAccess(w, *access)
		if !ok {
			return false
		}
		if a == AccessProject {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_access", "a section's default is company, chiefs, department or people", nil)
			return false
		}
		rb.Access = a
	}
	if owner != nil {
		to := strings.TrimSpace(*owner)
		if ownerError(w, c, rb.OwnerUnitID, to) {
			return false
		}
		rb.OwnerUnitID = to
	}
	if rb.Access == AccessDepartment && rb.OwnerUnitID == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "owner_required", "a department default needs a unit", nil)
		return false
	}
	if rb.Access != AccessDepartment {
		rb.OwnerUnitID = ""
	}
	switch {
	case rb.Access != AccessPeople:
		rb.Readers = nil
	case readers != nil:
		clean, ok := h.cleanReaders(ctx, w, *readers)
		if !ok {
			return false
		}
		rb.Readers = clean
	}
	return true
}

func (h *Handler) broadcastRubric(typ string, payload any) {
	if h.bus != nil {
		h.bus.Broadcast(typ, payload)
	}
}

// fileRubric checks the rubric a document is filed into: it exists and the
// caller may file into it (an admin any, an editor their own), and returns it.
// "" files it nowhere (a zero rubric). The caller holds rubricMu. It writes
// the response and reports false when refused.
func (h *Handler) fileRubric(w http.ResponseWriter, r *http.Request, c *httpx.Claims, id string) (Rubric, bool) {
	if id == "" {
		return Rubric{}, true
	}
	if h.rubrics == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_rubric", "section does not exist", map[string]string{"id": id})
		return Rubric{}, false
	}
	rb, err := h.rubrics.Get(r.Context(), id)
	if errors.Is(err, ErrRubricNotFound) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_rubric", "section does not exist", map[string]string{"id": id})
		return Rubric{}, false
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return Rubric{}, false
	}
	a, err := h.actor(r.Context(), c)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "user lookup failed", nil)
		return Rubric{}, false
	}
	if !a.canEditRubric(rb) {
		httpx.Error(w, http.StatusForbidden, "rubric_forbidden", "you file documents only into your own sections", map[string]string{"id": id})
		return Rubric{}, false
	}
	return rb, true
}

// wikiEditorStatus is one person's editor grant, for the admin.
type wikiEditorStatus struct {
	Granted   bool       `json:"granted"`
	GrantedBy string     `json:"grantedBy,omitempty"`
	GrantedAt *time.Time `json:"grantedAt,omitempty"`
}

func (h *Handler) editorStatus(w http.ResponseWriter, r *http.Request, id string) (wikiEditorStatus, bool) {
	if h.users == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "wiki_unavailable", "wiki sections are not set up", nil)
		return wikiEditorStatus{}, false
	}
	u, err := h.users.FindByID(r.Context(), id)
	if errors.Is(err, auth.ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "user not found", nil)
		return wikiEditorStatus{}, false
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return wikiEditorStatus{}, false
	}
	return wikiEditorStatus{Granted: u.WikiEditor, GrantedBy: u.WikiEditorBy, GrantedAt: u.WikiEditorAt}, true
}

// WikiEditor handles GET /users/{id}/wiki-editor. System admin only.
func (h *Handler) WikiEditor(w http.ResponseWriter, r *http.Request) {
	if st, ok := h.editorStatus(w, r, httpx.PathParam(r, "id")); ok {
		httpx.JSON(w, http.StatusOK, st)
	}
}

// SetWikiEditor handles PUT /users/{id}/wiki-editor {granted}: gives or takes
// the editor grant, recording who and when. A post never gives it. System
// admin only.
func (h *Handler) SetWikiEditor(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "no_claims", "auth required", nil)
		return
	}
	id := httpx.PathParam(r, "id")
	var req struct {
		Granted *bool `json:"granted"`
	}
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Granted == nil {
		httpx.Error(w, http.StatusBadRequest, "granted_required", "granted must be set", nil)
		return
	}
	if _, ok := h.editorStatus(w, r, id); !ok {
		return
	}
	now := time.Now().UTC()
	if err := h.users.Update(r.Context(), id, bson.M{
		"wiki_editor": *req.Granted, "wiki_editor_by": c.Email, "wiki_editor_at": now,
	}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	slog.Info("documents.wiki_editor_changed", "actor", c.Email, "user", id, "granted", *req.Granted)
	httpx.JSON(w, http.StatusOK, wikiEditorStatus{Granted: *req.Granted, GrantedBy: c.Email, GrantedAt: &now})
}
