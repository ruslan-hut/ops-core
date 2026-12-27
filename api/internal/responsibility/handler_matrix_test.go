package responsibility

import (
	"context"
	"testing"
	"time"
)

func TestEnrichAuto(t *testing.T) {
	h := &MatrixHandler{org: fakeOrg{holders: map[string][]Holder{
		"u-marketer": {{Name: "Марія Бондар", Email: "m@example.com"}},
		"u-design":   {{Name: "Дизайнер Один", Email: "d1@example.com"}, {Name: "Марія Бондар", Email: "m@example.com"}},
	}}}
	rows := []Row{
		{ID: "RR1", Position: PositionRef{Raw: "Маркетолог", UnitID: "u-marketer"}},
		{ID: "RR2", Position: PositionRef{Raw: "Маркетолог", UnitID: "u-marketer"},
			ExtraPositions: []PositionRef{{Raw: "Дизайнер", UnitID: "u-design"}, {Raw: "Маркетолог", UnitID: "u-marketer"}}},
		{ID: "RR3", Position: PositionRef{Raw: "CMO"}}, // unlinked position
		{ID: "RR4", Position: PositionRef{Raw: "Юрист", UnitID: "u-vacant"}},
	}
	h.enrichAuto(context.Background(), rows)

	if len(rows[0].AutoEmployees) != 1 || rows[0].AutoEmployees[0].Email != "m@example.com" {
		t.Errorf("linked position not enriched: %+v", rows[0].AutoEmployees)
	}
	// Every role's holders, each person once (G101).
	if len(rows[1].AutoEmployees) != 2 || rows[1].AutoEmployees[0].Email != "m@example.com" || rows[1].AutoEmployees[1].Email != "d1@example.com" {
		t.Errorf("extra positions' holders: %+v", rows[1].AutoEmployees)
	}
	if rows[1].Vacant() || !rows[3].Vacant() || rows[2].Vacant() {
		t.Errorf("vacant: held=%v vacant=%v unlinked=%v", rows[1].Vacant(), rows[3].Vacant(), rows[2].Vacant())
	}
	if rows[2].AutoEmployees != nil {
		t.Errorf("unlinked position must stay empty: %+v", rows[2].AutoEmployees)
	}
	if rows[3].AutoEmployees != nil {
		t.Errorf("vacant position must stay empty: %+v", rows[3].AutoEmployees)
	}
}

func TestRelinkSetsUnlinkedByRaw(t *testing.T) {
	rows := []Row{
		{ID: "RR1", Position: PositionRef{Raw: "Маркетолог"}},              // the row already patched
		{ID: "RR2", Position: PositionRef{Raw: " маркетолог "}},            // norm-equal raw → fixed
		{ID: "RR3", Position: PositionRef{Raw: "Юрист"}},                   // different raw → untouched
		{ID: "RR4", Position: PositionRef{Raw: "Маркетолог", UnitID: "x"}}, // already linked → untouched
		{ID: "RR5", Position: PositionRef{}},                               // empty → untouched
	}
	now := time.Now().UTC()
	sets := relinkSets(rows, relinkReq{
		Field: "position", MatchRaw: "Маркетолог", NewID: "u-marketer", ExcludeID: "RR1",
	}, now, "admin@example.com")

	if len(sets) != 1 {
		t.Fatalf("expected exactly RR2, got %v", sets)
	}
	set, ok := sets["RR2"]
	if !ok || set["position.unit_id"] != "u-marketer" {
		t.Errorf("RR2 not relinked: %v", sets)
	}
	if set["updated_by"] != "admin@example.com" {
		t.Errorf("audit fields missing: %v", set)
	}
}

func TestRelinkSetsLinkedByID(t *testing.T) {
	rows := []Row{
		{ID: "RR1", Position: PositionRef{Raw: "Маркетолог", UnitID: "u-old"}},
		{ID: "RR2", Position: PositionRef{Raw: "інша назва", UnitID: "u-old"}}, // raw differs, id matches
		{ID: "RR3", Position: PositionRef{Raw: "Маркетолог", UnitID: "u-new"}}, // already at target
		{ID: "RR4", Position: PositionRef{Raw: "Маркетолог"}},                  // unlinked → untouched in id mode
	}
	sets := relinkSets(rows, relinkReq{
		Field: "position", MatchID: "u-old", MatchRaw: "Маркетолог", NewID: "u-new", ExcludeID: "RR1",
	}, time.Now().UTC(), "admin@example.com")

	if len(sets) != 1 {
		t.Fatalf("expected exactly RR2, got %v", sets)
	}
	if sets["RR2"]["position.unit_id"] != "u-new" {
		t.Errorf("RR2 not moved to the new unit: %v", sets)
	}
}

func TestRelinkSetsExtraPositions(t *testing.T) {
	rows := []Row{
		{ID: "RR1", Position: PositionRef{Raw: "Маркетолог джун"}},
		{ID: "RR2",
			Position:       PositionRef{Raw: "CMO", UnitID: "u-cmo"},
			ExtraPositions: []PositionRef{{Raw: "щось"}, {Raw: "маркетолог  джун"}}},
	}
	sets := relinkSets(rows, relinkReq{
		Field: "position", MatchRaw: "Маркетолог джун", NewID: "u-jun",
	}, time.Now().UTC(), "admin@example.com")

	if sets["RR1"]["position.unit_id"] != "u-jun" {
		t.Errorf("main position not relinked: %v", sets)
	}
	if sets["RR2"]["extra_positions.1.unit_id"] != "u-jun" {
		t.Errorf("extra position not relinked: %v", sets)
	}
	if _, ok := sets["RR2"]["extra_positions.0.unit_id"]; ok {
		t.Errorf("non-matching extra position touched: %v", sets)
	}
	if _, ok := sets["RR2"]["position.unit_id"]; ok {
		t.Errorf("linked main position touched: %v", sets)
	}
}

func TestRowUnlinkedRolesOnly(t *testing.T) {
	cases := []struct {
		name string
		row  Row
		want bool
	}{
		{"plain text task", Row{Task: "x"}, false},
		{"named worker only", Row{Task: "x", Employee: EmployeeRef{Raw: "Хтось"}}, false},
		{"linked", Row{Position: PositionRef{Raw: "CMO", UnitID: "u"}}, false},
		{"unlinked main", Row{Position: PositionRef{Raw: "CMO"}}, true},
		{"unlinked extra", Row{Position: PositionRef{Raw: "CMO", UnitID: "u"}, ExtraPositions: []PositionRef{{Raw: "Юрист"}}}, true},
	}
	for _, c := range cases {
		if got := c.row.Unlinked(); got != c.want {
			t.Errorf("%s: Unlinked = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCleanPositions(t *testing.T) {
	main := PositionRef{Raw: "CMO", UnitID: "u-cmo"}
	got := cleanPositions(main, []PositionRef{
		{Raw: "CMO", UnitID: "u-cmo"}, {}, {Raw: " Юрист "}, {Raw: "юрист"}, {Raw: "Інша назва", UnitID: "u-cmo"},
	})
	if len(got) != 1 || got[0].Raw != "Юрист" {
		t.Errorf("cleanPositions = %+v", got)
	}
}

func TestEnrichAutoNilOrg(t *testing.T) {
	h := &MatrixHandler{}
	rows := []Row{{ID: "RR1", Position: PositionRef{UnitID: "u-x"}}}
	h.enrichAuto(context.Background(), rows) // must not panic
	if rows[0].AutoEmployees != nil {
		t.Errorf("nil org must leave rows untouched")
	}
}
