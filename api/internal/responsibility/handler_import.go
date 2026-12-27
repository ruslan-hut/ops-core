package responsibility

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// MatchSource supplies the live matching targets: 1C positions (with paths)
// and OpsCore users. Satisfied by an adapter in main.go over
// orgstructure.Resolver + auth.Repo.
type MatchSource interface {
	PositionOptions(ctx context.Context) ([]UnitOption, error)
	UserOptions(ctx context.Context) ([]UserOption, error)
}

// maxUploadBytes caps an import file; maxCommitBytes caps one commit request.
// A large commit payload with match metadata clears the global 1 MiB JSON
// cap, hence the dedicated decoder below. Payloads that don't fit a single
// request arrive chunked (see import_chunks.go) — per-request caps stay
// modest while the accumulated total is bounded by maxImportRows.
const (
	maxUploadBytes = 10 << 20
	maxCommitBytes = 8 << 20
)

// ImportHandler owns the preview/commit endpoints for both entities. All
// four routes are mounted behind RequireSystemAdminOrChief.
type ImportHandler struct {
	catalog *CatalogRepo
	rows    *MatrixRepo
	source  MatchSource
	bus     Broadcaster
	chunks  *chunkStore
}

func NewImportHandler(catalog *CatalogRepo, rows *MatrixRepo, source MatchSource, bus Broadcaster) *ImportHandler {
	return &ImportHandler{catalog: catalog, rows: rows, source: source, bus: bus, chunks: newChunkStore()}
}

func (h *ImportHandler) broadcast(entity string) {
	if h.bus != nil {
		h.bus.Broadcast(EventChanged, map[string]string{"entity": entity})
	}
}

// readUpload pulls the `file` field out of a multipart body. Writes the
// error response itself and returns nil when the request is bad.
func readUpload(w http.ResponseWriter, r *http.Request) []byte {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "file exceeds 10 MiB", nil)
			return nil
		}
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "multipart form expected", nil)
		return nil
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file", "form field `file` required", nil)
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "reading upload failed", nil)
		return nil
	}
	return data
}

// parseError maps parser sentinels onto the endpoint's stable error codes.
// Returns true when it wrote a response.
func parseError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrUnsupportedFormat):
		httpx.Error(w, http.StatusUnprocessableEntity, "unsupported_format", "file is neither CSV nor XLSX", nil)
	case errors.Is(err, ErrHeaderNotFound):
		httpx.Error(w, http.StatusUnprocessableEntity, "header_not_found", "expected header row not found", nil)
	case errors.Is(err, ErrEmptyFile):
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_file", "no data rows", nil)
	case errors.Is(err, ErrTooManyRows):
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_rows", "file exceeds the row limit", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "import failed", nil)
	}
	return true
}

func (h *ImportHandler) matcher(ctx context.Context) (*Matcher, error) {
	units, err := h.source.PositionOptions(ctx)
	if err != nil {
		return nil, err
	}
	users, err := h.source.UserOptions(ctx)
	if err != nil {
		return nil, err
	}
	return NewMatcher(units, users), nil
}

// PreviewMatrix — POST /responsibility/matrix/import/preview (multipart).
// Stateless: parses, matches, returns the annotated rows; writes nothing.
func (h *ImportHandler) PreviewMatrix(w http.ResponseWriter, r *http.Request) {
	data := readUpload(w, r)
	if data == nil {
		return
	}
	parsed, err := ParseMatrixSheet(data)
	if parseError(w, err) {
		return
	}
	nodes, err := h.catalog.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "catalog read failed", nil)
		return
	}
	existing, err := h.rows.List(r.Context(), MatrixFilter{})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "rows read failed", nil)
		return
	}
	m, err := h.matcher(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "match sources unavailable", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, BuildMatrixPreview(parsed, nodes, existing, m))
}

// PreviewCatalog — POST /responsibility/catalog/import/preview (multipart).
func (h *ImportHandler) PreviewCatalog(w http.ResponseWriter, r *http.Request) {
	data := readUpload(w, r)
	if data == nil {
		return
	}
	parsed, err := ParseCatalogSheet(data)
	if parseError(w, err) {
		return
	}
	nodes, err := h.catalog.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "catalog read failed", nil)
		return
	}
	m, err := h.matcher(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "match sources unavailable", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, BuildCatalogPreview(parsed, nodes, m))
}

// decodeCommit is ReadJSON with the import-sized body cap.
func decodeCommit(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxCommitBytes)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_json", "invalid body", nil)
		return false
	}
	return true
}

type catalogCommitReq struct {
	commitChunkMeta
	Mode  string              `json:"mode"`
	Nodes []CatalogCommitNode `json:"nodes"`
}

type catalogCommitResp struct {
	Inserted int   `json:"inserted"`
	Updated  int   `json:"updated"`
	Deleted  int   `json:"deleted"`
	Relinked int64 `json:"relinked"`
	// KeptGraphBacked: nodes a replace would have deleted but kept because
	// the knowledge graph addresses them.
	KeptGraphBacked int `json:"keptGraphBacked,omitempty"`
}

// CommitCatalog — POST /responsibility/catalog/import/commit.
func (h *ImportHandler) CommitCatalog(w http.ResponseWriter, r *http.Request) {
	var req catalogCommitReq
	if !decodeCommit(w, r, &req) {
		return
	}
	if req.Mode != ModeReplace && req.Mode != ModeMerge && req.Mode != ModeWipe {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_mode", "mode must be replace, merge or wipe", nil)
		return
	}
	if len(req.Nodes) > maxImportRows {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_rows", "payload exceeds the row limit", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if req.chunked() {
		s, code := h.chunks.push(
			claims.Email+"|catalog|"+req.SessionID, req.Mode, req.commitChunkMeta, time.Now().UTC(),
			func(s *commitSession) { s.catalogNodes = append(s.catalogNodes, req.Nodes...) },
			func(s *commitSession) int { return len(s.catalogNodes) },
		)
		if code != "" {
			httpx.Error(w, http.StatusUnprocessableEntity, code, "chunked commit rejected", nil)
			return
		}
		if s == nil {
			httpx.JSON(w, http.StatusAccepted, map[string]any{"pending": true, "received": req.Chunk})
			return
		}
		req.Nodes = s.catalogNodes
	}
	existing, err := h.catalog.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "catalog read failed", nil)
		return
	}
	planExisting := existing
	if req.Mode == ModeWipe {
		// A wipe would mint fresh ids under every graph edge and matrix row
		// that addresses the current nodes. Refuse while the graph holds
		// any of them: the graph layer is removed explicitly first, never
		// as a side effect of a sheet import.
		if anyGraphBackedNodes(existing) {
			httpx.Error(w, http.StatusConflict, "graph_backed", "the knowledge graph addresses catalog nodes; wipe is not allowed — use replace or merge", nil)
			return
		}
		// Wipe plans against an empty catalog: every node mints a fresh id,
		// KeepIDs holds only the import, and the DeleteMissing sweep below
		// removes everything old.
		planExisting = nil
	}
	plan := planCatalogImport(planExisting, req.Nodes, req.Mode, time.Now().UTC(), claims.Email)

	if err := h.catalog.BulkUpsert(r.Context(), plan.Upserts); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	// Renames (incl. wizard merge picks) propagate into the denormalized
	// name columns so linked matrix rows keep rendering the current name.
	for _, n := range plan.Renamed {
		if err := h.rows.RenameNode(r.Context(), n.ID, n.Kind, n.Name); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "rename propagation failed", nil)
			return
		}
	}
	resp := catalogCommitResp{Inserted: plan.Inserted, Updated: plan.Updated, KeptGraphBacked: plan.KeptGraphBacked}
	if req.Mode == ModeReplace || req.Mode == ModeWipe {
		deleted, err := h.catalog.DeleteMissing(r.Context(), plan.KeepIDs)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
			return
		}
		resp.Deleted = len(deleted)
		if req.Mode == ModeWipe {
			// Every old id dangles by construction — clear all matrix links
			// in one sweep; the relink pass below heals them against the
			// fresh catalog by name.
			if err := h.rows.UnlinkAllNodes(r.Context()); err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "unlink failed", nil)
				return
			}
		} else {
			for _, id := range deleted {
				if err := h.rows.UnlinkNode(r.Context(), id); err != nil {
					httpx.Error(w, http.StatusInternalServerError, "db_error", "unlink failed", nil)
					return
				}
			}
		}
	}
	// Re-link pass: matrix rows imported before this catalog heal by name.
	fresh, err := h.catalog.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "catalog reload failed", nil)
		return
	}
	procs, subs := indexNodes(fresh).RelinkMaps()
	resp.Relinked, err = h.rows.RelinkByName(r.Context(), procs, subs)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "relink failed", nil)
		return
	}
	h.broadcast("catalog")
	httpx.JSON(w, http.StatusOK, resp)
}

type matrixCommitReq struct {
	commitChunkMeta
	Mode        string             `json:"mode"`
	CreateNodes []MatrixCommitNode `json:"createNodes"`
	Rows        []MatrixCommitRow  `json:"rows"`
}

type matrixCommitResp struct {
	Inserted     int   `json:"inserted"`
	Updated      int   `json:"updated"`
	Deleted      int64 `json:"deleted"`
	NodesCreated int   `json:"nodesCreated"`
	Unlinked     int   `json:"unlinked"`
	// Folded: sheet lines of a task already met in the file, merged into
	// its row as extra positions.
	Folded int `json:"folded,omitempty"`
	// KeptGraphBacked: rows a replace would have deleted but kept because
	// graph edges address them.
	KeptGraphBacked int `json:"keptGraphBacked,omitempty"`
}

// CommitMatrix — POST /responsibility/matrix/import/commit.
func (h *ImportHandler) CommitMatrix(w http.ResponseWriter, r *http.Request) {
	var req matrixCommitReq
	if !decodeCommit(w, r, &req) {
		return
	}
	if req.Mode != ModeReplace && req.Mode != ModeMerge && req.Mode != ModeWipe {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_mode", "mode must be replace, merge or wipe", nil)
		return
	}
	if len(req.Rows) > maxImportRows || len(req.CreateNodes) > maxImportRows {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_rows", "payload exceeds the row limit", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if req.chunked() {
		s, code := h.chunks.push(
			claims.Email+"|matrix|"+req.SessionID, req.Mode, req.commitChunkMeta, time.Now().UTC(),
			func(s *commitSession) {
				s.matrixRows = append(s.matrixRows, req.Rows...)
				s.matrixNodes = append(s.matrixNodes, req.CreateNodes...)
			},
			func(s *commitSession) int { return len(s.matrixRows) },
		)
		if code != "" {
			httpx.Error(w, http.StatusUnprocessableEntity, code, "chunked commit rejected", nil)
			return
		}
		if s == nil {
			httpx.JSON(w, http.StatusAccepted, map[string]any{"pending": true, "received": req.Chunk})
			return
		}
		req.Rows, req.CreateNodes = s.matrixRows, s.matrixNodes
	}
	catalog, err := h.catalog.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "catalog read failed", nil)
		return
	}
	existing, err := h.rows.List(r.Context(), MatrixFilter{})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "rows read failed", nil)
		return
	}
	planExisting := existing
	if req.Mode == ModeWipe {
		// Same guard as the catalog: graph edges address rows by task key,
		// a wipe would orphan every one of them.
		if anyGraphBackedRows(existing) {
			httpx.Error(w, http.StatusConflict, "graph_backed", "the knowledge graph addresses matrix rows; wipe is not allowed — use replace or merge", nil)
			return
		}
		// Wipe plans against an empty matrix: every row mints a fresh id and
		// the DeleteMissing sweep below removes all the old ones. The catalog
		// stays live — auto-create and parent attachment still apply.
		planExisting = nil
	}
	plan := planMatrixImport(planExisting, catalog, req.Rows, req.CreateNodes, req.Mode, time.Now().UTC(), claims.Email)

	if err := h.catalog.BulkUpsert(r.Context(), plan.NewNodes); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "node write failed", nil)
		return
	}
	// Shared nodes that gained an extra parent (a subprocess met under a new
	// process, a process under a new macro) — persist the merged parent set.
	for nodeID := range plan.ParentFills {
		n := plan.NodeByID[nodeID]
		if err := h.catalog.Update(r.Context(), nodeID, bson.M{
			"parent_id": n.ParentID, "extra_parent_ids": n.ExtraParentIDs,
			"updated_at": time.Now().UTC(), "updated_by": claims.Email,
		}); err != nil && !errors.Is(err, ErrNodeNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "parent fill failed", nil)
			return
		}
	}
	for nodeID, owner := range plan.OwnerFills {
		if err := h.catalog.Update(r.Context(), nodeID, bson.M{
			"owner": owner, "updated_at": time.Now().UTC(), "updated_by": claims.Email,
		}); err != nil && !errors.Is(err, ErrNodeNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "owner fill failed", nil)
			return
		}
	}
	if err := h.rows.BulkUpsert(r.Context(), plan.Upserts); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "row write failed", nil)
		return
	}
	resp := matrixCommitResp{
		Inserted:        plan.Inserted,
		Updated:         plan.Updated,
		NodesCreated:    len(plan.NewNodes),
		Unlinked:        plan.Unlinked,
		Folded:          plan.Folded,
		KeptGraphBacked: plan.KeptGraphBacked,
	}
	if req.Mode == ModeReplace || req.Mode == ModeWipe {
		resp.Deleted, err = h.rows.DeleteMissing(r.Context(), plan.KeepIDs)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
			return
		}
	}
	h.broadcast("matrix")
	httpx.JSON(w, http.StatusOK, resp)
}
