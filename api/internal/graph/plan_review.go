package graph

import (
	"sort"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// What the import wizard asks the editor beyond keep/overwrite: which
// matches it already knows, which sheet rows duplicate a graph task under
// another subprocess, and which subprocesses hang under a process with no
// task. All three are computed by the pure planner; the commit re-plans and
// acts only on what the fresh plan still lists.

// Where a remembered match came from.
const (
	RememberedSaved  = "saved"  // picked in an earlier import (graph_meta.corrections)
	RememberedPortal = "portal" // the portal's own rows / owners link this text unanimously
)

// Remembered is a cell the matcher could not resolve that the plan filled
// from memory instead of listing it as unmatched. The wizard shows it with
// its dropdown preset, so the editor can change or forget it.
type Remembered struct {
	Kind   string `json:"kind"` // position | employee
	Raw    string `json:"raw"`
	ID     string `json:"id"`
	Source string `json:"source"`
}

// SheetDuplicate is a matrix row from the Sheets import (no graph id, not
// claimed by any file task) whose task text and process match a graph task
// filed under another (or no) subprocess — the same task counted twice.
type SheetDuplicate struct {
	RowID           string `json:"rowId"`
	Task            string `json:"task"`
	Process         string `json:"process"`
	Subprocess      string `json:"subprocess"`
	GraphID         string `json:"graphId"`
	GraphSubprocess string `json:"graphSubprocess"`
	// retarget is the hashed task key an edge addresses the row by, moved
	// onto the graph task when the row goes (empty: nothing to move).
	retarget string
}

// EmptySubprocess is a subprocess attached to a process the file lists,
// with no matrix row under that pair. InFile: the build itself places it
// there (its counters count it too, so detaching would only come back on
// the next import) — the wizard offers to detach only the others.
type EmptySubprocess struct {
	ProcessID      string `json:"processId"`
	ProcessName    string `json:"processName"`
	SubprocessID   string `json:"subprocessId"`
	SubprocessName string `json:"subprocessName"`
	InFile         bool   `json:"inFile"`
}

// DetachReq is one empty subprocess the editor detaches from a process.
type DetachReq struct {
	Subprocess string `json:"subprocess"`
	Process    string `json:"process"`
}

// ---------------------------------------------------------------------------
// remembered matches
// ---------------------------------------------------------------------------

// learn collects the portal's own answers: every position / worker text
// that the rows and process owners link to exactly one id. A text linked
// to two different ids teaches nothing.
func (p *planner) learn() {
	p.learnedPos = map[string]string{}
	p.learnedEmp = map[string]string{}
	put := func(m map[string]string, raw, id string) {
		k := norm(raw)
		if k == "" || id == "" {
			return
		}
		if cur, ok := m[k]; ok && cur != id {
			m[k] = ""
			return
		}
		m[k] = id
	}
	for _, r := range p.snap.Rows {
		put(p.learnedPos, r.Position.Raw, r.Position.UnitID)
		put(p.learnedEmp, r.Employee.Raw, strings.ToLower(r.Employee.Email))
		for _, e := range r.ExtraEmployees {
			put(p.learnedEmp, e.Raw, strings.ToLower(e.Email))
		}
	}
	for _, n := range p.snap.Nodes {
		put(p.learnedPos, n.Owner.Raw, n.Owner.UnitID)
	}
	if p.snap.Meta != nil {
		p.saved = p.snap.Meta.Corrections
	}
}

// pick resolves a cell the way positionRef / employeeRef need it: the
// request's pick, then a saved pick, then the matcher, then the portal's
// own link. A request entry with an empty id means "forget": only the
// matcher answers.
func (p *planner) pick(kind, raw string, req, saved, learned map[string]string, match func(string) responsibility.MatchResult) (string, bool, responsibility.MatchResult) {
	forget := false
	if id, ok := req[raw]; ok {
		if id != "" {
			return id, true, responsibility.MatchResult{}
		}
		forget = true
	}
	if !forget {
		if id := saved[raw]; id != "" {
			p.remember(kind, raw, id, RememberedSaved)
			return id, true, responsibility.MatchResult{}
		}
	}
	if match == nil {
		return "", false, responsibility.MatchResult{}
	}
	res := match(raw)
	if res.ID != "" || forget {
		return res.ID, res.ID != "", res
	}
	if id := learned[norm(raw)]; id != "" {
		p.remember(kind, raw, id, RememberedPortal)
		return id, true, res
	}
	return "", false, res
}

func (p *planner) remember(kind, raw, id, source string) {
	k := kind + "|" + raw
	if p.rememberedSeen[k] {
		return
	}
	p.rememberedSeen[k] = true
	p.remembered = append(p.remembered, Remembered{Kind: kind, Raw: raw, ID: id, Source: source})
}

// mergeCorrections is what the commit stores for the next import: the
// saved position and worker picks, overlaid by the request (an empty id
// forgets), plus the portal links this plan used — from now on they are
// explicit picks. Document picks are not kept: a matched document keeps its
// pipeline id in graph_ids already.
func (p *planner) mergeCorrections() Corrections {
	merge := func(saved, req map[string]string, kind string) map[string]string {
		out := map[string]string{}
		for k, v := range saved {
			if v != "" {
				out[k] = v
			}
		}
		for k, v := range req {
			if v == "" {
				delete(out, k)
			} else {
				out[k] = v
			}
		}
		for _, r := range p.remembered {
			if r.Kind == kind && r.Source == RememberedPortal {
				if _, ok := req[r.Raw]; !ok {
					out[r.Raw] = r.ID
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return Corrections{
		Positions: merge(p.saved.Positions, p.corr.Positions, KindPosition),
		Employees: merge(p.saved.Employees, p.corr.Employees, KindEmployee),
	}
}

// ---------------------------------------------------------------------------
// sheet rows duplicating a graph task
// ---------------------------------------------------------------------------

func (p *planner) sheetDuplicates(seenRows map[string]bool) {
	byText := map[string][]FTask{}
	for _, ft := range p.file.Task {
		byText[norm(ft.T)] = append(byText[norm(ft.T)], ft)
	}
	keyRows := map[string]int{}
	for _, r := range p.snap.Rows {
		keyRows[TaskKeyFor(norm(r.SubprocessName), norm(r.Task))]++
	}
	for _, r := range p.snap.Rows {
		if r.GraphTaskID != "" || seenRows[r.ID] {
			continue
		}
		for _, ft := range byText[norm(r.Task)] {
			if norm(r.SubprocessName) == norm(ft.Sub) || !inProcs(r.ProcessName, ft.Procs) {
				continue
			}
			d := SheetDuplicate{
				RowID: r.ID, Task: r.Task, Process: r.ProcessName, Subprocess: r.SubprocessName,
				GraphID: ft.ID, GraphSubprocess: ft.Sub,
			}
			if old := TaskKeyFor(norm(r.SubprocessName), norm(r.Task)); p.edgeKeys[old] && keyRows[old] == 1 {
				d.retarget = old
			}
			p.res.SheetDups = append(p.res.SheetDups, d)
			break
		}
	}
	sort.SliceStable(p.res.SheetDups, func(i, j int) bool {
		a, b := p.res.SheetDups[i], p.res.SheetDups[j]
		if a.Process != b.Process {
			return a.Process < b.Process
		}
		return a.Task < b.Task
	})
}

// inProcs: the row's process is one of the task's, or the row has none.
func inProcs(process string, procs []string) bool {
	if norm(process) == "" {
		return true
	}
	for _, pr := range procs {
		if norm(pr) == norm(process) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// empty subprocesses
// ---------------------------------------------------------------------------

func (p *planner) emptySubprocesses() {
	nodes := map[string]responsibility.Node{}
	for _, n := range p.snap.Nodes {
		nodes[n.ID] = n
	}
	for _, nr := range p.res.Nodes {
		nodes[nr.Node.ID] = nr.Node
	}
	rows := map[string]responsibility.Row{}
	for _, r := range p.snap.Rows {
		rows[r.ID] = r
	}
	for _, rr := range p.res.Rows {
		rows[rr.Row.ID] = rr.Row
	}
	byID, byName := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		if r.ProcessID != "" && r.SubprocessID != "" {
			byID[r.ProcessID+"|"+r.SubprocessID] = true
		}
		byName[norm(r.ProcessName)+"|"+norm(r.SubprocessName)] = true
	}
	inFile := map[string]bool{}
	for _, fs := range p.file.Sub {
		inFile[p.procKey[fs.Proc]+"|"+p.subKey[fs.ID]] = true
	}
	procs := map[string]bool{}
	for _, id := range p.procKey {
		procs[id] = true
	}
	for _, sub := range nodes {
		if sub.Kind != responsibility.KindSubprocess {
			continue
		}
		for _, pid := range sub.ParentIDs() {
			proc, ok := nodes[pid]
			if !procs[pid] || !ok {
				continue
			}
			if byID[pid+"|"+sub.ID] || byName[norm(proc.Name)+"|"+norm(sub.Name)] {
				continue
			}
			p.res.EmptySubs = append(p.res.EmptySubs, EmptySubprocess{
				ProcessID: pid, ProcessName: proc.Name, SubprocessID: sub.ID, SubprocessName: sub.Name,
				InFile: inFile[pid+"|"+sub.ID],
			})
		}
	}
	sort.Slice(p.res.EmptySubs, func(i, j int) bool {
		a, b := p.res.EmptySubs[i], p.res.EmptySubs[j]
		if a.ProcessName != b.ProcessName {
			return a.ProcessName < b.ProcessName
		}
		return a.SubprocessName < b.SubprocessName
	})
}
