package legacygraph

import (
	"context"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func fixtureTools(t *testing.T) *Tools {
	t.Helper()
	return NewTools(fixtureService())
}

// callerCtx is what JWTAuthScoped produces for a real MCP request: a
// context carrying the caller's claims.
func callerCtx(email, name string) context.Context {
	return httpx.WithClaims(context.Background(), &httpx.Claims{Email: email, Name: name})
}

// Every method must return the uniform envelope: defects array present,
// source stamped, list non-nil.
func TestEnvelopeInvariants(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()
	envelopes := map[string]Envelope{
		"find":                 tl.Find(ctx, "Виставка", ""),
		"graph_overview":       tl.GraphOverview(ctx),
		"get_process":          tl.GetProcess(ctx, "PC-P1"),
		"get_position":         tl.GetPosition(ctx, "PS:u-mkt"),
		"get_document":         tl.GetDocument(ctx, "DC1"),
		"get_coverage":         tl.GetCoverage(ctx, "PC-P1"),
		"get_gaps":             tl.GetGaps(ctx, "PC-P1"),
		"get_direction":        tl.GetDirection(ctx, "Онбординг хаб"),
		"check_connectivity":   tl.CheckConnectivity(ctx),
		"get_defects":          tl.GetDefects(ctx, "PC-P1"),
		"get_dependencies":     tl.GetDependencies(ctx, "DC1"),
		"search_tasks":         tl.SearchTasks(ctx, "підготовка стенду"),
		"list_keys":            tl.ListKeys(ctx, TypeProcess, "", 0),
		"get_document_content": tl.GetDocumentContent(ctx, "DC1", nil, 0),
		"whoami":               tl.WhoAmI(callerCtx("ksenia@example.com", "Ксенія Артеменко")),
	}
	for name, e := range envelopes {
		if e.Defects == nil {
			t.Errorf("%s: defects field missing", name)
		}
		if e.List == nil {
			t.Errorf("%s: list is nil", name)
		}
		if e.Source.IndexVersion == "" || e.Source.Checksum == "" {
			t.Errorf("%s: source stamp missing", name)
		}
		if e.Completeness.Shown > MaxListRows {
			t.Errorf("%s: list over the 50-row cap", name)
		}
		if e.Completeness.Shown != len(e.List) {
			t.Errorf("%s: completeness.shown %d != len(list) %d", name, e.Completeness.Shown, len(e.List))
		}
	}
}

func TestUnavailableWithoutIndex(t *testing.T) {
	tl := NewTools(NewService(nil, nil, nil, nil, nil, "")) // never refreshed
	e := tl.Find(context.Background(), "будь-що", "")
	if e.Error != ErrUnavailable {
		t.Fatalf("error = %q, want E-UNAVAILABLE", e.Error)
	}
}

func TestFindBranches(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()

	if e := tl.Find(ctx, "неіснуюче формулювання зовсім", ""); e.Error != ErrNotFound {
		t.Errorf("0 candidates: error = %q, want E-NOT-FOUND", e.Error)
	}

	e := tl.Find(ctx, "Виставка", "")
	if e.Error != "" || len(e.List) != 1 {
		t.Errorf("1 candidate: %+v", e)
	}

	// A single letter substring-matches far more than five entries.
	e = tl.Find(ctx, "а", "")
	if e.Error != ErrAmbiguous {
		t.Errorf(">5 candidates: error = %q, want E-AMBIGUOUS", e.Error)
	}
	if e.Numbers["candidates"] <= 5 || len(e.List) != 5 {
		t.Errorf(">5 candidates: numbers=%v list=%d", e.Numbers, len(e.List))
	}
	if e.Hint == "" {
		t.Error(">5 candidates: hint with grouped counts missing")
	}
}

func TestEmptyResultIsNotAnError(t *testing.T) {
	tl := fixtureTools(t)
	// PC-P2 has one task with a document (RR3) and one without (RR5) — use
	// PC-S1's parent process after removing gaps? Instead: gaps of a node
	// where every row carries a document. RR3 is PC-P2's only doc-bearing
	// row; RR5 has none, so PC-P2 has gaps. Use the subprocess PC-S2: zero
	// rows → zero gaps, and that is a valid "no gaps" answer.
	e := tl.GetGaps(context.Background(), "PC-S2")
	if e.Error != "" {
		t.Fatalf("empty gaps returned error %q — empty result must not be an error", e.Error)
	}
	if len(e.List) != 0 || e.Completeness.Total != 0 {
		t.Errorf("expected empty list, got %+v", e.List)
	}
}

func TestGetGapsListsUndocumentedTasks(t *testing.T) {
	tl := fixtureTools(t)
	e := tl.GetGaps(context.Background(), "PC-P1")
	if e.Numbers["tasksNoDoc"] != 2 {
		t.Errorf("tasksNoDoc = %d, want 2", e.Numbers["tasksNoDoc"])
	}
	// Source-row proxy present and rows ordered by it.
	if e.List[0]["sourceRow"].(int) > e.List[1]["sourceRow"].(int) {
		t.Error("gaps not ordered by source row")
	}
}

// A macro has no direct matrix rows; get_gaps must expand it to its child
// processes instead of returning a structurally empty "no gaps".
func TestGetGapsMacroExpands(t *testing.T) {
	tl := fixtureTools(t)
	e := tl.GetGaps(context.Background(), "PC-M1")
	if e.Error != "" {
		t.Fatalf("macro gaps: unexpected error %q", e.Error)
	}
	if e.Numbers["tasks"] != 5 || e.Numbers["tasksNoDoc"] != 3 {
		t.Errorf("macro gaps = %d/%d, want 5 tasks / 3 without doc", e.Numbers["tasks"], e.Numbers["tasksNoDoc"])
	}
}

func TestGetPositionGroups(t *testing.T) {
	tl := fixtureTools(t)
	e := tl.GetPosition(context.Background(), "PS:u-mkt")
	if e.Error != "" {
		t.Fatalf("unexpected error %q", e.Error)
	}
	groups := 0
	for _, row := range e.List {
		if row["kind"] == "group" {
			groups++
		}
	}
	if groups != e.Numbers["groups"] || groups == 0 {
		t.Errorf("groups rows = %d, numbers = %d", groups, e.Numbers["groups"])
	}
	if e.Numbers["zeroCoverage"] != 1 {
		t.Errorf("zeroCoverage = %d, want 1", e.Numbers["zeroCoverage"])
	}
}

func TestGetDocumentImpact(t *testing.T) {
	tl := fixtureTools(t)
	e := tl.GetDocument(context.Background(), "DC1")
	if e.Meta["presence"] != PresenceBoth {
		t.Errorf("presence = %q", e.Meta["presence"])
	}
	if e.Numbers["tasks"] != 1 || e.Numbers["positions"] != 1 {
		t.Errorf("numbers = %v", e.Numbers)
	}
	// Imported doc → OpsCore viewer link, Notion origin preserved as source.
	if e.Meta["inOpsCore"] != "yes" || e.Meta["url"] != "https://ops.example.com/wiki/doc/DC1" {
		t.Errorf("DC1 link = %q (inOpsCore=%q)", e.Meta["url"], e.Meta["inOpsCore"])
	}
	if e.Meta["sourceUrl"] != notionURL {
		t.Errorf("DC1 sourceUrl = %q, want %q", e.Meta["sourceUrl"], notionURL)
	}
	// The unregistered matrix link answers under its LK: key too, and links
	// out to its external source (not an OpsCore viewer).
	e = tl.GetDocument(context.Background(), "LK:gdoc:UNREG123")
	if e.Error != "" || e.Meta["presence"] != PresenceMatrix {
		t.Errorf("LK document: %+v", e)
	}
	if e.Meta["inOpsCore"] != "no" || e.Meta["url"] != gdocURL {
		t.Errorf("LK link = %q (inOpsCore=%q), want the source URL", e.Meta["url"], e.Meta["inOpsCore"])
	}
}

func TestGetDirection(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()

	e := tl.GetDirection(ctx, "Онбординг хаб")
	if e.Error != "" {
		t.Fatalf("unexpected error %q (%s)", e.Error, e.Hint)
	}
	if e.Numbers["materials"] != 2 || e.Numbers["linkedToTasks"] != 1 || e.Numbers["unlinked"] != 1 {
		t.Errorf("numbers = %v", e.Numbers)
	}

	// A document with no connected pages degrades explicitly.
	e = tl.GetDirection(ctx, "DC3")
	if e.Error != ErrSourceNotFilled {
		t.Errorf("no-links hub: error = %q, want source_not_filled", e.Error)
	}
}

func TestGetDependencies(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()

	e := tl.GetDependencies(ctx, "DC1")
	if e.Error != "" || e.Numbers["inbound"] != 1 {
		t.Errorf("DC1 dependencies: %+v", e)
	}
	if e.List[0]["direction"] != "relied_on_by" {
		t.Errorf("edge direction = %v", e.List[0])
	}

	// No edges at all → source_not_filled, NOT E-NOT-FOUND: "not described"
	// and "no such document" are different answers.
	e = tl.GetDependencies(ctx, "DC3")
	if e.Error != ErrSourceNotFilled {
		t.Errorf("DC3: error = %q, want source_not_filled", e.Error)
	}
	e = tl.GetDependencies(ctx, "DC-missing")
	if e.Error != ErrNotFound {
		t.Errorf("missing doc: error = %q, want E-NOT-FOUND", e.Error)
	}
}

func TestSearchTasks(t *testing.T) {
	tl := fixtureTools(t)
	e := tl.SearchTasks(context.Background(), "підготовка стенду")
	if e.Error != "" || len(e.List) != 1 {
		t.Fatalf("search: %+v", e)
	}
	row := e.List[0]
	if row["position"] != "Маркетолог" || row["process"] != "Виставка" {
		t.Errorf("row = %v", row)
	}
	if _, hasWorker := row["worker"]; hasWorker {
		t.Error("worker invented for an empty sheet cell")
	}
}

func TestGetDefectsUnknownVsClean(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()
	if e := tl.GetDefects(ctx, "no-such-key"); e.Error != ErrNotFound {
		t.Errorf("unknown key: error = %q, want E-NOT-FOUND", e.Error)
	}
	// RR1 is a known node with a duplicate defect on it.
	e := tl.GetDefects(ctx, "RR1")
	if e.Error != "" || e.Numbers["defects"] == 0 {
		t.Errorf("RR1 defects: %+v", e)
	}
}

func TestGetDocumentContent(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()

	e := tl.GetDocumentContent(ctx, "DC1", nil, 0)
	if e.Error != "" {
		t.Fatalf("unexpected error %q", e.Error)
	}
	if e.Numbers["sections"] != 3 || len(e.List) != 3 {
		t.Errorf("section list: %v / %d rows", e.Numbers, len(e.List))
	}
	if !strings.Contains(e.Content, "# Dark Event — Регламент") ||
		!strings.Contains(e.Content, "1. Крок один") {
		t.Errorf("content = %q", e.Content)
	}

	// Single section with offset paging.
	one := 1
	e = tl.GetDocumentContent(ctx, "DC1", &one, 0)
	if e.Content != "Порядок підготовки виїзного івенту." {
		t.Errorf("section content = %q", e.Content)
	}

	// A negative section index is as nonexistent as an over-range one —
	// it must NOT silently fall back to the whole document.
	neg := -3
	if e := tl.GetDocumentContent(ctx, "DC1", &neg, 0); e.Error != ErrNotFound {
		t.Errorf("negative section: error = %q, want E-NOT-FOUND", e.Error)
	}

	// A negative offset serves from 0 and must echo the offset actually
	// used, or the agent's next-page arithmetic goes negative.
	e = tl.GetDocumentContent(ctx, "DC1", nil, -100)
	if e.Error != "" || e.Numbers["contentOffset"] != 0 {
		t.Errorf("negative offset: error=%q contentOffset=%d, want 0", e.Error, e.Numbers["contentOffset"])
	}

	// Link-only document → source URL, source_not_filled.
	e = tl.GetDocumentContent(ctx, "DC3", nil, 0)
	if e.Error != ErrSourceNotFilled || !strings.Contains(e.Hint, gdocURL) {
		t.Errorf("link-only: %q / %q", e.Error, e.Hint)
	}

	// Unregistered matrix link → source_not_filled with the source URL.
	e = tl.GetDocumentContent(ctx, "LK:gdoc:UNREG123", nil, 0)
	if e.Error != ErrSourceNotFilled {
		t.Errorf("LK content: error = %q", e.Error)
	}

	if e := tl.GetDocumentContent(ctx, "DC-missing", nil, 0); e.Error != ErrNotFound {
		t.Errorf("missing: error = %q, want E-NOT-FOUND", e.Error)
	}
}

func TestListKeysTool(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()
	e := tl.ListKeys(ctx, TypeTask, "", 0)
	if e.Numbers["total"] != 5 {
		t.Errorf("total = %d, want 5", e.Numbers["total"])
	}
	if e := tl.ListKeys(ctx, "nonsense", "", 0); e.Error != ErrNotFound {
		t.Errorf("bad kind: error = %q", e.Error)
	}
}

func TestConnectivity(t *testing.T) {
	tl := fixtureTools(t)
	e := tl.CheckConnectivity(context.Background())
	if e.Numbers["stitched"] != 1 || e.Numbers["matrixOnly"] != 1 || e.Numbers["catalogOnly"] != 2 {
		t.Errorf("numbers = %v", e.Numbers)
	}
	if len(e.List) != 1 || e.List[0]["key"] != "LK:gdoc:UNREG123" {
		t.Errorf("matrix-only list = %v", e.List)
	}
}

func TestWhoAmI(t *testing.T) {
	tl := fixtureTools(t)

	t.Run("worker and linked position", func(t *testing.T) {
		e := tl.WhoAmI(callerCtx("Ksenia@Example.com", "Ксенія Артеменко")) // mixed case must normalize
		if e.Error != "" {
			t.Fatalf("error = %q", e.Error)
		}
		if e.Meta["email"] != "ksenia@example.com" || e.Meta["name"] != "Ксенія Артеменко" {
			t.Errorf("meta = %v", e.Meta)
		}
		if len(e.List) != 2 {
			t.Fatalf("list = %v, want worker + position", e.List)
		}
		if e.List[0]["key"] != "WK:ksenia@example.com" || e.List[0]["type"] != TypeWorker {
			t.Errorf("worker row = %v", e.List[0])
		}
		if e.List[1]["key"] != "PS:u-mkt" || e.List[1]["type"] != TypePosition {
			t.Errorf("position row = %v", e.List[1])
		}
		if e.Numbers["personalTasks"] != 1 || e.Numbers["positionTasks"] != 4 || e.Numbers["positions"] != 1 {
			t.Errorf("numbers = %v", e.Numbers)
		}
		if e.Hint != "" {
			t.Errorf("hint = %q, want none for a resolved caller", e.Hint)
		}
	})

	t.Run("post outside the matrix", func(t *testing.T) {
		e := tl.WhoAmI(callerCtx("bohdan@example.com", "Богдан"))
		if e.Error != "" || len(e.List) != 1 {
			t.Fatalf("envelope = %+v", e)
		}
		info, _ := e.List[0]["info"].(string)
		if !strings.Contains(info, "not in matrix") || !strings.Contains(info, "secondary post") {
			t.Errorf("info = %q", info)
		}
		if e.Numbers["personalTasks"] != 0 || e.Numbers["positionTasks"] != 0 {
			t.Errorf("numbers = %v", e.Numbers)
		}
	})

	t.Run("unlinked caller gets a hint, not an error", func(t *testing.T) {
		e := tl.WhoAmI(callerCtx("nobody@example.com", "Ніхто"))
		if e.Error != "" {
			t.Fatalf("error = %q, want none — an unlinked caller is a fact", e.Error)
		}
		if len(e.List) != 0 || e.Hint == "" {
			t.Errorf("list = %v, hint = %q", e.List, e.Hint)
		}
	})

	t.Run("no claims", func(t *testing.T) {
		if e := tl.WhoAmI(context.Background()); e.Error != ErrNotFound {
			t.Errorf("error = %q, want E-NOT-FOUND", e.Error)
		}
	})
}

func TestSearchTasksByNodeKey(t *testing.T) {
	tl := fixtureTools(t)
	ctx := context.Background()

	e := tl.SearchTasks(ctx, "PS:u-mkt")
	if e.Error != "" || e.Name != "Маркетолог" || e.Numbers["matches"] != 4 {
		t.Fatalf("position key: %+v", e)
	}
	// Rows keep their named worker — a row executed by a specific person
	// stays visible and marked when listing by position.
	if e.List[0]["key"] != "RR1" || e.List[0]["worker"] != "Ксенія Артеменко" {
		t.Errorf("first row = %v", e.List[0])
	}

	e = tl.SearchTasks(ctx, "WK:ksenia@example.com")
	if e.Numbers["matches"] != 1 || e.List[0]["key"] != "RR1" {
		t.Errorf("worker key: %+v", e)
	}

	// The raw-position key space (PSR:) works via the key find returns.
	f := tl.Find(ctx, "Івент-менеджер", TypePosition)
	if f.Error != "" || len(f.List) != 1 {
		t.Fatalf("find candidate: %+v", f)
	}
	e = tl.SearchTasks(ctx, f.List[0]["key"].(string))
	if e.Numbers["matches"] != 1 || e.List[0]["key"] != "RR2" {
		t.Errorf("raw position key: %+v", e)
	}

	if e = tl.SearchTasks(ctx, "PS:nope"); e.Error != ErrNotFound {
		t.Errorf("unknown key: error = %q, want E-NOT-FOUND", e.Error)
	}
}

// gateReader stands in for the documents' content gate: it answers by id as
// the caller's read rule would.
type gateReader struct {
	docs       map[string]documents.Document
	restricted map[string]bool
}

func (g gateReader) ReadContent(_ context.Context, id string) (documents.Document, error) {
	d, ok := g.docs[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	if g.restricted[id] {
		return d.Card(), documents.ErrContentRestricted
	}
	return d, nil
}

// With the content gate a closed document's content goes to whoever reads
// it, and the rest get E-CLOSED with the card's name — never the content.
func TestGetDocumentContentGate(t *testing.T) {
	ctx := context.Background()
	base := fixtureTools(t)
	full, err := base.svc.docs.Get(ctx, "DC1")
	if err != nil {
		t.Fatal(err)
	}
	full.Access = documents.AccessChiefs

	reader := NewTools(base.svc).WithContentReader(gateReader{docs: map[string]documents.Document{"DC1": full}})
	if e := reader.GetDocumentContent(ctx, "DC1", nil, 0); e.Error != "" || !strings.Contains(e.Content, "Регламент") {
		t.Errorf("reader: error=%q content=%q", e.Error, e.Content)
	}

	other := NewTools(base.svc).WithContentReader(gateReader{
		docs: map[string]documents.Document{"DC1": full}, restricted: map[string]bool{"DC1": true},
	})
	e := other.GetDocumentContent(ctx, "DC1", nil, 0)
	if e.Error != ErrClosed || e.Content != "" || !strings.Contains(e.Hint, "chiefs only") || e.Name != full.Title {
		t.Errorf("non-reader: error=%q hint=%q name=%q content=%q", e.Error, e.Hint, e.Name, e.Content)
	}

	if e := other.GetDocumentContent(ctx, "DC-missing", nil, 0); e.Error != ErrNotFound {
		t.Errorf("missing: error = %q, want E-NOT-FOUND", e.Error)
	}
}
