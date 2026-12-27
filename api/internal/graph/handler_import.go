package graph

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// maxUploadBytes caps a graph.json upload (the 03.11.2026 build is 1,9 MB;
// the next builds grow by a few hundred kB each).
const maxUploadBytes = 64 << 20

// sessionTTL bounds how long a staged file waits for its commit.
const sessionTTL = 30 * time.Minute

// FileFetcher pulls the newest graph.json from the configured Drive folder
// on demand. Nil when Drive is not configured.
type FileFetcher interface {
	Fetch(ctx context.Context) (data []byte, name string, err error)
}

// staged is one previewed file waiting for its commit.
type staged struct {
	file    *File
	name    string
	by      string
	touched time.Time
}

// ImportHandler owns the preview / commit / last endpoints.
type ImportHandler struct {
	deps   Deps
	source responsibility.MatchSource
	bus    Broadcaster
	drive  FileFetcher

	mu       sync.Mutex
	sessions map[string]*staged
	// commit serialises commits: two editors committing at once would
	// plan against the same snapshot and write over each other.
	commit sync.Mutex
}

func NewImportHandler(deps Deps, source responsibility.MatchSource, bus Broadcaster, drive FileFetcher) *ImportHandler {
	return &ImportHandler{deps: deps, source: source, bus: bus, drive: drive, sessions: map[string]*staged{}}
}

// WithDrive sets the on-demand Drive fetcher.
func (h *ImportHandler) WithDrive(f FileFetcher) *ImportHandler {
	h.drive = f
	return h
}

func (h *ImportHandler) broadcast(payload any) {
	if h.bus != nil {
		h.bus.Broadcast(EventChanged, payload)
	}
}

// previewReq is the JSON form of the preview request: pull from Drive, or
// re-plan an already staged file with corrections.
type previewReq struct {
	Source      string      `json:"source,omitempty"`
	SessionID   string      `json:"sessionId,omitempty"`
	Corrections Corrections `json:"corrections"`
}

// Preview — POST /graph/import/preview. Three shapes:
//
//   - multipart `file`: decode, stage, plan;
//   - JSON {"source":"drive"}: fetch from the Drive folder, stage, plan;
//   - JSON {"sessionId", "corrections"}: re-plan the staged file.
//
// Nothing is written. The plan carries the sessionId the commit refers to.
func (h *ImportHandler) Preview(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	var data []byte
	var name string
	var req previewReq
	ct := r.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, "multipart/"):
		data, name = readUpload(w, r)
		if data == nil {
			return
		}
	default:
		if !httpx.ReadJSON(w, r, &req) {
			return
		}
		switch {
		case req.SessionID != "":
			st := h.session(req.SessionID, claims.Email)
			if st == nil {
				httpx.Error(w, http.StatusNotFound, "session_expired", "preview session not found or expired; upload the file again", nil)
				return
			}
			h.plan(w, r, req.SessionID, st, req.Corrections)
			return
		case req.Source == "drive":
			if h.drive == nil {
				httpx.Error(w, http.StatusServiceUnavailable, "drive_not_configured", "no Drive folder configured for graph.json", nil)
				return
			}
			var err error
			data, name, err = h.drive.Fetch(r.Context())
			if err != nil {
				slog.Warn("graph.import.drive", "err", err)
				httpx.Error(w, http.StatusBadGateway, "drive_fetch_failed", err.Error(), nil)
				return
			}
		default:
			httpx.Error(w, http.StatusBadRequest, "invalid_request", "send a multipart file, {\"source\":\"drive\"} or {\"sessionId\":…}", nil)
			return
		}
	}
	file, err := Decode(data)
	if err != nil {
		var ec ErrContract
		switch {
		case errors.As(err, &ec):
			httpx.Error(w, http.StatusConflict, "contract_mismatch", err.Error(), map[string]string{"got": ec.Got, "want": ec.Want})
		case errors.Is(err, ErrNoPassport):
			httpx.Error(w, http.StatusUnprocessableEntity, "no_passport", err.Error(), nil)
		default:
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_graph", err.Error(), nil)
		}
		return
	}
	id := uuid.NewString()
	st := &staged{file: file, name: name, by: claims.Email, touched: time.Now()}
	h.mu.Lock()
	for k, s := range h.sessions {
		if time.Since(s.touched) > sessionTTL {
			delete(h.sessions, k)
		}
	}
	h.sessions[id] = st
	h.mu.Unlock()
	h.plan(w, r, id, st, req.Corrections)
}

func (h *ImportHandler) session(id, email string) *staged {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.sessions[id]
	if !ok || st.by != email || time.Since(st.touched) > sessionTTL {
		return nil
	}
	st.touched = time.Now()
	return st
}

func (h *ImportHandler) plan(w http.ResponseWriter, r *http.Request, id string, st *staged, corr Corrections) {
	snap, m, err := h.load(r.Context())
	if err != nil {
		slog.Error("graph.import.load", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "loading the portal state failed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	plan, _ := BuildPlan(st.file, snap, m, corr, time.Now().UTC(), claims.Email)
	plan.SessionID = id
	plan.EnsureLists()
	httpx.JSON(w, http.StatusOK, plan)
}

// commitReq is the commit body.
type commitReq struct {
	SessionID string `json:"sessionId"`
	Decisions
}

// Commit — POST /graph/import/commit. Re-plans the staged file against a
// fresh snapshot (so a record edited between preview and commit is seen),
// then applies the editor's decisions.
func (h *ImportHandler) Commit(w http.ResponseWriter, r *http.Request) {
	var req commitReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Mode == "" {
		req.Mode = ModeMerge
	}
	if req.Mode != ModeMerge && req.Mode != ModeReplace {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_mode", "mode must be merge or replace", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	st := h.session(req.SessionID, claims.Email)
	if st == nil {
		httpx.Error(w, http.StatusNotFound, "session_expired", "preview session not found or expired; preview the file again", nil)
		return
	}
	h.commit.Lock()
	defer h.commit.Unlock()
	snap, m, err := h.load(r.Context())
	if err != nil {
		slog.Error("graph.import.load", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "loading the portal state failed", nil)
		return
	}
	now := time.Now().UTC()
	_, res := BuildPlan(st.file, snap, m, req.Corrections, now, claims.Email)
	result, err := Apply(r.Context(), res, req.Decisions, h.deps, claims.Email, now)
	if err != nil {
		slog.Error("graph.import.apply", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "import failed: "+err.Error(), nil)
		return
	}
	h.mu.Lock()
	delete(h.sessions, req.SessionID)
	h.mu.Unlock()
	slog.Info("graph.import.commit", "by", claims.Email, "built", st.file.Built, "v", st.file.V, "file", st.name,
		"nodes", result.Nodes.Written, "rows", result.Rows.Written, "documents", result.Documents.Written,
		"edges", result.Edges.Written, "defects", result.Defects.Written, "mismatches", len(res.Mismatch))
	h.broadcast(map[string]string{"kind": "import"})
	if h.bus != nil {
		h.bus.Broadcast(responsibility.EventChanged, map[string]string{"entity": "catalog"})
		h.bus.Broadcast(responsibility.EventChanged, map[string]string{"entity": "matrix"})
	}
	httpx.JSON(w, http.StatusOK, result)
}

// Last — GET /graph/import/last: the passport and summary of the last
// import, or 404 before the first one.
func (h *ImportHandler) Last(w http.ResponseWriter, r *http.Request) {
	meta, err := h.deps.Graph.GetMeta(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "meta read failed", nil)
		return
	}
	if meta == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "no graph has been imported yet", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, meta)
}

// load reads the snapshot and builds the matcher.
func (h *ImportHandler) load(ctx context.Context) (Snapshot, *responsibility.Matcher, error) {
	var snap Snapshot
	var err error
	if snap.Nodes, err = h.deps.Catalog.List(ctx); err != nil {
		return snap, nil, err
	}
	if snap.Rows, err = h.deps.Rows.List(ctx, responsibility.MatrixFilter{}); err != nil {
		return snap, nil, err
	}
	if snap.Docs, err = h.deps.Docs.ListCards(ctx); err != nil {
		return snap, nil, err
	}
	if snap.Concepts, err = h.deps.Graph.ListConcepts(ctx); err != nil {
		return snap, nil, err
	}
	if snap.Directions, err = h.deps.Graph.ListDirections(ctx); err != nil {
		return snap, nil, err
	}
	if snap.Defects, err = h.deps.Graph.ListDefects(ctx); err != nil {
		return snap, nil, err
	}
	if snap.Edges, err = h.deps.Graph.ListEdges(ctx); err != nil {
		return snap, nil, err
	}
	if snap.IDs, err = h.deps.Graph.ListIDs(ctx); err != nil {
		return snap, nil, err
	}
	if snap.Meta, err = h.deps.Graph.GetMeta(ctx); err != nil {
		return snap, nil, err
	}
	var m *responsibility.Matcher
	if h.source != nil {
		units, err := h.source.PositionOptions(ctx)
		if err != nil {
			return snap, nil, err
		}
		users, err := h.source.UserOptions(ctx)
		if err != nil {
			return snap, nil, err
		}
		m = responsibility.NewMatcher(units, users)
	}
	return snap, m, nil
}

// readUpload pulls the `file` field out of a multipart body. Writes the
// error response itself and returns nil when the request is bad.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "file exceeds 64 MiB", nil)
			return nil, ""
		}
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "multipart form expected", nil)
		return nil, ""
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file", "form field `file` required", nil)
		return nil, ""
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "reading upload failed", nil)
		return nil, ""
	}
	if !json.Valid(data) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_graph", "file is not valid JSON", nil)
		return nil, ""
	}
	return data, hdr.Filename
}

// docSummary keeps the documents import in the compiler's eye for the
// handler's dependency shape (the repo is used through Deps).
var _ = documents.KindDocument
