package responsibility

import (
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Preview
// ---------------------------------------------------------------------------

// ImportStats summarizes a preview for the wizard's stat tiles. A row counts
// as unmatched when any of its non-empty cells failed to resolve, fuzzy when
// its worst cell is a fuzzy hit, matched otherwise. Existing counts sheet rows
// with at least one record the merge key ties to data already in the system
// ("will update").
type ImportStats struct {
	Total     int `json:"total"`
	Matched   int `json:"matched"`
	Fuzzy     int `json:"fuzzy"`
	Unmatched int `json:"unmatched"`
	Existing  int `json:"existing"`
}

// MatrixPreviewRow is one wizard row: every matchable cell carries its raw
// file value plus the match verdict, so the UI can render "file said" →
// "matched to" with a correction dropdown. A sheet row holds one subprocess
// and any number of processes — the commit expands it into one record per
// process, all sharing the subprocess, task and the rest of the fields. Owner
// cells are row-scoped: the process owner applies to every listed process.
type MatrixPreviewRow struct {
	Key             int           `json:"key"`
	Processes       []MatchResult `json:"processes"`
	Subprocess      MatchResult   `json:"subprocess"`
	ProcessOwner    MatchResult   `json:"processOwner"`
	SubprocessOwner MatchResult   `json:"subprocessOwner"`
	Task            string        `json:"task"`
	Position        MatchResult   `json:"position"`                 // the main role; empty raw = a plain-text task
	ExtraPositions  []MatchResult `json:"extraPositions,omitempty"` // the cell's other roles
	Tools           []string      `json:"tools,omitempty"`
	Regulations     []string      `json:"regulations,omitempty"`
	FlowchartURL    string        `json:"flowchartUrl,omitempty"`
	// ExistingRowIDs is index-aligned with Processes; "" = the record is new.
	// A row with an empty process cell carries exactly one entry, keyed on
	// the empty process name (it imports as a single subprocess-only record).
	ExistingRowIDs []string `json:"existingRowIds"`
}

type MatrixPreview struct {
	Rows  []MatrixPreviewRow `json:"rows"`
	Stats ImportStats        `json:"stats"`
}

// CatalogPreviewNode is one node the catalog import would produce. ParentKey
// references another node in the same preview (-1 for macros).
type CatalogPreviewNode struct {
	Key            int         `json:"key"`
	Kind           string      `json:"kind"`
	ParentKey      int         `json:"parentKey"`
	Name           string      `json:"name"`
	Owner          MatchResult `json:"owner"`
	ExistingNodeID string      `json:"existingNodeId,omitempty"`
}

type CatalogPreview struct {
	Nodes []CatalogPreviewNode `json:"nodes"`
	Stats ImportStats          `json:"stats"`
}

// nodeIndex answers "which catalog node carries this name" for matching and
// merge keys. Shared subprocesses are indexed under every parent process,
// plus globally by name — subprocess identity, like process identity, is
// the normalized name alone.
type nodeIndex struct {
	processes    map[string]Node            // norm(name) → process node (first wins)
	subprocesses map[string]map[string]Node // process id → norm(name) → node
	subsByName   map[string]Node            // norm(name) → subprocess node (first wins)
	macros       map[string]Node
}

func indexNodes(nodes []Node) nodeIndex {
	idx := nodeIndex{
		processes:    make(map[string]Node),
		subprocesses: make(map[string]map[string]Node),
		subsByName:   make(map[string]Node),
		macros:       make(map[string]Node),
	}
	for _, n := range nodes {
		key := normName(n.Name)
		switch n.Kind {
		case KindMacro:
			if _, ok := idx.macros[key]; !ok {
				idx.macros[key] = n
			}
		case KindProcess:
			if _, ok := idx.processes[key]; !ok {
				idx.processes[key] = n
			}
		case KindSubprocess:
			for _, pid := range n.ParentIDs() {
				m := idx.subprocesses[pid]
				if m == nil {
					m = make(map[string]Node)
					idx.subprocesses[pid] = m
				}
				if _, ok := m[key]; !ok {
					m[key] = n
				}
			}
			if _, ok := idx.subsByName[key]; !ok {
				idx.subsByName[key] = n
			}
		}
	}
	return idx
}

// RelinkMaps converts the index into the shapes MatrixRepo.RelinkByName
// takes.
func (idx nodeIndex) RelinkMaps() (map[string]string, map[string]map[string]string) {
	procs := make(map[string]string, len(idx.processes))
	for k, n := range idx.processes {
		procs[k] = n.ID
	}
	subs := make(map[string]map[string]string, len(idx.subprocesses))
	for pid, m := range idx.subprocesses {
		inner := make(map[string]string, len(m))
		for k, n := range m {
			inner[k] = n.ID
		}
		subs[pid] = inner
	}
	return procs, subs
}

func (idx nodeIndex) matchProcess(raw string) MatchResult {
	res := MatchResult{Raw: strings.TrimSpace(raw), Confidence: MatchNone}
	key := normName(raw)
	if key == "" {
		return res
	}
	if n, ok := idx.processes[key]; ok {
		res.ID, res.Label, res.Confidence = n.ID, n.Name, MatchExact
		return res
	}
	res.Reason = "no_match"
	return res
}

// matchSubprocessAny resolves a subprocess by name across the whole catalog —
// subprocess identity is global, one node per name. The commit attaches the
// row's process as an extra parent when the pairing is new, so a global hit
// is a real match, not a guess.
func (idx nodeIndex) matchSubprocessAny(raw string) MatchResult {
	res := MatchResult{Raw: strings.TrimSpace(raw), Confidence: MatchNone}
	key := normName(raw)
	if key == "" {
		return res
	}
	if n, ok := idx.subsByName[key]; ok {
		res.ID, res.Label, res.Confidence = n.ID, n.Name, MatchExact
		return res
	}
	res.Reason = "no_match"
	return res
}

// noSubprocess is the catalog's placeholder subprocess for a task the sheet
// filed under no subprocess. For matrix identity it is the same as an empty
// subprocess: a row with it and a row with none, same process and task, are
// one task — otherwise they stand side by side, unseen by the duplicate check.
const noSubprocess = "[підпроцес не вказано]"

var noSubprocessKey = normName(noSubprocess)

// matrixMergeKey is the natural identity of a matrix record across imports —
// one process, one subprocess, one task.
func matrixMergeKey(process, subprocess, task string) string {
	sub := normName(subprocess)
	if sub == noSubprocessKey {
		sub = ""
	}
	return normName(process) + "|" + sub + "|" + normName(task)
}

// rowMergeKey computes a stored row's merge key from its denormalized names.
func rowMergeKey(r Row) string {
	return matrixMergeKey(r.ProcessName, r.SubprocessName, r.Task)
}

// BuildMatrixPreview matches parsed sheet rows against the catalog, 1C
// positions and users, and ties them to existing rows by merge key.
func BuildMatrixPreview(parsed []MatrixSheetRow, nodes []Node, existing []Row, m *Matcher) MatrixPreview {
	idx := indexNodes(nodes)
	byKey := make(map[string]string, len(existing)) // merge key → row id
	for _, r := range existing {
		k := rowMergeKey(r)
		if _, ok := byKey[k]; !ok {
			byKey[k] = r.ID
		}
	}

	p := MatrixPreview{Rows: make([]MatrixPreviewRow, 0, len(parsed))}
	for _, sr := range parsed {
		row := MatrixPreviewRow{
			Key:          sr.Index,
			Task:         sr.Task,
			Subprocess:   idx.matchSubprocessAny(sr.Subprocess),
			Tools:        sr.Tools,
			Regulations:  sr.Regulations,
			FlowchartURL: sr.Flowchart,
		}
		// Owner cells are row-scoped: whoever the cell names owns every
		// process of the row. Nodes store a single owner, so the first
		// listed one wins.
		procOwner, subOwner := "", ""
		if len(sr.ProcessNames) > 0 && len(sr.ProcessOwners) > 0 {
			procOwner = sr.ProcessOwners[0]
		}
		if row.Subprocess.Raw != "" && len(sr.SubprocessOwners) > 0 {
			subOwner = sr.SubprocessOwners[0]
		}
		row.ProcessOwner = m.Position(procOwner)
		row.SubprocessOwner = m.Position(subOwner)

		row.Processes = make([]MatchResult, len(sr.ProcessNames))
		for j, name := range sr.ProcessNames {
			row.Processes[j] = idx.matchProcess(name)
		}
		// One record per process; a row without a process cell imports as a
		// single subprocess-only record.
		if len(sr.ProcessNames) == 0 {
			row.ExistingRowIDs = []string{byKey[matrixMergeKey("", sr.Subprocess, sr.Task)]}
		} else {
			row.ExistingRowIDs = make([]string, len(sr.ProcessNames))
			for j, name := range sr.ProcessNames {
				row.ExistingRowIDs[j] = byKey[matrixMergeKey(name, sr.Subprocess, sr.Task)]
			}
		}
		existingHit := false
		for _, id := range row.ExistingRowIDs {
			if id != "" {
				existingHit = true
				break
			}
		}

		for j, raw := range sr.Positions {
			if j == 0 {
				row.Position = m.Position(raw)
			} else {
				row.ExtraPositions = append(row.ExtraPositions, m.Position(raw))
			}
		}
		cells := append([]MatchResult{row.Position, row.Subprocess, row.ProcessOwner, row.SubprocessOwner}, row.Processes...)
		cells = append(cells, row.ExtraPositions...)
		p.Rows = append(p.Rows, row)
		tallyStats(&p.Stats, existingHit, cells...)
	}
	return p
}

// tallyStats classifies a row by its worst non-empty cell.
func tallyStats(s *ImportStats, existing bool, cells ...MatchResult) {
	s.Total++
	if existing {
		s.Existing++
	}
	worst := MatchExact
	for _, c := range cells {
		if c.Raw == "" {
			continue
		}
		switch c.Confidence {
		case MatchNone, MatchAmbiguous:
			worst = MatchNone
		case MatchFuzzy:
			if worst == MatchExact {
				worst = MatchFuzzy
			}
		}
	}
	switch worst {
	case MatchNone:
		s.Unmatched++
	case MatchFuzzy:
		s.Fuzzy++
	default:
		s.Matched++
	}
}

// BuildCatalogPreview flattens parsed catalog rows into a deduplicated node
// list (carry-down repeats macros and processes across sheet rows) and
// resolves each against 1C positions and the existing catalog.
func BuildCatalogPreview(parsed []CatalogSheetRow, existing []Node, m *Matcher) CatalogPreview {
	idx := indexNodes(existing)
	p := CatalogPreview{}
	macroKey := make(map[string]int)   // norm(macro) → preview key
	processKey := make(map[string]int) // norm(macro)|norm(process) → preview key

	add := func(kind string, parentKey int, name, owner string, existingID string) int {
		node := CatalogPreviewNode{
			Key:            len(p.Nodes),
			Kind:           kind,
			ParentKey:      parentKey,
			Name:           name,
			Owner:          m.Position(owner),
			ExistingNodeID: existingID,
		}
		p.Nodes = append(p.Nodes, node)
		tallyStats(&p.Stats, existingID != "", node.Owner)
		return node.Key
	}

	for _, row := range parsed {
		if row.Macro == "" {
			continue
		}
		mk := normName(row.Macro)
		mKey, ok := macroKey[mk]
		if !ok {
			existingID := ""
			if n, hit := idx.macros[mk]; hit {
				existingID = n.ID
			}
			mKey = add(KindMacro, -1, row.Macro, row.MacroOwner, existingID)
			macroKey[mk] = mKey
		}
		if row.Process == "" {
			continue
		}
		pk := mk + "|" + normName(row.Process)
		pKey, ok := processKey[pk]
		if !ok {
			existingID := ""
			if n, hit := idx.processes[normName(row.Process)]; hit {
				existingID = n.ID
			}
			pKey = add(KindProcess, mKey, row.Process, row.ProcessOwner, existingID)
			processKey[pk] = pKey
		}
		seenSub := make(map[string]bool)
		for _, sub := range row.Subprocesses {
			sk := normName(sub.Name)
			if sk == "" || seenSub[sk] {
				continue
			}
			seenSub[sk] = true
			// Subprocess identity is global — a name hit anywhere in the
			// catalog is the same subprocess; commit attaches this process
			// as an extra parent instead of minting a duplicate.
			existingID := ""
			if n, hit := idx.subsByName[sk]; hit {
				existingID = n.ID
			}
			add(KindSubprocess, pKey, sub.Name, sub.Owner, existingID)
		}
	}
	return p
}

// ---------------------------------------------------------------------------
// Commit planning (pure — the handlers execute the returned plan)
// ---------------------------------------------------------------------------

const (
	ModeReplace = "replace"
	ModeMerge   = "merge"
	// ModeWipe deletes everything first and keeps only the import: the
	// handler plans against an empty existing set (every node/row mints a
	// fresh id) and the replace-mode DeleteMissing sweep removes all the old
	// documents.
	ModeWipe = "wipe"
)

func validKind(k string) bool {
	return k == KindMacro || k == KindProcess || k == KindSubprocess
}

// CatalogCommitNode is one node the client selected for import, corrections
// applied. Parents must precede children in the payload (the preview emits
// them in that order).
type CatalogCommitNode struct {
	Key       int    `json:"key"`
	Kind      string `json:"kind"`
	ParentKey int    `json:"parentKey"`
	Name      string `json:"name"`
	// NodeID pins the node to an existing catalog node — the wizard's
	// "merge with existing" pick for a sheet entry whose name matches
	// nothing. The existing node keeps its id (matrix rows follow) and
	// takes the sheet's name; empty means resolve by merge key as usual.
	// Unknown or wrong-kind ids fall back to the merge key — never block.
	NodeID string      `json:"nodeId"`
	Owner  PositionRef `json:"owner"`
}

type CatalogPlan struct {
	Upserts []Node
	KeepIDs []string
	// Renamed lists updated nodes whose display name changed — the handler
	// propagates these into the matrix rows' denormalized name columns.
	Renamed  []Node
	Inserted int
	Updated  int
	// KeptGraphBacked counts nodes absent from a replace-mode payload that
	// stayed because the knowledge graph addresses them.
	KeptGraphBacked int
}

// planCatalogImport resolves incoming nodes against the existing catalog by
// merge key, preserving node identity — matrix rows point at these ids, so a
// re-import must never mint a new id for a node that already exists. Macros
// key on their name; processes and subprocesses also key on the name alone —
// the same process may sit in several macros and the same subprocess in
// several processes, so meeting one under another parent attaches that
// parent as an extra instead of minting a duplicate. The sheet is
// authoritative for owners: a non-empty incoming owner wins, an empty one
// keeps what the editor set.
func planCatalogImport(existing []Node, incoming []CatalogCommitNode, mode string, now time.Time, actor string) CatalogPlan {
	type exKey struct {
		kind, parent, name string
	}
	keyOf := func(kind, parentID, name string) exKey {
		if kind != KindMacro {
			parentID = "" // process and subprocess identity is global — the name alone
		}
		return exKey{kind, parentID, normName(name)}
	}
	byKey := make(map[exKey]Node, len(existing))
	byID := make(map[string]Node, len(existing))
	for _, n := range existing {
		if _, ok := byKey[keyOf(n.Kind, n.ParentID, n.Name)]; !ok {
			byKey[keyOf(n.Kind, n.ParentID, n.Name)] = n
		}
		byID[n.ID] = n
	}

	plan := CatalogPlan{}
	resolvedID := make(map[int]string, len(incoming)) // preview key → node id
	touched := make(map[exKey]int)                    // merge key → index in plan.Upserts
	plannedID := make(map[string]int)                 // existing node id → index in plan.Upserts
	for order, in := range incoming {
		name := strings.TrimSpace(in.Name)
		if name == "" || !validKind(in.Kind) {
			continue
		}
		parentID := ""
		if in.Kind != KindMacro {
			parentID = resolvedID[in.ParentKey]
			if parentID == "" {
				// Parent skipped or absent from the selection — a child
				// can't dangle, skip it too (the wizard keeps parent and
				// child selection in sync, this is belt and braces).
				continue
			}
		}
		k := keyOf(in.Kind, parentID, name)
		if i, ok := touched[k]; ok {
			// Second occurrence in the same payload — a shared process or
			// subprocess under its next parent (or a repeated line): union
			// the parent, keep the first occurrence's data.
			n := &plan.Upserts[i]
			if in.Kind != KindMacro {
				n.AddParent(parentID)
			}
			resolvedID[in.Key] = n.ID
			continue
		}
		node, exists := byKey[k]
		// An explicit merge pick from the wizard overrides name-based
		// resolution: the incoming entry folds into the chosen node, which
		// keeps its id and takes the sheet's name. Macros can't be merged
		// (mirrors the manual merge endpoint).
		if in.NodeID != "" && in.Kind != KindMacro {
			if n, ok := byID[in.NodeID]; ok && n.Kind == in.Kind {
				node, exists = n, true
			}
		}
		if exists {
			if i, ok := plannedID[node.ID]; ok {
				// The target is already planned under another key (a merge
				// pick and a name match landed on the same node): union the
				// parent, plan nothing new.
				n := &plan.Upserts[i]
				if in.Kind != KindMacro {
					n.AddParent(parentID)
				}
				resolvedID[in.Key] = n.ID
				touched[k] = i
				continue
			}
			prevName := node.Name
			node.Name = name
			if in.Owner.Raw != "" || in.Owner.UnitID != "" {
				node.Owner = in.Owner
			}
			if in.Kind != KindMacro {
				// Additive, never a re-home: shared processes and
				// subprocesses keep every parent they already have (prune
				// via the editor, not the import).
				node.AddParent(parentID)
			}
			node.Order = order
			node.UpdatedAt = now
			node.UpdatedBy = actor
			plan.Updated++
			if node.Name != prevName {
				plan.Renamed = append(plan.Renamed, node)
			}
			plannedID[node.ID] = len(plan.Upserts)
		} else {
			node = Node{
				ID:        "PC" + uuid.NewString(),
				Kind:      in.Kind,
				ParentID:  parentID,
				Name:      name,
				Owner:     in.Owner,
				Order:     order,
				Source:    SourceImport,
				CreatedAt: now,
				UpdatedAt: now,
				UpdatedBy: actor,
			}
			plan.Inserted++
		}
		resolvedID[in.Key] = node.ID
		touched[k] = len(plan.Upserts)
		plan.Upserts = append(plan.Upserts, node)
		plan.KeepIDs = append(plan.KeepIDs, node.ID)
	}
	switch mode {
	case ModeMerge:
		// Merge keeps everything it didn't touch; KeepIDs covers the whole
		// catalog so a later DeleteMissing is a no-op guard.
		for _, n := range existing {
			plan.KeepIDs = append(plan.KeepIDs, n.ID)
		}
	case ModeReplace:
		// Replace deletes what the sheet no longer lists — except nodes the
		// knowledge graph addresses. Graph edges and matrix rows point at
		// those ids; the sheet is not their only owner any more.
		for _, n := range existing {
			if _, planned := plannedID[n.ID]; planned || !n.GraphBacked() {
				continue
			}
			plan.KeepIDs = append(plan.KeepIDs, n.ID)
			plan.KeptGraphBacked++
		}
	}
	return plan
}

// MatrixCommitNode is a catalog node the wizard will auto-create for an
// unmatched process/subprocess, editable in the preview. Key is a
// client-chosen handle rows reference via ProcessKey/SubprocessKey; parents
// are either an existing node (ParentID) or another new node (ParentKey).
type MatrixCommitNode struct {
	Key       string      `json:"key"`
	Kind      string      `json:"kind"`
	ParentID  string      `json:"parentId"`
	ParentKey string      `json:"parentKey"`
	Name      string      `json:"name"`
	Owner     PositionRef `json:"owner"`
}

// MatrixCommitRow is one record to write, corrections applied — the client
// expands a preview row into one commit row per process. The process and
// subprocess reference either an existing node (…ID), a to-be-created one
// (…Key), or neither — in which case the raw name imports unlinked.
type MatrixCommitRow struct {
	ProcessID       string        `json:"processId"`
	ProcessKey      string        `json:"processKey"`
	ProcessName     string        `json:"processName"`
	SubprocessID    string        `json:"subprocessId"`
	SubprocessKey   string        `json:"subprocessKey"`
	SubprocessName  string        `json:"subprocessName"`
	ProcessOwner    PositionRef   `json:"processOwner"`
	SubprocessOwner PositionRef   `json:"subprocessOwner"`
	Task            string        `json:"task"`
	Position        PositionRef   `json:"position"`
	ExtraPositions  []PositionRef `json:"extraPositions"`
	Tools           []string      `json:"tools"`
	Regulations     []string      `json:"regulations"`
	FlowchartURL    string        `json:"flowchartUrl"`
}

type MatrixPlan struct {
	NewNodes []Node          // catalog nodes to create first
	Upserts  []Row           // matrix rows to write
	KeepIDs  []string        // for replace/wipe-mode delete
	NodeByID map[string]Node // catalog after creation, for owner enrichment
	Inserted int
	Updated  int
	Unlinked int // rows that land with at least one unresolved reference
	// Folded counts sheet lines merged into an earlier line of the same task
	// (their roles became its extra positions).
	Folded int
	// KeptGraphBacked counts rows absent from a replace-mode payload that
	// stayed because graph edges address them (see Row.GraphBacked).
	KeptGraphBacked int
	// OwnerFills: node id → owner to set, only where the node's owner is
	// currently empty (enrich-never-overwrite).
	OwnerFills map[string]PositionRef
	// ParentFills: ids of shared nodes that gained an extra parent during
	// this plan — the handler persists their (already merged, in NodeByID)
	// parent sets after the node writes.
	ParentFills map[string]bool
}

// addParent attaches an extra parent to a catalog node in the plan's local
// view and marks it for persistence. No-op when the id is unknown, the
// parent is empty, or already attached.
func (p *MatrixPlan) addParent(nodeID, parentID string) {
	n, ok := p.NodeByID[nodeID]
	if !ok || parentID == "" || n.HasParent(parentID) {
		return
	}
	n.AddParent(parentID)
	p.NodeByID[nodeID] = n
	p.ParentFills[nodeID] = true
}

// planMatrixImport resolves selected rows into writable Row documents plus
// the catalog nodes the auto-create toggle asked for. Unknown ids never
// fail the plan — they downgrade to unlinked, the server-side half of the
// never-block rule.
func planMatrixImport(existingRows []Row, catalog []Node, req []MatrixCommitRow, createNodes []MatrixCommitNode, mode string, now time.Time, actor string) MatrixPlan {
	plan := MatrixPlan{
		OwnerFills:  make(map[string]PositionRef),
		ParentFills: make(map[string]bool),
		NodeByID:    make(map[string]Node, len(catalog)),
	}
	for _, n := range catalog {
		plan.NodeByID[n.ID] = n
	}
	idx := indexNodes(catalog)

	// Resolve auto-created nodes first: reuse an existing node when the
	// merge key already matches (double import, or the catalog arrived in
	// between), mint a new id otherwise. Kind order guarantees parents
	// resolve before children.
	byKey := make(map[string]Node, len(createNodes)) // client key → node
	ordered := append([]MatrixCommitNode(nil), createNodes...)
	kindRank := map[string]int{KindMacro: 0, KindProcess: 1, KindSubprocess: 2}
	sort.SliceStable(ordered, func(i, j int) bool { return kindRank[ordered[i].Kind] < kindRank[ordered[j].Kind] })
	for _, cn := range ordered {
		name := strings.TrimSpace(cn.Name)
		if name == "" || !validKind(cn.Kind) || cn.Key == "" {
			continue
		}
		if _, dup := byKey[cn.Key]; dup {
			continue
		}
		parentID := cn.ParentID
		if parentID == "" && cn.ParentKey != "" {
			parentID = byKey[cn.ParentKey].ID
		}
		if _, ok := plan.NodeByID[parentID]; !ok {
			parentID = ""
		}
		if cn.Kind != KindMacro && parentID == "" {
			continue // dangling — rows referencing this key import unlinked
		}
		// Merge-key reuse against the live catalog. Process and subprocess
		// identity is the name alone, so a hit anywhere reuses the node.
		var hit Node
		var exists bool
		switch cn.Kind {
		case KindProcess:
			hit, exists = idx.processes[normName(name)]
		case KindSubprocess:
			hit, exists = idx.subsByName[normName(name)]
		case KindMacro:
			hit, exists = idx.macros[normName(name)]
		default:
			continue
		}
		if exists {
			if cn.Kind != KindMacro {
				// Reused under a new parent → attach it (extra), never
				// re-home the node.
				plan.addParent(hit.ID, parentID)
				hit = plan.NodeByID[hit.ID]
			}
			byKey[cn.Key] = hit
			continue
		}
		node := Node{
			ID:        "PC" + uuid.NewString(),
			Kind:      cn.Kind,
			ParentID:  parentID,
			Name:      name,
			Owner:     cn.Owner,
			Source:    SourceImport,
			CreatedAt: now,
			UpdatedAt: now,
			UpdatedBy: actor,
		}
		byKey[cn.Key] = node
		plan.NewNodes = append(plan.NewNodes, node)
		plan.NodeByID[node.ID] = node
		switch cn.Kind {
		case KindProcess:
			idx.processes[normName(name)] = node
		case KindSubprocess:
			m := idx.subprocesses[parentID]
			if m == nil {
				m = make(map[string]Node)
				idx.subprocesses[parentID] = m
			}
			m[normName(name)] = node
			idx.subsByName[normName(name)] = node
		case KindMacro:
			idx.macros[normName(name)] = node
		}
	}

	existingByKey := make(map[string]Row, len(existingRows))
	for _, r := range existingRows {
		k := rowMergeKey(r)
		if _, ok := existingByKey[k]; !ok {
			existingByKey[k] = r
		}
	}

	resolveRef := func(id, key string, wantKind string) (Node, bool) {
		if key != "" {
			if n, ok := byKey[key]; ok && n.Kind == wantKind {
				return n, true
			}
		}
		if id != "" {
			if n, ok := plan.NodeByID[id]; ok && n.Kind == wantKind {
				return n, true
			}
		}
		return Node{}, false
	}

	// One task is one row (G101): sheet lines naming the same process,
	// subprocess and task fold into the first, their roles becoming its
	// extra positions — a task done by several roles is never a duplicate.
	planned := make(map[string]int) // merge key → index in plan.Upserts
	for order, in := range req {
		task := strings.TrimSpace(in.Task)
		if task == "" {
			continue
		}
		row := Row{
			ProcessName:    strings.TrimSpace(in.ProcessName),
			SubprocessName: strings.TrimSpace(in.SubprocessName),
			Task:           task,
			Position:       in.Position,
			ExtraPositions: cleanPositions(in.Position, in.ExtraPositions),
			Tools:          cleanLinks(in.Tools),
			Regulations:    cleanLinks(in.Regulations),
			FlowchartURL:   strings.TrimSpace(in.FlowchartURL),
			Order:          order,
			Source:         SourceImport,
			UpdatedAt:      now,
			UpdatedBy:      actor,
		}
		if n, ok := resolveRef(in.ProcessID, in.ProcessKey, KindProcess); ok {
			row.ProcessID, row.ProcessName = n.ID, n.Name
			enrichOwner(plan.OwnerFills, plan.NodeByID, n.ID, in.ProcessOwner)
		}
		if n, ok := resolveRef(in.SubprocessID, in.SubprocessKey, KindSubprocess); ok {
			switch {
			case row.ProcessID != "" && n.HasParent(row.ProcessID):
				// The row's process already carries the subprocess.
			case row.ProcessID != "":
				// Shared subprocess met under a new process: attach the
				// process as an extra parent and keep the row's pair —
				// subprocess identity is global, the pairing is data.
				plan.addParent(n.ID, row.ProcessID)
			case row.ProcessName == "":
				// No process cell — inherit the subprocess's primary parent
				// so the pair stays renderable. An unresolved raw process
				// name keeps its file value instead (never overwrite raw).
				if parent, pok := plan.NodeByID[n.ParentID]; pok {
					row.ProcessID, row.ProcessName = parent.ID, parent.Name
				}
			}
			row.SubprocessID, row.SubprocessName = n.ID, n.Name
			enrichOwner(plan.OwnerFills, plan.NodeByID, n.ID, in.SubprocessOwner)
		}
		if at, ok := planned[rowMergeKey(row)]; ok {
			kept := &plan.Upserts[at]
			if kept.Position.Raw == "" && kept.Position.UnitID == "" {
				kept.Position = row.Position
			}
			kept.ExtraPositions = cleanPositions(kept.Position, append(append(kept.ExtraPositions, row.Position), row.ExtraPositions...))
			kept.Tools = mergeLinks(kept.Tools, row.Tools)
			kept.Regulations = mergeLinks(kept.Regulations, row.Regulations)
			if kept.FlowchartURL == "" {
				kept.FlowchartURL = row.FlowchartURL
			}
			plan.Folded++
			continue
		}
		if prev, ok := existingByKey[rowMergeKey(row)]; ok {
			row.ID = prev.ID
			row.CreatedAt = prev.CreatedAt
			// Graph-owned fields ride along: BulkUpsert replaces the whole
			// document, and the sheet knows nothing about the graph.
			row.GraphTaskID = prev.GraphTaskID
			row.SourceRow = prev.SourceRow
			row.GraphImportedAt = prev.GraphImportedAt
			plan.Updated++
		} else {
			row.ID = "RR" + uuid.NewString()
			row.CreatedAt = now
			plan.Inserted++
		}
		planned[rowMergeKey(row)] = len(plan.Upserts)
		plan.Upserts = append(plan.Upserts, row)
		plan.KeepIDs = append(plan.KeepIDs, row.ID)
	}
	for _, row := range plan.Upserts {
		if row.Unlinked() {
			plan.Unlinked++
		}
	}
	switch mode {
	case ModeMerge:
		for _, r := range existingRows {
			plan.KeepIDs = append(plan.KeepIDs, r.ID)
		}
	case ModeReplace:
		// Rows the knowledge graph addresses survive a replace even when
		// the sheet dropped them — deleting them would orphan graph edges
		// silently. They stay visible in the editor for a human decision.
		kept := make(map[string]bool, len(plan.KeepIDs))
		for _, id := range plan.KeepIDs {
			kept[id] = true
		}
		for _, r := range existingRows {
			if kept[r.ID] || !r.GraphBacked() {
				continue
			}
			plan.KeepIDs = append(plan.KeepIDs, r.ID)
			plan.KeptGraphBacked++
		}
	}
	return plan
}

// anyGraphBackedRows reports whether any stored row is addressed by the
// knowledge graph — the wipe-mode guard.
func anyGraphBackedRows(rows []Row) bool {
	for _, r := range rows {
		if r.GraphBacked() {
			return true
		}
	}
	return false
}

// anyGraphBackedNodes is the catalog counterpart of anyGraphBackedRows.
func anyGraphBackedNodes(nodes []Node) bool {
	for _, n := range nodes {
		if n.GraphBacked() {
			return true
		}
	}
	return false
}

// enrichOwner records an owner fill for a node whose owner is empty — the
// matrix sheet's owner columns enrich the catalog but never overwrite what
// the catalog (or an editor) already says.
func enrichOwner(fills map[string]PositionRef, nodes map[string]Node, nodeID string, owner PositionRef) {
	if owner.Raw == "" && owner.UnitID == "" {
		return
	}
	n, ok := nodes[nodeID]
	if !ok || n.Owner.Raw != "" || n.Owner.UnitID != "" {
		return
	}
	if _, already := fills[nodeID]; already {
		return
	}
	fills[nodeID] = owner
}
