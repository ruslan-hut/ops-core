package wikigraph

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// IDWriter persists the pipeline ids an export mints; *graph.Repo
// satisfies it.
type IDWriter interface {
	BulkUpsertIDs(ctx context.Context, ids []graph.IDMap) error
	GetMeta(ctx context.Context) (*graph.Meta, error)
	SetMeta(ctx context.Context, m graph.Meta) error
}

// Handler serves the graph read endpoints the portal UI uses and the
// graph.json export.
type Handler struct {
	svc *Service
	ids IDWriter
	org OrgSource

	mapMu   sync.Mutex
	mapMemo map[string][]byte // etag → encoded MapResult, for the live index only
	mapVer  string
}

// OrgSource is the org tree as the map handler reads it: the lookup plus
// the tree's build time, which goes into the map's ETag.
type OrgSource interface {
	OrgLookup
	BuiltAt() time.Time
}

func NewHandler(svc *Service, ids IDWriter) *Handler {
	return &Handler{svc: svc, ids: ids}
}

// WithOrg enables the org grouping of the map.
func (h *Handler) WithOrg(o OrgSource) *Handler {
	h.org = o
	return h
}

func (h *Handler) index(w http.ResponseWriter) *Index {
	idx := h.svc.Index()
	if idx == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "index_unavailable", "the graph index has not been built yet", nil)
		return nil
	}
	return idx
}

// Export — GET /graph/export: graph.json in Contract v1.3 shape. Ids
// minted for portal-created nodes are persisted so they stay stable.
func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	idx := h.index(w)
	if idx == nil {
		return
	}
	now := time.Now().UTC()
	f, minted, next := Export(idx, now)
	if h.ids != nil {
		if len(minted) > 0 {
			if err := h.ids.BulkUpsertIDs(r.Context(), minted); err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "persisting minted ids failed", nil)
				return
			}
		}
		meta, err := h.ids.GetMeta(r.Context())
		if err == nil {
			if meta == nil {
				meta = &graph.Meta{Passport: idx.Passport, ImportedAt: now}
			}
			meta.NextIDs = next
			if err := h.ids.SetMeta(r.Context(), *meta); err != nil {
				slog.Warn("wikigraph.export.meta", "err", err)
			}
		}
	}
	claims, _ := httpx.FromContext(r.Context())
	by := ""
	if claims != nil {
		by = claims.Email
	}
	slog.Info("wikigraph.export", "by", by, "version", f.V, "minted", len(minted), "tasks", len(f.Task), "edges", len(f.Edges))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="graph.json"`)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(f)
}

// Overview — GET /graph/overview: the М-02 envelope.
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, NewMethods(h.svc).GraphOverview(r.Context()))
}

// Search — GET /graph/search?q=&type=: the М-01 envelope.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	httpx.JSON(w, http.StatusOK, NewMethods(h.svc).Find(r.Context(), q.Get("q"), q.Get("type")))
}

// Node — GET /graph/node/{key}: the node's card (the matching method's
// envelope) plus its neighborhood for the canvas.
func (h *Handler) Node(w http.ResponseWriter, r *http.Request) {
	idx := h.index(w)
	if idx == nil {
		return
	}
	key := idx.Resolve(httpx.PathParam(r, "key"))
	kind := idx.KindOf(key)
	if kind == "" {
		httpx.Error(w, http.StatusNotFound, "not_found", "no node with this key", nil)
		return
	}
	m := NewMethods(h.svc)
	ctx := r.Context()
	var card Envelope
	switch kind {
	case TypeProcess:
		card = m.GetProcess(ctx, key)
	case TypeSubprocess:
		card = m.GetGaps(ctx, key, 0)
	case TypeTask:
		card = m.SearchTasks(ctx, key, 0)
	case TypePosition:
		card = m.GetPosition(ctx, key)
	case TypeEmployee:
		card = m.SearchTasks(ctx, key, 0)
	case TypeDocument:
		card = m.GetDocument(ctx, key)
	case TypeConcept:
		card = m.GetConcept(ctx, key)
	case TypeDirection:
		card = m.GetDirection(ctx, key, 0)
	case TypeDefect:
		card = m.GetDefects(ctx, key, 0)
	}
	q := r.URL.Query()
	hops, _ := strconv.Atoi(q.Get("hops"))
	if hops < 1 {
		hops = 1
	}
	if hops > 2 {
		hops = 2
	}
	nb := Neighborhood(idx, key, hops, splitList(q.Get("types")), splitList(q.Get("classes")))
	httpx.JSON(w, http.StatusOK, map[string]any{"kind": kind, "card": card, "neighborhood": nb})
}

// Map — GET /graph/map?by=process|org|direction|none&defects=1: every
// node of the graph placed in one cluster of the chosen grouping, plus
// every edge (map.go). Memoised per index version and served with an ETag:
// the payload is the whole graph and only changes when the index does.
func (h *Handler) Map(w http.ResponseWriter, r *http.Request) {
	idx := h.index(w)
	if idx == nil {
		return
	}
	q := r.URL.Query()
	by := q.Get("by")
	if by == "" {
		by = MapByProcess
	}
	if !ValidMapBy(by) {
		httpx.Error(w, http.StatusBadRequest, "invalid_by", "by must be process, org, direction or none", nil)
		return
	}
	var org OrgLookup
	orgStamp := ""
	if by == MapByOrg {
		if h.org == nil {
			httpx.Error(w, http.StatusServiceUnavailable, "org_unavailable", "the org structure is not available", nil)
			return
		}
		org = h.org
		orgStamp = strconv.FormatInt(h.org.BuiltAt().UnixNano(), 36)
	}
	defects := q.Get("defects") == "1"
	etag := fmt.Sprintf(`"%s|%s|%t|%s"`, idx.Version, by, defects, orgStamp)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	h.mapMu.Lock()
	if h.mapVer != idx.Version {
		h.mapMemo, h.mapVer = map[string][]byte{}, idx.Version
	}
	body, ok := h.mapMemo[etag]
	h.mapMu.Unlock()
	if !ok {
		var err error
		body, err = json.Marshal(BuildMap(idx, org, by, defects))
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "encode_error", "encoding the map failed", nil)
			return
		}
		h.mapMu.Lock()
		if h.mapVer == idx.Version {
			h.mapMemo[etag] = body
		}
		h.mapMu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// etagMatches reads If-None-Match: a list of tags, possibly weak, and —
// behind Apache's mod_deflate — carrying the "-gzip" suffix it appends to
// the ETag of a compressed response.
func etagMatches(header, etag string) bool {
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
		t = strings.Replace(t, `-gzip"`, `"`, 1)
		if t == etag || t == "*" {
			return true
		}
	}
	return false
}

func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
