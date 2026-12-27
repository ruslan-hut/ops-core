package wikigraph

import (
	"sort"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// NbNode is one node of a neighborhood.
type NbNode struct {
	Key     string `json:"key"`
	GraphID string `json:"graphId,omitempty"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Tasks   int    `json:"tasks,omitempty"`
	Depth   int    `json:"depth"`
	Extra   string `json:"extra,omitempty"`
}

// NbEdge is one edge of a neighborhood. Structural edges carry no id.
type NbEdge struct {
	ID     string `json:"id,omitempty"`
	R      string `json:"r"`
	From   string `json:"from"`
	To     string `json:"to"`
	Class  string `json:"class,omitempty"`
	Origin string `json:"origin,omitempty"`
	Src    string `json:"src,omitempty"`
	Status string `json:"status,omitempty"`
	Local  bool   `json:"local,omitempty"`
}

// NbResult is what the canvas draws.
type NbResult struct {
	Center    string   `json:"center"`
	Nodes     []NbNode `json:"nodes"`
	Edges     []NbEdge `json:"edges"`
	Truncated bool     `json:"truncated,omitempty"`
}

// maxNbNodes caps a neighborhood so a hub (a process with 245 tasks) does
// not flood the canvas; the card lists carry the full picture.
const maxNbNodes = 160

// Neighborhood collects the nodes within hops of key and the edges among
// them. types narrows which node kinds are expanded; classes narrows reg
// edges by link class (empty = all, never filtered by default).
func Neighborhood(idx *Index, key string, hops int, types, classes []string) NbResult {
	wantType := map[string]bool{}
	for _, t := range types {
		wantType[t] = true
	}
	wantClass := map[string]bool{}
	for _, c := range classes {
		wantClass[c] = true
	}
	allowType := func(k string) bool { return len(wantType) == 0 || wantType[k] }
	allowClass := func(c string) bool { return len(wantClass) == 0 || wantClass[c] }

	res := NbResult{Center: key}
	depth := map[string]int{key: 0}
	edges := map[string]NbEdge{}
	addEdge := func(e NbEdge) {
		id := e.R + "|" + e.From + "|" + e.To
		if _, ok := edges[id]; !ok {
			edges[id] = e
		}
	}
	frontier := []string{key}
	for d := 0; d < hops && len(depth) < maxNbNodes; d++ {
		var next []string
		visit := func(from, to, kind string) {
			if !allowType(kind) {
				return
			}
			if _, seen := depth[to]; !seen {
				if len(depth) >= maxNbNodes {
					res.Truncated = true
					return
				}
				depth[to] = d + 1
				next = append(next, to)
			}
		}
		for _, k := range frontier {
			switch kind := idx.KindOf(k); kind {
			case TypeProcess:
				p := idx.Procs[k]
				for _, sid := range p.SubIDs {
					visit(k, sid, TypeSubprocess)
					addEdge(NbEdge{R: "sub_of", From: sid, To: k})
				}
				if p.OwnerSet && p.OwnerKey != "" && idx.Positions[p.OwnerKey] != nil {
					visit(k, p.OwnerKey, TypePosition)
					addEdge(NbEdge{R: "owner", From: k, To: p.OwnerKey})
				}
				for _, c := range p.Docs {
					visit(k, c.Key, TypeDocument)
				}
				if p.Regulation != "" {
					visit(k, p.Regulation, TypeDocument)
					addEdge(NbEdge{R: graph.EdgeRegProc, From: p.Regulation, To: k, Class: graph.ClassConcerns})
				}
			case TypeSubprocess:
				s := idx.Subs[k]
				for _, pid := range s.ProcIDs {
					visit(k, pid, TypeProcess)
					addEdge(NbEdge{R: "sub_of", From: k, To: pid})
				}
				for _, tk := range s.TaskKeys {
					visit(k, tk, TypeTask)
					addEdge(NbEdge{R: "in_sub", From: tk, To: k})
				}
			case TypeTask:
				t := idx.Tasks[k]
				for _, pr := range t.Procs {
					visit(k, pr.Key, TypeProcess)
					addEdge(NbEdge{R: "in_proc", From: k, To: pr.Key})
				}
				for _, sr := range t.Subs {
					visit(k, sr.Key, TypeSubprocess)
					addEdge(NbEdge{R: "in_sub", From: k, To: sr.Key})
				}
				for _, pk := range t.PositionKeys {
					visit(k, pk, TypePosition)
					addEdge(NbEdge{R: "exec", From: k, To: pk})
				}
				for _, ek := range t.EmployeeKeys {
					visit(k, ek, TypeEmployee)
					addEdge(NbEdge{R: "does", From: k, To: ek})
				}
				for _, dl := range t.Docs {
					if !allowClass(dl.Class) {
						continue
					}
					visit(k, dl.Key, TypeDocument)
					addEdge(NbEdge{ID: dl.EdgeID, R: graph.EdgeReg, From: dl.Key, To: k, Class: dl.Class, Origin: dl.Origin, Src: dl.Src, Local: dl.Local})
				}
			case TypePosition:
				p := idx.Positions[k]
				for _, tk := range p.TaskKeys {
					visit(k, tk, TypeTask)
					addEdge(NbEdge{R: "exec", From: tk, To: k})
				}
			case TypeEmployee:
				e := idx.Employees[k]
				for _, tk := range e.TaskKeys {
					visit(k, tk, TypeTask)
					addEdge(NbEdge{R: "does", From: tk, To: k})
				}
				for _, pk := range e.PositionKeys {
					visit(k, pk, TypePosition)
					addEdge(NbEdge{R: "holds", From: k, To: pk})
				}
			case TypeDocument:
				d := idx.Docs[k]
				for _, dl := range d.TaskLinks {
					if !allowClass(dl.Class) {
						continue
					}
					visit(k, dl.Key, TypeTask)
					addEdge(NbEdge{ID: dl.EdgeID, R: graph.EdgeReg, From: k, To: dl.Key, Class: dl.Class, Origin: dl.Origin, Src: dl.Src, Local: dl.Local})
				}
				for _, r := range d.Req {
					visit(k, r.Key, TypeDocument)
					addEdge(NbEdge{ID: r.ID, R: graph.EdgeReq, From: k, To: r.Key, Origin: r.Origin, Status: r.Status})
				}
				for _, r := range d.ReqBy {
					visit(k, r.Key, TypeDocument)
					addEdge(NbEdge{ID: r.ID, R: graph.EdgeReq, From: r.Key, To: k, Origin: r.Origin, Status: r.Status})
				}
				for _, cid := range d.Defines {
					visit(k, cid, TypeConcept)
					addEdge(NbEdge{R: graph.EdgeDefines, From: k, To: cid})
				}
				for _, cid := range d.Assumes {
					visit(k, cid, TypeConcept)
					addEdge(NbEdge{R: graph.EdgeAssumes, From: k, To: cid})
				}
				for _, dk := range d.DirKeys {
					visit(k, dk, TypeDirection)
					addEdge(NbEdge{R: graph.EdgeInDir, From: k, To: dk})
				}
			case TypeConcept:
				c := idx.Concepts[k]
				for _, did := range c.DefinedBy {
					visit(k, did, TypeDocument)
					addEdge(NbEdge{R: graph.EdgeDefines, From: did, To: k})
				}
				for _, did := range c.AssumedBy {
					visit(k, did, TypeDocument)
					addEdge(NbEdge{R: graph.EdgeAssumes, From: did, To: k})
				}
			case TypeDirection:
				dir := idx.Dirs[k]
				for _, did := range dir.Docs {
					visit(k, did, TypeDocument)
					addEdge(NbEdge{R: graph.EdgeInDir, From: did, To: k})
				}
			case TypeDefect:
				d := idx.Defects[k]
				for _, pk := range d.Procs {
					visit(k, pk, TypeProcess)
					addEdge(NbEdge{R: "defect", From: k, To: pk})
				}
				for _, tk := range d.Tasks {
					visit(k, tk, TypeTask)
					addEdge(NbEdge{R: "defect", From: k, To: tk})
				}
				for _, dk := range d.Docs {
					visit(k, dk, TypeDocument)
					addEdge(NbEdge{R: "defect", From: k, To: dk})
				}
			}
		}
		frontier = next
	}
	// Edge ids for stored edges found through the task side are filled
	// above; defects touching any collected node are added as edges too.
	for k := range depth {
		for _, did := range idx.DefectsBy[k] {
			if _, seen := depth[did]; seen {
				addEdge(NbEdge{R: "defect", From: did, To: k})
			}
		}
	}
	for k, d := range depth {
		n := NbNode{Key: k, GraphID: idx.GraphID[k], Kind: idx.KindOf(k), Depth: d}
		n.Name, n.Extra, n.Tasks = nodeFacts(idx, k)
		res.Nodes = append(res.Nodes, n)
	}
	sort.Slice(res.Nodes, func(i, j int) bool {
		if res.Nodes[i].Depth != res.Nodes[j].Depth {
			return res.Nodes[i].Depth < res.Nodes[j].Depth
		}
		return res.Nodes[i].Key < res.Nodes[j].Key
	})
	for _, e := range edges {
		if _, ok := depth[e.From]; !ok {
			continue
		}
		if _, ok := depth[e.To]; !ok {
			continue
		}
		res.Edges = append(res.Edges, e)
	}
	sort.Slice(res.Edges, func(i, j int) bool {
		a, b := res.Edges[i], res.Edges[j]
		if a.R != b.R {
			return a.R < b.R
		}
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
	if res.Nodes == nil {
		res.Nodes = []NbNode{}
	}
	if res.Edges == nil {
		res.Edges = []NbEdge{}
	}
	return res
}
