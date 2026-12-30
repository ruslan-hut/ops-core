package wikigraph

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// RefreshInterval is the safety-net rebuild cadence. Mutations mark the
// snapshot stale and trigger a debounced rebuild well before this fires;
// the ticker only covers drift (e.g. a missed event during a deploy).
const RefreshInterval = 5 * time.Minute

// staleDebounce batches bursts of mutations (an import writes thousands of
// rows) into one rebuild.
const staleDebounce = 2 * time.Second

// Data sources, kept as narrow interfaces so Build and the methods test
// without a database.
type CatalogSource interface {
	List(ctx context.Context) ([]responsibility.Node, error)
}

type MatrixSource interface {
	List(ctx context.Context, f responsibility.MatrixFilter) ([]responsibility.Row, error)
}

type DocSource interface {
	// ListCards is every document's card, closed ones without their content
	// (documents.Repo.ListCards).
	ListCards(ctx context.Context) ([]documents.Meta, error)
	ListLinks(ctx context.Context) ([]documents.DocLinks, error)
	Get(ctx context.Context, id string) (documents.Document, error)
}

// GraphSource is the graph edge layer; *graph.Repo satisfies it.
type GraphSource interface {
	ListConcepts(ctx context.Context) ([]graph.Concept, error)
	ListDirections(ctx context.Context) ([]graph.Direction, error)
	ListDefects(ctx context.Context) ([]graph.Defect, error)
	ListEdges(ctx context.Context) ([]graph.Edge, error)
	ListIDs(ctx context.Context) ([]graph.IDMap, error)
	GetMeta(ctx context.Context) (*graph.Meta, error)
}

// UserSource lists accounts for employee names and whoami.
type UserSource interface {
	ListUsers(ctx context.Context) ([]UserRef, error)
}

// Service owns the published snapshot: load → Build → atomic swap. A
// failed rebuild keeps the previous snapshot and records the error so the
// methods can report E-INDEX-STALE instead of serving silently old data.
type Service struct {
	catalog  CatalogSource
	matrix   MatrixSource
	docs     DocSource
	graph    GraphSource
	users    UserSource
	org      responsibility.OrgInfo // nil-safe
	identity OrgIdentity            // nil-safe
	versions VersionSource          // nil-safe
	baseURL  string

	idx atomic.Pointer[Index]
	// pub is the same snapshot without the documents whose card is hidden
	// (a restricted section's, a project's): what everyone but a system
	// admin is answered from (IndexFor).
	pub     atomic.Pointer[Index]
	rebuild sync.Mutex
	stale   atomic.Bool
	lastErr atomic.Pointer[buildErr]
}

type buildErr struct {
	at  time.Time
	err error
}

func NewService(catalog CatalogSource, matrix MatrixSource, docs DocSource, g GraphSource, users UserSource, org responsibility.OrgInfo, identity OrgIdentity, baseURL string) *Service {
	return &Service{catalog: catalog, matrix: matrix, docs: docs, graph: g, users: users, org: org, identity: identity, baseURL: baseURL}
}

// NewStaticService wraps a prebuilt snapshot — for fixtures and tests,
// and for the few callers that hold an index of their own. Never rebuilds.
func NewStaticService(idx *Index, docs DocSource) *Service {
	s := &Service{docs: docs}
	s.idx.Store(idx)
	s.pub.Store(idx)
	return s
}

// Index returns the current snapshot — one atomic load, nil until the
// first successful build. It holds every document's card: the graph
// editors' view.
func (s *Service) Index() *Index { return s.idx.Load() }

// IndexFor returns the snapshot the caller ctx carries is answered from: the
// full one for a system admin, otherwise the one without the documents whose
// card is hidden from those who do not read them (G107). Their content is
// never in either: it goes out through the documents' content gate.
func (s *Service) IndexFor(ctx context.Context) *Index {
	if c, ok := httpx.FromContext(ctx); ok && auth.IsSystemAdmin(c) {
		return s.idx.Load()
	}
	if p := s.pub.Load(); p != nil {
		return p
	}
	return s.idx.Load()
}

// Docs exposes the live document reader for get_document_content.
func (s *Service) Docs() DocSource { return s.docs }

// Stale reports whether methods should flag E-INDEX-STALE: the last
// rebuild failed and the published snapshot is older than three cycles.
func (s *Service) Stale() bool {
	last := s.lastErr.Load()
	idx := s.idx.Load()
	if last == nil || idx == nil {
		return false
	}
	return time.Since(idx.BuiltAt) > 3*RefreshInterval
}

// MarkStale flags the snapshot for rebuild. Cheap and hot-path safe — the
// broadcaster tee calls it on every responsibility / document / graph
// mutation event.
func (s *Service) MarkStale() { s.stale.Store(true) }

// Refresh loads the sources and publishes a fresh snapshot. On any load
// error the previous snapshot stays published.
func (s *Service) Refresh(ctx context.Context) error {
	s.rebuild.Lock()
	defer s.rebuild.Unlock()
	s.stale.Store(false)

	in, err := s.load(ctx)
	if errors.Is(err, ErrStatic) {
		return err
	}
	if err != nil {
		s.lastErr.Store(&buildErr{at: time.Now(), err: err})
		s.stale.Store(true)
		return err
	}
	idx := Build(in)
	pubIn := in
	pubIn.Docs = make([]documents.Meta, 0, len(in.Docs))
	for _, d := range in.Docs {
		if d.CardOpen() {
			pubIn.Docs = append(pubIn.Docs, d)
		}
	}
	pub := idx
	if len(pubIn.Docs) != len(in.Docs) {
		pub = Build(pubIn)
	}
	s.idx.Store(idx)
	s.pub.Store(pub)
	s.lastErr.Store(nil)
	slog.Info("wikigraph.index_built",
		"version", idx.Version,
		"tasks", idx.Global.Tasks, "documents", idx.Global.Documents,
		"links", idx.Global.Links, "concepts", idx.Global.Concepts, "defects", idx.Global.Defects,
		"built", idx.Passport.Built)
	return nil
}

// ErrStatic is returned by Refresh on a NewStaticService: there are no
// sources to reload from.
var ErrStatic = errors.New("wikigraph: static service has no sources")

func (s *Service) load(ctx context.Context) (Input, error) {
	in := Input{BaseURL: s.baseURL, BuiltAt: time.Now().UTC()}
	if s.catalog == nil || s.matrix == nil || s.docs == nil {
		return in, ErrStatic
	}
	var err error
	if in.Nodes, err = s.catalog.List(ctx); err != nil {
		return in, err
	}
	if in.Rows, err = s.matrix.List(ctx, responsibility.MatrixFilter{}); err != nil {
		return in, err
	}
	if in.Docs, err = s.docs.ListCards(ctx); err != nil {
		return in, err
	}
	if in.DocLinks, err = s.docs.ListLinks(ctx); err != nil {
		return in, err
	}
	if s.graph != nil {
		if in.Concepts, err = s.graph.ListConcepts(ctx); err != nil {
			return in, err
		}
		if in.Directions, err = s.graph.ListDirections(ctx); err != nil {
			return in, err
		}
		if in.Defects, err = s.graph.ListDefects(ctx); err != nil {
			return in, err
		}
		if in.Edges, err = s.graph.ListEdges(ctx); err != nil {
			return in, err
		}
		if in.IDs, err = s.graph.ListIDs(ctx); err != nil {
			return in, err
		}
		if in.Meta, err = s.graph.GetMeta(ctx); err != nil {
			return in, err
		}
	}
	if s.users != nil {
		if in.Users, err = s.users.ListUsers(ctx); err != nil {
			return in, err
		}
	}
	if s.org != nil {
		in.PositionNames = s.org.PositionName
		in.Holders = map[string][]responsibility.Holder{}
		seen := map[string]bool{}
		for _, r := range in.Rows {
			for _, u := range r.PositionUnitIDs() {
				if !seen[u] {
					seen[u] = true
					in.Holders[u] = s.org.PositionHolders(ctx, u)
				}
			}
		}
	}
	return in, nil
}

// Run keeps the snapshot fresh until ctx is done: a short poll turns the
// stale flag into a debounced rebuild, and the RefreshInterval ticker
// rebuilds unconditionally as a drift safety net.
func (s *Service) Run(ctx context.Context) {
	poll := time.NewTicker(staleDebounce)
	full := time.NewTicker(RefreshInterval)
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
			slog.Warn("wikigraph.refresh", "err", err)
		}
	}
}
