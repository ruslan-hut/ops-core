package graph

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// A pick made in one import is saved, offered by the next preview as
// remembered (not unmatched), and an empty request entry forgets it.
func TestCorrectionsAreRememberedAcrossImports(t *testing.T) {
	f := loadMini(t)
	empty := responsibility.NewMatcher(nil, nil)
	corr := Corrections{Positions: map[string]string{"Маркетолог": "U-mkt"}}
	_, first := BuildPlan(f, Snapshot{}, empty, corr, t0, "admin@x")
	if first.Corrections.Positions["Маркетолог"] != "U-mkt" {
		t.Fatalf("pick not kept for the next import: %+v", first.Corrections)
	}

	snap := Snapshot{Meta: &Meta{Corrections: first.Corrections}}
	plan, res := BuildPlan(f, snap, empty, Corrections{}, t0.Add(time.Hour), "admin@x")
	if res.Roles["RL001"] != "PS:U-mkt" {
		t.Errorf("saved pick not applied: %v", res.Roles)
	}
	found := false
	for _, r := range plan.Remembered {
		if r.Kind == KindPosition && r.Raw == "Маркетолог" && r.ID == "U-mkt" && r.Source == RememberedSaved {
			found = true
		}
	}
	if !found {
		t.Errorf("remembered list: %+v", plan.Remembered)
	}
	for _, u := range plan.Unmatched {
		if u.Raw == "Маркетолог" {
			t.Errorf("remembered cell still listed as unmatched")
		}
	}

	plan, res = BuildPlan(f, snap, empty, Corrections{Positions: map[string]string{"Маркетолог": ""}}, t0.Add(time.Hour), "admin@x")
	if res.Roles["RL001"] != "PSR:"+norm("Маркетолог") {
		t.Errorf("forgotten pick still applied: %v", res.Roles)
	}
	if _, ok := res.Corrections.Positions["Маркетолог"]; ok {
		t.Errorf("forgotten pick still saved: %+v", res.Corrections)
	}
	if len(plan.Remembered) != 0 {
		t.Errorf("forgotten pick still remembered: %+v", plan.Remembered)
	}
}

// What the portal links unanimously is reused when the matcher fails;
// a text linked two ways teaches nothing.
func TestPortalLinksFillWhatTheMatcherMisses(t *testing.T) {
	f := loadMini(t)
	empty := responsibility.NewMatcher(nil, nil)
	snap := Snapshot{Rows: []responsibility.Row{
		{ID: "RRa", ProcessName: "Інший", Task: "x", Position: responsibility.PositionRef{Raw: "Маркетолог", UnitID: "U-mkt"},
			Employee: responsibility.EmployeeRef{Raw: "Артеменко Ксенія Андріївна", Email: "artemenko@x"}},
		{ID: "RRb", ProcessName: "Інший", Task: "y", Position: responsibility.PositionRef{Raw: "CMO", UnitID: "U-1"}},
		{ID: "RRc", ProcessName: "Інший", Task: "z", Position: responsibility.PositionRef{Raw: "CMO", UnitID: "U-2"}},
	}}
	plan, res := BuildPlan(f, snap, empty, Corrections{}, t0, "admin@x")
	if res.Roles["RL001"] != "PS:U-mkt" || res.Emps["EM001"] != "WK:artemenko@x" {
		t.Errorf("portal links unused: %v %v", res.Roles, res.Emps)
	}
	if res.Roles["RL002"] != "PSR:"+norm("CMO") {
		t.Errorf("ambiguous text must stay unmatched: %v", res.Roles)
	}
	if res.Corrections.Positions["Маркетолог"] != "U-mkt" {
		t.Errorf("used portal link not saved as a pick: %+v", res.Corrections)
	}
	sources := map[string]string{}
	for _, r := range plan.Remembered {
		sources[r.Raw] = r.Source
	}
	if sources["Маркетолог"] != RememberedPortal || sources["Артеменко Ксенія Андріївна"] != RememberedPortal {
		t.Errorf("remembered: %+v", plan.Remembered)
	}
}

// A sheet row repeating a graph task under another subprocess is listed;
// the same text in another process, or a row the file claims, is not.
func TestSheetRowsDuplicatingAGraphTaskAreListed(t *testing.T) {
	f := loadMini(t)
	_, first := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	snap := snapshotFrom(first)
	dupKey := TaskKeyFor(norm("Старий підпроцес"), norm("Задача один"))
	snap.Rows = append(snap.Rows,
		responsibility.Row{ID: "RRdup", ProcessName: "Процес А", SubprocessName: "Старий підпроцес", Task: "Задача один"},
		responsibility.Row{ID: "RRnosub", ProcessName: "Процес А", Task: "задача два"},
		responsibility.Row{ID: "RRother", ProcessName: "Процес Б", SubprocessName: "Х", Task: "Задача один"},
	)
	snap.Edges = append(snap.Edges, Edge{ID: "GEd", R: EdgeReg, From: Ref{KindDocument, "DCx"}, To: Ref{KindTask, dupKey}})
	plan, res := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	got := map[string]SheetDuplicate{}
	for _, d := range plan.SheetDuplicates {
		got[d.RowID] = d
	}
	if len(got) != 2 {
		t.Fatalf("duplicates: %+v", plan.SheetDuplicates)
	}
	if d := got["RRdup"]; d.GraphID != "T0001" || d.GraphSubprocess != "Підпроцес 1" {
		t.Errorf("RRdup: %+v", d)
	}
	if got["RRnosub"].GraphID != "T0002" {
		t.Errorf("row without a subprocess: %+v", got["RRnosub"])
	}
	for _, d := range res.SheetDups {
		if d.RowID == "RRdup" && d.retarget != dupKey {
			t.Errorf("edge on the sheet row must move to the graph task: %+v", d)
		}
	}
}

// A subprocess hanging under a file process without any task is a warning;
// one the build itself places there is marked so.
func TestEmptySubprocessesAreReported(t *testing.T) {
	f := loadMini(t)
	f.Sub = append(f.Sub, FSub{ID: "SP009", N: "Порожній у збірці", Proc: "P002", Sid: "SN009", Canon: "Порожній у збірці"})
	_, first := BuildPlan(f, Snapshot{}, miniMatcher(), Corrections{}, t0, "admin@x")
	snap := snapshotFrom(first)
	procA := ""
	for _, id := range first.IDs {
		if id.ID == "P001" {
			procA = id.Key
		}
	}
	snap.Nodes = append(snap.Nodes, responsibility.Node{ID: "PCempty", Kind: responsibility.KindSubprocess, Name: "Зі Sheets", ParentID: procA})
	plan, _ := BuildPlan(f, snap, miniMatcher(), Corrections{}, t0.Add(time.Hour), "admin@x")
	got := map[string]EmptySubprocess{}
	for _, e := range plan.EmptySubprocesses {
		got[e.SubprocessName] = e
	}
	if len(got) != 2 {
		t.Fatalf("empty subprocesses: %+v", plan.EmptySubprocesses)
	}
	if e := got["Зі Sheets"]; e.ProcessID != procA || e.InFile {
		t.Errorf("sheet subprocess: %+v", e)
	}
	if !got["Порожній у збірці"].InFile {
		t.Errorf("build's own empty subprocess must be marked in file: %+v", got["Порожній у збірці"])
	}
}
