package wikigraph

import (
	"context"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// A matrix row holds roles only (G101): its task is found under every role,
// and who does it is whoever holds one of them in 1C now; a linked role
// nobody holds is a vacancy.
func TestTaskUnderEveryRole(t *testing.T) {
	in := Input{
		Rows: []responsibility.Row{
			{ID: "RR1", Task: "Бриф", SubprocessName: "S",
				Position:       responsibility.PositionRef{Raw: "CMO", UnitID: "U-cmo"},
				ExtraPositions: []responsibility.PositionRef{{Raw: "Дизайнер", UnitID: "U-des"}},
				// The sheet's old named worker is not responsibility.
				Employee: responsibility.EmployeeRef{Raw: "Звільнена Людина"}},
			{ID: "RR2", Task: "Звіт", SubprocessName: "S",
				Position: responsibility.PositionRef{Raw: "Юрист", UnitID: "U-law"}},
		},
		PositionNames: func(id string) string {
			return map[string]string{"U-cmo": "CMO", "U-des": "Дизайнер", "U-law": "Юрист"}[id]
		},
		Holders: map[string][]responsibility.Holder{
			"U-cmo": {{Name: "Артеменко Ксенія", Email: "a@x"}},
			"U-des": {{Name: "Дизайнер Один", Email: "d@x"}, {Name: "Артеменко Ксенія", Email: "a@x"}},
		},
	}
	m := NewMethods(staticService(Build(in), nil))
	ctx := context.Background()

	for _, pos := range []string{"PS:U-cmo", "PS:U-des"} {
		e := m.SearchTasks(ctx, pos, 0)
		if len(e.List) != 1 || e.List[0]["task"] != "Бриф" {
			t.Fatalf("%s: tasks = %+v", pos, e.List)
		}
		row := e.List[0]
		resp, _ := row["responsible"].([]string)
		if len(resp) != 2 || resp[0] != "Артеменко Ксенія" || resp[1] != "Дизайнер Один" {
			t.Errorf("%s: responsible = %v", pos, row["responsible"])
		}
		if ps, _ := row["positions"].([]map[string]any); len(ps) != 2 {
			t.Errorf("%s: positions = %v", pos, row["positions"])
		}
	}
	if e := m.SearchTasks(ctx, "WK:d@x", 0); len(e.List) != 1 {
		t.Errorf("a holder of the extra role must find the task: %+v", e.List)
	}
	if e := m.SearchTasks(ctx, "WKR:звільнена людина", 0); len(e.List) != 0 {
		t.Errorf("the old named worker must not be a node: %+v", e.List)
	}
	e := m.SearchTasks(ctx, "PS:U-law", 0)
	if len(e.List) != 1 || e.List[0]["vacant"] != true || e.List[0]["responsible"] != nil {
		t.Errorf("vacancy: %+v", e.List)
	}
}

// A row the pipeline never numbered joins the numbered task with the same
// subprocess and text (the same task in another process, or another role's
// line of it) instead of standing beside it as a TN: twin; a text two
// numbered tasks share is not guessed.
func TestUnnumberedRowJoinsItsTask(t *testing.T) {
	x := Build(Input{Rows: []responsibility.Row{
		{ID: "RR1", GraphTaskID: "T0405", Task: "Умови програми", SubprocessName: "Накопичувальна", ProcessID: "P1",
			Position: responsibility.PositionRef{Raw: "Керівник продажів"}},
		{ID: "RR2", Task: "умови  програми", SubprocessName: "Накопичувальна", ProcessID: "P2",
			Position: responsibility.PositionRef{Raw: "Діджітал маркетолог"}},
		{ID: "RR3", GraphTaskID: "T0001", Task: "Спільна", SubprocessName: "S"},
		{ID: "RR4", GraphTaskID: "T0002", Task: "Спільна", SubprocessName: "S"},
		{ID: "RR5", Task: "Спільна", SubprocessName: "S"},
		{ID: "RR6", GraphTaskID: "TN:0123456789", Task: "Нова", SubprocessName: "S"},
		{ID: "RR7", Task: "Нова", SubprocessName: "S"},
	}})
	got := x.Tasks["T0405"]
	if got == nil || len(got.RowIDs) != 2 || len(got.PositionKeys) != 2 {
		t.Fatalf("T0405 = %+v", got)
	}
	if len(x.Tasks) != 6 {
		keys := []string{}
		for k := range x.Tasks {
			keys = append(keys, k)
		}
		t.Errorf("tasks = %v, want T0405, T0001, T0002, TN:0123456789 and two hashed keys", keys)
	}
	for _, id := range []string{"RR5", "RR7"} {
		found := false
		for k, tk := range x.Tasks {
			for _, r := range tk.RowIDs {
				if r == id && len(k) > 3 && k[:3] == "TN:" && k != "TN:0123456789" {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s must keep its own TN: key", id)
		}
	}
}
