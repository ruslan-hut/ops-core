package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/legacygraph"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

type lgCatalog []responsibility.Node

func (c lgCatalog) List(context.Context) ([]responsibility.Node, error) { return c, nil }

type lgMatrix []responsibility.Row

func (m lgMatrix) List(context.Context, responsibility.MatrixFilter) ([]responsibility.Row, error) {
	return m, nil
}

type lgDocs struct {
	metas []documents.Meta
	full  map[string]documents.Document
}

func (d lgDocs) ListMeta(context.Context) ([]documents.Meta, error)      { return d.metas, nil }
func (d lgDocs) ListLinks(context.Context) ([]documents.DocLinks, error) { return nil, nil }
func (d lgDocs) Get(_ context.Context, id string) (documents.Document, error) {
	doc, ok := d.full[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	return doc, nil
}

// legacyFixture builds the first schema's engine from the same mini graph
// the graph tools test with: its catalog, matrix rows and documents.
func legacyFixture(t *testing.T) (*legacygraph.Tools, map[string]string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "graph", "testdata", "mini_graph.json"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := graph.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	_, res := graph.BuildPlan(f, graph.Snapshot{}, nil, graph.Corrections{}, t0, "test@x")
	var cat lgCatalog
	for _, nr := range res.Nodes {
		cat = append(cat, nr.Node)
	}
	var rows lgMatrix
	for _, rr := range res.Rows {
		rows = append(rows, rr.Row)
	}
	docs := lgDocs{full: map[string]documents.Document{}}
	ids := map[string]string{}
	for _, dr := range res.Docs {
		d := *dr.New
		if d.Graph != nil && d.Graph.Sensitivity == "low" {
			d.Status = documents.StatusImported
			d.Sections = []documents.Section{{Type: documents.SecH1, Text: "Регламент"}, {Type: documents.SecP, Text: "Порядок дій описано тут."}}
		}
		docs.metas = append(docs.metas, documents.Meta{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Status: d.Status, Source: d.Source, Graph: d.Graph})
		docs.full[d.ID] = d
		ids[dr.GraphID] = d.ID
	}
	for _, nr := range res.Nodes {
		for _, gid := range nr.GraphIDs {
			ids[gid] = nr.Node.ID
		}
	}
	svc := legacygraph.NewService(cat, rows, docs, nil, nil, "https://ops.test")
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	return legacygraph.NewTools(svc).WithContentGate(true), ids
}

func call(t *testing.T, ts ToolSet, name string, args map[string]any) (Envelope, string) {
	t.Helper()
	raw, _ := json.Marshal(args)
	e := ts.Call(callerCtx("reader@x", "Reader"), name, raw)
	b, _ := json.Marshal(e)
	return e, string(b)
}

// The first schema's tools answer through MCP exactly as the original
// engine does: same envelope, buildDate and no builtAt.
func TestLegacyToolsAnswerAsTheOriginalEngine(t *testing.T) {
	lg, ids := legacyFixture(t)
	tl := fixtureTools().WithLegacy(lg)
	ctx := callerCtx("reader@x", "Reader")
	p001 := ids["P001"]
	if p001 == "" {
		t.Fatal("fixture lacks P001")
	}
	for _, c := range []struct {
		name string
		args map[string]any
		want legacygraph.Envelope
	}{
		{"get_process", map[string]any{"id": p001}, lg.GetProcess(ctx, p001)},
		{"get_coverage", map[string]any{"id": p001}, lg.GetCoverage(ctx, p001)},
		{"get_gaps", map[string]any{"id": p001}, lg.GetGaps(ctx, p001)},
		{"graph_overview", map[string]any{}, lg.GraphOverview(ctx)},
		{"check_connectivity", map[string]any{}, lg.CheckConnectivity(ctx)},
		{"find", map[string]any{"query": "Процес"}, lg.Find(ctx, "Процес", "")},
		{"list_keys", map[string]any{"type": "worker"}, lg.ListKeys(ctx, "worker", "", 0)},
	} {
		got, js := call(t, tl, c.name, c.args)
		want, _ := json.Marshal(fromLegacy(c.want))
		gotJS, _ := json.Marshal(got)
		if string(gotJS) != string(want) {
			t.Errorf("%s differs from the original engine:\n got %s\nwant %s", c.name, gotJS, want)
		}
		if !strings.Contains(js, `"buildDate"`) || strings.Contains(js, `"builtAt"`) {
			t.Errorf("%s: source must carry buildDate only: %s", c.name, js)
		}
	}
	// The knowledge-graph versions answer under their own names.
	if e, js := call(t, tl, "graph_process", map[string]any{"id": "P001"}); e.Error != "" || !strings.Contains(js, `"builtAt"`) || strings.Contains(js, `"buildDate"`) {
		t.Errorf("graph_process: %s", js)
	}
}

// get_document_content is always on and keeps the sensitivity gate.
func TestLegacyContentIsGated(t *testing.T) {
	lg, ids := legacyFixture(t)
	tl := fixtureTools().WithLegacy(lg)
	if e, _ := call(t, tl, "get_document_content", map[string]any{"id": ids["R001"]}); e.Error != ErrClosed {
		t.Errorf("high sensitivity must be E-CLOSED: %+v", e)
	}
	if e, _ := call(t, tl, "get_document_content", map[string]any{"id": ids["R002"]}); e.Error != "" || !strings.Contains(e.Content, "Порядок дій") {
		t.Errorf("low sensitivity reads: %+v", e)
	}
}

// The guide sees the knowledge graph only: no first-schema duplicates, but
// the shared content reader stays. Neither whoami is in its view: the guide
// does not work out who is asking (T-41).
func TestGraphOnlyHidesTheFirstSchema(t *testing.T) {
	lg, _ := legacyFixture(t)
	tl := fixtureTools().WithLegacy(lg)
	all, only := map[string]bool{}, map[string]bool{}
	for _, d := range tl.Definitions() {
		all[d.Name] = true
	}
	for _, d := range tl.GraphOnly().Definitions() {
		only[d.Name] = true
	}
	for _, n := range []string{"whoami", "graph_whoami", "find", "get_process", "graph_overview", "search_tasks", "list_keys"} {
		if !all[n] || only[n] {
			t.Errorf("%s: served=%v, in guide view=%v", n, all[n], only[n])
		}
	}
	for _, n := range []string{"graph_find", "graph_process", "graph_stats", "graph_concept", "get_document_content"} {
		if !only[n] {
			t.Errorf("%s missing from the guide view", n)
		}
	}
	if e, _ := call(t, tl.GraphOnly(), "get_process", map[string]any{"id": "x"}); e.Error != ErrBadInput {
		t.Errorf("guide view must not answer first-schema tools: %+v", e)
	}
}
