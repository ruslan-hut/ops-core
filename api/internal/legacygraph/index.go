// Package mcpserver exposes the responsibility matrix, process catalog and
// document portal to an external AI agent over the Model Context Protocol.
//
// Everything the tools answer comes from an immutable in-memory Index built
// in one pass from three collections' projections — the same
// derive-don't-store philosophy as orgstructure.Tree. The model never reads
// raw sources, and closed data (task contents, finances, document bodies)
// is absent from the Index by construction: Build only ever sees catalog
// nodes, matrix rows and document metadata + link sections.
package legacygraph

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Node types used in envelopes, search entries and list_keys.
const (
	TypeMacro      = "macro"
	TypeProcess    = "process"
	TypeSubprocess = "subprocess"
	TypePosition   = "position"
	TypeWorker     = "worker"
	TypeDocument   = "document"
	TypeTask       = "task"
	TypeGraph      = "graph"
	TypeDirection  = "direction"
	TypeCaller     = "caller"
)

// Key prefixes. Catalog nodes (PC…), matrix rows (RR…) and registered
// documents (DC…) use their collection ids as keys directly; synthetic keys
// cover the entities that exist only as sheet text or matrix links. Raw is
// always kept next to the resolved id (house rule), so an unlinked position
// is still a first-class node — under its PSR: key.
const (
	keyPosLinked  = "PS:"  // + org unit id
	keyPosRaw     = "PSR:" // + NormName(raw)
	keyWorker     = "WK:"  // + email
	keyWorkerRaw  = "WKR:" // + NormName(raw)
	keyLinkDoc    = "LK:"  // + documents norm key (matrix link with no registered document)
	keyDupSubject = "DUP:" // + merge key (duplicate_task defect subject)
)

// Edge origins for document↔document dependencies. Today every edge comes
// from the related-pages link sections of portal documents; the curated
// connection graph, when it arrives, plugs in as "confirmed".
const (
	OriginPageLinks = "page_links"
	OriginConfirmed = "confirmed"
)

// Presence of a document across the two sources (spec М-05).
const (
	PresenceMatrix  = "matrix"  // referenced by matrix rows, not registered in the portal
	PresenceCatalog = "catalog" // registered in the portal, no matrix reference
	PresenceBoth    = "both"
)

// OrgNames resolves a 1C position id to its display name. Satisfied by the
// respOrgAdapter in main.go (which also satisfies responsibility.OrgInfo).
type OrgNames interface {
	PositionName(id string) string
}

// Input is everything Build consumes — the closed-data whitelist. Document
// bodies (sections) are deliberately absent: DocLinks carries only the link
// sections' url/label.
type Input struct {
	Nodes    []responsibility.Node
	Rows     []responsibility.Row
	Docs     []documents.Meta
	DocLinks []documents.DocLinks
	Org      OrgNames // nil-safe: raw names are used when nil
	// BaseURL is the OpsCore origin (config public_url) used to build the
	// in-app document link `<base>/wiki/doc/<id>`. Empty falls the link
	// back to the external source URL.
	BaseURL string
	BuiltAt time.Time
}

// CountedRef is one list entry standing behind a number: a node key, its
// display name and the count that put it on the list. NoDoc rides along
// where the pair "tasks / of them without a document" is the point.
type CountedRef struct {
	Key   string `json:"key,omitempty"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	NoDoc int    `json:"noDoc,omitempty"`
}

// ProcNode is the per-catalog-node aggregate (kind discriminates
// macro / process / subprocess).
type ProcNode struct {
	ID        string
	Kind      string
	Name      string
	ParentIDs []string
	OwnerKey  string // position key of the owner, "" when unset/unlinked
	OwnerName string // live position name else raw sheet text

	TaskTotal  int
	TasksNoDoc int

	// Children in catalog order: processes for a macro, subprocesses for a
	// process.
	Children []string

	Positions []CountedRef // positions with task counts, desc
	Docs      []CountedRef // documents with task counts, desc
}

// PosGroup is one process/subprocess bucket of a position's tasks — the
// grouped slice С-03 requires instead of a flat task dump.
type PosGroup struct {
	ProcessID      string `json:"processId,omitempty"`
	ProcessName    string `json:"processName"`
	SubprocessID   string `json:"subprocessId,omitempty"`
	SubprocessName string `json:"subprocessName,omitempty"`
	Tasks          int    `json:"tasks"`
	NoDoc          int    `json:"noDoc"`
}

// PositionAgg aggregates every matrix row held by one position.
type PositionAgg struct {
	Key    string
	Name   string // live position name for linked, raw sheet text otherwise
	UnitID string // "" = unlinked
	Raw    string

	TaskTotal    int
	TasksWithDoc int
	TasksNoDoc   int

	Groups       []PosGroup   // process → subprocess buckets, task count desc
	Docs         []CountedRef // documents regulating the position's tasks
	ZeroCoverage []CountedRef // zero-covered subprocesses in the position's zone
	TaskIDs      []string     // matrix row ids held by the position, in import order
}

// WorkerAgg aggregates rows by named worker.
type WorkerAgg struct {
	Key   string
	Name  string
	Email string

	TaskTotal int
	Positions []CountedRef
	Processes []CountedRef
	TaskIDs   []string // matrix row ids naming the worker (incl. co-assignments), in import order
}

// DocEdge is one document→document dependency edge.
type DocEdge struct {
	Key    string `json:"key,omitempty"` // DC id or LK: key; "" when the target URL resolves to nothing we know
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
	Origin string `json:"origin"`
}

// ProcOwnerRef is a process reference with its owner — the escalation
// point М-05 wants next to every affected process.
type ProcOwnerRef struct {
	Key   string `json:"key,omitempty"`
	Name  string `json:"name"`
	Owner string `json:"owner,omitempty"`
	Count int    `json:"count"`
}

// DocAgg is the per-document aggregate. It covers both registered portal
// documents (key = DC id) and matrix links with no registered document
// (key = LK: + norm key) — the agent must be able to ask about "Dark Event
// — Регламент" whether or not someone registered it in the portal.
type DocAgg struct {
	Key      string
	ID       string // DC id, "" for link-only matrix references
	Title    string
	Kind     string
	Status   string
	Provider string
	NormKey  string
	URL      string
	Presence string

	TaskTotal       int
	PositionTotal   int
	SubprocessTotal int
	ProcessTotal    int

	// Link is where a person should open this document: the in-app OpsCore
	// viewer (`<base>/wiki/doc/<id>`) when the page is imported into the
	// portal, or the external source URL (Notion/Google/Miro) when it is
	// link-only or an unregistered matrix link. InOpsCore says which kind.
	Link      string
	InOpsCore bool

	Positions    []CountedRef   // full list — the "whom to warn" set
	Processes    []ProcOwnerRef // with owners
	Subprocesses []CountedRef

	OutLinks  []DocEdge // related-pages targets of this document
	Backlinks []DocEdge // documents whose related pages point here
}

// TaskDoc is one document reference on a task row.
type TaskDoc struct {
	Key   string `json:"key,omitempty"`
	Title string `json:"title"`
	Field string `json:"field"` // tools | regulations | flowchart
	URL   string `json:"url,omitempty"`
	// Link is the recommended URL to open (see DocAgg.Link): the OpsCore
	// in-app viewer for imported pages, the external source otherwise.
	Link      string `json:"link,omitempty"`
	InOpsCore bool   `json:"inOpsCore,omitempty"`
}

// TaskEntry is one matrix row, verbatim.
type TaskEntry struct {
	ID    string
	Order int // import sequence — the "source row" proxy

	Name           string
	ProcessID      string
	ProcessName    string
	SubprocessID   string
	SubprocessName string

	PositionKey  string
	PositionName string
	WorkerName   string // "" when the sheet cell is empty — never invented
	WorkerEmail  string
	ProcessOwner string // owner of the linked process — the escalation point

	Docs   []TaskDoc
	HasDoc bool
}

// CoveragePair is one subprocess of a process with its coverage numbers.
type CoveragePair struct {
	SubprocessID string `json:"subprocessId"`
	Name         string `json:"name"`
	Tasks        int    `json:"tasks"`
	NoDoc        int    `json:"noDoc"`
}

// GlobalStats is the graph_overview snapshot (spec М-02).
type GlobalStats struct {
	Tasks          int
	Macros         int
	Processes      int
	Subprocesses   int
	Positions      int
	Workers        int
	Documents      int // unique documents: registered + matrix-only links
	RegisteredDocs int
	MatrixDocs     int // referenced from matrix rows (registered or not)
	Edges          int

	TasksWithDoc int
	TasksNoDoc   int
	NoDocPct     int // rounded percentage of tasks without a document

	DefectsTotal   int
	DefectsByClass map[string]int
}

// Index is the immutable snapshot every tool reads. Totals are precomputed
// at build time — completeness marks are data, never an on-the-fly count.
type Index struct {
	Version  string
	BuiltAt  time.Time
	Checksum string
	// BaseURL is the OpsCore origin, kept so tools that read a document
	// live (get_document_content) can build the same in-app link.
	BaseURL string

	Processes map[string]*ProcNode
	Positions map[string]*PositionAgg
	Workers   map[string]*WorkerAgg
	Documents map[string]*DocAgg
	Tasks     map[string]*TaskEntry
	Coverage  map[string][]CoveragePair // process id → pairs, gap-severity sorted

	Global  GlobalStats
	Defects []Defect
	// DefectsBy indexes defect ids by every node key a defect touches, so
	// the envelope's defects field is an O(1) lookup on every method.
	DefectsBy map[string][]string
	// defectByID resolves a defect id back to its registry row.
	defectByID map[string]*Defect

	Search *SearchIndex
}

// wikiDocRoute matches the in-app /wiki/doc/{id} links the matrix attach
// picker stores for manual portal documents. Mirrors the regex in
// responsibility.component.ts — keep in sync.
var wikiDocRoute = regexp.MustCompile(`/wiki/doc/([^/?#]+)`)

// docResolver resolves a raw matrix/related-pages URL to a document key:
// a DC id for in-app routes and registered sources, an LK: key otherwise.
type docResolver struct {
	byNormKey map[string]string // norm key → DC id
	byID      map[string]bool
}

func (d docResolver) resolve(rawURL string) (key, normKey string) {
	if m := wikiDocRoute.FindStringSubmatch(rawURL); m != nil {
		if d.byID[m[1]] {
			return m[1], ""
		}
		return "", ""
	}
	_, nk, _ := documents.NormalizeURL(rawURL)
	if nk == "" {
		return "", ""
	}
	if id, ok := d.byNormKey[nk]; ok {
		return id, nk
	}
	return keyLinkDoc + nk, nk
}

// docLinkFor returns where a person should open this document. An imported
// portal page (registered DC id, content present — not link-only) opens in
// the OpsCore viewer at <base>/wiki/doc/<id>; a link-only page or an
// unregistered matrix link has no in-app content, so its external source
// (Notion/Google/Miro) URL is returned instead. Without a base URL the
// in-app link can't be absolute, so the source is used as a safe fallback.
func docLinkFor(a *DocAgg, base string) (link string, inOpsCore bool) {
	if a.ID != "" && a.Status != documents.StatusLinkOnly && base != "" {
		return base + "/wiki/doc/" + a.ID, true
	}
	return a.URL, false
}

// positionKey derives the synthetic node key + display name for a position
// cell. Empty raw and empty unit id yields ("", "").
func positionKey(ref responsibility.PositionRef, org OrgNames) (key, name string) {
	if ref.UnitID != "" {
		name = ref.Raw
		if org != nil {
			if n := org.PositionName(ref.UnitID); n != "" {
				name = n
			}
		}
		if name == "" {
			name = ref.UnitID
		}
		return keyPosLinked + ref.UnitID, name
	}
	if strings.TrimSpace(ref.Raw) == "" {
		return "", ""
	}
	return keyPosRaw + responsibility.NormName(ref.Raw), strings.TrimSpace(ref.Raw)
}

// workerKey derives the node key + display name for an employee cell.
func workerKey(ref responsibility.EmployeeRef) (key, name string) {
	name = strings.TrimSpace(ref.Raw)
	if e := strings.ToLower(strings.TrimSpace(ref.Email)); e != "" {
		if name == "" {
			name = e
		}
		return keyWorker + e, name
	}
	if name == "" {
		return "", ""
	}
	return keyWorkerRaw + responsibility.NormName(name), name
}

// Build assembles the full snapshot in one pass. Pure and total: bad or
// partial data degrades into defects, never into a failed build.
func Build(in Input) *Index {
	idx := &Index{
		BuiltAt:   in.BuiltAt,
		BaseURL:   strings.TrimRight(in.BaseURL, "/"),
		Processes: make(map[string]*ProcNode, len(in.Nodes)),
		Positions: make(map[string]*PositionAgg),
		Workers:   make(map[string]*WorkerAgg),
		Documents: make(map[string]*DocAgg, len(in.Docs)),
		Tasks:     make(map[string]*TaskEntry, len(in.Rows)),
		Coverage:  make(map[string][]CoveragePair),
		DefectsBy: make(map[string][]string),
	}

	// --- catalog nodes -------------------------------------------------
	for _, n := range in.Nodes {
		ownerKey, ownerName := positionKey(n.Owner, in.Org)
		idx.Processes[n.ID] = &ProcNode{
			ID: n.ID, Kind: n.Kind, Name: n.Name,
			ParentIDs: n.ParentIDs(),
			OwnerKey:  ownerKey, OwnerName: ownerName,
		}
		switch n.Kind {
		case responsibility.KindMacro:
			idx.Global.Macros++
		case responsibility.KindProcess:
			idx.Global.Processes++
		case responsibility.KindSubprocess:
			idx.Global.Subprocesses++
		}
	}
	for _, n := range in.Nodes { // children in catalog order (Nodes arrive order-sorted)
		for _, p := range n.ParentIDs() {
			if parent, ok := idx.Processes[p]; ok {
				parent.Children = append(parent.Children, n.ID)
			}
		}
	}

	// --- documents -----------------------------------------------------
	resolver := docResolver{
		byNormKey: make(map[string]string, len(in.Docs)),
		byID:      make(map[string]bool, len(in.Docs)),
	}
	for _, d := range in.Docs {
		resolver.byID[d.ID] = true
		agg := &DocAgg{
			Key: d.ID, ID: d.ID, Title: d.Title, Kind: d.Kind,
			Status: d.Status, Presence: PresenceCatalog,
		}
		if d.Source != nil {
			agg.Provider = d.Source.Provider
			agg.URL = d.Source.URL
			// Join by a freshly computed key with stored fallback — same
			// rule as documents.BuildInventory.
			agg.NormKey = d.Source.NormKey
			if _, k, _ := documents.NormalizeURL(d.Source.URL); k != "" {
				agg.NormKey = k
			}
			if agg.NormKey != "" {
				resolver.byNormKey[agg.NormKey] = d.ID
			}
		}
		idx.Documents[d.ID] = agg
		idx.Global.RegisteredDocs++
	}

	// --- matrix rows ---------------------------------------------------
	type tally struct {
		tasks, noDoc int
	}
	// groupTally is a position's process/subprocess bucket. The denormalized
	// row names ride along so unlinked (empty-id) rows keep their names and
	// two different unlinked processes never merge into one bucket.
	type groupTally struct {
		procID, procName, subID, subName string
		tasks, noDoc                     int
	}
	posByProc := map[string]map[string]*tally{}      // process/subprocess id → position key → tally
	docByProc := map[string]map[string]int{}         // process/subprocess id → doc key → tasks
	docAffects := map[string]map[string]*tally{}     // doc key → dimension key → tally (positions/processes/subprocesses)
	posGroups := map[string]map[string]*groupTally{} // position key → group identity → tally
	posDocs := map[string]map[string]int{}           // position key → doc key → tasks
	workerPos := map[string]map[string]int{}         // worker key → position key → tasks
	workerProc := map[string]map[string]int{}        // worker key → process id → tasks
	covBySub := map[string]*tally{}                  // subprocess id → tally (see coverage pass)
	mergeSeen := map[string][]string{}               // duplicate-task merge key → row ids
	edges := 0

	bump := func(m map[string]map[string]*tally, a, b string, noDoc bool) {
		if a == "" || b == "" {
			return
		}
		inner, ok := m[a]
		if !ok {
			inner = map[string]*tally{}
			m[a] = inner
		}
		t, ok := inner[b]
		if !ok {
			t = &tally{}
			inner[b] = t
		}
		t.tasks++
		if noDoc {
			t.noDoc++
		}
	}
	bumpN := func(m map[string]map[string]int, a, b string) {
		if a == "" || b == "" {
			return
		}
		if m[a] == nil {
			m[a] = map[string]int{}
		}
		m[a][b]++
	}

	for _, r := range in.Rows {
		posKey, posName := positionKey(r.Position, in.Org)
		entry := &TaskEntry{
			ID: r.ID, Order: r.Order, Name: r.Task,
			ProcessID: r.ProcessID, ProcessName: r.ProcessName,
			SubprocessID: r.SubprocessID, SubprocessName: r.SubprocessName,
			PositionKey: posKey, PositionName: posName,
		}
		if wk, wn := workerKey(r.Employee); wk != "" {
			entry.WorkerName = wn
			entry.WorkerEmail = strings.ToLower(strings.TrimSpace(r.Employee.Email))
		}
		if p, ok := idx.Processes[r.ProcessID]; ok {
			entry.ProcessOwner = p.OwnerName
		}

		seenDoc := map[string]bool{}
		for _, l := range responsibility.RowLinkRefs(r) {
			key, _ := resolver.resolve(l.URL)
			if key == "" {
				continue
			}
			if seenDoc[key] {
				continue
			}
			seenDoc[key] = true
			title := l.Label
			if agg, ok := idx.Documents[key]; ok && agg.Title != "" {
				title = agg.Title
			}
			entry.Docs = append(entry.Docs, TaskDoc{Key: key, Title: title, Field: l.Field, URL: l.URL})
		}
		entry.HasDoc = len(entry.Docs) > 0
		idx.Tasks[r.ID] = entry
		idx.Global.Tasks++
		if entry.HasDoc {
			idx.Global.TasksWithDoc++
		} else {
			idx.Global.TasksNoDoc++
		}

		noDoc := !entry.HasDoc
		// Per-node tallies. A row touching an unknown process id still
		// counts globally; the dangling reference shows up as a defect.
		for _, nodeID := range []string{r.ProcessID, r.SubprocessID} {
			if node, ok := idx.Processes[nodeID]; ok {
				node.TaskTotal++
				if noDoc {
					node.TasksNoDoc++
				}
				bump(posByProc, nodeID, posKey, noDoc)
				for _, d := range entry.Docs {
					bumpN(docByProc, nodeID, d.Key)
				}
				edges++
			}
		}
		// Coverage tallies are keyed by subprocess alone, NOT by the row's
		// process id: a catalog PATCH may re-parent a subprocess while the
		// matrix rows keep the old process_id (no row fix-up on re-parent),
		// and a process-keyed tally would silently drop those rows and
		// report a false zero coverage under the new parent.
		if r.SubprocessID != "" {
			t, ok := covBySub[r.SubprocessID]
			if !ok {
				t = &tally{}
				covBySub[r.SubprocessID] = t
			}
			t.tasks++
			if noDoc {
				t.noDoc++
			}
		}

		if posKey != "" {
			pos, ok := idx.Positions[posKey]
			if !ok {
				pos = &PositionAgg{Key: posKey, Name: posName, UnitID: r.Position.UnitID, Raw: r.Position.Raw}
				idx.Positions[posKey] = pos
			}
			pos.TaskTotal++
			pos.TaskIDs = append(pos.TaskIDs, r.ID)
			if noDoc {
				pos.TasksNoDoc++
			} else {
				pos.TasksWithDoc++
			}
			// Group identity: catalog id when linked, normalized name when
			// not — so unlinked rows group by their denormalized names
			// instead of collapsing into one anonymous "" bucket.
			gkProc, gkSub := r.ProcessID, r.SubprocessID
			if gkProc == "" {
				gkProc = "~" + responsibility.NormName(r.ProcessName)
			}
			if gkSub == "" {
				gkSub = "~" + responsibility.NormName(r.SubprocessName)
			}
			if posGroups[posKey] == nil {
				posGroups[posKey] = map[string]*groupTally{}
			}
			gt, ok := posGroups[posKey][gkProc+"|"+gkSub]
			if !ok {
				gt = &groupTally{
					procID: r.ProcessID, procName: r.ProcessName,
					subID: r.SubprocessID, subName: r.SubprocessName,
				}
				posGroups[posKey][gkProc+"|"+gkSub] = gt
			}
			gt.tasks++
			if noDoc {
				gt.noDoc++
			}
			for _, d := range entry.Docs {
				bumpN(posDocs, posKey, d.Key)
			}
			edges++
		}

		workers := append([]responsibility.EmployeeRef{r.Employee}, r.ExtraEmployees...)
		seenWorker := map[string]bool{}
		for _, w := range workers {
			wk, wn := workerKey(w)
			if wk == "" || seenWorker[wk] {
				continue
			}
			seenWorker[wk] = true
			wa, ok := idx.Workers[wk]
			if !ok {
				wa = &WorkerAgg{Key: wk, Name: wn, Email: strings.ToLower(strings.TrimSpace(w.Email))}
				idx.Workers[wk] = wa
			}
			wa.TaskTotal++
			wa.TaskIDs = append(wa.TaskIDs, r.ID)
			bumpN(workerPos, wk, posKey)
			bumpN(workerProc, wk, r.ProcessID)
			edges++
		}

		for _, d := range entry.Docs {
			agg, ok := idx.Documents[d.Key]
			if !ok {
				agg = &DocAgg{Key: d.Key, Title: d.Title, Presence: PresenceMatrix}
				if strings.HasPrefix(d.Key, keyLinkDoc) {
					agg.NormKey = strings.TrimPrefix(d.Key, keyLinkDoc)
					agg.URL = d.URL
					if p, _, _ := documents.NormalizeURL(d.URL); p != "" {
						agg.Provider = p
					}
				}
				idx.Documents[d.Key] = agg
			} else if agg.Presence == PresenceCatalog {
				agg.Presence = PresenceBoth
			}
			if agg.Title == "" {
				agg.Title = d.Title
			}
			agg.TaskTotal++
			// The dimension prefix keeps bump's empty-component guard from
			// firing — guard here so empty cells don't become phantom
			// {Key:"", Name:""} rows in the document's impact lists.
			if posKey != "" {
				bump(docAffects, d.Key, "P|"+posKey, noDoc)
			}
			if r.ProcessID != "" {
				bump(docAffects, d.Key, "PR|"+r.ProcessID, noDoc)
			}
			if r.SubprocessID != "" {
				bump(docAffects, d.Key, "SU|"+r.SubprocessID, noDoc)
			}
			edges++
		}

		// Duplicate detection: same normalized process+subprocess+task is
		// one identity; fan-out across processes is legitimate (a task done
		// in several processes is several rows), so the process is part of
		// the key.
		mk := responsibility.NormName(r.ProcessName) + "|" + responsibility.NormName(r.SubprocessName) + "|" + responsibility.NormName(r.Task)
		mergeSeen[mk] = append(mergeSeen[mk], r.ID)
	}

	// --- assemble sorted per-node lists --------------------------------
	nameOf := func(key string) string {
		switch {
		case strings.HasPrefix(key, "PC"):
			if n, ok := idx.Processes[key]; ok {
				return n.Name
			}
		default:
			if p, ok := idx.Positions[key]; ok {
				return p.Name
			}
			if d, ok := idx.Documents[key]; ok {
				return d.Title
			}
		}
		return key
	}
	sortRefs := func(refs []CountedRef) {
		sort.SliceStable(refs, func(i, j int) bool {
			if refs[i].Count != refs[j].Count {
				return refs[i].Count > refs[j].Count
			}
			return refs[i].Name < refs[j].Name
		})
	}
	refsOf := func(m map[string]*tally) []CountedRef {
		out := make([]CountedRef, 0, len(m))
		for k, t := range m {
			out = append(out, CountedRef{Key: k, Name: nameOf(k), Count: t.tasks, NoDoc: t.noDoc})
		}
		sortRefs(out)
		return out
	}
	refsOfN := func(m map[string]int) []CountedRef {
		out := make([]CountedRef, 0, len(m))
		for k, c := range m {
			out = append(out, CountedRef{Key: k, Name: nameOf(k), Count: c})
		}
		sortRefs(out)
		return out
	}

	for id, node := range idx.Processes {
		node.Positions = refsOf(posByProc[id])
		node.Docs = refsOfN(docByProc[id])
	}

	for key, pos := range idx.Positions {
		groups := make([]PosGroup, 0, len(posGroups[key]))
		for _, t := range posGroups[key] {
			g := PosGroup{
				ProcessID: t.procID, ProcessName: t.procName,
				SubprocessID: t.subID, SubprocessName: t.subName,
				Tasks: t.tasks, NoDoc: t.noDoc,
			}
			// Prefer live catalog names for linked ids; the row's
			// denormalized name stays as the fallback for unlinked ones.
			if n, ok := idx.Processes[t.procID]; ok {
				g.ProcessName = n.Name
			}
			if n, ok := idx.Processes[t.subID]; ok {
				g.SubprocessName = n.Name
			}
			groups = append(groups, g)
		}
		sort.SliceStable(groups, func(i, j int) bool {
			if groups[i].ProcessName != groups[j].ProcessName {
				return groups[i].ProcessName < groups[j].ProcessName
			}
			if groups[i].Tasks != groups[j].Tasks {
				return groups[i].Tasks > groups[j].Tasks
			}
			return groups[i].SubprocessName < groups[j].SubprocessName
		})
		pos.Groups = groups
		pos.Docs = refsOfN(posDocs[key])
	}

	for key, w := range idx.Workers {
		w.Positions = refsOfN(workerPos[key])
		w.Processes = refsOfN(workerProc[key])
	}

	for key, agg := range idx.Documents {
		var positions []CountedRef
		var subs []CountedRef
		var procs []ProcOwnerRef
		for dim, t := range docAffects[key] {
			kind, k, _ := strings.Cut(dim, "|")
			switch kind {
			case "P":
				positions = append(positions, CountedRef{Key: k, Name: nameOf(k), Count: t.tasks})
			case "PR":
				ref := ProcOwnerRef{Key: k, Name: nameOf(k), Count: t.tasks}
				if n, ok := idx.Processes[k]; ok {
					ref.Owner = n.OwnerName
				}
				procs = append(procs, ref)
			case "SU":
				subs = append(subs, CountedRef{Key: k, Name: nameOf(k), Count: t.tasks})
			}
		}
		sortRefs(positions)
		sortRefs(subs)
		sort.SliceStable(procs, func(i, j int) bool {
			if procs[i].Count != procs[j].Count {
				return procs[i].Count > procs[j].Count
			}
			return procs[i].Name < procs[j].Name
		})
		agg.Positions, agg.Processes, agg.Subprocesses = positions, procs, subs
		agg.PositionTotal = len(positions)
		agg.ProcessTotal = len(procs)
		agg.SubprocessTotal = len(subs)
	}

	// Recommended link per document: OpsCore in-app viewer when the page is
	// imported into the portal, external source otherwise. Computed before
	// edges/tasks so both can reuse it.
	for _, agg := range idx.Documents {
		agg.Link, agg.InOpsCore = docLinkFor(agg, idx.BaseURL)
	}
	// Stamp the same link onto each task's document references.
	for _, t := range idx.Tasks {
		for i := range t.Docs {
			if agg, ok := idx.Documents[t.Docs[i].Key]; ok {
				t.Docs[i].Link, t.Docs[i].InOpsCore = agg.Link, agg.InOpsCore
			} else if t.Docs[i].Link == "" {
				t.Docs[i].Link = t.Docs[i].URL
			}
		}
	}

	// --- coverage ------------------------------------------------------
	for id, node := range idx.Processes {
		if node.Kind != responsibility.KindProcess {
			continue
		}
		pairs := make([]CoveragePair, 0, len(node.Children))
		for _, subID := range node.Children {
			sub, ok := idx.Processes[subID]
			if !ok || sub.Kind != responsibility.KindSubprocess {
				continue
			}
			p := CoveragePair{SubprocessID: subID, Name: sub.Name}
			if t, ok := covBySub[subID]; ok {
				p.Tasks, p.NoDoc = t.tasks, t.noDoc
			}
			pairs = append(pairs, p)
		}
		// Gap-severity order: zero-covered first (larger subprocess load
		// would sort higher, but zero-covered have no rows — sort them by
		// name), then fully-undocumented, then by undocumented count desc.
		sort.SliceStable(pairs, func(i, j int) bool {
			zi, zj := pairs[i].Tasks == 0, pairs[j].Tasks == 0
			if zi != zj {
				return zi
			}
			fi, fj := pairs[i].Tasks > 0 && pairs[i].NoDoc == pairs[i].Tasks, pairs[j].Tasks > 0 && pairs[j].NoDoc == pairs[j].Tasks
			if fi != fj {
				return fi
			}
			if pairs[i].NoDoc != pairs[j].NoDoc {
				return pairs[i].NoDoc > pairs[j].NoDoc
			}
			return pairs[i].Name < pairs[j].Name
		})
		idx.Coverage[id] = pairs
	}

	// Zero-covered subprocesses per position zone (processes where the
	// position holds at least one task).
	for _, pos := range idx.Positions {
		zone := map[string]bool{}
		for _, g := range pos.Groups {
			if g.ProcessID != "" {
				zone[g.ProcessID] = true
			}
		}
		// A subprocess shared by several zone processes (extraParentIds)
		// appears in each parent's coverage — dedupe so it is listed once.
		seenZero := map[string]bool{}
		for procID := range zone {
			for _, p := range idx.Coverage[procID] {
				if p.Tasks == 0 && !seenZero[p.SubprocessID] {
					seenZero[p.SubprocessID] = true
					pos.ZeroCoverage = append(pos.ZeroCoverage, CountedRef{Key: p.SubprocessID, Name: p.Name})
				}
			}
		}
		sort.SliceStable(pos.ZeroCoverage, func(i, j int) bool {
			return pos.ZeroCoverage[i].Name < pos.ZeroCoverage[j].Name
		})
	}

	// --- document ↔ document edges (related-pages sections) ------------
	edges += buildDocEdges(idx, in.DocLinks, resolver)
	for _, n := range idx.Processes {
		edges += len(n.ParentIDs)
	}
	for _, d := range idx.Documents {
		if d.Presence == PresenceBoth {
			edges++ // the matrix↔portal stitch itself
		}
		if d.Presence == PresenceBoth || d.Presence == PresenceMatrix {
			idx.Global.MatrixDocs++
		}
	}

	idx.Global.Positions = len(idx.Positions)
	idx.Global.Workers = len(idx.Workers)
	idx.Global.Documents = len(idx.Documents)
	idx.Global.Edges = edges
	if idx.Global.Tasks > 0 {
		idx.Global.NoDocPct = (idx.Global.TasksNoDoc*100 + idx.Global.Tasks/2) / idx.Global.Tasks
	}

	// --- defects, search, checksum -------------------------------------
	buildDefects(idx, in, mergeSeen)
	idx.Search = buildSearch(idx)
	idx.Checksum = checksum(in)
	idx.Version = fmt.Sprintf("v%d-%s", in.BuiltAt.Unix(), idx.Checksum[:8])
	return idx
}

// buildDocEdges wires OutLinks/Backlinks from the portal documents'
// related-pages link sections and returns the number of edges added. A
// document's link to its own source is skipped, duplicates collapse — the
// same rules as documents.BuildInventory's doc-borne pass.
func buildDocEdges(idx *Index, docLinks []documents.DocLinks, resolver docResolver) int {
	edges := 0
	for _, dl := range docLinks {
		src, ok := idx.Documents[dl.ID]
		if !ok {
			continue
		}
		ownKey := ""
		if dl.SourceURL != "" {
			_, ownKey, _ = documents.NormalizeURL(dl.SourceURL)
		}
		seen := map[string]bool{}
		for _, s := range dl.Links {
			key, nk := resolver.resolve(s.URL)
			if key == "" || key == dl.ID || (nk != "" && nk == ownKey) || seen[key] {
				continue
			}
			seen[key] = true
			title := s.Label
			edgeURL := s.URL
			target, known := idx.Documents[key]
			if known {
				if target.Title != "" {
					title = target.Title
				}
				// Prefer the recommended link (OpsCore for imported pages)
				// over the raw related-pages URL.
				if target.Link != "" {
					edgeURL = target.Link
				}
			} else {
				// The URL resolves to nothing the index knows (no registered
				// doc, no matrix reference). Per the DocEdge contract the
				// key must be "" — handing out a key that get_document
				// would reject with E-NOT-FOUND is worse than no key. The
				// raw URL still identifies the material.
				key = ""
			}
			src.OutLinks = append(src.OutLinks, DocEdge{Key: key, Title: title, URL: edgeURL, Origin: OriginPageLinks})
			if known {
				target.Backlinks = append(target.Backlinks, DocEdge{Key: dl.ID, Title: src.Title, URL: src.Link, Origin: OriginPageLinks})
				edges++ // only key-resolved links are graph edges
			}
		}
	}
	return edges
}

// checksum hashes the canonical identity of the inputs: ids + update
// stamps + shape counts. Same data → same checksum, any change → new one.
func checksum(in Input) string {
	h := sha256.New()
	line := func(parts ...string) {
		h.Write([]byte(strings.Join(parts, "|")))
		h.Write([]byte{'\n'})
	}
	ids := make([]string, 0, len(in.Nodes))
	stamp := map[string]string{}
	for _, n := range in.Nodes {
		ids = append(ids, n.ID)
		stamp[n.ID] = n.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	for _, r := range in.Rows {
		ids = append(ids, r.ID)
		stamp[r.ID] = r.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	for _, d := range in.Docs {
		ids = append(ids, d.ID)
		stamp[d.ID] = d.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	sort.Strings(ids)
	for _, id := range ids {
		line(id, stamp[id])
	}
	links := make([]string, 0, len(in.DocLinks))
	for _, dl := range in.DocLinks {
		for _, s := range dl.Links {
			links = append(links, dl.ID+"|"+s.URL)
		}
	}
	sort.Strings(links)
	for _, l := range links {
		line(l)
	}
	return hex.EncodeToString(h.Sum(nil))
}
