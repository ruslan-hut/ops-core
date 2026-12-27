package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// fixtureService builds a static wikigraph service from the mini graph
// fixture — the same file the graph and wikigraph packages test with.
func fixtureService() *wikigraph.Service {
	data, err := os.ReadFile(filepath.Join("..", "graph", "testdata", "mini_graph.json"))
	if err != nil {
		panic(err)
	}
	f, err := graph.Decode(data)
	if err != nil {
		panic(err)
	}
	t0 := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	_, res := graph.BuildPlan(f, graph.Snapshot{}, nil, graph.Corrections{}, t0, "test@x")
	in := wikigraph.Input{BuiltAt: t0, BaseURL: "https://ops.test"}
	for _, nr := range res.Nodes {
		in.Nodes = append(in.Nodes, nr.Node)
	}
	for _, rr := range res.Rows {
		in.Rows = append(in.Rows, rr.Row)
	}
	full := map[string]documents.Document{}
	for _, dr := range res.Docs {
		d := dr.New
		in.Docs = append(in.Docs, documents.Meta{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Status: d.Status, Source: d.Source, Graph: d.Graph})
		full[d.ID] = *d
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
	in.Meta = &graph.Meta{Passport: res.Passport, NextIDs: res.NextIDs, ImportedAt: t0, Imports: 1}
	// R002 is the one low-sensitivity document; give it a body so the
	// content tool has something to page.
	for id, d := range full {
		if d.Graph != nil && d.Graph.Sensitivity == "low" {
			d.Status = documents.StatusImported
			d.Sections = []documents.Section{{Type: documents.SecH1, Text: "Регламент"}, {Type: documents.SecP, Text: "Порядок дій описано тут."}}
			full[id] = d
			for i := range in.Docs {
				if in.Docs[i].ID == id {
					in.Docs[i].Status = documents.StatusImported
				}
			}
		}
	}
	return wikigraph.NewStaticService(wikigraph.Build(in), fakeDocs{full: full})
}

type fakeDocs struct{ full map[string]documents.Document }

func (f fakeDocs) ListMeta(context.Context) ([]documents.Meta, error)      { return nil, nil }
func (f fakeDocs) ListCards(context.Context) ([]documents.Meta, error)     { return nil, nil }
func (f fakeDocs) ListLinks(context.Context) ([]documents.DocLinks, error) { return nil, nil }
func (f fakeDocs) Get(_ context.Context, id string) (documents.Document, error) {
	d, ok := f.full[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	return d, nil
}

func fixtureTools() *Tools { return NewTools(fixtureService(), "https://ops.test") }

// callerCtx is what JWTAuthScoped produces for a real MCP request: a
// context carrying the caller's claims.
func callerCtx(email, name string) context.Context {
	return httpx.WithClaims(context.Background(), &httpx.Claims{Email: email, Name: name})
}
