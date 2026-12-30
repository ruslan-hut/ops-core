package wikigraph

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

func TestBuildAggregates(t *testing.T) {
	idx := Build(miniInput(t))
	p := idx.Procs[keyOf(t, idx, "P001")]
	if p.Tasks != 3 || p.NoLink != 1 || p.NoNonWrong != 2 || p.NoCover != 2 {
		t.Errorf("P001 tasks/noLink/noNonWrong/noCover = %d/%d/%d/%d", p.Tasks, p.NoLink, p.NoNonWrong, p.NoCover)
	}
	if len(p.SubIDs) != 2 || p.ZeroAny != 0 || p.ZeroCover != 1 {
		t.Errorf("P001 subs=%d zeroAny=%d zeroCover=%d", len(p.SubIDs), p.ZeroAny, p.ZeroCover)
	}
	if len(p.Positions) != 2 || p.Positions[0].Name != "Маркетолог" || p.Positions[0].Count != 2 {
		t.Errorf("P001 positions: %+v", p.Positions)
	}
	if !p.OwnerSet || p.OwnerName != "CMO" {
		t.Errorf("P001 owner: %+v", p)
	}
	if q := idx.Procs[keyOf(t, idx, "P002")]; q.OwnerSet {
		t.Errorf("P002 must have no owner (no owner edge in the file)")
	}
	r2 := idx.Docs[keyOf(t, idx, "R002")]
	if r2.Links != 1 || r2.TasksEff != 1 || r2.PositionsEff != 1 || r2.ProcsEff != 1 || len(r2.Defines) != 1 || len(r2.Assumes) != 1 || len(r2.Req) != 1 {
		t.Errorf("R002: %+v", r2)
	}
	if r2.Presence != PresenceBoth || r2.Sens != "low" || r2.Struct != "read" {
		t.Errorf("R002 card: presence=%s sens=%s struct=%s", r2.Presence, r2.Sens, r2.Struct)
	}
	r3 := idx.Docs[keyOf(t, idx, "R003")]
	if r3.Links != 1 || r3.TasksEff != 0 || r3.TasksAll != 1 || r3.ByClass[graph.ClassWrong] != 1 {
		t.Errorf("R003 (wrong only): %+v", r3)
	}
	c1 := idx.Concepts[keyOf(t, idx, "C001")]
	if c1.Orphan || len(c1.DefinedBy) != 2 || len(c1.AssumedBy) != 1 || len(c1.Tasks) != 1 {
		t.Errorf("C001: %+v", c1)
	}
	c2 := idx.Concepts[keyOf(t, idx, "C002")]
	if !c2.Orphan || len(c2.Tasks) != 1 {
		t.Errorf("C002: %+v", c2)
	}
	g := idx.Global
	if g.Tasks != 3 || g.TasksNoDoc != 1 || g.TasksNoCover != 2 || g.ConceptOrphans != 1 || g.MatrixDocs != 3 || g.CatalogDocs != 2 || g.Documents != 5 {
		t.Errorf("global: %+v", g)
	}
	if len(idx.DefectsByKey["версії"]) != 1 || len(idx.DefectsBy[keyOf(t, idx, "P002")]) != 1 || len(idx.DefectsBy["T0002"]) != 1 {
		t.Errorf("defect indexes: %v %v", idx.DefectsByKey, idx.DefectsBy)
	}
	if idx.Resolve("P001") != p.ID || idx.Resolve(p.ID) != p.ID {
		t.Errorf("resolve: %s", idx.Resolve("P001"))
	}
	if idx.GraphID[keyOf(t, idx, "SP001")] != "SN001" {
		t.Errorf("subprocess should show its stable name id, got %s", idx.GraphID[keyOf(t, idx, "SP001")])
	}
}

func TestEnvelopeInvariants(t *testing.T) {
	m, idx := miniMethods(t)
	ctx := callerCtx("artemenko@x", "Артеменко")
	p := keyOf(t, idx, "P001")
	for name, e := range map[string]Envelope{
		"find":         m.Find(ctx, "Процес А", TypeProcess),
		"overview":     m.GraphOverview(ctx),
		"process":      m.GetProcess(ctx, "P001"),
		"position":     m.GetPosition(ctx, "RL001"),
		"document":     m.GetDocument(ctx, "R002"),
		"coverage":     m.GetCoverage(ctx, p),
		"gaps":         m.GetGaps(ctx, p, 0),
		"direction":    m.GetDirection(ctx, "ПРОДУКТ", 0),
		"connectivity": m.CheckConnectivity(ctx),
		"defects":      m.GetDefects(ctx, "версії", 0),
		"dependencies": m.GetDependencies(ctx, "R002"),
		"tasks":        m.SearchTasks(ctx, "Задача", 0),
		"whoami":       m.WhoAmI(ctx),
		"keys":         m.ListKeys(ctx, TypeConcept, "", 0),
		"concept":      m.GetConcept(ctx, "C001"),
	} {
		if e.List == nil || e.Defects == nil || e.Source.IndexVersion == "" {
			t.Errorf("%s: envelope invariants broken: %+v", name, e)
		}
		if e.Error != "" {
			t.Errorf("%s: unexpected error %s: %s", name, e.Error, e.Hint)
		}
		if _, err := json.Marshal(e); err != nil {
			t.Errorf("%s: not serialisable: %v", name, err)
		}
	}
}

func TestProcessAndCoverageNumbers(t *testing.T) {
	m, _ := miniMethods(t)
	ctx := context.Background()
	e := m.GetProcess(ctx, "P001")
	want := map[string]int{"tasks": 3, "subprocesses": 2, "positions": 2, "documents": 3, "tasksNoDoc": 1, "tasksNoDocExclWrong": 2, "tasksNoCover": 2, "zeroAnySubs": 0, "zeroCoverSubs": 1, "positionSlots": 3, "defectiveRows": 1}
	for k, v := range want {
		if e.Numbers[k] != v {
			t.Errorf("process %s = %d, want %d", k, e.Numbers[k], v)
		}
	}
	if e.Meta["owner"] != "CMO" || e.Meta["ownerSet"] != "true" || e.Meta["graphId"] != "P001" || e.Meta["regulation"] != "Регламент процесу А" || e.Meta["defectiveRows"] != "3" {
		t.Errorf("process meta: %v", e.Meta)
	}
	// Every document row carries its class breakdown; the wrong-only one
	// has 0 tasks but is still listed.
	seenWrong := false
	for _, row := range e.List {
		if row["kind"] == TypeDocument {
			bc, _ := row["byClass"].(map[string]int)
			if bc[graph.ClassWrong] == 1 {
				seenWrong = true
				if row["tasks"] != 0 {
					t.Errorf("wrong-only document counted as covering: %v", row)
				}
			}
		}
	}
	if !seenWrong {
		t.Error("the wrong-class document must appear with its class, never filtered")
	}
	cov := m.GetCoverage(ctx, "P001")
	if cov.Numbers["zeroCoverSubs"] != 1 || cov.Numbers["tasksNoCover"] != 2 || cov.Numbers["tasksNoDoc"] != 1 {
		t.Errorf("coverage: %v", cov.Numbers)
	}
	if first := cov.List[0]; first["name"] != "Підпроцес 2" || first["zero"] != true {
		t.Errorf("zero-covered subprocess should sort first: %v", first)
	}
	if e := m.GetProcess(ctx, "P999"); e.Error != ErrNotFound {
		t.Errorf("unknown id → %s", e.Error)
	}
	if e := m.GetCoverage(ctx, "P002"); e.Numbers["subprocesses"] != 1 || e.Meta["ownerSet"] != "false" {
		t.Errorf("P002 coverage: %v %v", e.Numbers, e.Meta)
	}
}

func TestGapsSplitByClass(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.GetGaps(context.Background(), "P001", 0)
	if e.Numbers["tasksNoDoc"] != 1 || e.Numbers["tasksNoDocExclWrong"] != 2 || e.Numbers["tasksConcernsOnly"] != 0 || e.Numbers["tasksNoCover"] != 2 {
		t.Errorf("gaps numbers: %v", e.Numbers)
	}
	kinds := map[string]int{}
	for _, row := range e.List {
		kinds[row["kind"].(string)]++
		if docs, _ := row["documents"].([]map[string]any); row["task"] == "Задача два" && (len(docs) != 1 || docs[0]["class"] != graph.ClassWrong) {
			t.Errorf("the wrong link must stay visible with its class: %v", row)
		}
	}
	if kinds["noDoc"] != 2 {
		t.Errorf("kinds: %v", kinds)
	}
	if e.Completeness.Shown != 2 || e.Completeness.Total != 2 {
		t.Errorf("completeness: %+v", e.Completeness)
	}
	if e := m.GetGaps(context.Background(), "SN002", 0); e.Type != TypeSubprocess || e.Meta["process"] != "Процес А" || e.Numbers["tasks"] != 1 {
		t.Errorf("subprocess gaps: %+v", e)
	}
}

func TestDocumentImpactExcludesWrong(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.GetDocument(context.Background(), "R003")
	if e.Numbers["links"] != 1 || e.Numbers["tasks"] != 0 || e.Numbers["tasksAll"] != 1 || e.Numbers["positions"] != 0 || e.Numbers["positionsAll"] != 1 || e.Numbers["class_wrong"] != 1 {
		t.Errorf("R003: %v", e.Numbers)
	}
	e = m.GetDocument(context.Background(), "R002")
	if e.Numbers["tasks"] != 1 || e.Numbers["positions"] != 1 || e.Numbers["processes"] != 1 || e.Numbers["defines"] != 1 || e.Numbers["assumes"] != 1 || e.Numbers["reliesOn"] != 1 {
		t.Errorf("R002: %v", e.Numbers)
	}
	// A link-only document opens at its source; an imported page would carry
	// the in-app viewer link instead.
	if e.Meta["url"] != "https://app.notion.com/p/workspace/Reglament-34f00000a0cc8132acb1d3cce87a6bca" || e.Meta["inOpsCore"] != "no" || e.Meta["presence"] != PresenceBoth || e.Meta["sensitivity"] != "low" || e.Meta["catalogPos"] != "2" {
		t.Errorf("R002 meta: %v", e.Meta)
	}
	kinds := map[string]int{}
	for _, row := range e.List {
		kinds[row["kind"].(string)]++
	}
	if kinds[TypePosition] != 1 || kinds[TypeProcess] != 1 || kinds[TypeSubprocess] != 1 || kinds["defines"] != 1 || kinds["assumes"] != 1 || kinds["subPage"] != 1 || kinds["alias"] != 1 {
		t.Errorf("R002 rows: %v", kinds)
	}
}

func TestPositionSlice(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.GetPosition(context.Background(), "RL001")
	if e.Name != "Маркетолог" || e.Numbers["tasks"] != 2 || e.Numbers["tasksWithDoc"] != 2 || e.Numbers["tasksNoCover"] != 1 || e.Numbers["processes"] != 1 || e.Numbers["documents"] != 3 {
		t.Errorf("RL001: %s %v", e.Name, e.Numbers)
	}
	if e.Meta["linked"] != "true" {
		t.Errorf("RL001 should be linked to 1C: %v", e.Meta)
	}
	cmo := m.GetPosition(context.Background(), "RL002")
	if cmo.Meta["holders"] != "Артеменко Ксенія Андріївна" || cmo.Numbers["zeroCoverSubs"] != 0 {
		t.Errorf("RL002: %v %v", cmo.Meta, cmo.Numbers)
	}
}

// A task whose only link is a wrong one has no document in every slice, not in
// the whole-matrix number alone (G176).
func TestWrongOnlyTaskHasNoDocumentEverywhere(t *testing.T) {
	m, idx := miniMethods(t)
	ctx := context.Background()
	if e := m.GetCoverage(ctx, "P001"); true {
		noDoc, valid := 0, 0
		for _, r := range e.List {
			noDoc += r["noDoc"].(int)
			valid += r["noDocExclWrong"].(int)
		}
		if noDoc != 1 || valid != 2 {
			t.Errorf("P001 by subprocess: noDoc %d, without wrong links %d", noDoc, valid)
		}
	}
	found := 0
	for _, pos := range idx.Positions {
		want := 0
		for _, k := range pos.TaskKeys {
			if !idx.Tasks[k].HasNonWrong {
				want++
			}
			if idx.Tasks[k].HasLink && !idx.Tasks[k].HasNonWrong {
				found++
			}
		}
		e := m.GetPosition(ctx, pos.Key)
		if e.Numbers["tasksNoDocExclWrong"] != want || e.Numbers["tasksWithDocExclWrong"] != e.Numbers["tasks"]-want {
			t.Errorf("%s: %v, want %d without a document", pos.Name, e.Numbers, want)
		}
	}
	if found == 0 {
		t.Fatal("the fixture has no position with a wrong-only task")
	}
}

func TestConceptSeparatesDefinesFromAssumes(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.GetConcept(context.Background(), "C001")
	if e.Numbers["definedBy"] != 2 || e.Numbers["assumedBy"] != 1 || e.Numbers["tasks"] != 1 || e.Numbers["orphan"] != 0 || e.Meta["explained"] != "true" {
		t.Errorf("C001: %v %v", e.Numbers, e.Meta)
	}
	kinds := map[string]int{}
	for _, row := range e.List {
		kinds[row["kind"].(string)]++
	}
	if kinds["defines"] != 2 || kinds["assumes"] != 1 || kinds[TypeTask] != 1 || kinds[TypeProcess] != 1 {
		t.Errorf("C001 rows: %v", kinds)
	}
	orphan := m.GetConcept(context.Background(), "C002")
	if orphan.Error != "" || orphan.Numbers["orphan"] != 1 || orphan.Meta["explained"] != "false" || orphan.Hint == "" {
		t.Errorf("C002 must be an OK envelope flagged as a documentation gap: %+v", orphan)
	}
}

func TestFindTiersAndAmbiguity(t *testing.T) {
	m, _ := miniMethods(t)
	ctx := context.Background()
	if e := m.Find(ctx, "Процес А", TypeProcess); e.Error != "" || e.Numbers["candidates"] != 1 || e.List[0]["graphId"] != "P001" {
		t.Errorf("exact: %+v", e)
	}
	if e := m.Find(ctx, "процес", TypeProcess); e.Numbers["candidates"] != 2 {
		t.Errorf("substring: %+v", e)
	}
	if e := m.Find(ctx, "ЗАЯВКИ", TypeDocument); e.Numbers["candidates"] != 1 || e.List[0]["name"] != "Форма заявки" {
		t.Errorf("case-insensitive, alias-aware: %+v", e)
	}
	if e := m.Find(ctx, "нічого такого", ""); e.Error != ErrNotFound {
		t.Errorf("miss: %+v", e)
	}
	if e := m.Find(ctx, "а", ""); e.Error != ErrAmbiguous || e.Completeness.Shown != 5 || e.Completeness.Total <= 5 {
		t.Errorf("ambiguous: %+v", e)
	}
	if e := m.Find(ctx, "x", "robot"); e.Error != ErrBadInput {
		t.Errorf("bad type: %+v", e)
	}
}

func TestSearchTasksCarriesClassesAndOwnerFact(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.SearchTasks(context.Background(), "Задача три", 0)
	if e.Numbers["matches"] != 1 {
		t.Fatalf("matches: %+v", e)
	}
	row := e.List[0]
	procs := row["processes"].([]map[string]any)
	if len(procs) != 2 {
		t.Fatalf("T0003 processes: %v", procs)
	}
	seenUnset := false
	for _, p := range procs {
		if p["ownerSet"] == false {
			seenUnset = true
		}
	}
	if !seenUnset {
		t.Error("the ownerless process must say so")
	}
	if row["employee"] != "Артеменко Ксенія Андріївна" || row["position"] != "CMO" {
		t.Errorf("row: %v", row)
	}
	byKey := m.SearchTasks(context.Background(), "RL001", 0)
	if byKey.Numbers["matches"] != 2 || byKey.Name != "Маркетолог" {
		t.Errorf("by position key: %+v", byKey)
	}
	one := m.SearchTasks(context.Background(), "Задача один", 0)
	docs := one.List[0]["documents"].([]map[string]any)
	if len(docs) != 2 || docs[0]["class"] != graph.ClassDescribes || docs[1]["class"] != graph.ClassTool {
		t.Errorf("T0001 documents (describes first): %v", docs)
	}
}

func TestSearchTasksBySheetRow(t *testing.T) {
	m, idx := miniMethods(t)
	ctx := context.Background()
	if len(idx.ByRow) == 0 {
		t.Fatal("the fixture has no sheet rows")
	}
	for row, key := range idx.ByRow {
		n := strconv.Itoa(row)
		for _, q := range []string{n, "рядок " + n, "Рядка №" + n, "задача рядка " + n, "row " + n, "№" + n} {
			e := m.SearchTasks(ctx, q, 0)
			if e.Error != "" || len(e.List) != 1 || e.List[0]["key"] != key {
				t.Errorf("%q: want %s, got %+v", q, key, e)
			}
		}
	}
	if e := m.SearchTasks(ctx, "рядок 999999", 0); e.Error != ErrNotFound || len(e.List) != 0 {
		t.Errorf("unknown row: %+v", e)
	}
	if _, _, ok := sheetRow("16 зразків"); ok {
		t.Error("text that starts with a number is not a row")
	}
}

func TestDefectsByKeyAndNode(t *testing.T) {
	m, _ := miniMethods(t)
	ctx := context.Background()
	if e := m.GetDefects(ctx, "версії", 0); e.Numbers["defects"] != 1 || e.List[0]["ref"] != "C001" {
		t.Errorf("by key: %+v", e)
	}
	if e := m.GetDefects(ctx, "P002", 0); e.Numbers["defects"] != 1 || e.Type != TypeProcess {
		t.Errorf("by node: %+v", e)
	}
	if e := m.GetDefects(ctx, "T0002", 0); e.Numbers["defects"] != 1 {
		t.Errorf("by task row: %+v", e)
	}
	if e := m.GetDefects(ctx, "P001", 0); e.Error != "" || e.Numbers["defects"] != 1 {
		t.Errorf("P001 touched by the row defect: %+v", e)
	}
	if e := m.GetDefects(ctx, "щось", 0); e.Error != ErrBadInput {
		t.Errorf("unknown key: %+v", e)
	}
	if e := m.GetDefects(ctx, "дублі", 0); e.Error != "" || e.Numbers["defects"] != 0 {
		t.Errorf("known key, nothing under it, is an empty list: %+v", e)
	}
}

func TestDependenciesAndDirectionAndConnectivity(t *testing.T) {
	m, _ := miniMethods(t)
	ctx := context.Background()
	dep := m.GetDependencies(ctx, "R002")
	if dep.Numbers["reliesOn"] != 1 || dep.List[0]["origin"] != "confirmed" || dep.List[0]["confirmedBy"] != "O.K." {
		t.Errorf("R002 deps: %+v", dep)
	}
	if e := m.GetDependencies(ctx, "R003"); e.Error != ErrSourceNotFilled {
		t.Errorf("no edges → source_not_filled: %+v", e)
	}
	dir := m.GetDirection(ctx, "продукт", 0)
	if dir.Error != "" || dir.Numbers["materials"] != 1 || dir.Numbers["attached"] != 0 {
		t.Errorf("direction: %+v", dir)
	}
	// The list is the materials; the sections are counted beside it.
	if len(dir.List) != 1 || dir.Completeness.Total != 1 || dir.List[0]["kind"] != "material" || len(dir.Sections["sections"]) != 1 {
		t.Errorf("direction rows: %+v", dir)
	}
	con := m.CheckConnectivity(ctx)
	if con.Numbers["matrixDocs"] != 3 || con.Numbers["inCatalog"] != 1 || con.Numbers["outsideCatalog"] != 2 || con.Numbers["catalogOnly"] != 1 || con.Numbers["uniqueTotal"] != 5 {
		t.Errorf("connectivity: %v", con.Numbers)
	}
}

// The catalog's links are the graph's, not the matrix cells', and a wrong link
// is none.
func TestCatalogLinksAndMatrixProcesses(t *testing.T) {
	in := miniInput(t)
	before := Build(in)
	var free string
	for id, d := range before.Docs {
		if d.Presence == PresenceCatalog && d.TasksEff == 0 {
			free = id
		}
	}
	if free == "" {
		t.Fatal("the fixture has no catalog document without a task")
	}
	link := func(cls string) GlobalStats {
		var e graph.Edge
		for _, x := range in.Edges {
			if x.R == graph.EdgeReg {
				e = x
			}
		}
		e.ID, e.From.Key, e.Class = "extra", free, cls
		with := in
		with.Edges = append(slices.Clone(in.Edges), e)
		return Build(with).Global
	}
	was := before.Global.CatalogLinked
	if got := link(graph.ClassConcerns).CatalogLinked; got != was+1 {
		t.Errorf("a linked material: %d, want %d", got, was+1)
	}
	if got := link(graph.ClassWrong).CatalogLinked; got != was {
		t.Errorf("a wrong link: %d, want %d", got, was)
	}

	in.Nodes = append(slices.Clone(in.Nodes), responsibility.Node{ID: "PCidle", Kind: responsibility.KindProcess, Name: "Idle process"})
	g := Build(in).Global
	if g.MatrixProcesses != before.Global.MatrixProcesses || g.MatrixProcesses == 0 {
		t.Errorf("matrix processes: %d, was %d", g.MatrixProcesses, before.Global.MatrixProcesses)
	}
	if g.Processes != before.Global.Processes+1 {
		t.Errorf("processes: %d, was %d", g.Processes, before.Global.Processes)
	}
}

func TestFoundation(t *testing.T) {
	for want, d := range map[string]DocAgg{
		"built_on_others": {Req: make([]ReqEdge, 3), ReqBy: make([]ReqEdge, 2)},
		"base":            {ReqBy: make([]ReqEdge, 3)},
		"not_declared":    {TasksEff: 40},
	} {
		if got := foundation(&d); got != want {
			t.Errorf("foundation = %s, want %s", got, want)
		}
	}
}

func TestResolvedDefectsAreNotOpen(t *testing.T) {
	idx := Build(Input{BuiltAt: t0, Defects: []graph.Defect{
		{ID: "DF1", Key: "версії", Status: graph.DefectResolved},
		{ID: "DF2", Key: "версії", Status: graph.DefectOpen},
		{ID: "DF3", Key: "дублі", Status: graph.DefectResolved},
	}})
	m := NewMethods(NewStaticService(idx, nil))
	ctx := context.Background()
	for name, e := range map[string]Envelope{"overview": m.GraphOverview(ctx), "connectivity": m.CheckConnectivity(ctx)} {
		if e.Numbers["defects_версії"] != 2 || e.Numbers["open_версії"] != 1 || e.Numbers["defects_дублі"] != 1 || e.Numbers["open_дублі"] != 0 {
			t.Errorf("%s: %v", name, e.Numbers)
		}
	}
	e := m.GetDefects(ctx, "версії", 0)
	if e.List[0]["id"] != "DF2" || e.List[1]["id"] != "DF1" || e.Numbers["open"] != 1 || e.Numbers["totalOpen_дублі"] != 0 {
		t.Errorf("open first: %+v", e)
	}
}

func TestWhoAmI(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.WhoAmI(callerCtx("artemenko@x", "Артеменко Ксенія"))
	if e.Error != "" || e.Meta["matched"] != "true" || e.Numbers["personalTasks"] != 1 || e.Numbers["positionTasks"] != 1 {
		t.Errorf("matched caller: %+v", e)
	}
	stranger := m.WhoAmI(callerCtx("nobody@x", "Nobody"))
	if stranger.Error != ErrNotMatched || stranger.Meta["matched"] != "false" {
		t.Errorf("stranger: %+v", stranger)
	}
	if e := m.WhoAmI(context.Background()); e.Error != ErrNotFound {
		t.Errorf("no claims: %+v", e)
	}
}

func TestListKeysPagesAndUnavailable(t *testing.T) {
	m, _ := miniMethods(t)
	e := m.ListKeys(context.Background(), TypeTask, "", 0)
	if e.Numbers["total"] != 3 || e.Completeness.Shown != 3 {
		t.Errorf("list tasks: %+v", e)
	}
	if e := m.ListKeys(context.Background(), TypeDefect, "", 0); e.Numbers["total"] != 3 {
		t.Errorf("list defects: %+v", e)
	}
	empty := NewMethods(&Service{})
	if e := empty.GetProcess(context.Background(), "P001"); e.Error != ErrUnavailable {
		t.Errorf("no index: %+v", e)
	}
}

func TestExportRoundTrips(t *testing.T) {
	in := miniInput(t)
	idx := Build(in)
	f, minted, next := Export(idx, t0)
	if len(minted) != 0 {
		t.Errorf("an imported graph needs no new ids: %+v", minted)
	}
	if next["P"] != 3 {
		t.Errorf("next ids: %v", next)
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	back, err := graph.Decode(data)
	if err != nil {
		t.Fatalf("export is not a valid v1.3 file: %v", err)
	}
	if len(back.Proc) != 2 || len(back.Sub) != 3 || len(back.Role) != 2 || len(back.Emp) != 1 || len(back.Res) != 4 || len(back.NewRes) != 1 || len(back.Conc) != 2 || len(back.Defects) != 3 || len(back.Task) != 3 || len(back.Dir) != 1 {
		t.Errorf("counts: proc %d sub %d role %d emp %d res %d new_res %d conc %d defects %d task %d dir %d",
			len(back.Proc), len(back.Sub), len(back.Role), len(back.Emp), len(back.Res), len(back.NewRes), len(back.Conc), len(back.Defects), len(back.Task), len(back.Dir))
	}
	// Re-importing the export onto the same portal state is a no-op.
	snap := graph.Snapshot{Nodes: in.Nodes, Rows: in.Rows, Docs: in.Docs, Concepts: in.Concepts, Directions: in.Directions, Defects: in.Defects, Edges: in.Edges, IDs: in.IDs, Meta: in.Meta}
	plan, _ := graph.BuildPlan(back, snap, miniMatcher(), graph.Corrections{}, t0.Add(time.Hour), "test@x")
	for kind, kp := range plan.Kinds {
		if kp.New+kp.Changed+kp.Conflicts+kp.Missing != 0 {
			t.Errorf("%s after re-import of the export: %+v", kind, kp)
		}
	}
	if len(plan.Consistency) != 0 {
		t.Errorf("exported counters must agree with exported edges: %+v", plan.Consistency)
	}
}

func TestLevelAudienceAndLayer(t *testing.T) {
	in := miniInput(t)
	for i := range in.Docs {
		if in.Docs[i].Title == "База знань" {
			in.Docs[i].Graph.Level, in.Docs[i].Graph.Audience = "deep", "обидва"
		}
	}
	for i := range in.Concepts {
		in.Concepts[i].Layer = "prod"
	}
	idx := Build(in)
	m := NewMethods(staticService(idx, fakeIdentity{}))
	ctx := context.Background()

	if e := m.GetDocument(ctx, "K001"); e.Meta["level"] != "deep" || e.Meta["audience"] != "обидва" {
		t.Errorf("document meta: %+v", e.Meta)
	}
	if e := m.GetDocument(ctx, "R001"); e.Meta["level"] != "" || e.Meta["audience"] != "" {
		t.Errorf("a card without them stays silent: %+v", e.Meta)
	}
	if e := m.GetConcept(ctx, "C001"); e.Meta["layer"] != "prod" {
		t.Errorf("concept meta: %+v", e.Meta)
	}
	seen := false
	for _, row := range m.GetDirection(ctx, "DIR01", 0).List {
		if row["name"] == "База знань" {
			seen = row["level"] == "deep" && row["audience"] == "обидва"
		}
	}
	if !seen {
		t.Error("the direction's material must carry level and audience")
	}

	f, _, _ := Export(idx, t0)
	for _, r := range f.Res {
		if r.ID == "K001" && (r.Level != "deep" || r.Aud != "обидва") {
			t.Errorf("export: %+v", r)
		}
	}
	for _, c := range f.Conc {
		if c.Layer != "prod" {
			t.Errorf("export layer: %+v", c)
		}
	}
}
