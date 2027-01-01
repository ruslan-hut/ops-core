package graph

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

var t0 = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

func TestConflictBeyondPreviewLimit(t *testing.T) {
	p := planner{plan: &Plan{Kinds: map[string]KindPlan{}}}
	for i := 0; i <= maxPlanItems; i++ {
		p.add(KindDefect, Item{State: StateNew})
	}
	p.add(KindDefect, Item{State: StateConflict})
	k := p.plan.Kinds[KindDefect]
	if !k.Truncated || k.New != maxPlanItems+1 || len(k.Items) != maxPlanItems+1 || k.Items[maxPlanItems].State != StateConflict {
		t.Fatal("late conflict missing from truncated preview")
	}
}

func TestAbsentDefectDecision(t *testing.T) {
	for _, d := range []Defect{
		{ID: "DFgone", Audit: Audit{Source: SourceImport}, Text: "old", Status: DefectResolved},
		{ID: "DFgone", Audit: Audit{Source: SourceImport, LocalEdit: true}, Text: "old"},
	} {
		p := planner{file: &File{}, snap: Snapshot{Defects: []Defect{d}}}
		p.plan = &Plan{Kinds: map[string]KindPlan{}}
		p.res = &Resolution{}
		p.defects()
		if len(p.res.Defects) != 1 || !p.res.Defects[0].dropConflict(true) || p.res.Defects[0].dropConflict(false) {
			t.Fatalf("unexpected decisions for %+v", d)
		}
		if (DefectRes{State: StateConflict, Kept: &d}).dropConflict(true) {
			t.Fatal("a present conflict must be overwritten, not dropped")
		}
	}
}

func loadMini(t *testing.T) *File {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "mini_graph.json"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// miniMatcher knows the fixture's position and the one employee.
func miniMatcher() *responsibility.Matcher {
	return responsibility.NewMatcher(
		[]responsibility.UnitOption{
			{ID: "U-mkt", Name: "Маркетолог", Path: "Маркетинг / Маркетолог", Active: true},
			{ID: "U-cmo", Name: "CMO", Path: "Маркетинг / CMO", Active: true},
		},
		[]responsibility.UserOption{{Email: "artemenko@x", Name: "Артеменко Ксенія Андріївна", Active: true}},
	)
}

// snapshotFrom simulates a commit: the resolution's writes become the
// portal state the next plan compares against.
func snapshotFrom(res *Resolution) Snapshot {
	var s Snapshot
	for _, nr := range res.Nodes {
		s.Nodes = append(s.Nodes, nr.Node)
	}
	for _, rr := range res.Rows {
		if rr.State != StateMissing {
			s.Rows = append(s.Rows, rr.Row)
		}
	}
	for _, dr := range res.Docs {
		if dr.New != nil {
			d := dr.New
			s.Docs = append(s.Docs, documents.Meta{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Status: d.Status,
				Source: d.Source, Graph: d.Graph, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, UpdatedBy: d.UpdatedBy})
		}
	}
	for _, cr := range res.Concepts {
		s.Concepts = append(s.Concepts, cr.Concept)
	}
	for _, dr := range res.Dirs {
		s.Directions = append(s.Directions, dr.Dir)
	}
	for _, dr := range res.Defects {
		if dr.State != StateMissing {
			s.Defects = append(s.Defects, dr.Defect)
		}
	}
	for _, er := range res.Edges {
		if er.State != StateMissing {
			s.Edges = append(s.Edges, er.Edge)
		}
	}
	s.IDs = res.IDs
	s.Meta = &Meta{Passport: res.Passport, NextIDs: res.NextIDs, ImportedAt: t0}
	return s
}

func TestDecodeRefusesOtherContracts(t *testing.T) {
	if _, err := Decode([]byte(`{"v":"1","built":"x","contract":"Контракт індексу графа v1.4","proc":[]}`)); err == nil {
		t.Fatal("v1.4 must be refused")
	} else if _, ok := err.(ErrContract); !ok {
		t.Fatalf("want ErrContract, got %v", err)
	}
	if _, err := Decode([]byte(`{"proc":[]}`)); err != ErrNoPassport {
		t.Fatalf("want ErrNoPassport, got %v", err)
	}
	if _, err := Decode([]byte(`{`)); err == nil {
		t.Fatal("garbage must fail")
	}
}

func TestDefectIDIsContentDerived(t *testing.T) {
	a := DefectID("оунер", "P025")
	if a != DefectID("оунер", "P025") || len(a) != 8 || a[:2] != "DF" {
		t.Fatalf("unstable or malformed id %q", a)
	}
	if a == DefectID("оунер", "P026") {
		t.Fatal("different objects must differ")
	}
}

func TestFirstImportPlansEverythingNew(t *testing.T) {
	f := loadMini(t)
	plan, res := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	if len(plan.Consistency) != 0 {
		t.Fatalf("fixture counters must agree with its edges: %+v", plan.Consistency)
	}
	want := map[string]int{
		KindProcess: 2, KindSubprocess: 2, KindTask: 3, KindDocument: 5,
		KindConcept: 2, KindDirection: 1, KindDefect: 3, "edge": 10,
	}
	for kind, n := range want {
		kp := plan.Kinds[kind]
		if kp.New != n || kp.Changed+kp.Conflicts+kp.Missing+kp.Unchanged+kp.Linked != 0 {
			t.Errorf("%s: %+v, want %d new", kind, kp, n)
		}
	}
	if plan.Kinds[KindPosition].Linked != 2 || plan.Kinds[KindEmployee].Linked != 1 {
		t.Errorf("positions/employees should link through the matcher: %+v %+v", plan.Kinds[KindPosition], plan.Kinds[KindEmployee])
	}
	if len(plan.Unmatched) != 0 {
		t.Errorf("unexpected unmatched: %+v", plan.Unmatched)
	}
	if len(plan.SkippedEdges) != 0 {
		t.Errorf("no edge should be skipped: %v", plan.SkippedEdges)
	}
	// Three processes-worth of nodes: the import macro, 2 processes, 2 subs.
	if len(res.Nodes) != 5 {
		t.Fatalf("nodes = %d, want 5 (macro + 2 + 2)", len(res.Nodes))
	}
	// T0003 fans out over two processes → 4 rows.
	if len(res.Rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(res.Rows))
	}
	// The shared subprocess has both processes as parents.
	for _, nr := range res.Nodes {
		if nr.Node.Kind == responsibility.KindSubprocess && nr.Node.Name == "Підпроцес 1" && len(nr.Node.ParentIDs()) != 2 {
			t.Errorf("shared subprocess parents = %v", nr.Node.ParentIDs())
		}
	}
	// reg edges are stored document → task with the class kept.
	classes := map[string]string{}
	for _, er := range res.Edges {
		if er.Edge.R == EdgeReg {
			classes[er.Edge.To.Key] += er.Edge.Class + ","
			if er.Edge.From.Kind != KindDocument || er.Edge.To.Kind != KindTask {
				t.Errorf("reg orientation: %+v", er.Edge)
			}
		}
	}
	if classes["T0002"] != "wrong," {
		t.Errorf("T0002 class = %q, want wrong (never filtered)", classes["T0002"])
	}
	// Defect objects parsed: "рядок 3" → T0002; "каталог №1, №2" → K001 and R002.
	for _, dr := range res.Defects {
		switch dr.Defect.Ref {
		case "D002":
			if len(dr.Defect.Tasks) != 1 || dr.Defect.Tasks[0] != "T0002" {
				t.Errorf("row parse: %+v", dr.Defect.Tasks)
			}
		case "C001":
			if len(dr.Defect.Docs) != 2 {
				t.Errorf("catalog parse: %+v", dr.Defect.Docs)
			}
		case "D001":
			if len(dr.Defect.Procs) != 1 {
				t.Errorf("proc map: %+v", dr.Defect.Procs)
			}
		}
	}
	// Documents: sensitivity, struct, catalog card, matrix presence.
	for _, dr := range res.Docs {
		switch dr.GraphID {
		case "R002":
			g := dr.New.Graph
			if g.Sensitivity != "low" || g.StructRead != "read" || g.Catalog == nil || g.Catalog.Pos != 2 || !g.InMatrix || len(g.Aliases) != 1 {
				t.Errorf("R002 card: %+v", g)
			}
			if dr.New.Source == nil || dr.New.Source.NormKey != "notion:34f00000a0cc8132acb1d3cce87a6bca" {
				t.Errorf("R002 source: %+v", dr.New.Source)
			}
		case "R001":
			if dr.New.Graph.StructRead != "unknown" || dr.New.Graph.Sensitivity != "high" {
				t.Errorf("R001 card: %+v", dr.New.Graph)
			}
		case "K001":
			if dr.New.Graph.InMatrix || dr.New.Graph.Catalog == nil || dr.New.Graph.DocType != "train" {
				t.Errorf("K001 card: %+v", dr.New.Graph)
			}
		}
	}
	if res.NextIDs["P"] != 3 || res.NextIDs["T"] != 4 || res.NextIDs["NR-"] != 2 {
		t.Errorf("next ids: %v", res.NextIDs)
	}
}

func TestReimportOfTheSameFileChangesNothing(t *testing.T) {
	f := loadMini(t)
	_, res := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	snap := snapshotFrom(res)
	plan, res2 := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	for kind, kp := range plan.Kinds {
		if kp.New+kp.Changed+kp.Conflicts+kp.Missing+kp.Linked != 0 {
			t.Errorf("%s: %+v, want all unchanged", kind, kp)
		}
	}
	if len(res2.Retargets) != 0 {
		t.Errorf("no retargets expected: %v", res2.Retargets)
	}
	// Ids are stable across the re-plan.
	first := map[string]string{}
	for _, id := range res.IDs {
		first[id.ID] = id.Key
	}
	for _, id := range res2.IDs {
		if first[id.ID] != id.Key {
			t.Errorf("id %s moved %s → %s", id.ID, first[id.ID], id.Key)
		}
	}
	if plan.Previous == nil || plan.Previous.Built != "01.11.2026" {
		t.Errorf("previous passport missing: %+v", plan.Previous)
	}
}

func TestLocalEditsBecomeConflictsAndDroppedEdgesMissing(t *testing.T) {
	f := loadMini(t)
	_, res := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	snap := snapshotFrom(res)

	// An editor re-classed one link and edited a document card after the
	// import; the file still says the old values.
	for i := range snap.Edges {
		if snap.Edges[i].R == EdgeReg && snap.Edges[i].To.Key == "T0001" && snap.Edges[i].Class == ClassDescribes {
			snap.Edges[i].Class = ClassConcerns
			snap.Edges[i].LocalEdit = true
		}
	}
	for i := range snap.Docs {
		if snap.Docs[i].Title == "Блок-схема процесу" {
			snap.Docs[i].Graph.DocType = "instr"
			snap.Docs[i].Graph.LocalEdit = true
		}
	}
	// A process renamed in the portal after the import (updated later than
	// the stamp) is a conflict too; a plain rename in the file is a change.
	later := t0.Add(2 * time.Hour)
	for i := range snap.Nodes {
		if snap.Nodes[i].Name == "Процес Б" {
			snap.Nodes[i].Name = "Процес Б (ред.)"
			snap.Nodes[i].UpdatedAt = later
			snap.Nodes[i].UpdatedBy = "editor@x"
		}
	}
	// The file drops one assumes edge and renames a concept.
	var edges []FEdge
	for _, e := range f.Edges {
		if e.R == EdgeAssumes && e.A == "R002" {
			continue
		}
		edges = append(edges, e)
	}
	f.Edges = edges
	f.Conc[1].N = "Discovery-дзвінок (оновлено)"

	plan, res2 := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0.Add(3*time.Hour), "admin@x")
	ek := plan.Kinds["edge"]
	if ek.Conflicts != 1 || ek.Missing != 1 {
		t.Fatalf("edges: %+v, want 1 conflict + 1 missing", ek)
	}
	if plan.Kinds[KindDocument].Conflicts != 1 {
		t.Errorf("documents: %+v, want 1 conflict", plan.Kinds[KindDocument])
	}
	if plan.Kinds[KindProcess].Conflicts != 1 {
		t.Errorf("processes: %+v, want 1 conflict", plan.Kinds[KindProcess])
	}
	if plan.Kinds[KindConcept].Changed != 1 {
		t.Errorf("concepts: %+v, want 1 changed", plan.Kinds[KindConcept])
	}
	// The conflicting edge carries both versions for the commit.
	for _, er := range res2.Edges {
		if er.State == StateConflict {
			if er.Kept == nil || er.Kept.Class != ClassConcerns || er.Edge.Class != ClassDescribes {
				t.Errorf("conflict versions: file=%s kept=%+v", er.Edge.Class, er.Kept)
			}
		}
		if er.State == StateMissing && er.Edge.R != EdgeAssumes {
			t.Errorf("missing edge should be the dropped assumes: %+v", er.Edge)
		}
	}
	for _, it := range plan.Kinds[KindProcess].Items {
		if it.State == StateConflict && (len(it.Fields) != 1 || it.Fields[0].Name != "name" || !it.Local) {
			t.Errorf("process conflict item: %+v", it)
		}
	}
}

func TestSheetOnlyRowsAreNumberedAndRetargeted(t *testing.T) {
	f := loadMini(t)
	// The matrix already exists from the sheet import, without graph ids,
	// and an editor already attached an edge to the hashed task key.
	rows := []responsibility.Row{
		{ID: "RR1", ProcessName: "Процес А", SubprocessName: "Підпроцес 1", Task: "Задача один", Position: responsibility.PositionRef{Raw: "Маркетолог", UnitID: "U-mkt"}},
		{ID: "RR2", ProcessName: "Процес А", SubprocessName: "Підпроцес 2", Task: "Задача два", Position: responsibility.PositionRef{Raw: "Маркетолог", UnitID: "U-mkt"}},
	}
	hashed := TaskKeyFor(norm("Підпроцес 1"), norm("Задача один"))
	snap := Snapshot{Rows: rows, Edges: []Edge{{ID: "GEx", R: EdgeReg, From: Ref{KindDocument, "DCx"}, To: Ref{KindTask, hashed}, Class: ClassTool, Audit: Audit{Source: SourceManual}}}}
	plan, res := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0, "admin@x")
	if plan.Kinds[KindTask].Linked != 2 || plan.Kinds[KindTask].New != 1 {
		t.Fatalf("tasks: %+v, want 2 linked + 1 new", plan.Kinds[KindTask])
	}
	if res.Retargets[hashed] != "T0001" {
		t.Errorf("retarget missing: %v", res.Retargets)
	}
	for _, rr := range res.Rows {
		if rr.Row.ID == "RR1" && (rr.Row.GraphTaskID != "T0001" || rr.Row.SourceRow != 2) {
			t.Errorf("RR1 not numbered: %+v", rr.Row)
		}
	}
}

func TestCorrectionsResolveUnmatchedCells(t *testing.T) {
	f := loadMini(t)
	empty := responsibility.NewMatcher(nil, nil)
	plan, _ := BuildPlan(f, Snapshot{}, empty, Corrections{}, t0, "admin@x")
	if len(plan.Unmatched) != 3 {
		t.Fatalf("unmatched = %d, want 3 (two positions, one employee): %+v", len(plan.Unmatched), plan.Unmatched)
	}
	corr := Corrections{Positions: map[string]string{"Маркетолог": "U-mkt", "CMO": "U-cmo"}, Employees: map[string]string{"Артеменко Ксенія Андріївна": "artemenko@x"}}
	plan2, res := BuildPlan(f, Snapshot{}, empty, corr, t0, "admin@x")
	if len(plan2.Unmatched) != 0 {
		t.Errorf("corrections should clear unmatched: %+v", plan2.Unmatched)
	}
	if res.Roles["RL001"] != "PS:U-mkt" || res.Emps["EM001"] != "WK:artemenko@x" {
		t.Errorf("keys: %v %v", res.Roles, res.Emps)
	}
}

func TestPlanEnsureListsNeverNull(t *testing.T) {
	p := &Plan{Kinds: map[string]KindPlan{"edge": {}}}
	p.EnsureLists()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "null") {
		t.Fatalf("plan carries a null list: %s", b)
	}
}

// A link the previous graph import made is resolved again (so a matcher fix
// repairs it); a link the portal owns is kept when the text is the same.
func TestOwnerAndPositionLinksRepairOnlyWhatTheImportMade(t *testing.T) {
	f := loadMini(t)
	_, first := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	snap := snapshotFrom(first)
	p001 := ""
	for _, id := range first.IDs {
		if id.ID == "P001" {
			p001 = id.Key
		}
	}
	// The earlier import linked P001's owner and a row's position wrongly.
	for i := range snap.Nodes {
		if snap.Nodes[i].ID == p001 {
			snap.Nodes[i].Owner.UnitID = "U-wrong"
		}
	}
	for i := range snap.Rows {
		if snap.Rows[i].Position.Raw == "Маркетолог" {
			snap.Rows[i].Position.UnitID = "U-wrong"
		}
	}
	_, res := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	for _, nr := range res.Nodes {
		if nr.Node.ID == p001 && nr.Node.Owner.UnitID != "U-cmo" {
			t.Errorf("graph-made owner link not repaired: %+v", nr.Node.Owner)
		}
	}
	for _, rr := range res.Rows {
		if rr.Row.Position.Raw == "Маркетолог" && rr.Row.Position.UnitID != "U-mkt" {
			t.Errorf("graph-made position link not repaired: %+v", rr.Row.Position)
		}
	}

	// The same links set by the portal (never graph-imported) stay.
	sheet := snapshotFrom(first)
	for i := range sheet.Nodes {
		sheet.Nodes[i].GraphImportedAt = nil
		if sheet.Nodes[i].ID == p001 {
			sheet.Nodes[i].Owner.UnitID = "U-manual"
		}
	}
	for i := range sheet.Rows {
		sheet.Rows[i].GraphImportedAt = nil
		if sheet.Rows[i].Position.Raw == "Маркетолог" {
			sheet.Rows[i].Position.UnitID = "U-manual"
		}
	}
	_, res = BuildPlan(f, sheet, miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	for _, nr := range res.Nodes {
		if nr.Node.ID == p001 && nr.Node.Owner.UnitID != "U-manual" {
			t.Errorf("portal owner link overwritten: %+v", nr.Node.Owner)
		}
	}
	for _, rr := range res.Rows {
		if rr.Row.Position.Raw == "Маркетолог" && rr.Row.Position.UnitID != "U-manual" {
			t.Errorf("portal position link overwritten: %+v", rr.Row.Position)
		}
	}
}

// Two file tasks with the same text get two rows, keep them across imports,
// and nothing flips on a re-import.
func TestSameNamedTasksKeepTheirOwnRows(t *testing.T) {
	f := loadMini(t)
	twin := f.Task[0]
	twin.ID, twin.Row, twin.Pos = "T0099", 99, "CMO"
	f.Task = append(f.Task, twin)
	_, first := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	rowsOf := func(res *Resolution, id string) []responsibility.Row {
		var out []responsibility.Row
		for _, rr := range res.Rows {
			if rr.Row.GraphTaskID == id {
				out = append(out, rr.Row)
			}
		}
		return out
	}
	if len(rowsOf(first, f.Task[0].ID)) == 0 || len(rowsOf(first, "T0099")) == 0 {
		t.Fatalf("each twin needs its own row: %v / %v", rowsOf(first, f.Task[0].ID), rowsOf(first, "T0099"))
	}
	plan, second := BuildPlan(f, snapshotFrom(first), miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	if kp := plan.Kinds[KindTask]; kp.Changed+kp.New+kp.Conflicts != 0 {
		t.Errorf("re-import must change nothing: %+v", kp)
	}
	for _, r := range rowsOf(second, "T0099") {
		if r.Position.Raw != "CMO" {
			t.Errorf("twin's position flipped: %+v", r.Position)
		}
	}
}

// Level, audience and layer have no editor in the portal: the file always
// wins, a local edit elsewhere on the record survives, and a difference in
// them alone is a change, not a conflict.
func TestImportOnlyFieldsNeverConflict(t *testing.T) {
	f := loadMini(t)
	_, res := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	snap := snapshotFrom(res)
	for i := range snap.Docs {
		switch snap.Docs[i].Title {
		case "База знань":
			snap.Docs[i].Graph.LocalEdit = true
		case "Регламент процесу А":
			snap.Docs[i].Graph.DocType = "instr"
			snap.Docs[i].Graph.LocalEdit = true
		}
	}
	for i := range snap.Concepts {
		if snap.Concepts[i].Name == "Discovery-дзвінок" {
			snap.Concepts[i].Kind = "term"
			snap.Concepts[i].LocalEdit = true
		}
	}
	for i := range f.Res {
		if f.Res[i].ID == "K001" || f.Res[i].ID == "R002" {
			f.Res[i].Level, f.Res[i].Aud = "base", "керівник"
		}
	}
	for i := range f.Conc {
		f.Conc[i].Layer = "proc"
	}

	plan, res2 := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	if kp := plan.Kinds[KindDocument]; kp.Changed != 1 || kp.Conflicts != 1 {
		t.Errorf("documents: %+v, want 1 changed + 1 conflict", kp)
	}
	if kp := plan.Kinds[KindConcept]; kp.Changed != 1 || kp.Conflicts != 1 {
		t.Errorf("concepts: %+v, want 1 changed + 1 conflict", kp)
	}
	for _, dr := range res2.Docs {
		switch dr.GraphID {
		case "K001":
			if dr.State != StateChanged || dr.Graph.Level != "base" || dr.Graph.Audience != "керівник" {
				t.Errorf("K001: %s %+v", dr.State, dr.Graph)
			}
		case "R002":
			if dr.KeptGraph == nil {
				t.Fatalf("R002 must be a conflict, got %s", dr.State)
			}
			if k := dr.KeptGraph; k.DocType != "instr" || k.Level != "base" || k.Audience != "керівник" {
				t.Errorf("kept card: %+v", k)
			}
		}
	}
	for _, cr := range res2.Concepts {
		if cr.State == StateConflict && (cr.Kept.Kind != "term" || cr.Kept.Layer != "proc") {
			t.Errorf("kept concept: %+v", cr.Kept)
		}
	}
}
