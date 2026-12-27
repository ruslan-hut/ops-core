package legacygraph

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// RefreshInterval is the safety-net rebuild cadence. Mutations mark the
// snapshot stale and trigger a debounced rebuild well before this fires;
// the ticker only covers drift (e.g. a missed event during a deploy).
const RefreshInterval = 5 * time.Minute

// staleDebounce batches bursts of mutations (imports write hundreds of
// rows) into one rebuild.
const staleDebounce = 2 * time.Second

// Data sources, kept as narrow interfaces so Build and the tool handlers
// test without a database. Satisfied by responsibility.CatalogRepo,
// responsibility.MatrixRepo and documents.Repo respectively.
type CatalogSource interface {
	List(ctx context.Context) ([]responsibility.Node, error)
}

type MatrixSource interface {
	List(ctx context.Context, f responsibility.MatrixFilter) ([]responsibility.Row, error)
}

type DocSource interface {
	ListMeta(ctx context.Context) ([]documents.Meta, error)
	ListLinks(ctx context.Context) ([]documents.DocLinks, error)
	Get(ctx context.Context, id string) (documents.Document, error)
}

// CallerPost is one org post of the authenticated caller, resolved from the
// 1C tree. PositionID lives in the same key space the matrix position cells
// link to, so "PS:" + PositionID addresses idx.Positions directly.
type CallerPost struct {
	PositionID     string
	PositionName   string
	DepartmentID   string
	DepartmentName string
	Secondary      bool
}

// OrgIdentity resolves an OpsCore account to its 1C posts — the seam whoami
// uses to map the JWT's email onto position nodes. Empty means no 1C link or
// no actual assignment: report that, never guess. Satisfied by the
// mcpIdentityAdapter in main.go; nil-safe like OrgNames.
type OrgIdentity interface {
	PostsForEmail(email string) []CallerPost
}

// Service owns the published snapshot: load → Build → atomic swap. A
// failed rebuild keeps the previous snapshot and records the error so the
// tools can report E-INDEX-STALE instead of serving silently old data.
type Service struct {
	catalog  CatalogSource
	matrix   MatrixSource
	docs     DocSource
	org      OrgNames
	identity OrgIdentity
	baseURL  string // OpsCore origin for in-app document links

	idx     atomic.Pointer[Index]
	rebuild sync.Mutex
	stale   atomic.Bool
	lastErr atomic.Pointer[buildErr]
}

type buildErr struct {
	at  time.Time
	err error
}

func NewService(catalog CatalogSource, matrix MatrixSource, docs DocSource, org OrgNames, identity OrgIdentity, baseURL string) *Service {
	return &Service{catalog: catalog, matrix: matrix, docs: docs, org: org, identity: identity, baseURL: baseURL}
}

// Index returns the current snapshot — one atomic load, nil until the
// first successful build.
func (s *Service) Index() *Index { return s.idx.Load() }

// Stale reports whether tools should flag E-INDEX-STALE: the last rebuild
// failed and the published snapshot is older than three refresh cycles.
func (s *Service) Stale() bool {
	last := s.lastErr.Load()
	idx := s.idx.Load()
	if last == nil || idx == nil {
		return false
	}
	return time.Since(idx.BuiltAt) > 3*RefreshInterval
}

// MarkStale flags the snapshot for rebuild. Cheap and hot-path safe — the
// tee broadcaster in main.go calls it on every responsibility/document
// mutation event.
func (s *Service) MarkStale() { s.stale.Store(true) }

// Refresh loads the three sources and publishes a fresh snapshot. On any
// load error the previous snapshot stays published.
func (s *Service) Refresh(ctx context.Context) error {
	s.rebuild.Lock()
	defer s.rebuild.Unlock()
	s.stale.Store(false)

	in := Input{Org: s.org, BaseURL: s.baseURL, BuiltAt: time.Now().UTC()}
	var err error
	if in.Nodes, err = s.catalog.List(ctx); err == nil {
		if in.Rows, err = s.matrix.List(ctx, responsibility.MatrixFilter{}); err == nil {
			if in.Docs, err = s.docs.ListMeta(ctx); err == nil {
				in.DocLinks, err = s.docs.ListLinks(ctx)
			}
		}
	}
	if err != nil {
		s.lastErr.Store(&buildErr{at: time.Now(), err: err})
		// Re-arm the flag: the pending rebuild wasn't delivered, so the
		// poll must retry in seconds, not wait for the safety ticker —
		// otherwise one transient DB error leaves stale data unflagged
		// for a full RefreshInterval.
		s.stale.Store(true)
		return err
	}

	idx := Build(in)
	s.idx.Store(idx)
	s.lastErr.Store(nil)
	slog.Info("mcp.index_built",
		"version", idx.Version,
		"tasks", idx.Global.Tasks,
		"documents", idx.Global.Documents,
		"defects", idx.Global.DefectsTotal,
	)
	return nil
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
			slog.Warn("mcp.refresh", "err", err)
		}
	}
}
