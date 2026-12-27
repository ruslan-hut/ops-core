package legacygraph

import (
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

func TestBuildGlobalCounts(t *testing.T) {
	idx := Build(fixtureInput())
	g := idx.Global

	if g.Tasks != 5 {
		t.Errorf("tasks = %d, want 5", g.Tasks)
	}
	if g.Macros != 1 || g.Processes != 2 || g.Subprocesses != 2 {
		t.Errorf("nodes = %d/%d/%d, want 1/2/2", g.Macros, g.Processes, g.Subprocesses)
	}
	if g.Positions != 2 { // PS:u-mkt + PSR:івент-менеджер
		t.Errorf("positions = %d, want 2", g.Positions)
	}
	if g.Workers != 1 {
		t.Errorf("workers = %d, want 1", g.Workers)
	}
	// DC1 + DC2 + DC3 + the unregistered matrix link.
	if g.Documents != 4 || g.RegisteredDocs != 3 || g.MatrixDocs != 2 {
		t.Errorf("documents = %d/%d/%d, want 4/3/2", g.Documents, g.RegisteredDocs, g.MatrixDocs)
	}
	if g.TasksWithDoc != 2 || g.TasksNoDoc != 3 {
		t.Errorf("tasks with/without doc = %d/%d, want 2/3", g.TasksWithDoc, g.TasksNoDoc)
	}
	if g.NoDocPct != 60 {
		t.Errorf("noDocPct = %d, want 60", g.NoDocPct)
	}
}

func TestBuildProcessAggregates(t *testing.T) {
	idx := Build(fixtureInput())

	p1 := idx.Processes["PC-P1"]
	if p1 == nil {
		t.Fatal("PC-P1 missing")
	}
	if p1.TaskTotal != 3 || p1.TasksNoDoc != 2 {
		t.Errorf("P1 tasks = %d/%d noDoc, want 3/2", p1.TaskTotal, p1.TasksNoDoc)
	}
	if p1.OwnerName != "CMO" || p1.OwnerKey != "PS:u-cmo" {
		t.Errorf("P1 owner = %q/%q", p1.OwnerName, p1.OwnerKey)
	}
	if len(p1.Positions) != 2 {
		t.Fatalf("P1 positions = %d, want 2", len(p1.Positions))
	}
	// Маркетолог holds 2 of P1's rows, Івент-менеджер 1 — desc order.
	if p1.Positions[0].Name != "Маркетолог" || p1.Positions[0].Count != 2 {
		t.Errorf("P1 top position = %+v", p1.Positions[0])
	}
	if len(p1.Docs) != 1 || p1.Docs[0].Key != "DC1" {
		t.Errorf("P1 docs = %+v", p1.Docs)
	}

	// The subprocess node aggregates its own rows too.
	s1 := idx.Processes["PC-S1"]
	if s1.TaskTotal != 3 {
		t.Errorf("S1 tasks = %d, want 3", s1.TaskTotal)
	}
}

func TestBuildCoverage(t *testing.T) {
	idx := Build(fixtureInput())
	pairs := idx.Coverage["PC-P1"]
	if len(pairs) != 2 {
		t.Fatalf("coverage pairs = %d, want 2", len(pairs))
	}
	// Zero-covered subprocess sorts first (gap severity).
	if pairs[0].SubprocessID != "PC-S2" || pairs[0].Tasks != 0 {
		t.Errorf("first pair = %+v, want zero-covered PC-S2", pairs[0])
	}
	if pairs[1].SubprocessID != "PC-S1" || pairs[1].Tasks != 3 || pairs[1].NoDoc != 2 {
		t.Errorf("second pair = %+v, want PC-S1 3/2", pairs[1])
	}
}

func TestBuildPositions(t *testing.T) {
	idx := Build(fixtureInput())

	mkt := idx.Positions["PS:u-mkt"]
	if mkt == nil {
		t.Fatal("PS:u-mkt missing")
	}
	if mkt.TaskTotal != 4 || mkt.TasksWithDoc != 2 || mkt.TasksNoDoc != 2 {
		t.Errorf("маркетолог tasks = %d (%d/%d), want 4 (2/2)", mkt.TaskTotal, mkt.TasksWithDoc, mkt.TasksNoDoc)
	}
	// Zone = processes where the position holds rows (P1 + P2); P1 has the
	// zero-covered S2.
	if len(mkt.ZeroCoverage) != 1 || mkt.ZeroCoverage[0].Key != "PC-S2" {
		t.Errorf("zero coverage = %+v, want [PC-S2]", mkt.ZeroCoverage)
	}

	// Unlinked position keeps its raw identity under a PSR: key.
	unlinked := idx.Positions["PSR:івент-менеджер"]
	if unlinked == nil {
		t.Fatal("unlinked position missing")
	}
	if unlinked.UnitID != "" || unlinked.TaskTotal != 1 {
		t.Errorf("unlinked = %+v", unlinked)
	}
}

func TestBuildDocuments(t *testing.T) {
	idx := Build(fixtureInput())

	dc1 := idx.Documents["DC1"]
	if dc1 == nil {
		t.Fatal("DC1 missing")
	}
	if dc1.Presence != PresenceBoth {
		t.Errorf("DC1 presence = %q, want both", dc1.Presence)
	}
	if dc1.TaskTotal != 1 || dc1.PositionTotal != 1 || dc1.ProcessTotal != 1 || dc1.SubprocessTotal != 1 {
		t.Errorf("DC1 counts = %d/%d/%d/%d", dc1.TaskTotal, dc1.PositionTotal, dc1.ProcessTotal, dc1.SubprocessTotal)
	}
	if len(dc1.Processes) != 1 || dc1.Processes[0].Owner != "CMO" {
		t.Errorf("DC1 processes = %+v, want owner CMO", dc1.Processes)
	}
	// Backlink from the hub document's related pages.
	if len(dc1.Backlinks) != 1 || dc1.Backlinks[0].Key != "DC2" || dc1.Backlinks[0].Origin != OriginPageLinks {
		t.Errorf("DC1 backlinks = %+v", dc1.Backlinks)
	}

	// The matrix link with no registered document is a first-class node.
	unreg := idx.Documents["LK:gdoc:UNREG123"]
	if unreg == nil {
		t.Fatal("unregistered matrix doc missing")
	}
	if unreg.Presence != PresenceMatrix || unreg.TaskTotal != 1 || unreg.Title != "Регламент виставки" {
		t.Errorf("unregistered = %+v", unreg)
	}

	// Hub's outbound edges: the registered target and the stray external.
	dc2 := idx.Documents["DC2"]
	if len(dc2.OutLinks) != 2 {
		t.Fatalf("DC2 outlinks = %d, want 2", len(dc2.OutLinks))
	}
	if dc2.OutLinks[0].Key != "DC1" || dc2.OutLinks[0].Title != "Dark Event — Регламент" {
		t.Errorf("DC2 first edge = %+v", dc2.OutLinks[0])
	}
	// The stray URL resolves to no node the index knows, so per the DocEdge
	// contract its key is empty — the server must never hand out a key its
	// own tools would reject with E-NOT-FOUND. The URL still identifies it.
	if dc2.OutLinks[1].Key != "" || dc2.OutLinks[1].URL != strayURL {
		t.Errorf("DC2 second edge = %+v, want empty key with the raw URL", dc2.OutLinks[1])
	}
	if _, ok := idx.Documents["LK:gdoc:STRAY456"]; ok {
		t.Error("stray related-pages link must not materialize a document aggregate")
	}
}

// A row with an empty position cell or unlinked (empty-id) process or
// subprocess must not become a phantom {Key:"", Name:""} entry in a
// document's impact lists.
func TestDocAggregatesSkipEmptyDimensions(t *testing.T) {
	idx := Build(fixtureInput())

	// RR3 carries the LK doc and has no subprocess at all.
	unreg := idx.Documents["LK:gdoc:UNREG123"]
	if unreg.SubprocessTotal != 0 || len(unreg.Subprocesses) != 0 {
		t.Errorf("subprocesses = %d %+v, want none", unreg.SubprocessTotal, unreg.Subprocesses)
	}
	for _, doc := range idx.Documents {
		for _, r := range doc.Positions {
			if r.Key == "" {
				t.Errorf("%s: phantom position entry %+v", doc.Key, r)
			}
		}
		for _, r := range doc.Processes {
			if r.Key == "" {
				t.Errorf("%s: phantom process entry %+v", doc.Key, r)
			}
		}
		for _, r := range doc.Subprocesses {
			if r.Key == "" {
				t.Errorf("%s: phantom subprocess entry %+v", doc.Key, r)
			}
		}
	}
}

// Unlinked rows keep their denormalized names in the position's groups, and
// two different unlinked processes stay two groups instead of merging into
// one anonymous bucket.
func TestPositionGroupsKeepUnlinkedNames(t *testing.T) {
	in := fixtureInput()
	base := in.Rows[0]
	base.ID, base.Order, base.Task = "RR7", 7, "Задача без прив'язки один"
	base.ProcessID, base.ProcessName = "", "Продажі"
	base.SubprocessID, base.SubprocessName = "", ""
	base.Regulations = nil
	in.Rows = append(in.Rows, base)
	base.ID, base.Order, base.Task = "RR8", 8, "Задача без прив'язки два"
	base.ProcessName = "Фінанси"
	in.Rows = append(in.Rows, base)
	idx := Build(in)

	pos := idx.Positions["PS:u-mkt"]
	names := map[string]bool{}
	for _, g := range pos.Groups {
		names[g.ProcessName+"|"+g.SubprocessName] = true
	}
	if !names["Продажі|"] || !names["Фінанси|"] {
		t.Errorf("unlinked groups merged or lost their names: %+v", pos.Groups)
	}
	// RR5's subprocess is unlinked but named — the name must survive.
	found := false
	for _, g := range pos.Groups {
		if g.ProcessID == "PC-P2" && g.SubprocessName == "Бронювання локації" && g.SubprocessID == "" {
			found = true
		}
	}
	if !found {
		t.Errorf("RR5's denormalized subprocess name lost: %+v", pos.Groups)
	}
}

// A catalog re-parent moves a subprocess to another process while the
// matrix rows keep the old process_id (no row fix-up exists). Coverage is
// keyed by subprocess alone so those rows must stay counted under the new
// parent instead of producing a false zero coverage.
func TestCoverageSurvivesReparent(t *testing.T) {
	in := fixtureInput()
	for i, n := range in.Nodes {
		if n.ID == "PC-S1" {
			in.Nodes[i].ParentID = "PC-P2" // re-parent; rows still say PC-P1
		}
	}
	idx := Build(in)

	var s1 CoveragePair
	for _, p := range idx.Coverage["PC-P2"] {
		if p.SubprocessID == "PC-S1" {
			s1 = p
		}
	}
	if s1.Tasks != 3 || s1.NoDoc != 2 {
		t.Errorf("re-parented coverage = %+v, want 3 tasks / 2 noDoc", s1)
	}
	for _, id := range idx.DefectsBy["PC-S1"] {
		if d := idx.defectByID[id]; d != nil && d.Class == DefectZeroCoverage {
			t.Error("false zero_coverage defect on a subprocess that has rows")
		}
	}
}

// A zero-covered subprocess shared by several parents (extraParentIds) is
// one defect and one zero-coverage entry, not one per parent.
func TestSharedSubprocessNoDuplicates(t *testing.T) {
	in := fixtureInput()
	in.Nodes = append(in.Nodes, in.Nodes[0])
	shared := &in.Nodes[len(in.Nodes)-1]
	shared.ID, shared.Kind, shared.Name = "PC-S3", responsibility.KindSubprocess, "Спільний підпроцес"
	shared.ParentID, shared.ExtraParentIDs = "PC-P1", []string{"PC-P2"}
	idx := Build(in)

	ids := idx.DefectsBy["PC-S3"]
	if len(ids) != 1 {
		t.Fatalf("DefectsBy[PC-S3] = %v, want exactly one id", ids)
	}
	count := 0
	for _, d := range idx.Defects {
		if d.SubjectKey == "PC-S3" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("registry holds the shared-subprocess defect %d times", count)
	}
	// The position covering both parents lists the subprocess once.
	pos := idx.Positions["PS:u-mkt"]
	seen := 0
	for _, z := range pos.ZeroCoverage {
		if z.Key == "PC-S3" {
			seen++
		}
	}
	if seen != 1 {
		t.Errorf("position zero coverage lists PC-S3 %d times, want 1", seen)
	}
}

// An imported portal document links to the OpsCore viewer; a link-only or
// unregistered page links to its external (Notion/Google) source.
func TestDocumentRecommendedLink(t *testing.T) {
	idx := Build(fixtureInput())

	// DC1 is an imported Notion doc → OpsCore in-app viewer, not Notion.
	dc1 := idx.Documents["DC1"]
	if !dc1.InOpsCore || dc1.Link != "https://ops.example.com/wiki/doc/DC1" {
		t.Errorf("DC1 link = %q (inOpsCore=%v), want the OpsCore viewer", dc1.Link, dc1.InOpsCore)
	}

	// The unregistered matrix link has no in-app content → its source URL.
	unreg := idx.Documents["LK:gdoc:UNREG123"]
	if unreg.InOpsCore || unreg.Link != gdocURL {
		t.Errorf("unregistered link = %q (inOpsCore=%v), want the source URL", unreg.Link, unreg.InOpsCore)
	}

	// The task carrying DC1 propagates the OpsCore link.
	r1 := idx.Tasks["RR1"]
	if len(r1.Docs) != 1 || !r1.Docs[0].InOpsCore || r1.Docs[0].Link != "https://ops.example.com/wiki/doc/DC1" {
		t.Errorf("RR1 doc link = %+v, want the OpsCore viewer", r1.Docs)
	}
}

// With no base URL configured the in-app link can't be absolute, so even an
// imported doc falls back to its source URL.
func TestDocumentLinkNoBaseFallsBackToSource(t *testing.T) {
	in := fixtureInput()
	in.BaseURL = ""
	idx := Build(in)
	dc1 := idx.Documents["DC1"]
	if dc1.InOpsCore || dc1.Link != notionURL {
		t.Errorf("no-base DC1 link = %q (inOpsCore=%v), want the source URL", dc1.Link, dc1.InOpsCore)
	}
}

// Same input twice → byte-identical defect registry, including order.
// The zero_coverage pass iterates a map and must sort before emitting.
func TestDefectRegistryDeterminism(t *testing.T) {
	a := Build(fixtureInput())
	b := Build(fixtureInput())
	if len(a.Defects) != len(b.Defects) {
		t.Fatalf("defect counts differ: %d vs %d", len(a.Defects), len(b.Defects))
	}
	for i := range a.Defects {
		if a.Defects[i] != b.Defects[i] {
			t.Fatalf("defect order differs at %d: %+v vs %+v", i, a.Defects[i], b.Defects[i])
		}
	}
}

func TestBuildTaskEntries(t *testing.T) {
	idx := Build(fixtureInput())

	r1 := idx.Tasks["RR1"]
	if r1.WorkerName != "Ксенія Артеменко" || r1.WorkerEmail != "ksenia@example.com" {
		t.Errorf("RR1 worker = %q/%q", r1.WorkerName, r1.WorkerEmail)
	}
	if r1.ProcessOwner != "CMO" {
		t.Errorf("RR1 process owner = %q, want CMO", r1.ProcessOwner)
	}
	if len(r1.Docs) != 1 || r1.Docs[0].Key != "DC1" || r1.Docs[0].Field != "regulations" {
		t.Errorf("RR1 docs = %+v", r1.Docs)
	}
	// The registered title wins over the sheet label.
	if r1.Docs[0].Title != "Dark Event — Регламент" {
		t.Errorf("RR1 doc title = %q", r1.Docs[0].Title)
	}

	r2 := idx.Tasks["RR2"]
	if r2.HasDoc || r2.WorkerName != "" {
		t.Errorf("RR2 = %+v, want no doc and no invented worker", r2)
	}
}

func TestChecksumDeterminism(t *testing.T) {
	a := Build(fixtureInput())
	b := Build(fixtureInput())
	if a.Checksum != b.Checksum {
		t.Errorf("same input, different checksums: %s vs %s", a.Checksum, b.Checksum)
	}

	in := fixtureInput()
	in.Rows[0].UpdatedAt = time.Date(2026, 8, 21, 13, 0, 0, 0, time.UTC)
	c := Build(in)
	if c.Checksum == a.Checksum {
		t.Error("changed input kept the same checksum")
	}
	// Version embeds the checksum prefix.
	if len(c.Version) == 0 || c.Version == a.Version {
		t.Errorf("version did not change: %q", c.Version)
	}
}

func TestWikiDocRouteResolution(t *testing.T) {
	in := fixtureInput()
	// A row attaching a portal document via the in-app /wiki/doc route.
	in.Rows = append(in.Rows, fixtureInput().Rows[0])
	in.Rows[len(in.Rows)-1].ID = "RR6"
	in.Rows[len(in.Rows)-1].Task = "Задача з вікі-вкладенням"
	in.Rows[len(in.Rows)-1].Regulations = []string{"[Онбординг хаб](" + wikiDocURL + ")"}
	idx := Build(in)

	entry := idx.Tasks["RR6"]
	if len(entry.Docs) != 1 || entry.Docs[0].Key != "DC2" {
		t.Fatalf("wiki attachment resolved to %+v, want DC2", entry.Docs)
	}
	if idx.Documents["DC2"].Presence != PresenceBoth {
		t.Errorf("DC2 presence = %q, want both", idx.Documents["DC2"].Presence)
	}
}

func TestBuildTaskIDs(t *testing.T) {
	idx := Build(fixtureInput())

	pos := idx.Positions["PS:u-mkt"]
	if got, want := strings.Join(pos.TaskIDs, ","), "RR1,RR3,RR4,RR5"; got != want {
		t.Errorf("position TaskIDs = %s, want %s", got, want)
	}
	w := idx.Workers["WK:ksenia@example.com"]
	if got, want := strings.Join(w.TaskIDs, ","), "RR1"; got != want {
		t.Errorf("worker TaskIDs = %s, want %s", got, want)
	}

	// A co-assignment via ExtraEmployees lands on the worker's task list too.
	in := fixtureInput()
	in.Rows[2].ExtraEmployees = []responsibility.EmployeeRef{
		{Raw: "Ксенія Артеменко", Email: "ksenia@example.com"},
	}
	w = Build(in).Workers["WK:ksenia@example.com"]
	if got, want := strings.Join(w.TaskIDs, ","), "RR1,RR3"; got != want {
		t.Errorf("worker TaskIDs with co-assignment = %s, want %s", got, want)
	}
}
