package wikigraph

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

var t0 = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

// inputFromFile runs a graph.json through the import planner against an
// empty portal and turns the resolution into Build's Input — the state
// the portal would hold right after the first commit.
func inputFromFile(t *testing.T, path string, m *responsibility.Matcher, users []UserRef) Input {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("no graph at %s: %v", path, err)
	}
	f, err := graph.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	_, res := graph.BuildPlan(f, graph.Snapshot{}, m, graph.Corrections{}, t0, "test@x")
	in := Input{BuiltAt: t0, BaseURL: "https://ops.test", Users: users}
	for _, nr := range res.Nodes {
		in.Nodes = append(in.Nodes, nr.Node)
	}
	for _, rr := range res.Rows {
		in.Rows = append(in.Rows, rr.Row)
	}
	for _, dr := range res.Docs {
		d := dr.New
		in.Docs = append(in.Docs, documents.Meta{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Status: d.Status, Source: d.Source, Graph: d.Graph, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt})
	}
	for _, cr := range res.Concepts {
		in.Concepts = append(in.Concepts, cr.Concept)
	}
	for _, dr := range res.Dirs {
		in.Directions = append(in.Directions, dr.Dir)
	}
	for _, dr := range res.Defects {
		in.Defects = append(in.Defects, dr.Defect)
	}
	for _, er := range res.Edges {
		in.Edges = append(in.Edges, er.Edge)
	}
	in.IDs = res.IDs
	in.Meta = &graph.Meta{Passport: res.Passport, Legend: res.Legend, NextIDs: res.NextIDs, ImportedAt: t0, ImportedBy: "test@x", Imports: 1, Consistency: res.Mismatch}
	return in
}

func miniMatcher() *responsibility.Matcher {
	return responsibility.NewMatcher(
		[]responsibility.UnitOption{
			{ID: "U-mkt", Name: "Маркетолог", Path: "Маркетинг / Маркетолог", Active: true},
			{ID: "U-cmo", Name: "CMO", Path: "Маркетинг / CMO", Active: true},
		},
		[]responsibility.UserOption{{Email: "artemenko@x", Name: "Артеменко Ксенія Андріївна", Active: true}},
	)
}

func miniInput(t *testing.T) Input {
	t.Helper()
	in := inputFromFile(t, filepath.Join("..", "graph", "testdata", "mini_graph.json"), miniMatcher(),
		[]UserRef{{Email: "artemenko@x", Name: "Артеменко Ксенія Андріївна", Active: true}})
	in.PositionNames = func(id string) string {
		return map[string]string{"U-mkt": "Маркетолог", "U-cmo": "CMO"}[id]
	}
	in.Holders = map[string][]responsibility.Holder{"U-cmo": {{Name: "Артеменко Ксенія Андріївна", Email: "artemenko@x"}}}
	return in
}

// staticService is a Service whose snapshot is handed in directly.
func staticService(idx *Index, identity OrgIdentity) *Service {
	s := &Service{identity: identity}
	s.idx.Store(idx)
	return s
}

type fakeIdentity map[string][]CallerPost

func (f fakeIdentity) PostsForEmail(email string) []CallerPost { return f[email] }

func miniMethods(t *testing.T) (*Methods, *Index) {
	t.Helper()
	idx := Build(miniInput(t))
	ident := fakeIdentity{"artemenko@x": {{PositionID: "U-cmo", PositionName: "CMO", DepartmentName: "Маркетинг"}}}
	return NewMethods(staticService(idx, ident)), idx
}

func callerCtx(email, name string) context.Context {
	return httpx.WithClaims(context.Background(), &httpx.Claims{Email: email, Name: name})
}

// keyOf finds the portal key behind a pipeline id.
func keyOf(t *testing.T, idx *Index, graphID string) string {
	t.Helper()
	k, ok := idx.ByGraphID[graphID]
	if !ok {
		t.Fatalf("no key for %s", graphID)
	}
	return k
}
