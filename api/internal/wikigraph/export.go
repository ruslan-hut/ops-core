package wikigraph

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// Export projects the snapshot into graph.json (Contract v1.3) so the
// architect's counters check and the test suite keep working against the
// portal's state. Pipeline ids come from the id map; nodes the portal
// created get the next free id in the same namespace. The ids minted here
// are returned so the caller persists them — an export must never hand
// out an id twice.
//
// Structural edges are reconstructed from the records (one in_proc/in_sub
// per task × process, exec and does per task, owner, sub_of, holds); the
// stored layer (reg, reg_proc, req, defines, assumes, in_dir) is written
// with its class, origin and confirmation fields.
func Export(idx *Index, now time.Time) (*graph.File, []graph.IDMap, map[string]int) {
	next := map[string]int{}
	if idx.NextIDs != nil {
		for k, v := range idx.NextIDs {
			next[k] = v
		}
	}
	var minted []graph.IDMap
	gid := func(key, kind, prefix, format string) string {
		if id := idx.GraphID[key]; id != "" {
			return id
		}
		n := next[prefix]
		if n == 0 {
			n = 1
		}
		next[prefix] = n + 1
		id := fmt.Sprintf(format, prefix, n)
		idx.GraphID[key] = id
		minted = append(minted, graph.IDMap{ID: id, Kind: kind, Key: key})
		return id
	}

	f := &graph.File{Legend: idx.Legend, Stats: graph.FStats{}}
	f.V = fmt.Sprintf("portal-%d", idx.Imports)
	f.Built = now.Format("02.01.2006")
	f.SrcSum = idx.Checksum[:12]
	f.Contract = graph.SupportedContract
	f.Builder = "opscore-portal"
	f.Scope = strings.TrimSpace(idx.Passport.Scope)
	if f.Scope != "" {
		f.Scope += "; "
	}
	f.Scope += "правки порталу OpsCore"

	// --- processes ------------------------------------------------------
	procs := sortedBy(idx.Procs, func(p *ProcAgg) string { return p.GraphID + "|" + p.Name })
	for _, p := range procs {
		f.Proc = append(f.Proc, graph.FProc{
			ID: gid(p.ID, graph.KindProcess, "P", "%s%03d"), N: p.Name, OwnerRole: p.OwnerName,
			IdxTasks: p.Tasks, IdxNoDoc: p.NoLink, IdxSub: len(p.SubIDs), IdxPos: len(p.Positions),
		})
	}
	// --- subprocesses: one SP per (process, subprocess) pair, one SN per name
	spOf := map[string]string{} // procID|subID → SP id
	spSeq := 0
	for _, p := range procs {
		for _, sid := range p.SubIDs {
			s := idx.Subs[sid]
			spSeq++
			sp := fmt.Sprintf("SP%03d", spSeq)
			spOf[p.ID+"|"+s.ID] = sp
			f.Sub = append(f.Sub, graph.FSub{ID: sp, N: s.Name, Proc: idx.GraphID[p.ID], Sid: gid(s.ID, graph.KindSubprocess, "SN", "%s%03d"), Canon: s.Name})
		}
	}
	// --- positions, employees -------------------------------------------
	positions := sortedBy(idx.Positions, func(p *PosAgg) string { return p.GraphID + "|" + p.Name })
	for _, p := range positions {
		f.Role = append(f.Role, graph.FRole{ID: gid(p.Key, graph.KindPosition, "RL", "%s%03d"), N: p.Name, IdxTasks: p.Tasks, IdxWithDoc: p.WithDoc, IdxNoDoc: p.NoDoc})
	}
	emps := sortedBy(idx.Employees, func(e *EmpAgg) string { return e.GraphID + "|" + e.Name })
	for _, e := range emps {
		roles := make([]string, 0, len(e.PositionKeys))
		for _, pk := range e.PositionKeys {
			if p := idx.Positions[pk]; p != nil {
				roles = append(roles, p.Name)
			}
		}
		f.Emp = append(f.Emp, graph.FEmp{ID: gid(e.Key, graph.KindEmployee, "EM", "%s%03d"), N: e.Name, Roles: roles})
	}
	// --- documents ------------------------------------------------------
	docs := sortedBy(idx.Docs, func(d *DocAgg) string { return d.GraphID + "|" + d.Title })
	for _, d := range docs {
		if d.Presence == PresencePortal && d.GraphID == "" {
			continue // an OpsCore document the graph never saw
		}
		var id string
		switch {
		case d.GraphID != "":
			id = d.GraphID
		case d.Presence == PresenceMatrix || d.Presence == PresenceBoth:
			id = gid(d.ID, graph.KindDocument, "R", "%s%03d")
		case d.Presence == PresenceCatalog:
			id = gid(d.ID, graph.KindDocument, "K", "%s%03d")
		default:
			id = gid(d.ID, graph.KindDocument, "NR-", "%s%02d")
		}
		if strings.HasPrefix(id, "NR-") {
			f.NewRes = append(f.NewRes, graph.FNewRes{ID: id, T: d.Title, Prov: d.Prov, Addr: d.URL, Type: d.TypeRaw, St: d.DocStatus, Src: "inbound_link", InMatrix: d.Presence == PresenceMatrix || d.Presence == PresenceBoth})
			continue
		}
		aliases := append([]string{}, d.Aliases...)
		r := graph.FRes{
			ID: id, T: d.Title, Alias: aliases,
			IdxTasks: d.Links, IdxPos: d.PositionsAll, IdxSub: d.SubsEff, IdxProc: d.ProcsEff,
			Prov: d.Prov, Addr: d.URL, Type: d.TypeRaw, DocStatus: d.DocStatus, Sens: d.Sens, Lang: d.Lang, Level: d.Level, Aud: d.Audience,
			Nid: notionID(d.URL), Sect: d.CatSect, CatT: d.CatTitle, CatPos: d.CatPos,
		}
		if d.Struct != "" && d.Struct != "unknown" {
			s := d.Struct
			r.Struct = &s
		}
		inMatrix := d.Presence == PresenceMatrix || d.Presence == PresenceBoth
		inCatalog := d.Presence == PresenceCatalog || d.Presence == PresenceBoth
		if inMatrix {
			r.Src = "matrix"
		} else {
			r.Src = "catalog"
			r.St = d.DocStatus
			r.InMatrix = &inMatrix
		}
		if inCatalog {
			r.InCatalog = &inCatalog
		}
		for _, dk := range d.DirKeys {
			if dir := idx.Dirs[dk]; dir != nil {
				r.Dirs = append(r.Dirs, dir.Name)
			}
		}
		for _, sp := range d.SubPages {
			r.SubPages = append(r.SubPages, sp.Title)
		}
		f.Res = append(f.Res, r)
	}
	// --- proc_reg -------------------------------------------------------
	for _, p := range procs {
		row := graph.FProcReg{Proc: idx.GraphID[p.ID], N: p.Name}
		if p.Regulation != "" {
			row.Res = idx.GraphID[p.Regulation]
			row.Where, row.How = "portal", "edge"
		}
		f.ProcReg = append(f.ProcReg, row)
	}
	// --- concepts, directions -------------------------------------------
	concepts := sortedBy(idx.Concepts, func(c *ConcAgg) string { return c.GraphID + "|" + c.Name })
	for _, c := range concepts {
		fc := graph.FConc{ID: gid(c.ID, graph.KindConcept, "C", "%s%03d"), N: c.Name, Kind: c.Kind, Alias: append([]string{}, c.Aliases...), DefBy: []string{}, AsmBy: []string{}, Layer: c.Layer}
		if fc.Alias == nil {
			fc.Alias = []string{}
		}
		for _, did := range c.DefinedBy {
			fc.DefBy = append(fc.DefBy, idx.GraphID[did])
		}
		for _, did := range c.AssumedBy {
			fc.AsmBy = append(fc.AsmBy, idx.GraphID[did])
		}
		f.Conc = append(f.Conc, fc)
	}
	dirs := sortedBy(idx.Dirs, func(d *DirAgg) string { return d.GraphID + "|" + d.Name })
	for _, d := range dirs {
		f.Dir = append(f.Dir, graph.FDir{ID: gid(d.ID, graph.KindDirection, "DIR", "%s%02d"), N: d.Name, Mat: len(d.Docs), Pos: len(d.Docs)})
	}
	// --- defects --------------------------------------------------------
	defects := sortedBy(idx.Defects, func(d *graph.Defect) string { return d.Key + "|" + d.ID })
	for _, d := range defects {
		fd := graph.FDefect{ID: d.ID, Ref: d.Ref, Key: d.Key, Cls: d.Cls, Obj: d.Obj, T: d.Text, Eff: d.Effect, Src: d.Src, Proc: []string{}}
		for _, pk := range d.Procs {
			if g := idx.GraphID[pk]; g != "" {
				fd.Proc = append(fd.Proc, g)
			}
		}
		f.Defects = append(f.Defects, fd)
	}
	// --- tasks and structural edges -------------------------------------
	tasks := sortedBy(idx.Tasks, func(t *TaskAgg) string { return fmt.Sprintf("%08d|%s|%s", t.Row, t.GraphID, t.Name) })
	var edges []graph.FEdge
	nodoc := 0
	for _, t := range tasks {
		id := gid(t.Key, graph.KindTask, "T", "%s%04d")
		ft := graph.FTask{ID: id, Row: t.Row, T: t.Name, Pos: t.PositionName, Emp: t.EmployeeName, Docs: [][2]string{}, Procs: []string{}}
		if len(t.Subs) > 0 {
			ft.Sub = t.Subs[0].Name
		}
		for _, pr := range t.Procs {
			ft.Procs = append(ft.Procs, pr.Name)
			edges = append(edges, graph.FEdge{R: "in_proc", A: id, B: idx.GraphID[pr.Key], S: "matrix", C: 1})
			for _, sr := range t.Subs {
				if sp := spOf[pr.Key+"|"+sr.Key]; sp != "" {
					edges = append(edges, graph.FEdge{R: "in_sub", A: id, B: sp, S: "matrix", C: 1})
				}
			}
		}
		for _, pk := range t.PositionKeys {
			edges = append(edges, graph.FEdge{R: "exec", A: id, B: idx.GraphID[pk], S: "matrix", C: 1})
		}
		for _, ek := range t.EmployeeKeys {
			edges = append(edges, graph.FEdge{R: "does", A: id, B: idx.GraphID[ek], S: "matrix", C: 1})
		}
		for _, dl := range t.Docs {
			ft.Docs = append(ft.Docs, [2]string{idx.GraphID[dl.Key], dl.Origin})
			edges = append(edges, graph.FEdge{R: graph.EdgeReg, A: id, B: idx.GraphID[dl.Key], S: dl.Src, C: 1, K: dl.Class, O: dl.Origin, Why: dl.Why})
		}
		if !t.HasLink {
			nodoc++
		}
		f.Task = append(f.Task, ft)
	}
	for _, p := range procs {
		if p.OwnerSet && p.OwnerKey != "" {
			if g := idx.GraphID[p.OwnerKey]; g != "" {
				edges = append(edges, graph.FEdge{R: "owner", A: idx.GraphID[p.ID], B: g, S: "matrix", C: 1})
			}
		}
		for _, sid := range p.SubIDs {
			edges = append(edges, graph.FEdge{R: "sub_of", A: spOf[p.ID+"|"+sid], B: idx.GraphID[p.ID], S: "struct", C: 1})
		}
		if p.Regulation != "" {
			edges = append(edges, graph.FEdge{R: graph.EdgeRegProc, A: idx.GraphID[p.Regulation], B: idx.GraphID[p.ID], S: "auto:name", C: 1, K: graph.ClassConcerns})
		}
	}
	for _, e := range emps {
		for _, pk := range e.PositionKeys {
			if g := idx.GraphID[pk]; g != "" {
				edges = append(edges, graph.FEdge{R: "holds", A: idx.GraphID[e.Key], B: g, S: "matrix", C: 1})
			}
		}
	}
	for _, d := range docs {
		a := idx.GraphID[d.ID]
		if a == "" {
			continue
		}
		for _, r := range d.Req {
			e := idx.Edges[r.ID]
			fe := graph.FEdge{R: graph.EdgeReq, A: a, B: idx.GraphID[r.Key], S: "derived", C: 0.65, Status: r.Status, By: r.By, On: r.On, E: r.Evidence}
			if e != nil {
				fe.S, fe.C, fe.Cand = e.Src, e.Conf, e.Cand
			}
			edges = append(edges, fe)
		}
		for _, cid := range d.Defines {
			edges = append(edges, graph.FEdge{R: graph.EdgeDefines, A: a, B: idx.GraphID[cid], S: "llm", C: 0.8})
		}
		for _, cid := range d.Assumes {
			edges = append(edges, graph.FEdge{R: graph.EdgeAssumes, A: a, B: idx.GraphID[cid], S: "llm", C: 0.8})
		}
		for _, dk := range d.DirKeys {
			edges = append(edges, graph.FEdge{R: graph.EdgeInDir, A: a, B: idx.GraphID[dk], S: "catalog", C: 1})
		}
	}
	f.Edges = edges

	// --- stats ----------------------------------------------------------
	g := idx.Global
	setInt := func(k string, v int) { f.Stats[k] = []byte(fmt.Sprintf("%d", v)) }
	setInt("tasks", len(f.Task))
	setInt("processes", len(f.Proc))
	setInt("subprocesses", len(f.Sub))
	setInt("positions", len(f.Role))
	setInt("employees", len(f.Emp))
	setInt("documents", g.MatrixDocs)
	setInt("new_res", len(f.NewRes))
	setInt("concepts", len(f.Conc))
	setInt("edges", len(f.Edges))
	setInt("tasks_with_doc", len(f.Task)-nodoc)
	setInt("tasks_no_doc", nodoc)
	setInt("defects", len(f.Defects))
	setInt("docs_unique_total", len(f.Res)+len(f.NewRes))
	setInt("catalog_pages", g.CatalogDocs)
	setInt("catalog_positions", g.CatalogPositions)
	setInt("directions", len(f.Dir))
	for k, n := range g.LinksByClass {
		setInt("k_"+k, n)
	}
	byKey := make([]string, 0, len(g.DefectsByKey))
	for k, n := range g.DefectsByKey {
		byKey = append(byKey, fmt.Sprintf("%q:%d", k, n))
	}
	sort.Strings(byKey)
	f.Stats["defects_by_key"] = []byte("{" + strings.Join(byKey, ",") + "}")
	return f, minted, next
}

// notionID extracts the 32-hex page id out of a Notion address.
func notionID(u string) string {
	provider, key, _ := documents.NormalizeURL(u)
	if provider != documents.ProviderNotion {
		return ""
	}
	return strings.TrimPrefix(key, documents.ProviderNotion+":")
}

// sortedBy returns a map's values ordered by the key func.
func sortedBy[T any](m map[string]*T, key func(*T) string) []*T {
	out := make([]*T, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool { return key(out[i]) < key(out[j]) })
	return out
}
