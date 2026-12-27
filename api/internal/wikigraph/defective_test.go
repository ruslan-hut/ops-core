package wikigraph

import (
	"reflect"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// The defective rows of a process (G47, T-18): owner-column errors bound
// to a row and tasks without a position — never a process-level owner
// defect, a wrong link or a resolved defect.
func TestDefectiveRows(t *testing.T) {
	defs := []*graph.Defect{
		{ID: "D1", Key: "оунер", Obj: "рядок 183", Tasks: []string{"T0183"}, Procs: []string{"P"}},
		{ID: "D2", Key: "оунер", Obj: "рядок 350", Tasks: []string{"T0350"}, Procs: []string{"P", "Q"}},
		{ID: "D3", Key: "без_посади", Obj: "T0272", Procs: []string{"P"}},
		{ID: "D4", Key: "оунер", Obj: "P005", Procs: []string{"P"}}, // process without owner
		{ID: "D5", Key: "помилкові", Obj: "R015 → T0265", Tasks: []string{"T0265"}, Procs: []string{"P"}},
		{ID: "D6", Key: "оунер", Obj: "рядок 301", Tasks: []string{"T0301"}, Procs: []string{"P"}, Status: graph.DefectResolved},
		{ID: "D7", Key: "оунер", Obj: "рядок 464", Tasks: []string{"T0464"}, Procs: []string{"P"}}, // row not in the index: parsed
	}
	x := &Index{
		Tasks: map[string]*TaskAgg{
			"k183": {Row: 183}, "k350": {Row: 350}, "k272": {Row: 272}, "k265": {Row: 265}, "k301": {Row: 301},
		},
		ByGraphID: map[string]string{"T0183": "k183", "T0350": "k350", "T0272": "k272", "T0265": "k265", "T0301": "k301"},
		Defects:   map[string]*graph.Defect{},
		DefectsBy: map[string][]string{},
	}
	for _, d := range defs {
		x.Defects[d.ID] = d
		for _, p := range d.Procs {
			x.DefectsBy[p] = append(x.DefectsBy[p], d.ID)
		}
	}
	if got, want := x.DefectiveRows("P"), []int{183, 272, 350, 464}; !reflect.DeepEqual(got, want) {
		t.Errorf("defective rows of P = %v, want %v", got, want)
	}
	if got := x.DefectiveRows("Q"); !reflect.DeepEqual(got, []int{350}) {
		t.Errorf("defective rows of Q = %v", got)
	}
	if _, ok := x.DefectiveRow(defs[3]); ok {
		t.Error("a process-level owner defect is not a defective row")
	}
	if _, ok := x.DefectiveRow(defs[4]); ok {
		t.Error("a wrong link is not a defective row")
	}
	if joinInts([]int{183, 272}) != "183, 272" {
		t.Error("joinInts")
	}
}
