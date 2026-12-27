package wikigraph

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// mapIndex is a hand-built index: two macros, three processes (one with no
// macro), subprocesses shared between processes, tasks, positions in two
// 1C units, documents in directions, a concept and a defect.
func mapIndex() *Index {
	x := &Index{
		Version: "v1-test",
		Macros:  map[string]Ref{"M1": {Key: "M1", Name: "Маркетинг"}, "M2": {Key: "M2", Name: "Виробництво"}},
		Procs: map[string]*ProcAgg{
			"P1": {ID: "P1", Name: "Івенти", ParentIDs: []string{"M1"}, SubIDs: []string{"S1", "S2"}, OwnerSet: true, OwnerKey: "PS:pos-cmo"},
			"P2": {ID: "P2", Name: "Контент", ParentIDs: []string{"M1"}, SubIDs: []string{"S2"}},
			"P3": {ID: "P3", Name: "Сироти"},
		},
		Subs: map[string]*SubAgg{
			"S1": {ID: "S1", Name: "Логістика", ProcIDs: []string{"P1"}},
			"S2": {ID: "S2", Name: "Бриф", ProcIDs: []string{"P2", "P1"}},
		},
		Tasks: map[string]*TaskAgg{
			"T1": {Key: "T1", Name: "Забронювати", Procs: []Ref{{Key: "P1"}}, Subs: []Ref{{Key: "S1"}}, PositionKey: "PS:pos-mkt", EmployeeKey: "WK:a@x", PositionKeys: []string{"PS:pos-mkt"}, EmployeeKeys: []string{"WK:a@x"},
				Docs: []DocLink{{Key: "D1", Class: graph.ClassDescribes}}},
			"T2": {Key: "T2", Name: "Бриф", Procs: []Ref{{Key: "P1"}, {Key: "P2"}}, Subs: []Ref{{Key: "S1"}, {Key: "S2"}}, PositionKey: "PS:pos-mkt", PositionKeys: []string{"PS:pos-mkt"}},
			"T3": {Key: "T3", Name: "Лише процес", Procs: []Ref{{Key: "P3"}}, PositionKey: "PSR:nobody", PositionKeys: []string{"PSR:nobody"}},
			"T4": {Key: "T4", Name: "Нічий", Docs: []DocLink{{Key: "D2", Class: graph.ClassTool}}},
		},
		Positions: map[string]*PosAgg{
			"PS:pos-mkt": {Key: "PS:pos-mkt", Name: "Маркетолог", UnitID: "pos-mkt", ByProc: []Counted{{Key: "P1", Count: 2}}},
			"PS:pos-cmo": {Key: "PS:pos-cmo", Name: "CMO", UnitID: "pos-cmo"},
			"PSR:nobody": {Key: "PSR:nobody", Name: "Хтось"},
		},
		Employees: map[string]*EmpAgg{"WK:a@x": {Key: "WK:a@x", Name: "Артеменко", PositionKeys: []string{"PS:pos-mkt"}, TaskKeys: []string{"T1"}}},
		Docs: map[string]*DocAgg{
			"D1": {ID: "D1", Title: "Регламент івентів", Subs: []Counted{{Key: "S1", Count: 1}}, Procs: []Counted{{Key: "P1", Count: 1}},
				Positions: []Counted{{Key: "PS:pos-mkt", Count: 1}}, DirKeys: []string{"DIR1"}, CatSect: "Регламенти", Defines: []string{"C1"}},
			"D2": {ID: "D2", Title: "Шаблон", CatSect: "Шаблони"},
		},
		Concepts: map[string]*ConcAgg{"C1": {ID: "C1", Name: "Івент", DefinedBy: []string{"D1"}}},
		Dirs:     map[string]*DirAgg{"DIR1": {ID: "DIR1", Name: "Маркетинг", Docs: []string{"D1"}}},
		Defects:  map[string]*graph.Defect{"DF1": {Key: "no_doc", Text: "немає документа", Tasks: []string{"T4"}}},
	}
	return x
}

// fakeOrg: department dep-mkt holds unit sub-smm; positions sit in them.
type fakeOrg map[string]string // unit → container ("" root = itself)

func (f fakeOrg) ContainerOf(id string) string {
	p, ok := f[id]
	if !ok {
		return ""
	}
	if p == "" {
		return id
	}
	return p
}
func (f fakeOrg) UnitName(id string) string { return "unit " + id }

var testOrg = fakeOrg{"dep-mkt": "", "sub-smm": "dep-mkt", "pos-cmo": "dep-mkt", "pos-mkt": "sub-smm"}

func clusterOf(t *testing.T, m MapResult, key string) MapCluster {
	t.Helper()
	for _, n := range m.Nodes {
		if n.Key == key {
			return m.Clusters[n.C]
		}
	}
	t.Fatalf("no node %s", key)
	return MapCluster{}
}

func nodeOf(m MapResult, key string) MapNode {
	for _, n := range m.Nodes {
		if n.Key == key {
			return n
		}
	}
	return MapNode{}
}

func TestMapByProcess(t *testing.T) {
	m := BuildMap(mapIndex(), nil, MapByProcess, false)
	for key, want := range map[string]string{
		"P1": "p:P1", "P3": "p:P3",
		"S1":         "s:S1",
		"S2":         "s:S2", // under P1: «Івенти» sorts before «Контент»
		"T1":         "s:S1",
		"T2":         "s:S2", // «Бриф» before «Логістика»
		"T3":         "p:P3", // no subprocess → its process
		"PS:pos-mkt": "p:P1", "WK:a@x": "p:P1",
		"D1": "s:S1", "C1": "s:S1",
	} {
		if got := clusterOf(t, m, key).ID; got != want {
			t.Errorf("%s in %s, want %s", key, got, want)
		}
	}
	if got := m.Clusters[clusterOf(t, m, "S2").Parent].ID; got != "p:P1" {
		t.Errorf("S2 under %s, want p:P1", got)
	}
	if nodeOf(m, "T2").Alt != 1 || nodeOf(m, "S2").Alt != 1 {
		t.Errorf("alt T2=%d S2=%d", nodeOf(m, "T2").Alt, nodeOf(m, "S2").Alt)
	}
	if p3 := clusterOf(t, m, "P3"); p3.Parent != -1 {
		t.Errorf("P3 has no macro, should be top-level: %+v", p3)
	}
	// T4 links only D2, D2 links only T4: nothing to vote → unassigned.
	if c := clusterOf(t, m, "T4"); c.Kind != ClusterUnassigned {
		t.Errorf("T4 in %+v", c)
	}
	// Direction DIR1 takes D1's cluster by vote.
	if got := clusterOf(t, m, "DIR1").ID; got != "s:S1" {
		t.Errorf("DIR1 in %s", got)
	}
	// Defects stay out unless asked.
	for _, n := range m.Nodes {
		if n.Kind == TypeDefect {
			t.Errorf("defect %s present", n.Key)
		}
	}
	// Sizes roll up: macro M1 holds everything placed under P1 and P2.
	total := 0
	for _, c := range m.Clusters {
		if c.Parent < 0 {
			total += c.Size
		}
	}
	if total != len(m.Nodes) {
		t.Errorf("top-level sizes %d, nodes %d", total, len(m.Nodes))
	}
}

func TestMapByOrg(t *testing.T) {
	m := BuildMap(mapIndex(), testOrg, MapByOrg, false)
	for key, want := range map[string]string{
		"PS:pos-mkt": "u:sub-smm", "PS:pos-cmo": "u:dep-mkt",
		"T1": "u:sub-smm", "WK:a@x": "u:sub-smm",
		"P1": "u:dep-mkt", // owner CMO
		"D1": "u:sub-smm",
	} {
		if got := clusterOf(t, m, key).ID; got != want {
			t.Errorf("%s in %s, want %s", key, got, want)
		}
	}
	smm := clusterOf(t, m, "T1")
	if smm.Level != 1 || m.Clusters[smm.Parent].ID != "u:dep-mkt" || smm.Name != "unit sub-smm" {
		t.Errorf("sub-smm cluster %+v", smm)
	}
	// An unlinked position and its task: unassigned (T3 has no other tie).
	if c := clusterOf(t, m, "PSR:nobody"); c.Kind != ClusterUnassigned {
		t.Errorf("PSR:nobody in %+v", c)
	}
	// Without an org lookup nothing is placed by the rules.
	m = BuildMap(mapIndex(), nil, MapByOrg, false)
	if c := clusterOf(t, m, "PS:pos-mkt"); c.Kind != ClusterUnassigned {
		t.Errorf("no org: %+v", c)
	}
}

func TestMapByDirection(t *testing.T) {
	m := BuildMap(mapIndex(), nil, MapByDirection, false)
	d1 := clusterOf(t, m, "D1")
	if d1.Kind != ClusterSection || d1.Name != "Регламенти" || m.Clusters[d1.Parent].ID != "d:DIR1" {
		t.Errorf("D1 in %+v", d1)
	}
	d2 := clusterOf(t, m, "D2")
	if d2.Kind != ClusterSection || m.Clusters[d2.Parent].Kind != ClusterUnassigned {
		t.Errorf("D2 in %+v", d2)
	}
	if got := clusterOf(t, m, "DIR1").ID; got != "d:DIR1" {
		t.Errorf("DIR1 in %s", got)
	}
	// T1 follows its document, T4 follows D2.
	if clusterOf(t, m, "T1").ID != d1.ID || clusterOf(t, m, "T4").ID != d2.ID {
		t.Errorf("tasks did not follow their documents")
	}
}

func TestMapNoneAndDefects(t *testing.T) {
	m := BuildMap(mapIndex(), nil, MapByNone, true)
	if len(m.Clusters) != 1 || m.Clusters[0].Kind != ClusterAll || m.Clusters[0].Size != len(m.Nodes) {
		t.Fatalf("clusters %+v", m.Clusters)
	}
	found := false
	for _, e := range m.Edges {
		if m.Rels[e[2]] == "defect" {
			found = true
		}
	}
	if !found || m.Clusters[0].ByKind[TypeDefect] != 1 {
		t.Errorf("defect missing: %v", m.Clusters[0].ByKind)
	}
}

func TestMapEdges(t *testing.T) {
	m := BuildMap(mapIndex(), nil, MapByNone, false)
	idx := map[string]int{}
	for i, n := range m.Nodes {
		idx[n.Key] = i
	}
	has := func(r, from, to, class string) bool {
		for _, e := range m.Edges {
			c := ""
			if e[3] >= 0 {
				c = m.Classes[e[3]]
			}
			if m.Rels[e[2]] == r && e[0] == idx[from] && e[1] == idx[to] && c == class {
				return true
			}
		}
		return false
	}
	for _, c := range [][4]string{
		{"sub_of", "S2", "P2", ""}, {"owner", "P1", "PS:pos-cmo", ""}, {"in_sub", "T1", "S1", ""},
		{"exec", "T1", "PS:pos-mkt", ""}, {"does", "T1", "WK:a@x", ""}, {"holds", "WK:a@x", "PS:pos-mkt", ""},
		{graph.EdgeReg, "D1", "T1", graph.ClassDescribes}, {graph.EdgeDefines, "D1", "C1", ""}, {graph.EdgeInDir, "D1", "DIR1", ""},
	} {
		if !has(c[0], c[1], c[2], c[3]) {
			t.Errorf("missing edge %v", c)
		}
	}
}

func TestMapDeterministic(t *testing.T) {
	for _, by := range []string{MapByProcess, MapByOrg, MapByDirection, MapByNone} {
		a, _ := json.Marshal(BuildMap(mapIndex(), testOrg, by, true))
		for i := 0; i < 5; i++ {
			b, _ := json.Marshal(BuildMap(mapIndex(), testOrg, by, true))
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("%s: output differs between runs", by)
			}
		}
	}
}

// The org lookup may report a cycle-broken or deep chain; the walk is capped.
func TestMapOrgDeepChain(t *testing.T) {
	org := fakeOrg{"pos-mkt": "u0"}
	for i := 0; i < 20; i++ {
		org[unitN(i)] = unitN(i + 1)
	}
	org[unitN(20)] = ""
	m := BuildMap(mapIndex(), org, MapByOrg, false)
	if c := clusterOf(t, m, "PS:pos-mkt"); c.Level > maxOrgDepth+1 {
		t.Errorf("chain not capped: level %d", c.Level)
	}
}

func unitN(i int) string { return "u" + string(rune('a'+i)) }

func TestMapMiniGraph(t *testing.T) {
	idx := Build(miniInput(t))
	for _, by := range []string{MapByProcess, MapByDirection, MapByNone} {
		m := BuildMap(idx, nil, by, false)
		if len(m.Nodes) == 0 {
			t.Fatalf("%s: no nodes", by)
		}
		for _, n := range m.Nodes {
			if n.C < 0 || n.C >= len(m.Clusters) {
				t.Fatalf("%s: node %s cluster %d", by, n.Key, n.C)
			}
		}
	}
}

// A wrapper with no node of its own and one child cluster is dropped:
// a single macro over every process must not be the whole top level.
func TestMapCollapsesSingleChildWrappers(t *testing.T) {
	x := mapIndex()
	x.Macros = map[string]Ref{"M0": {Key: "M0", Name: "Імпорт графа"}}
	x.Procs["P1"].ParentIDs = []string{"M0"}
	x.Procs["P2"].ParentIDs = []string{"M0"}
	x.Procs["P3"].ParentIDs = []string{"M0"}
	m := BuildMap(x, nil, MapByProcess, false)
	for _, c := range m.Clusters {
		if c.Kind == ClusterMacro {
			t.Fatalf("wrapper macro kept: %+v", c)
		}
	}
	p1 := clusterOf(t, m, "P1")
	if p1.Parent != -1 || p1.Level != 0 {
		t.Errorf("P1 not promoted: %+v", p1)
	}
	if s1 := clusterOf(t, m, "S1"); s1.Level != 1 || m.Clusters[s1.Parent].ID != "p:P1" {
		t.Errorf("S1 %+v", s1)
	}
	// Two macros with members each stay.
	m = BuildMap(mapIndex(), nil, MapByProcess, false)
	if c := clusterOf(t, m, "P1"); c.Parent < 0 || m.Clusters[c.Parent].Kind != ClusterMacro {
		t.Errorf("macro M1 dropped: %+v", c)
	}
}

type stampedOrg struct{ fakeOrg }

func (stampedOrg) BuiltAt() time.Time { return t0 }

func TestMapHandler(t *testing.T) {
	h := NewHandler(staticService(mapIndex(), nil), nil)
	get := func(url, inm string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		rec := httptest.NewRecorder()
		h.Map(rec, req)
		return rec
	}
	if rec := get("/graph/map?by=bogus", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bogus by: %d", rec.Code)
	}
	if rec := get("/graph/map?by=org", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("org without lookup: %d", rec.Code)
	}
	rec := get("/graph/map", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("default: %d %s", rec.Code, rec.Body)
	}
	var m MapResult
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m.By != MapByProcess || len(m.Nodes) == 0 {
		t.Fatalf("body: %v %+v", err, m.By)
	}
	etag := rec.Header().Get("ETag")
	gz := etag[:len(etag)-1] + `-gzip"`
	for _, inm := range []string{etag, gz, `W/` + etag, `"other", ` + gz} {
		if rec := get("/graph/map?by=process", inm); rec.Code != http.StatusNotModified {
			t.Errorf("If-None-Match %s: %d", inm, rec.Code)
		}
	}
	if rec := get("/graph/map?by=direction", etag); rec.Code != http.StatusOK {
		t.Errorf("other grouping matched the etag")
	}
	h.WithOrg(stampedOrg{testOrg})
	if rec := get("/graph/map?by=org", ""); rec.Code != http.StatusOK {
		t.Errorf("org: %d", rec.Code)
	}
}
