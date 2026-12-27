package documents

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// searchDebounce batches a burst of document writes (a bulk import) into one
// rebuild; searchRefresh is the safety net for a change no event announced.
const (
	searchDebounce = 2 * time.Second
	searchRefresh  = 5 * time.Minute
)

// maxSearchHits caps the answer of GET /documents/search.
const maxSearchHits = 50

// ContentSource is what the content index is built from; *Repo satisfies it.
type ContentSource interface {
	ListContent(ctx context.Context) ([]Document, error)
}

// SearchService owns the published content index: load → build → atomic
// swap, on start, after a document write and every searchRefresh. A failed
// rebuild keeps the previous index.
type SearchService struct {
	src     ContentSource
	idx     atomic.Pointer[ContentIndex]
	rebuild sync.Mutex
	stale   atomic.Bool
}

func NewSearchService(src ContentSource) *SearchService {
	return &SearchService{src: src}
}

// Index returns the current index — one atomic load, nil until the first
// successful build.
func (s *SearchService) Index() *ContentIndex { return s.idx.Load() }

// MarkStale flags the index for a rebuild. Cheap; called on every document
// write.
func (s *SearchService) MarkStale() { s.stale.Store(true) }

// Refresh rebuilds the index from the store and publishes it.
func (s *SearchService) Refresh(ctx context.Context) error {
	s.rebuild.Lock()
	defer s.rebuild.Unlock()
	s.stale.Store(false)
	docs, err := s.src.ListContent(ctx)
	if err != nil {
		s.stale.Store(true)
		return err
	}
	x := BuildContentIndex(docs, time.Now().UTC())
	s.idx.Store(x)
	slog.Debug("documents.content_index_built", "documents", x.Len())
	return nil
}

// Run keeps the index fresh until ctx is done.
func (s *SearchService) Run(ctx context.Context) {
	poll := time.NewTicker(searchDebounce)
	full := time.NewTicker(searchRefresh)
	defer poll.Stop()
	defer full.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			if !s.stale.Load() {
				continue
			}
		case <-full.C:
		}
		if err := s.Refresh(ctx); err != nil {
			slog.Warn("documents.content_index", "err", err)
		}
	}
}

// WithSearch supplies the content index behind GET /documents/search; every
// document write marks it stale. Without it the search answers 503.
func (h *Handler) WithSearch(s *SearchService) *Handler {
	h.search = s
	return h
}

func (h *Handler) searchStale() {
	if h.search != nil {
		h.search.MarkStale()
	}
}

// SearchHit is one document whose content matches a search. Marks are the
// [start, end) ranges of the matched words in Snippet, in UTF-16 code units.
type SearchHit struct {
	ID      string   `json:"id"`
	Snippet string   `json:"snippet"`
	Marks   [][2]int `json:"marks"`
}

// Search handles GET /documents/search?q= — the documents whose content holds
// every word of q, best first, each with the passage that shows it. A hit is
// a document the caller reads: the read rule runs on its access as stored
// now, not as it was when the index was built, so a document closed a moment
// ago is already gone, and a snippet only ever comes from a document the
// caller may open.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	q := normText(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(q); n < MinSearchLen || n > MaxSearchLen {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_query", "the query is 3 to 200 characters", nil)
		return
	}
	var idx *ContentIndex
	if h.search != nil {
		idx = h.search.Index()
	}
	if idx == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "search_unavailable", "the search index is not built yet", nil)
		return
	}
	matches := idx.match(q)
	out := make([]SearchHit, 0, min(len(matches), maxSearchHits))
	if len(matches) == 0 {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	ids := make([]string, len(matches))
	for i, m := range matches {
		ids[i] = m.doc.id
	}
	gates, err := h.repo.Gates(r.Context(), ids)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "access lookup failed", nil)
		return
	}
	v, err := h.viewOf(r.Context(), gates)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return
	}
	for _, m := range matches {
		// Not found: deleted since the index was built.
		g, ok := gates[m.doc.id]
		if !ok || !v.canRead(claims, g) {
			continue
		}
		snippet, marks := m.doc.snippet(q)
		if marks == nil {
			marks = [][2]int{}
		}
		out = append(out, SearchHit{ID: m.doc.id, Snippet: snippet, Marks: marks})
		if len(out) == maxSearchHits {
			break
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}

// viewOf loads what the read rule needs for several documents at once: the
// projects, in one list, when any of them is a project document. Same answer
// as view, document by document.
func (h *Handler) viewOf(ctx context.Context, gates map[string]gate) (readView, error) {
	v := readView{sections: h.sections}
	if h.projects == nil {
		return v, nil
	}
	need := false
	for _, g := range gates {
		if normAccess(g.Access) == AccessProject && len(g.ProjectIDs) > 0 {
			need = true
			break
		}
	}
	if !need {
		return v, nil
	}
	ps, err := h.projects.List(ctx)
	if err != nil {
		return v, err
	}
	v.projects = make(map[string]auth.ProjectZone, len(ps))
	for _, p := range ps {
		v.projects[p.ID] = p.Zone()
	}
	return v, nil
}
