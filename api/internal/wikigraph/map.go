package wikigraph

import (
	"sort"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// The whole-graph map behind /graph: every node, each placed in exactly
// one cluster of a grouping tree, plus every edge among them. The client
// lays the tree out (nested circles) and collapses clusters by zoom, so
// the server only decides membership — deterministically, so a cluster
// does not change its members between two loads of the same index.

// Map groupings (?by=).
const (
	MapByProcess   = "process"
	MapByOrg       = "org"
	MapByDirection = "direction"
	MapByNone      = "none"
)

// Cluster kinds the client styles and labels.
const (
	ClusterAll        = "all"
	ClusterMacro      = "macro"
	ClusterProcess    = "process"
	ClusterSubprocess = "subprocess"
	ClusterUnit       = "unit"
	ClusterDirection  = "direction"
	ClusterSection    = "section"
	ClusterUnassigned = "unassigned"
)

// maxOrgDepth caps the unit chain walked above a position, the same guard
// the org tree applies to itself.
const maxOrgDepth = 8

// OrgLookup is the slice of the org tree the org grouping reads, satisfied
// by an adapter over *orgstructure.Resolver. Read per request — nothing
// derived from the tree is stored in the index.
type OrgLookup interface {
	// ContainerOf is the unit a unit sits in, the unit itself for a root,
	// "" for an id the tree has never seen.
	ContainerOf(unitID string) string
	UnitName(unitID string) string
}

// MapCluster is one node of the grouping tree. Parent is an index into
// Clusters, -1 for a top-level cluster. Key is set when the cluster is
// itself a graph node (a process, a subprocess, a direction).
type MapCluster struct {
	ID     string         `json:"id"`
	Parent int            `json:"parent"`
	Level  int            `json:"level"`
	Kind   string         `json:"kind"`
	Key    string         `json:"key,omitempty"`
	Name   string         `json:"name"`
	Size   int            `json:"size"`
	ByKind map[string]int `json:"byKind"`
}

// MapNode is one graph node. C indexes its cluster; Alt counts the other
// clusters it could have gone to (a task in three subprocesses has Alt 2).
type MapNode struct {
	Key   string `json:"key"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	C     int    `json:"c"`
	Alt   int    `json:"alt,omitempty"`
	Tasks int    `json:"tasks,omitempty"`
}

// MapResult is the whole map. Edges are [from, to, rel, class] — indices
// into Nodes, Rels and Classes; class is -1 when the edge carries none.
type MapResult struct {
	By       string       `json:"by"`
	Version  string       `json:"version"`
	Clusters []MapCluster `json:"clusters"`
	Nodes    []MapNode    `json:"nodes"`
	Edges    [][4]int     `json:"edges"`
	Rels     []string     `json:"rels"`
	Classes  []string     `json:"classes"`
}

// ValidMapBy reports whether by names a grouping.
func ValidMapBy(by string) bool {
	switch by {
	case MapByProcess, MapByOrg, MapByDirection, MapByNone:
		return true
	}
	return false
}

// mapBuilder accumulates clusters by id so a path is created once.
type mapBuilder struct {
	idx      *Index
	clusters []MapCluster
	byID     map[string]int
}

func (b *mapBuilder) cluster(id string, parent int, kind, key, name string) int {
	if i, ok := b.byID[id]; ok {
		return i
	}
	level := 0
	if parent >= 0 {
		level = b.clusters[parent].Level + 1
	}
	b.clusters = append(b.clusters, MapCluster{ID: id, Parent: parent, Level: level, Kind: kind, Key: key, Name: name, ByKind: map[string]int{}})
	b.byID[id] = len(b.clusters) - 1
	return len(b.clusters) - 1
}

func (b *mapBuilder) unassigned() int {
	return b.cluster("unassigned", -1, ClusterUnassigned, "", "")
}

// BuildMap places every node of the index into one cluster of the chosen
// grouping. org may be nil; the org grouping then puts everything in
// Unassigned (the handler refuses it before that). Pure.
func BuildMap(idx *Index, org OrgLookup, by string, defects bool) MapResult {
	b := &mapBuilder{idx: idx, byID: map[string]int{}}
	res := MapResult{By: by, Version: idx.Version}

	keys := mapKeys(idx, defects)
	pos := make(map[string]int, len(keys))
	for i, k := range keys {
		pos[k] = i
	}
	place := make([]int, len(keys)) // node → cluster, -1 = not yet placed
	alt := make([]int, len(keys))
	for i := range place {
		place[i] = -1
	}
	set := func(k string, c, others int) {
		if i, ok := pos[k]; ok && c >= 0 {
			place[i] = c
			if others > 0 {
				alt[i] = others
			}
		}
	}
	at := func(k string) int {
		if i, ok := pos[k]; ok {
			return place[i]
		}
		return -1
	}

	switch by {
	case MapByProcess:
		placeByProcess(b, idx, set, at)
	case MapByOrg:
		placeByOrg(b, idx, org, set, at)
	case MapByDirection:
		placeByDirection(b, idx, set, at)
	default:
		all := b.cluster("all", -1, ClusterAll, "", "")
		for _, k := range keys {
			set(k, all, 0)
		}
	}

	edges, rels, classes := mapEdges(idx, pos, defects)
	res.Rels, res.Classes, res.Edges = rels, classes, edges

	// Whatever the rules left unplaced takes the cluster most of its
	// neighbours are in; a few synchronous passes let that ripple one step
	// at a time (a task through its documents, then its process through
	// its tasks) without depending on map order.
	adj := make([][]int, len(keys))
	for _, e := range edges {
		adj[e[0]] = append(adj[e[0]], e[1])
		adj[e[1]] = append(adj[e[1]], e[0])
	}
	for pass := 0; pass < 3; pass++ {
		next := append([]int(nil), place...)
		changed := false
		for i := range keys {
			if place[i] >= 0 {
				continue
			}
			votes := map[int]int{}
			for _, j := range adj[i] {
				if place[j] >= 0 {
					votes[place[j]]++
				}
			}
			best, bestN := -1, 0
			for c, n := range votes {
				if n > bestN || (n == bestN && c < best) {
					best, bestN = c, n
				}
			}
			if best >= 0 {
				next[i] = best
				changed = true
			}
		}
		place = next
		if !changed {
			break
		}
	}

	res.Nodes = make([]MapNode, len(keys))
	for i, k := range keys {
		c := place[i]
		if c < 0 {
			c = b.unassigned()
		}
		name, _, tasks := nodeFacts(idx, k)
		res.Nodes[i] = MapNode{Key: k, Kind: idx.KindOf(k), Name: name, C: c, Alt: alt[i], Tasks: tasks}
	}

	res.Clusters = collapseChains(b.clusters, res.Nodes)
	// Sizes and kind breakdowns roll up the tree.
	for _, n := range res.Nodes {
		for c := n.C; c >= 0; c = res.Clusters[c].Parent {
			res.Clusters[c].Size++
			res.Clusters[c].ByKind[n.Kind]++
		}
	}
	return res
}

// collapseChains drops every cluster that holds no node of its own and
// exactly one child cluster — a wrapper the reader would have to open only
// to find one thing inside (the single macro a graph.json import creates).
// The child takes its place; levels are recomputed and node cluster
// indices rewritten in place.
func collapseChains(cs []MapCluster, nodes []MapNode) []MapCluster {
	direct := make([]int, len(cs))
	for _, n := range nodes {
		direct[n.C]++
	}
	children := make([][]int, len(cs))
	for i, c := range cs {
		if c.Parent >= 0 {
			children[c.Parent] = append(children[c.Parent], i)
		}
	}
	drop := make([]bool, len(cs))
	for i := range cs {
		drop[i] = direct[i] == 0 && len(children[i]) == 1
	}
	// The same at the top: one wrapper next to nothing but Unassigned.
	top := -1
	for i, c := range cs {
		if c.Parent >= 0 || c.Kind == ClusterUnassigned {
			continue
		}
		if top != -1 {
			top = -2
			break
		}
		top = i
	}
	if top >= 0 && direct[top] == 0 && len(children[top]) > 0 {
		drop[top] = true
	}
	// A kept cluster's parent is its nearest kept ancestor.
	keptParent := func(i int) int {
		p := cs[i].Parent
		for p >= 0 && drop[p] {
			p = cs[p].Parent
		}
		return p
	}
	newIdx := make([]int, len(cs))
	out := make([]MapCluster, 0, len(cs))
	for i, c := range cs {
		if drop[i] {
			newIdx[i] = -1
			continue
		}
		newIdx[i] = len(out)
		out = append(out, c)
	}
	// Parents come before children in cs (a path is built root-first), so
	// one forward pass sets every level.
	for i := range cs {
		if drop[i] {
			continue
		}
		o := &out[newIdx[i]]
		if p := keptParent(i); p >= 0 {
			o.Parent = newIdx[p]
			o.Level = out[o.Parent].Level + 1
		} else {
			o.Parent, o.Level = -1, 0
		}
	}
	for i := range nodes {
		nodes[i].C = newIdx[nodes[i].C]
	}
	return out
}

// mapKeys lists every node key in a stable order: by kind, then key.
func mapKeys(idx *Index, defects bool) []string {
	var keys []string
	add := func(m []string) {
		sort.Strings(m)
		keys = append(keys, m...)
	}
	add(keysOf(idx.Procs))
	add(keysOf(idx.Subs))
	add(keysOf(idx.Tasks))
	add(keysOf(idx.Positions))
	add(keysOf(idx.Employees))
	add(keysOf(idx.Docs))
	add(keysOf(idx.Concepts))
	add(keysOf(idx.Dirs))
	if defects {
		add(keysOf(idx.Defects))
	}
	return keys
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// mapEdges lists the edges among the given nodes, the same relations the
// neighborhood draws, each once.
func mapEdges(idx *Index, pos map[string]int, defects bool) ([][4]int, []string, []string) {
	relIdx, classIdx := map[string]int{}, map[string]int{}
	var rels, classes []string
	seen := map[[3]int]bool{}
	var out [][4]int
	add := func(r, from, to, class string) {
		f, ok1 := pos[from]
		t, ok2 := pos[to]
		if !ok1 || !ok2 || f == t {
			return
		}
		ri, ok := relIdx[r]
		if !ok {
			ri = len(rels)
			relIdx[r] = ri
			rels = append(rels, r)
		}
		id := [3]int{f, t, ri}
		if seen[id] {
			return
		}
		seen[id] = true
		ci := -1
		if class != "" {
			if ci, ok = classIdx[class]; !ok {
				ci = len(classes)
				classIdx[class] = ci
				classes = append(classes, class)
			}
		}
		out = append(out, [4]int{f, t, ri, ci})
	}
	for _, k := range keysSorted(idx.Procs) {
		p := idx.Procs[k]
		for _, sid := range p.SubIDs {
			add("sub_of", sid, k, "")
		}
		if p.OwnerSet && p.OwnerKey != "" {
			add("owner", k, p.OwnerKey, "")
		}
		if p.Regulation != "" {
			add(graph.EdgeRegProc, p.Regulation, k, graph.ClassConcerns)
		}
	}
	for _, k := range keysSorted(idx.Tasks) {
		t := idx.Tasks[k]
		for _, r := range t.Procs {
			add("in_proc", k, r.Key, "")
		}
		for _, r := range t.Subs {
			add("in_sub", k, r.Key, "")
		}
		for _, pk := range t.PositionKeys {
			add("exec", k, pk, "")
		}
		for _, ek := range t.EmployeeKeys {
			add("does", k, ek, "")
		}
		for _, dl := range t.Docs {
			add(graph.EdgeReg, dl.Key, k, dl.Class)
		}
	}
	for _, k := range keysSorted(idx.Employees) {
		for _, pk := range idx.Employees[k].PositionKeys {
			add("holds", k, pk, "")
		}
	}
	for _, k := range keysSorted(idx.Docs) {
		d := idx.Docs[k]
		for _, r := range d.Req {
			add(graph.EdgeReq, k, r.Key, "")
		}
		for _, cid := range d.Defines {
			add(graph.EdgeDefines, k, cid, "")
		}
		for _, cid := range d.Assumes {
			add(graph.EdgeAssumes, k, cid, "")
		}
		for _, dk := range d.DirKeys {
			add(graph.EdgeInDir, k, dk, "")
		}
	}
	if defects {
		for _, k := range keysSorted(idx.Defects) {
			d := idx.Defects[k]
			for _, x := range d.Procs {
				add("defect", k, x, "")
			}
			for _, x := range d.Tasks {
				add("defect", k, x, "")
			}
			for _, x := range d.Docs {
				add("defect", k, x, "")
			}
		}
	}
	if out == nil {
		out = [][4]int{}
	}
	if rels == nil {
		rels = []string{}
	}
	if classes == nil {
		classes = []string{}
	}
	return out, rels, classes
}

func keysSorted[V any](m map[string]V) []string {
	k := keysOf(m)
	sort.Strings(k)
	return k
}

// firstByName picks the key with the smallest display name (key breaks a
// tie) among those name() knows; "" when none.
func firstByName(keys []string, name func(string) (string, bool)) string {
	best, bestName := "", ""
	for _, k := range keys {
		n, ok := name(k)
		if !ok {
			continue
		}
		if best == "" || n < bestName || (n == bestName && k < best) {
			best, bestName = k, n
		}
	}
	return best
}

// --- by process: macro → process → subprocess ---------------------------

func placeByProcess(b *mapBuilder, idx *Index, set func(string, int, int), at func(string) int) {
	procName := func(k string) (string, bool) {
		if p := idx.Procs[k]; p != nil {
			return p.Name, true
		}
		return "", false
	}
	subName := func(k string) (string, bool) {
		if s := idx.Subs[k]; s != nil {
			return s.Name, true
		}
		return "", false
	}
	macroName := func(k string) (string, bool) {
		if m, ok := idx.Macros[k]; ok {
			return m.Name, true
		}
		return "", false
	}
	procCluster := map[string]int{}
	for _, k := range keysSorted(idx.Procs) {
		p := idx.Procs[k]
		// A process outside any macro is a top-level cluster of its own —
		// a graph.json import carries no macros at all.
		parent := -1
		if mk := firstByName(p.ParentIDs, macroName); mk != "" {
			parent = b.cluster("m:"+mk, -1, ClusterMacro, "", idx.Macros[mk].Name)
		}
		c := b.cluster("p:"+k, parent, ClusterProcess, k, p.Name)
		procCluster[k] = c
		set(k, c, 0)
	}
	subCluster := map[string]int{}
	for _, k := range keysSorted(idx.Subs) {
		s := idx.Subs[k]
		parent := b.unassigned()
		if pk := firstByName(s.ProcIDs, procName); pk != "" {
			parent = procCluster[pk]
		}
		c := b.cluster("s:"+k, parent, ClusterSubprocess, k, s.Name)
		subCluster[k] = c
		set(k, c, len(s.ProcIDs)-1)
	}
	for _, k := range keysSorted(idx.Tasks) {
		t := idx.Tasks[k]
		subs, procs := refKeys(t.Subs), refKeys(t.Procs)
		if sk := firstByName(subs, subName); sk != "" {
			set(k, subCluster[sk], len(subs)-1)
		} else if pk := firstByName(procs, procName); pk != "" {
			set(k, procCluster[pk], len(procs)-1)
		}
	}
	for _, k := range keysSorted(idx.Positions) {
		p := idx.Positions[k]
		if len(p.ByProc) > 0 {
			if c, ok := procCluster[p.ByProc[0].Key]; ok {
				set(k, c, len(p.ByProc)-1)
			}
		}
	}
	for _, k := range keysSorted(idx.Employees) {
		e := idx.Employees[k]
		for _, pk := range e.PositionKeys {
			if c := at(pk); c >= 0 {
				set(k, c, len(e.PositionKeys)-1)
				break
			}
		}
	}
	for _, k := range keysSorted(idx.Docs) {
		d := idx.Docs[k]
		// Subs and Procs are by task count, desc: the first is where the
		// document is used most.
		switch {
		case len(d.Subs) > 0 && hasKey(subCluster, d.Subs[0].Key):
			set(k, subCluster[d.Subs[0].Key], len(d.Subs)-1)
		case len(d.Procs) > 0 && hasKey(procCluster, d.Procs[0].Key):
			set(k, procCluster[d.Procs[0].Key], len(d.Procs)-1)
		}
	}
	placeConcepts(idx, set, at)
}

// --- by org: the 1C unit chain above each position ----------------------

func placeByOrg(b *mapBuilder, idx *Index, org OrgLookup, set func(string, int, int), at func(string) int) {
	if org == nil {
		return
	}
	// unitCluster builds the chain root → … → unit and returns the unit's
	// cluster; -1 when the tree has never seen the unit.
	memo := map[string]int{}
	var unitCluster func(id string, depth int) int
	unitCluster = func(id string, depth int) int {
		if c, ok := memo[id]; ok {
			return c
		}
		up := org.ContainerOf(id)
		if up == "" {
			memo[id] = -1
			return -1
		}
		parent := -1
		if up != id && depth < maxOrgDepth {
			parent = unitCluster(up, depth+1)
		}
		name := org.UnitName(id)
		c := b.cluster("u:"+id, parent, ClusterUnit, "", name)
		memo[id] = c
		return c
	}
	for _, k := range keysSorted(idx.Positions) {
		p := idx.Positions[k]
		if p.UnitID == "" {
			continue
		}
		// A position is itself a unit row; it goes into the unit it sits
		// in, not a cluster of its own.
		if up := org.ContainerOf(p.UnitID); up != "" {
			set(k, unitCluster(up, 0), 0)
		}
	}
	for _, k := range keysSorted(idx.Tasks) {
		if t := idx.Tasks[k]; t.PositionKey != "" {
			set(k, at(t.PositionKey), 0)
		}
	}
	for _, k := range keysSorted(idx.Employees) {
		e := idx.Employees[k]
		for _, pk := range e.PositionKeys {
			if c := at(pk); c >= 0 {
				set(k, c, len(e.PositionKeys)-1)
				break
			}
		}
	}
	for _, k := range keysSorted(idx.Procs) {
		if p := idx.Procs[k]; p.OwnerSet && p.OwnerKey != "" {
			set(k, at(p.OwnerKey), 0)
		}
	}
	for _, k := range keysSorted(idx.Docs) {
		d := idx.Docs[k]
		for i, c := range d.Positions {
			if cl := at(c.Key); cl >= 0 {
				set(k, cl, len(d.Positions)-1-i)
				break
			}
		}
	}
	placeConcepts(idx, set, at)
}

// --- by direction: direction → catalog section --------------------------

func placeByDirection(b *mapBuilder, idx *Index, set func(string, int, int), at func(string) int) {
	dirName := func(k string) (string, bool) {
		if d := idx.Dirs[k]; d != nil {
			return d.Name, true
		}
		return "", false
	}
	dirCluster := map[string]int{}
	for _, k := range keysSorted(idx.Dirs) {
		c := b.cluster("d:"+k, -1, ClusterDirection, k, idx.Dirs[k].Name)
		dirCluster[k] = c
		set(k, c, 0)
	}
	for _, k := range keysSorted(idx.Docs) {
		d := idx.Docs[k]
		parent := -1
		if dk := firstByName(d.DirKeys, dirName); dk != "" {
			parent = dirCluster[dk]
		}
		switch {
		case parent >= 0 && d.CatSect != "":
			set(k, b.cluster(b.clusters[parent].ID+"/"+norm(d.CatSect), parent, ClusterSection, "", d.CatSect), len(d.DirKeys)-1)
		case parent >= 0:
			set(k, parent, len(d.DirKeys)-1)
		case d.CatSect != "":
			u := b.unassigned()
			set(k, b.cluster("unassigned/"+norm(d.CatSect), u, ClusterSection, "", d.CatSect), 0)
		}
	}
	placeConcepts(idx, set, at)
}

// placeConcepts puts a concept with the document that defines it, else
// the first that assumes it.
func placeConcepts(idx *Index, set func(string, int, int), at func(string) int) {
	for _, k := range keysSorted(idx.Concepts) {
		c := idx.Concepts[k]
		for _, list := range [][]string{c.DefinedBy, c.AssumedBy} {
			docs := append([]string(nil), list...)
			sort.Strings(docs)
			placed := false
			for _, d := range docs {
				if cl := at(d); cl >= 0 {
					set(k, cl, 0)
					placed = true
					break
				}
			}
			if placed {
				break
			}
		}
	}
}

func refKeys(refs []Ref) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.Key)
	}
	return out
}

func hasKey(m map[string]int, k string) bool {
	_, ok := m[k]
	return ok
}

// nodeFacts is a node's display name, its one-line extra and its task
// count — what both the neighborhood and the map print next to a dot.
func nodeFacts(idx *Index, k string) (name, extra string, tasks int) {
	switch idx.KindOf(k) {
	case TypeProcess:
		p := idx.Procs[k]
		name, tasks = p.Name, p.Tasks
		if p.OwnerSet {
			extra = p.OwnerName
		}
	case TypeSubprocess:
		s := idx.Subs[k]
		name, tasks = s.Name, s.Tasks
	case TypeTask:
		t := idx.Tasks[k]
		name, extra = t.Name, t.PositionName
	case TypePosition:
		p := idx.Positions[k]
		name, tasks = p.Name, p.Tasks
	case TypeEmployee:
		e := idx.Employees[k]
		name, tasks = e.Name, len(e.TaskKeys)
	case TypeDocument:
		d := idx.Docs[k]
		name, tasks, extra = d.Title, d.TasksEff, d.Type
	case TypeConcept:
		c := idx.Concepts[k]
		name, extra = c.Name, c.Kind
	case TypeDirection:
		name = idx.Dirs[k].Name
	case TypeDefect:
		d := idx.Defects[k]
		name, extra = d.Text, d.Key
	}
	return
}
