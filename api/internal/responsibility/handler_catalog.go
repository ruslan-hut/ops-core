package responsibility

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Broadcaster is the subset of realtime.Hub this package needs.
type Broadcaster interface {
	Broadcast(typ string, payload any)
}

// EventChanged nudges open clients to refetch the catalog/matrix after any
// mutation. Payload: {"entity": "catalog"|"matrix"}.
const EventChanged = "responsibility.changed"

// CatalogHandler owns CRUD over process_catalog nodes. Reads are open to
// any authenticated user; writes are mounted behind
// RequireSystemAdminOrChief in main.go.
type CatalogHandler struct {
	repo *CatalogRepo
	rows *MatrixRepo
	bus  Broadcaster
}

func NewCatalogHandler(repo *CatalogRepo, rows *MatrixRepo, bus Broadcaster) *CatalogHandler {
	return &CatalogHandler{repo: repo, rows: rows, bus: bus}
}

func (h *CatalogHandler) broadcast() {
	if h.bus != nil {
		h.bus.Broadcast(EventChanged, map[string]string{"entity": "catalog"})
	}
}

func (h *CatalogHandler) List(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

type nodeCreateReq struct {
	Kind     string      `json:"kind"`
	ParentID string      `json:"parentId"`
	Name     string      `json:"name"`
	Owner    PositionRef `json:"owner"`
	Order    *int        `json:"order"`
}

// validParent enforces the kind chain macro â†’ process â†’ subprocess when a
// parent is given. An empty parent is valid for every kind â€” nodes are
// created unattached on the table tab and placed later on the tree tab.
func (h *CatalogHandler) validParent(r *http.Request, kind, parentID string) bool {
	if kind == KindMacro {
		return parentID == ""
	}
	if parentID == "" {
		return true
	}
	parent, err := h.repo.Get(r.Context(), parentID)
	if err != nil {
		return false
	}
	return ChildKind(parent.Kind) == kind
}

// duplicateName reports whether another node of the same kind already
// carries the (normalized) name. Names compare globally within a kind â€”
// macro names are unique, and process/subprocess identity is the name
// itself (one node shared across parents).
func (h *CatalogHandler) duplicateName(r *http.Request, kind, name, excludeID string) (bool, error) {
	nodes, err := h.repo.List(r.Context())
	if err != nil {
		return false, err
	}
	want := normName(name)
	for _, n := range nodes {
		if n.ID == excludeID || n.Kind != kind {
			continue
		}
		if normName(n.Name) == want {
			return true, nil
		}
	}
	return false, nil
}

func (h *CatalogHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req nodeCreateReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "name_required", "name required", nil)
		return
	}
	if req.Kind != KindMacro && req.Kind != KindProcess && req.Kind != KindSubprocess {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_kind", "kind must be macro, process or subprocess", nil)
		return
	}
	if !h.validParent(r, req.Kind, req.ParentID) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent", "parent must exist and precede the kind in macro â†’ process â†’ subprocess", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	// Names are unique per kind â€” process and subprocess identity is the
	// name itself (one node shared across parents), so a duplicate is a
	// conflict, never a second node. Attaching an existing node to another
	// parent is the tree tab's job (PATCH parentIds).
	dup, err := h.duplicateName(r, req.Kind, req.Name, "")
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if dup {
		httpx.Error(w, http.StatusConflict, "duplicate_name", "a node of this kind with this name already exists", nil)
		return
	}
	now := time.Now().UTC()
	n := Node{
		ID:        "PC" + uuid.NewString(),
		Kind:      req.Kind,
		ParentID:  req.ParentID,
		Name:      req.Name,
		Owner:     req.Owner,
		Source:    SourceManual,
		CreatedAt: now,
		UpdatedAt: now,
		UpdatedBy: claims.Email,
	}
	if req.Order != nil {
		n.Order = *req.Order
	}
	if err := h.repo.Insert(r.Context(), n); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcast()
	httpx.JSON(w, http.StatusCreated, n)
}

type nodePatchReq struct {
	Name  *string      `json:"name"`
	Owner *PositionRef `json:"owner"`
	Order *int         `json:"order"`
	// ParentIDs replaces a shared node's parent set (first id becomes
	// primary): a process's macros or a subprocess's processes. Macros have
	// no parent.
	ParentIDs *[]string `json:"parentIds"`
	// Kind is accepted only to produce a clear error â€” node kinds never
	// change (matrix rows and children depend on them).
	Kind *string `json:"kind"`
}

func (h *CatalogHandler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req nodePatchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	node, err := h.repo.Get(r.Context(), id)
	if errors.Is(err, ErrNodeNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "unknown node", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if req.Kind != nil && *req.Kind != node.Kind {
		httpx.Error(w, http.StatusUnprocessableEntity, "kind_immutable", "node kind cannot change", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	set := bson.M{"updated_at": time.Now().UTC(), "updated_by": claims.Email}
	renamed := false
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "name_required", "name required", nil)
			return
		}
		if name != node.Name {
			dup, err := h.duplicateName(r, node.Kind, name, node.ID)
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
				return
			}
			if dup {
				httpx.Error(w, http.StatusConflict, "duplicate_name", "a sibling with this name already exists", nil)
				return
			}
			set["name"] = name
			node.Name = name
			renamed = true
		}
	}
	if req.Owner != nil {
		set["owner"] = *req.Owner
		node.Owner = *req.Owner
	}
	if req.Order != nil {
		set["order"] = *req.Order
		node.Order = *req.Order
	}
	if req.ParentIDs != nil {
		if node.Kind == KindMacro {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent", "macros have no parent", nil)
			return
		}
		// An empty list detaches the node entirely â€” it stays in the table
		// tab and the "unattached" tree section until placed again.
		ids := *req.ParentIDs
		wantKind := KindMacro
		if node.Kind == KindSubprocess {
			wantKind = KindProcess
		}
		for _, pid := range ids {
			parent, err := h.repo.Get(r.Context(), pid)
			if err != nil || parent.Kind != wantKind {
				httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent", "every parent must be an existing node one level up", nil)
				return
			}
		}
		node.SetParents(ids)
		set["parent_id"] = node.ParentID
		set["extra_parent_ids"] = node.ExtraParentIDs
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if renamed {
		// Propagate into the denormalized name columns so matrix rows keep
		// rendering the current name. Best-effort ordering: the node update
		// already landed, a failure here leaves stale names that the next
		// rename or relink pass repairs.
		if err := h.rows.RenameNode(r.Context(), node.ID, node.Kind, node.Name); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "rename propagation failed", nil)
			return
		}
	}
	h.broadcast()
	httpx.JSON(w, http.StatusOK, node)
}

func (h *CatalogHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	if _, err := h.repo.Get(r.Context(), id); errors.Is(err, ErrNodeNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "unknown node", nil)
		return
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	children, err := h.repo.CountChildren(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if children > 0 {
		httpx.Error(w, http.StatusConflict, "has_children", "delete children first", map[string]any{"children": children})
		return
	}
	// Referencing matrix rows are unlinked, not deleted â€” they go red in
	// the UI and stay fixable, per the never-block rule.
	if err := h.rows.UnlinkNode(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "unlink failed", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcast()
	w.WriteHeader(http.StatusNoContent)
}
