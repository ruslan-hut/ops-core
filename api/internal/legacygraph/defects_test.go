package legacygraph

import "testing"

func classCount(idx *Index, class string) int {
	return idx.Global.DefectsByClass[class]
}

func TestDefectDerivation(t *testing.T) {
	idx := Build(fixtureInput())

	for class, want := range map[string]int{
		DefectUnlinkedPosition: 1, // RR2's Івент-менеджер
		DefectUnlinkedProcess:  1, // RR5's subprocess name without id
		DefectTaskNoDocument:   3, // RR2, RR4, RR5
		DefectZeroCoverage:     1, // PC-S2
		DefectDocNotRegistered: 1, // the gdoc matrix link
		DefectDuplicateTask:    1, // RR1 + RR4
		DefectNodeNoOwner:      1, // PC-P2
	} {
		if got := classCount(idx, class); got != want {
			t.Errorf("%s = %d, want %d", class, got, want)
		}
	}
	if idx.Global.DefectsTotal != len(idx.Defects) {
		t.Errorf("DefectsTotal %d != registry %d", idx.Global.DefectsTotal, len(idx.Defects))
	}
}

func TestFanOutIsNotDuplicate(t *testing.T) {
	// RR5 shares subprocess+task text with RR1 but lives in another
	// process — a legitimate fan-out row, not a duplicate.
	idx := Build(fixtureInput())
	for _, d := range idx.Defects {
		if d.Class != DefectDuplicateTask {
			continue
		}
		for _, id := range []string{"RR5"} {
			for _, ref := range idx.DefectsBy[id] {
				if ref == d.ID {
					t.Errorf("fan-out row %s flagged as duplicate", id)
				}
			}
		}
	}
}

func TestDefectIDStability(t *testing.T) {
	a := Build(fixtureInput())
	b := Build(fixtureInput())
	if len(a.Defects) != len(b.Defects) {
		t.Fatalf("defect counts differ: %d vs %d", len(a.Defects), len(b.Defects))
	}
	ids := map[string]string{}
	for _, d := range a.Defects {
		ids[d.Class+"|"+d.SubjectKey] = d.ID
	}
	for _, d := range b.Defects {
		if ids[d.Class+"|"+d.SubjectKey] != d.ID {
			t.Errorf("defect id drifted across rebuilds: %s %s", d.Class, d.SubjectKey)
		}
	}
	// Format contract: C- plus 8 hex chars.
	for _, d := range a.Defects {
		if len(d.ID) != 10 || d.ID[:2] != "C-" {
			t.Errorf("bad defect id format: %q", d.ID)
		}
	}
}

func TestDefectsTouchRelatedNodes(t *testing.T) {
	idx := Build(fixtureInput())

	// RR2's defects must surface on its process, subprocess and position.
	rr2 := map[string]bool{}
	for _, id := range idx.DefectsBy["RR2"] {
		rr2[id] = true
	}
	if len(rr2) == 0 {
		t.Fatal("RR2 has no defects")
	}
	for _, node := range []string{"PC-P1", "PC-S1", "PSR:івент-менеджер"} {
		touched := false
		for _, id := range idx.DefectsBy[node] {
			if rr2[id] {
				touched = true
				break
			}
		}
		if !touched {
			t.Errorf("node %s does not surface RR2's defects", node)
		}
	}

	// The zero-coverage defect touches the process and its owner.
	found := false
	for _, id := range idx.DefectsBy["PC-P1"] {
		if d := idx.defectByID[id]; d != nil && d.Class == DefectZeroCoverage {
			found = true
		}
	}
	if !found {
		t.Error("PC-P1 does not surface the zero-coverage defect")
	}
}
