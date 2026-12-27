package responsibility

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)

func catalogFixture() []Node {
	return []Node{
		{ID: "PCm1", Kind: KindMacro, Name: "Управление продуктом", Order: 0},
		{ID: "PCp1", Kind: KindProcess, ParentID: "PCm1", Name: "Разработка продукта", Order: 1},
		{ID: "PCs1", Kind: KindSubprocess, ParentID: "PCp1", Name: "Анализ рынка", Order: 2},
	}
}

func TestPlanCatalogImportMergePreservesIDs(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом", Owner: PositionRef{Raw: "CPO", UnitID: "u-cpo"}},
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "разработка ПРОДУКТА"}, // case drift — same merge key
		{Key: 2, Kind: KindSubprocess, ParentKey: 1, Name: "Новый подпроцесс"},
	}
	plan := planCatalogImport(catalogFixture(), incoming, ModeMerge, t0, "admin@x")
	if plan.Inserted != 1 || plan.Updated != 2 {
		t.Fatalf("inserted/updated = %d/%d, want 1/2", plan.Inserted, plan.Updated)
	}
	byName := map[string]Node{}
	for _, n := range plan.Upserts {
		byName[n.Name] = n
	}
	// Existing macro keeps its id and takes the incoming owner.
	m := byName["Управление продуктом"]
	if m.ID != "PCm1" || m.Owner.UnitID != "u-cpo" {
		t.Errorf("macro = %+v", m)
	}
	// The renamed-in-case process keeps its id, takes the sheet's casing.
	p := byName["разработка ПРОДУКТА"]
	if p.ID != "PCp1" || p.ParentID != "PCm1" {
		t.Errorf("process = %+v", p)
	}
	sub := byName["Новый подпроцесс"]
	if sub.ID == "" || sub.ParentID != "PCp1" || sub.Source != SourceImport {
		t.Errorf("subprocess = %+v", sub)
	}
	// Merge mode keeps untouched nodes alive: PCs1 must be in KeepIDs.
	if !containsStr(plan.KeepIDs, "PCs1") {
		t.Errorf("merge KeepIDs must include untouched PCs1: %v", plan.KeepIDs)
	}
}

func TestPlanCatalogImportReplaceDropsMissing(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом"},
	}
	plan := planCatalogImport(catalogFixture(), incoming, ModeReplace, t0, "admin@x")
	if containsStr(plan.KeepIDs, "PCp1") || containsStr(plan.KeepIDs, "PCs1") {
		t.Errorf("replace KeepIDs must not include unselected nodes: %v", plan.KeepIDs)
	}
	if !containsStr(plan.KeepIDs, "PCm1") {
		t.Errorf("selected macro must be kept: %v", plan.KeepIDs)
	}
}

func TestPlanCatalogImportSharedProcessAcrossMacros(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Маркетинг"},
		{Key: 1, Kind: KindMacro, ParentKey: -1, Name: "Продажи"},
		{Key: 2, Kind: KindProcess, ParentKey: 0, Name: "Работа с подрядчиками"},
		{Key: 3, Kind: KindProcess, ParentKey: 1, Name: "Работа с подрядчиками"},
		{Key: 4, Kind: KindSubprocess, ParentKey: 2, Name: "Поиск"},
		{Key: 5, Kind: KindSubprocess, ParentKey: 3, Name: "Поиск"},
	}
	plan := planCatalogImport(nil, incoming, ModeMerge, t0, "admin@x")
	// Two macros, ONE shared process, ONE subprocess — not two of each.
	if len(plan.Upserts) != 4 {
		t.Fatalf("upserts = %+v", plan.Upserts)
	}
	var proc, m1, m2 Node
	subs := 0
	for _, n := range plan.Upserts {
		switch {
		case n.Kind == KindProcess:
			proc = n
		case n.Kind == KindSubprocess:
			subs++
		case n.Name == "Маркетинг":
			m1 = n
		case n.Name == "Продажи":
			m2 = n
		}
	}
	if proc.ParentID != m1.ID || len(proc.ExtraParentIDs) != 1 || proc.ExtraParentIDs[0] != m2.ID {
		t.Errorf("shared process parents = %q/%v, want %q + [%q]", proc.ParentID, proc.ExtraParentIDs, m1.ID, m2.ID)
	}
	if subs != 1 {
		t.Errorf("subprocess count = %d, want 1 (deduped under the shared process)", subs)
	}
}

func TestPlanCatalogImportAttachesExistingProcessToNewMacro(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Новый макро"},
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "Разработка продукта"},
	}
	plan := planCatalogImport(catalogFixture(), incoming, ModeMerge, t0, "admin@x")
	var proc Node
	for _, n := range plan.Upserts {
		if n.Kind == KindProcess {
			proc = n
		}
	}
	if proc.ID != "PCp1" {
		t.Fatalf("existing process must keep its id: %+v", proc)
	}
	if proc.ParentID != "PCm1" || len(proc.ExtraParentIDs) != 1 {
		t.Errorf("parents = %q/%v — the new macro must attach as an extra parent", proc.ParentID, proc.ExtraParentIDs)
	}
}

func TestPlanCatalogImportExplicitMergeTarget(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом"},
		// Renamed in the sheet — no name match; the wizard picked PCp1/PCs1.
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "Создание продукта", NodeID: "PCp1"},
		{Key: 2, Kind: KindSubprocess, ParentKey: 1, Name: "Исследование рынка", NodeID: "PCs1"},
	}
	plan := planCatalogImport(catalogFixture(), incoming, ModeMerge, t0, "admin@x")
	if plan.Inserted != 0 || plan.Updated != 3 {
		t.Fatalf("inserted/updated = %d/%d, want 0/3", plan.Inserted, plan.Updated)
	}
	byID := map[string]Node{}
	for _, n := range plan.Upserts {
		byID[n.ID] = n
	}
	if p := byID["PCp1"]; p.Name != "Создание продукта" || p.ParentID != "PCm1" {
		t.Errorf("merged process must keep its id and take the sheet name: %+v", p)
	}
	if s := byID["PCs1"]; s.Name != "Исследование рынка" || s.ParentID != "PCp1" {
		t.Errorf("merged subprocess = %+v", s)
	}
	// Both merges renamed their node — the handler must propagate.
	if len(plan.Renamed) != 2 {
		t.Errorf("renamed = %+v, want the merged process and subprocess", plan.Renamed)
	}
}

func TestPlanCatalogImportMergeTargetFallsBack(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом"},
		// Unknown id and wrong-kind id both fall back to the merge key.
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "Новый процесс", NodeID: "PC-bogus"},
		{Key: 2, Kind: KindProcess, ParentKey: 0, Name: "Ещё процесс", NodeID: "PCm1"},
	}
	plan := planCatalogImport(catalogFixture(), incoming, ModeMerge, t0, "admin@x")
	if plan.Inserted != 2 {
		t.Fatalf("both bad-target processes must insert as new: %+v", plan)
	}
	for _, n := range plan.Upserts {
		if n.Kind == KindProcess && (n.ID == "PCp1" || n.ID == "PCm1") {
			t.Errorf("bad merge target must not capture an existing id: %+v", n)
		}
	}
}

func TestPlanCatalogImportMergeTargetDeduped(t *testing.T) {
	// A name match and a merge pick land on the same existing node — one
	// upsert, parents unioned.
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом"},
		{Key: 1, Kind: KindMacro, ParentKey: -1, Name: "Маркетинг"},
		{Key: 2, Kind: KindProcess, ParentKey: 0, Name: "Разработка продукта"},
		{Key: 3, Kind: KindProcess, ParentKey: 1, Name: "Разработка", NodeID: "PCp1"},
	}
	plan := planCatalogImport(catalogFixture(), incoming, ModeMerge, t0, "admin@x")
	var procs []Node
	for _, n := range plan.Upserts {
		if n.Kind == KindProcess {
			procs = append(procs, n)
		}
	}
	if len(procs) != 1 || procs[0].ID != "PCp1" {
		t.Fatalf("both entries must fold into PCp1 once: %+v", procs)
	}
	if len(procs[0].ParentIDs()) != 2 {
		t.Errorf("parents must union across the two entries: %+v", procs[0].ParentIDs())
	}
}

func TestPlanCatalogImportSkipsDanglingChild(t *testing.T) {
	incoming := []CatalogCommitNode{
		// Parent key 5 doesn't exist in the payload.
		{Key: 1, Kind: KindProcess, ParentKey: 5, Name: "Сирота"},
	}
	plan := planCatalogImport(nil, incoming, ModeMerge, t0, "admin@x")
	if len(plan.Upserts) != 0 {
		t.Fatalf("dangling child must be skipped: %+v", plan.Upserts)
	}
}

func TestPlanMatrixImportLinksAndDowngrades(t *testing.T) {
	rows := []MatrixCommitRow{
		{
			ProcessID: "PCp1", ProcessName: "Разработка продукта",
			SubprocessID: "PCs1", SubprocessName: "Анализ рынка",
			Task:     "Задача 1",
			Position: PositionRef{Raw: "Маркетолог", UnitID: "u1"},
		},
		{
			// Bogus process id → downgrade to unlinked, keep the name.
			ProcessID: "PC-bogus", ProcessName: "Неизвестный процесс",
			Task:     "Задача 2",
			Position: PositionRef{Raw: "Хтось"},
		},
	}
	plan := planMatrixImport(nil, catalogFixture(), rows, nil, ModeMerge, t0, "admin@x")
	if len(plan.Upserts) != 2 || plan.Inserted != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	r0 := plan.Upserts[0]
	if r0.ProcessID != "PCp1" || r0.SubprocessID != "PCs1" || r0.Unlinked() {
		t.Errorf("row0 = %+v", r0)
	}
	r1 := plan.Upserts[1]
	if r1.ProcessID != "" || r1.ProcessName != "Неизвестный процесс" || !r1.Unlinked() {
		t.Errorf("row1 must import unlinked with its name kept: %+v", r1)
	}
	if plan.Unlinked != 1 {
		t.Errorf("unlinked = %d, want 1", plan.Unlinked)
	}
}

// Sheet lines of one task fold into one row; their roles become its extra
// positions and the stale copies of a replace go (G101).
func TestPlanMatrixImportFoldsOneTaskIntoOneRow(t *testing.T) {
	existing := []Row{
		{ID: "RRa", ProcessName: "P", SubprocessName: "S", Task: "Задача", Position: PositionRef{Raw: "Маркетолог"}},
		{ID: "RRb", ProcessName: "P", SubprocessName: "S", Task: "Задача", Position: PositionRef{Raw: "Помічник маркетолога"}},
	}
	rows := []MatrixCommitRow{
		{ProcessName: "P", SubprocessName: "S", Task: "Задача", Position: PositionRef{Raw: "CMO", UnitID: "u-cmo"}, Tools: []string{"https://a"}},
		{ProcessName: "P", SubprocessName: "S", Task: "Задача", Position: PositionRef{Raw: "Дизайнер", UnitID: "u-d"}, Tools: []string{"https://a", "https://b"}},
		{ProcessName: "P", SubprocessName: "S", Task: "Задача", Position: PositionRef{Raw: "CMO", UnitID: "u-cmo"}},
	}
	plan := planMatrixImport(existing, nil, rows, nil, ModeReplace, t0, "admin@x")
	if len(plan.Upserts) != 1 || plan.Folded != 2 || plan.Updated != 1 || plan.Inserted != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	r := plan.Upserts[0]
	if r.ID != "RRa" || r.Position.UnitID != "u-cmo" || len(r.ExtraPositions) != 1 || r.ExtraPositions[0].UnitID != "u-d" {
		t.Errorf("folded row = %+v", r)
	}
	if len(r.Tools) != 2 {
		t.Errorf("tools = %v", r.Tools)
	}
	if containsStr(plan.KeepIDs, "RRb") {
		t.Errorf("stale copy must go in replace: %v", plan.KeepIDs)
	}
}

func TestPlanMatrixImportMergeUpdatesByNaturalKey(t *testing.T) {
	existing := []Row{{
		ID: "RRold", ProcessName: "Разработка продукта", SubprocessName: "Анализ рынка",
		Task: "Задача 1", CreatedAt: t0.Add(-time.Hour),
	}}
	rows := []MatrixCommitRow{{
		ProcessID: "PCp1", ProcessName: "Разработка продукта",
		SubprocessID: "PCs1", SubprocessName: "Анализ рынка",
		Task: "  Задача 1 ",
	}}
	plan := planMatrixImport(existing, catalogFixture(), rows, nil, ModeMerge, t0, "admin@x")
	if plan.Updated != 1 || plan.Inserted != 0 {
		t.Fatalf("updated/inserted = %d/%d", plan.Updated, plan.Inserted)
	}
	if plan.Upserts[0].ID != "RRold" || !plan.Upserts[0].CreatedAt.Equal(t0.Add(-time.Hour)) {
		t.Errorf("identity not preserved: %+v", plan.Upserts[0])
	}
}

func TestPlanMatrixImportWipeMintsNewIDs(t *testing.T) {
	rows := []MatrixCommitRow{{
		ProcessID: "PCp1", ProcessName: "Разработка продукта",
		SubprocessID: "PCs1", SubprocessName: "Анализ рынка",
		Task: "Задача 1",
	}}
	// The handler passes existing = nil for wipe: every row inserts fresh
	// and KeepIDs holds only the import, so DeleteMissing removes the rest.
	plan := planMatrixImport(nil, catalogFixture(), rows, nil, ModeWipe, t0, "admin@x")
	if plan.Inserted != 1 || plan.Updated != 0 {
		t.Fatalf("inserted/updated = %d/%d, want 1/0", plan.Inserted, plan.Updated)
	}
	if plan.Upserts[0].ID == "RRold" {
		t.Errorf("wipe must mint a fresh id: %+v", plan.Upserts[0])
	}
	if containsStr(plan.KeepIDs, "RRold") || len(plan.KeepIDs) != 1 {
		t.Errorf("wipe KeepIDs must hold only the import: %v", plan.KeepIDs)
	}
}

func TestPlanCatalogImportWipeMintsNewIDs(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом"},
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "Разработка продукта"},
	}
	// The handler passes existing = nil for wipe — no id reuse.
	plan := planCatalogImport(nil, incoming, ModeWipe, t0, "admin@x")
	if plan.Inserted != 2 || plan.Updated != 0 {
		t.Fatalf("inserted/updated = %d/%d, want 2/0", plan.Inserted, plan.Updated)
	}
	for _, n := range plan.Upserts {
		if n.ID == "PCm1" || n.ID == "PCp1" {
			t.Errorf("wipe must not reuse existing ids: %+v", n)
		}
	}
	if len(plan.KeepIDs) != 2 {
		t.Errorf("wipe KeepIDs must hold only the import: %v", plan.KeepIDs)
	}
}

func TestPlanMatrixImportCreateNodes(t *testing.T) {
	rows := []MatrixCommitRow{
		{ProcessKey: "n-proc", ProcessName: "Новый процесс", SubprocessKey: "n-sub", SubprocessName: "Новый саб", Task: "Задача X"},
		// Second row references a createNode whose name already exists in
		// the catalog — must reuse PCp1, not mint a duplicate.
		{ProcessKey: "n-dup", ProcessName: "Разработка продукта", Task: "Задача Y"},
	}
	createNodes := []MatrixCommitNode{
		{Key: "n-proc", Kind: KindProcess, ParentID: "PCm1", Name: "Новый процесс", Owner: PositionRef{Raw: "CPO"}},
		{Key: "n-sub", Kind: KindSubprocess, ParentKey: "n-proc", Name: "Новый саб"},
		{Key: "n-dup", Kind: KindProcess, ParentID: "PCm1", Name: "Разработка продукта"},
	}
	plan := planMatrixImport(nil, catalogFixture(), rows, createNodes, ModeMerge, t0, "admin@x")
	if len(plan.NewNodes) != 2 {
		t.Fatalf("newNodes = %+v", plan.NewNodes)
	}
	r0 := plan.Upserts[0]
	if r0.ProcessID == "" || r0.SubprocessID == "" || r0.Unlinked() {
		t.Errorf("row0 must link to created nodes: %+v", r0)
	}
	// The subprocess's parent must be the created process.
	var created map[string]Node = plan.NodeByID
	if created[r0.SubprocessID].ParentID != r0.ProcessID {
		t.Errorf("created subprocess parent mismatch")
	}
	if plan.Upserts[1].ProcessID != "PCp1" {
		t.Errorf("duplicate createNode must reuse the existing id: %+v", plan.Upserts[1])
	}
}

func TestPlanMatrixImportOwnerEnrichment(t *testing.T) {
	catalog := catalogFixture() // PCp1 owner empty
	catalog = append(catalog, Node{ID: "PCp2", Kind: KindProcess, ParentID: "PCm1", Name: "С владельцем", Owner: PositionRef{Raw: "CFO", UnitID: "u-cfo"}})
	rows := []MatrixCommitRow{
		{ProcessID: "PCp1", ProcessName: "Разработка продукта", ProcessOwner: PositionRef{Raw: "CPO", UnitID: "u-cpo"}, Task: "T1"},
		{ProcessID: "PCp2", ProcessName: "С владельцем", ProcessOwner: PositionRef{Raw: "CMO", UnitID: "u-cmo"}, Task: "T2"},
	}
	plan := planMatrixImport(nil, catalog, rows, nil, ModeMerge, t0, "admin@x")
	if fill, ok := plan.OwnerFills["PCp1"]; !ok || fill.UnitID != "u-cpo" {
		t.Errorf("empty owner must be enriched: %+v", plan.OwnerFills)
	}
	if _, ok := plan.OwnerFills["PCp2"]; ok {
		t.Errorf("existing owner must never be overwritten: %+v", plan.OwnerFills)
	}
}

func TestBuildMatrixPreview(t *testing.T) {
	parsed := []MatrixSheetRow{
		{Index: 0, ProcessNames: []string{"Разработка продукта"}, Subprocess: "Анализ рынка", Task: "Задача 1", Positions: []string{"Маркетолог"}},
		{Index: 1, ProcessNames: []string{"Нет такого"}, Task: "Задача 2", Positions: []string{"Хтось Невідомий"}},
	}
	existing := []Row{{ID: "RRold", ProcessName: "Разработка продукта", SubprocessName: "Анализ рынка", Task: "Задача 1"}}
	p := BuildMatrixPreview(parsed, catalogFixture(), existing, testMatcher())
	if p.Stats.Total != 2 || p.Stats.Existing != 1 {
		t.Fatalf("stats = %+v", p.Stats)
	}
	r0 := p.Rows[0]
	if len(r0.Processes) != 1 {
		t.Fatalf("row0 processes = %+v", r0.Processes)
	}
	if r0.Processes[0].ID != "PCp1" || r0.Processes[0].Confidence != MatchExact {
		t.Errorf("row0 process = %+v", r0.Processes[0])
	}
	if r0.Subprocess.ID != "PCs1" {
		t.Errorf("row0 subprocess = %+v", r0.Subprocess)
	}
	if r0.Position.ID != "u1" || len(r0.ExtraPositions) != 0 {
		t.Errorf("row0 refs = %+v / %+v", r0.Position, r0.ExtraPositions)
	}
	if len(r0.ExistingRowIDs) != 1 || r0.ExistingRowIDs[0] != "RRold" {
		t.Errorf("row0 existing = %v", r0.ExistingRowIDs)
	}
	r1 := p.Rows[1]
	if r1.Processes[0].Confidence != MatchNone || r1.Position.Confidence != MatchNone {
		t.Errorf("row1 must be unmatched: %+v", r1)
	}
	if p.Stats.Unmatched != 1 {
		t.Errorf("stats = %+v", p.Stats)
	}
}

func TestBuildMatrixPreviewListCells(t *testing.T) {
	parsed := []MatrixSheetRow{{
		Index:        0,
		ProcessNames: []string{"Разработка продукта", "Нет такого"},
		// Owner cells are row-scoped — one owner cell for all the row's
		// processes, the first listed name wins.
		ProcessOwners: []string{"Маркетолог", "Хтось Невідомий"},
		Task:          "Задача 1",
		Positions:     []string{"Маркетолог", "Хтось Невідомий"},
	}}
	p := BuildMatrixPreview(parsed, catalogFixture(), nil, testMatcher())
	r := p.Rows[0]
	if len(r.Processes) != 2 {
		t.Fatalf("processes = %+v", r.Processes)
	}
	if r.Processes[0].ID != "PCp1" || r.Processes[1].Confidence != MatchNone {
		t.Errorf("processes = %+v / %+v", r.Processes[0], r.Processes[1])
	}
	if r.ProcessOwner.ID != "u1" {
		t.Errorf("row-scoped owner = %+v", r.ProcessOwner)
	}
	if r.Position.ID != "u1" || len(r.ExtraPositions) != 1 || r.ExtraPositions[0].Confidence != MatchNone {
		t.Errorf("positions = %+v / %+v", r.Position, r.ExtraPositions)
	}
	if p.Stats.Unmatched != 1 {
		t.Errorf("stats = %+v", p.Stats)
	}
}

func TestBuildMatrixPreviewExistingPerProcess(t *testing.T) {
	catalog := append(catalogFixture(),
		Node{ID: "PCp2", Kind: KindProcess, ParentID: "PCm1", Name: "Второй процесс"},
	)
	// The same subprocess+task already exists under the first process but
	// not the second — existingRowIds must align per process.
	existing := []Row{{ID: "RRold", ProcessName: "Разработка продукта", SubprocessName: "Анализ рынка", Task: "Задача 1"}}
	parsed := []MatrixSheetRow{{
		Index:        0,
		ProcessNames: []string{"Разработка продукта", "Второй процесс"},
		Subprocess:   "Анализ рынка",
		Task:         "Задача 1",
	}}
	p := BuildMatrixPreview(parsed, catalog, existing, testMatcher())
	r := p.Rows[0]
	if len(r.ExistingRowIDs) != 2 || r.ExistingRowIDs[0] != "RRold" || r.ExistingRowIDs[1] != "" {
		t.Fatalf("existingRowIds = %v", r.ExistingRowIDs)
	}
	if p.Stats.Existing != 1 {
		t.Errorf("stats = %+v", p.Stats)
	}
}

func TestBuildMatrixPreviewOrphanSubprocessStaysUnmatched(t *testing.T) {
	parsed := []MatrixSheetRow{{
		Index:        0,
		ProcessNames: []string{"Разработка продукта"},
		Subprocess:   "Нет такого саба",
		Task:         "Задача 1",
	}}
	p := BuildMatrixPreview(parsed, catalogFixture(), nil, testMatcher())
	r := p.Rows[0]
	if r.Processes[0].ID != "PCp1" || r.Subprocess.Raw != "Нет такого саба" || r.Subprocess.Confidence != MatchNone {
		t.Errorf("orphan subprocess must stay visible and unmatched: %+v", r)
	}
	if p.Stats.Unmatched != 1 {
		t.Errorf("stats = %+v", p.Stats)
	}
}

func TestPlanMatrixImportSharedSubprocessAttachesProcess(t *testing.T) {
	catalog := append(catalogFixture(),
		Node{ID: "PCp2", Kind: KindProcess, ParentID: "PCm1", Name: "Второй процесс"},
		Node{ID: "PCs2", Kind: KindSubprocess, ParentID: "PCp2", Name: "Саб второго"},
	)
	rows := []MatrixCommitRow{{
		// The client paired the subprocess with a process that isn't (yet)
		// its parent — subprocess identity is global, so the pair is kept
		// and the process attaches as an extra parent of the subprocess.
		ProcessID: "PCp1", ProcessName: "Разработка продукта",
		SubprocessID: "PCs2", SubprocessName: "Саб второго",
		Task: "Задача 1",
	}}
	plan := planMatrixImport(nil, catalog, rows, nil, ModeMerge, t0, "admin@x")
	r := plan.Upserts[0]
	if r.ProcessID != "PCp1" || r.SubprocessID != "PCs2" || r.Unlinked() {
		t.Errorf("row = %+v", r)
	}
	if !plan.ParentFills["PCs2"] {
		t.Errorf("subprocess must be marked for a parent fill: %+v", plan.ParentFills)
	}
	if n := plan.NodeByID["PCs2"]; n.ParentID != "PCp2" || !n.HasParent("PCp1") {
		t.Errorf("parent set = primary %q extras %v — must keep PCp2 and gain PCp1", n.ParentID, n.ExtraParentIDs)
	}
}

func TestPlanCatalogImportSharedSubprocessAcrossProcesses(t *testing.T) {
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Маркетинг"},
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "Подарочные активности"},
		{Key: 2, Kind: KindProcess, ParentKey: 0, Name: "Работа с контентом"},
		{Key: 3, Kind: KindSubprocess, ParentKey: 1, Name: "Проведение Акций"},
		{Key: 4, Kind: KindSubprocess, ParentKey: 2, Name: "Проведение Акций"},
	}
	plan := planCatalogImport(nil, incoming, ModeMerge, t0, "admin@x")
	var subs []Node
	var p1, p2 Node
	for _, n := range plan.Upserts {
		switch {
		case n.Kind == KindSubprocess:
			subs = append(subs, n)
		case n.Name == "Подарочные активности":
			p1 = n
		case n.Name == "Работа с контентом":
			p2 = n
		}
	}
	if len(subs) != 1 {
		t.Fatalf("same-named subprocess must fold into one shared node: %+v", subs)
	}
	if subs[0].ParentID != p1.ID || !subs[0].HasParent(p2.ID) {
		t.Errorf("shared subprocess parents = %q/%v, want %q + [%q]", subs[0].ParentID, subs[0].ExtraParentIDs, p1.ID, p2.ID)
	}
}

func TestBuildMatrixPreviewMatchesSubprocessAcrossProcesses(t *testing.T) {
	catalog := append(catalogFixture(),
		Node{ID: "PCp2", Kind: KindProcess, ParentID: "PCm1", Name: "Работа с контентом"},
	)
	// "Анализ рынка" lives under PCp1 only; the row names PCp2 — the global
	// name match must win over "no match" (commit attaches the parent).
	parsed := []MatrixSheetRow{{
		Index:        0,
		Task:         "Задача",
		ProcessNames: []string{"Работа с контентом"},
		Subprocess:   "Анализ рынка",
	}}
	p := BuildMatrixPreview(parsed, catalog, nil, testMatcher())
	r := p.Rows[0]
	if r.Processes[0].ID != "PCp2" {
		t.Errorf("process = %+v", r.Processes[0])
	}
	if r.Subprocess.ID != "PCs1" || r.Subprocess.Confidence != MatchExact {
		t.Errorf("subprocess must match globally by name: %+v", r.Subprocess)
	}
}

func TestBuildCatalogPreview(t *testing.T) {
	parsed := []CatalogSheetRow{
		{Index: 0, Macro: "Управление продуктом", MacroOwner: "CMO", Process: "Разработка продукта", ProcessOwner: "Маркетолог",
			Subprocesses: []SubprocessCell{{Name: "Анализ рынка"}, {Name: "Новый саб"}}},
		{Index: 1, Macro: "Управление продуктом", Process: "Второй процесс"},
	}
	p := BuildCatalogPreview(parsed, catalogFixture(), testMatcher())
	// macro + 2 processes + 2 subprocesses = 5 nodes; macro deduped across rows.
	if len(p.Nodes) != 5 {
		t.Fatalf("nodes = %+v", p.Nodes)
	}
	if p.Nodes[0].Kind != KindMacro || p.Nodes[0].ExistingNodeID != "PCm1" {
		t.Errorf("macro = %+v", p.Nodes[0])
	}
	proc := p.Nodes[1]
	if proc.Kind != KindProcess || proc.ExistingNodeID != "PCp1" || proc.ParentKey != 0 {
		t.Errorf("process = %+v", proc)
	}
	if proc.Owner.ID != "u1" {
		t.Errorf("process owner match = %+v", proc.Owner)
	}
	sub := p.Nodes[2]
	if sub.ExistingNodeID != "PCs1" || sub.ParentKey != proc.Key {
		t.Errorf("existing subprocess = %+v", sub)
	}
	if p.Nodes[3].ExistingNodeID != "" {
		t.Errorf("new subprocess must have no existing id: %+v", p.Nodes[3])
	}
}

func TestPlanMatrixImportCarriesGraphFieldsAndKeepsGraphBacked(t *testing.T) {
	imported := t0.Add(-2 * time.Hour)
	existing := []Row{
		{
			ID: "RRold", ProcessName: "Разработка продукта", SubprocessName: "Анализ рынка",
			Task: "Задача 1", CreatedAt: t0.Add(-time.Hour),
			GraphTaskID: "T0016", SourceRow: 16, GraphImportedAt: &imported,
		},
		{
			ID: "RRgraph", ProcessName: "Разработка продукта", SubprocessName: "Анализ рынка",
			Task: "Задача з графа", GraphTaskID: "T0099",
		},
		{
			ID: "RRsheet", ProcessName: "Разработка продукта", SubprocessName: "Анализ рынка",
			Task: "Задача лише з таблиці",
		},
	}
	rows := []MatrixCommitRow{{
		ProcessID: "PCp1", ProcessName: "Разработка продукта",
		SubprocessID: "PCs1", SubprocessName: "Анализ рынка",
		Task: "Задача 1",
	}}
	plan := planMatrixImport(existing, catalogFixture(), rows, nil, ModeReplace, t0, "admin@x")
	got := plan.Upserts[0]
	if got.GraphTaskID != "T0016" || got.SourceRow != 16 || got.GraphImportedAt == nil {
		t.Fatalf("graph fields dropped on re-import: %+v", got)
	}
	if !containsStr(plan.KeepIDs, "RRgraph") {
		t.Errorf("replace must keep the graph-backed row absent from the sheet: %v", plan.KeepIDs)
	}
	if containsStr(plan.KeepIDs, "RRsheet") {
		t.Errorf("replace must still drop a sheet-only row absent from the sheet: %v", plan.KeepIDs)
	}
	if plan.KeptGraphBacked != 1 {
		t.Errorf("KeptGraphBacked = %d, want 1", plan.KeptGraphBacked)
	}
}

func TestPlanCatalogImportReplaceKeepsGraphBackedNodes(t *testing.T) {
	imported := t0.Add(-time.Hour)
	existing := catalogFixture()
	existing = append(existing, Node{ID: "PCgraph", Kind: KindProcess, ParentID: "PCm1", Name: "Процес з графа", GraphImportedAt: &imported})
	existing = append(existing, Node{ID: "PCsheet", Kind: KindProcess, ParentID: "PCm1", Name: "Процес лише з таблиці"})
	incoming := []CatalogCommitNode{
		{Key: 0, Kind: KindMacro, ParentKey: -1, Name: "Управление продуктом"},
		{Key: 1, Kind: KindProcess, ParentKey: 0, Name: "Разработка продукта"},
	}
	plan := planCatalogImport(existing, incoming, ModeReplace, t0, "admin@x")
	if !containsStr(plan.KeepIDs, "PCgraph") {
		t.Errorf("graph-backed node must survive replace: %v", plan.KeepIDs)
	}
	if containsStr(plan.KeepIDs, "PCsheet") {
		t.Errorf("sheet-only node must be dropped by replace: %v", plan.KeepIDs)
	}
	if plan.KeptGraphBacked != 1 {
		t.Errorf("KeptGraphBacked = %d, want 1", plan.KeptGraphBacked)
	}
	if !anyGraphBackedNodes(existing) || anyGraphBackedNodes(catalogFixture()) {
		t.Error("anyGraphBackedNodes disagrees with the fixture")
	}
}

// The catalog's placeholder subprocess and an empty one are the same task
// identity, so the duplicate check and the import's fold see the pair.
func TestMergeKeyPlaceholderSubprocessIsEmpty(t *testing.T) {
	a := matrixMergeKey("Накопительная система B2B", "", "Формирование условий")
	b := matrixMergeKey("Накопительная система B2B", "  [Підпроцес не вказано] ", "формирование  условий")
	if a != b {
		t.Fatalf("placeholder subprocess must equal empty: %q vs %q", a, b)
	}
	if c := matrixMergeKey("Накопительная система B2B", "Інший", "Формирование условий"); c == a {
		t.Fatalf("a real subprocess must stay distinct: %q", c)
	}
}
