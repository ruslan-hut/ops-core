package responsibility

import (
	"context"
	"slices"
	"testing"
)

// fakeOrg satisfies OrgInfo without a tree: names maps unit id → position
// name, holders maps unit id → current occupants.
type fakeOrg struct {
	names   map[string]string
	holders map[string][]Holder
}

func (f fakeOrg) PositionName(id string) string { return f.names[id] }
func (f fakeOrg) PositionHolders(_ context.Context, id string) []Holder {
	return f.holders[id]
}

func testNodes() []Node {
	return []Node{
		{ID: "PCm1", Kind: KindMacro, Name: "Управление продуктом", Owner: PositionRef{Raw: "CPO", UnitID: "u-cpo"}, Order: 0},
		{ID: "PCp1", Kind: KindProcess, ParentID: "PCm1", Name: "Разработка нового продукта", Owner: PositionRef{Raw: "CPO", UnitID: "u-cpo"}, Order: 1},
		{ID: "PCs1", Kind: KindSubprocess, ParentID: "PCp1", Name: "Анализ рынка", Order: 2},
		{ID: "PCs2", Kind: KindSubprocess, ParentID: "PCp1", Name: "Создание карточки", Order: 3},
		{ID: "PCp2", Kind: KindProcess, ParentID: "PCm1", Name: "Ціноутворення", Owner: PositionRef{Raw: "CFO"}, Order: 4},
		{ID: "PCm2", Kind: KindMacro, Name: "Управление брендом", Owner: PositionRef{Raw: "CMO", UnitID: "u-unknown"}, Order: 5},
	}
}

func TestComputeMap(t *testing.T) {
	org := fakeOrg{
		names:   map[string]string{"u-cpo": "Chief Product Officer"},
		holders: map[string][]Holder{"u-cpo": {{Name: "Ксенія Артеменко", Email: "ksenia@example.com"}}},
	}
	m := computeMap(context.Background(), testNodes(), org)

	macro, ok := m.Macros["Управление продуктом"]
	if !ok {
		t.Fatalf("macro missing; got %v", m.Macros)
	}
	// Linked owner renders the live position name, not the raw code.
	if macro.Owner != "Chief Product Officer" {
		t.Errorf("macro owner = %q, want live position name", macro.Owner)
	}
	if len(macro.Processes) != 2 {
		t.Fatalf("processes = %d, want 2", len(macro.Processes))
	}
	p := macro.Processes[0]
	if p.Name != "Разработка нового продукта" || p.OwnerRaw != "CPO" {
		t.Errorf("unexpected first process %+v", p)
	}
	if !slices.Equal(p.Subprocesses, []string{"Анализ рынка", "Создание карточки"}) {
		t.Errorf("subprocesses = %v", p.Subprocesses)
	}
	// Unlinked owner falls back to the raw sheet text.
	if macro.Processes[1].Owner != "CFO" {
		t.Errorf("unlinked owner = %q, want raw CFO", macro.Processes[1].Owner)
	}
	// Unknown unit id also falls back to raw.
	if m.Macros["Управление брендом"].Owner != "CMO" {
		t.Errorf("unknown-unit owner = %q, want raw CMO", m.Macros["Управление брендом"].Owner)
	}
	// Roles: distinct labels in first-seen order.
	if !slices.Equal(m.Roles, []string{"Chief Product Officer", "CFO", "CMO"}) {
		t.Errorf("roles = %v", m.Roles)
	}
	// Glossary only carries linked owners with a resolvable holder.
	if len(m.Glossary) != 1 {
		t.Fatalf("glossary = %v, want single entry", m.Glossary)
	}
	entry, _ := m.Glossary["Chief Product Officer"].(map[string]any)
	if entry["name"] != "Ксенія Артеменко" || entry["email"] != "ksenia@example.com" {
		t.Errorf("glossary entry = %v", entry)
	}
}

func TestComputeMapNilOrg(t *testing.T) {
	m := computeMap(context.Background(), testNodes(), nil)
	if m.Macros["Управление продуктом"].Owner != "CPO" {
		t.Errorf("owner without org info = %q, want raw", m.Macros["Управление продуктом"].Owner)
	}
	if m.Glossary != nil {
		t.Errorf("glossary should be empty without org info, got %v", m.Glossary)
	}
}

func TestNormName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  Управление   Ассортиментом ", "управление ассортиментом"},
		{"Кер. відділу закупок", "кер. відділу закупок"},
		{"учёт", "учет"},
		{"об\u02BCєкт", "об'єкт"},         // modifier apostrophe folded
		{"\uFEFF" + "Процесс", "процесс"}, // BOM stripped
		{"два\u00A0слова", "два слова"},   // NBSP folded to a space
		{"два\u202Fслова", "два слова"},   // narrow NBSP likewise
		{"", ""},
	}
	for _, c := range cases {
		if got := normName(c.in); got != c.want {
			t.Errorf("normName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
