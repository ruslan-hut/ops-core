package legacygraph

import "testing"

func TestFindExactWinsAlone(t *testing.T) {
	idx := Build(fixtureInput())
	// "Виставка" is an exact node name and a substring of others — the
	// exact tier must win alone.
	cands := idx.Search.Find("Виставка")
	if len(cands) != 1 || cands[0].Key != "PC-P2" {
		t.Fatalf("Find(Виставка) = %+v, want the exact process", cands)
	}
}

func TestFindSubstring(t *testing.T) {
	idx := Build(fixtureInput())
	cands := idx.Search.Find("бронювання")
	if len(cands) == 0 {
		t.Fatal("substring search found nothing")
	}
	// Shorter names rank first: the subprocess before the longer task rows.
	if cands[0].Key != "PC-S1" {
		t.Errorf("first candidate = %+v, want subprocess PC-S1", cands[0])
	}
}

func TestFindFuzzyTypo(t *testing.T) {
	idx := Build(fixtureInput())
	// One transposition away from "івенти виїзні".
	cands := idx.Search.Find("івенти виїзін", TypeProcess)
	if len(cands) != 1 || cands[0].Key != "PC-P1" {
		t.Fatalf("fuzzy search = %+v, want PC-P1", cands)
	}
}

func TestFindKindFilter(t *testing.T) {
	idx := Build(fixtureInput())
	cands := idx.Search.Find("бронювання локації під івент", TypeTask)
	for _, c := range cands {
		if c.Type != TypeTask {
			t.Errorf("kind filter leaked: %+v", c)
		}
	}
	if len(cands) < 2 { // RR1, RR4 (RR5's identical text too)
		t.Errorf("task search = %d candidates, want the duplicated rows", len(cands))
	}
}

func TestFindNormalizationParity(t *testing.T) {
	idx := Build(fixtureInput())
	// NBSP, case and collapsed spaces must all normalize away — same
	// rules as the import identity.
	cands := idx.Search.Find("ВИСТАВКА ")
	if len(cands) != 1 || cands[0].Key != "PC-P2" {
		t.Fatalf("normalization drifted: %+v", cands)
	}
}

func TestListKeys(t *testing.T) {
	idx := Build(fixtureInput())

	page, total := idx.Search.ListKeys(TypeProcess, "", 0, 50)
	if total != 2 || len(page) != 2 {
		t.Fatalf("processes = %d/%d, want 2/2", len(page), total)
	}
	// Name-sorted stable pages.
	if page[0].Name != "Виставка" {
		t.Errorf("first key = %+v", page[0])
	}

	// Query narrowing.
	page, total = idx.Search.ListKeys(TypeDocument, "регламент", 0, 50)
	if total != 2 { // DC1 + the unregistered "Регламент виставки"
		t.Errorf("documents matching регламент = %d, want 2", total)
	}

	// Paging.
	page, total = idx.Search.ListKeys(TypeTask, "", 0, 2)
	if len(page) != 2 || total != 5 {
		t.Errorf("page 1 = %d of %d, want 2 of 5", len(page), total)
	}
	page2, _ := idx.Search.ListKeys(TypeTask, "", 2, 2)
	if len(page2) != 2 || page2[0].Key == page[0].Key {
		t.Errorf("page 2 = %+v", page2)
	}
	page3, _ := idx.Search.ListKeys(TypeTask, "", 4, 2)
	if len(page3) != 1 {
		t.Errorf("page 3 = %d rows, want 1", len(page3))
	}
	none, _ := idx.Search.ListKeys(TypeTask, "", 99, 2)
	if none != nil {
		t.Errorf("out-of-range page = %+v, want empty", none)
	}
}
