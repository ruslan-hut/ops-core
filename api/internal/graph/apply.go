package graph

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Import modes. Merge writes what the file has and leaves the rest; replace
// additionally removes import-sourced records the file no longer lists
// (edges, defects) and detaches matrix rows from task ids the file dropped.
const (
	ModeMerge   = "merge"
	ModeReplace = "replace"
)

// Decisions is the editor's answer to the preview: which conflicts take
// the file's version, whether to drop what the file no longer lists, the
// manual matches for unresolved cells, the sheet rows duplicating a graph
// task to delete, and the empty subprocesses to detach.
type Decisions struct {
	Mode          string      `json:"mode"`
	Overwrite     []string    `json:"overwrite,omitempty"`
	DeleteMissing bool        `json:"deleteMissing,omitempty"`
	Corrections   Corrections `json:"corrections"`
	DropRows      []string    `json:"dropRows,omitempty"`
	Detach        []DetachReq `json:"detach,omitempty"`
}

// Result summarises what a commit wrote.
type Result struct {
	Nodes      KindResult `json:"nodes"`
	Rows       KindResult `json:"rows"`
	Documents  KindResult `json:"documents"`
	Concepts   KindResult `json:"concepts"`
	Directions KindResult `json:"directions"`
	Defects    KindResult `json:"defects"`
	Edges      KindResult `json:"edges"`
	IDs        int        `json:"ids"`
	Retargeted int        `json:"retargeted"`
	Passport   Passport   `json:"passport"`
}

// KindResult counts one kind's writes.
type KindResult struct {
	Written  int `json:"written"`
	Kept     int `json:"kept"`     // conflicts resolved as keep
	Deleted  int `json:"deleted"`  // missing records removed (edges, defects); sheet duplicate rows dropped
	Detached int `json:"detached"` // rows whose task id the file dropped; empty subprocesses detached
	Skipped  int `json:"skipped"`  // unchanged, nothing written
}

// Deps are the repositories apply writes through.
type Deps struct {
	Catalog *responsibility.CatalogRepo
	Rows    *responsibility.MatrixRepo
	Docs    *documents.Repo
	Graph   *Repo
}

// Apply executes a resolution under the editor's decisions. Order matters:
// catalog nodes first (rows and edges point at them), then rows, documents,
// concepts, directions, defects, edges, the id map, and the meta record.
// Not transactional (single-instance deployment, same stance as the sheet
// import); a failure mid-way leaves earlier kinds written, and re-running
// the import is idempotent.
func Apply(ctx context.Context, res *Resolution, dec Decisions, deps Deps, actor string, now time.Time) (Result, error) {
	overwrite := make(map[string]bool, len(dec.Overwrite))
	for _, k := range dec.Overwrite {
		overwrite[k] = true
	}
	deleteMissing := dec.DeleteMissing || dec.Mode == ModeReplace
	var out Result
	out.Passport = res.Passport

	// --- catalog nodes --------------------------------------------------
	var nodes []responsibility.Node
	for _, nr := range res.Nodes {
		switch nr.State {
		case StateUnchanged:
			// Still stamp: the import stamp is what makes the next
			// preview tell "edited since" from "never looked at".
			nodes = append(nodes, nr.Node)
			out.Nodes.Skipped++
		case StateConflict:
			if overwrite[nr.Node.ID] || nr.Kept == nil {
				nodes = append(nodes, nr.Node)
				out.Nodes.Written++
			} else {
				nodes = append(nodes, *nr.Kept)
				out.Nodes.Kept++
			}
		default:
			nodes = append(nodes, nr.Node)
			out.Nodes.Written++
		}
	}
	if err := deps.Catalog.BulkUpsert(ctx, nodes); err != nil {
		return out, fmt.Errorf("catalog: %w", err)
	}

	// --- matrix rows ----------------------------------------------------
	var rows []responsibility.Row
	detach := map[string]bson.M{}
	for _, rr := range res.Rows {
		switch rr.State {
		case StateMissing:
			if deleteMissing {
				detach[rr.Row.ID] = bson.M{
					"graph_task_id": "", "source_row": 0, "graph_imported_at": nil,
					"updated_at": now, "updated_by": actor,
				}
				out.Rows.Detached++
			} else {
				out.Rows.Skipped++
			}
		case StateUnchanged:
			rows = append(rows, rr.Row)
			out.Rows.Skipped++
		case StateConflict:
			if overwrite[rr.Row.GraphTaskID] || rr.Kept == nil {
				rows = append(rows, rr.Row)
				out.Rows.Written++
			} else {
				rows = append(rows, *rr.Kept)
				out.Rows.Kept++
			}
		default:
			rows = append(rows, rr.Row)
			out.Rows.Written++
		}
	}
	if err := deps.Rows.BulkUpsert(ctx, rows); err != nil {
		return out, fmt.Errorf("rows: %w", err)
	}
	if len(detach) > 0 {
		if _, err := deps.Rows.UpdateEach(ctx, detach); err != nil {
			return out, fmt.Errorf("rows detach: %w", err)
		}
	}
	for old, newKey := range res.Retargets {
		if err := deps.Graph.RetargetKey(ctx, old, newKey); err != nil {
			return out, fmt.Errorf("retarget %s: %w", old, err)
		}
		out.Retargeted++
	}
	// Sheet rows duplicating a graph task: only those the fresh plan still
	// lists — a row numbered or edited into another task since the preview
	// is no longer a duplicate and stays.
	drop := make(map[string]bool, len(dec.DropRows))
	for _, id := range dec.DropRows {
		drop[id] = true
	}
	var dropIDs []string
	for _, d := range res.SheetDups {
		if !drop[d.RowID] {
			continue
		}
		dropIDs = append(dropIDs, d.RowID)
		if d.retarget != "" {
			if err := deps.Graph.RetargetKey(ctx, d.retarget, d.GraphID); err != nil {
				return out, fmt.Errorf("retarget %s: %w", d.retarget, err)
			}
			out.Retargeted++
		}
	}
	if len(dropIDs) > 0 {
		n, err := deps.Rows.DeleteByIDs(ctx, dropIDs)
		if err != nil {
			return out, fmt.Errorf("rows drop: %w", err)
		}
		out.Rows.Deleted += int(n)
	}

	// Empty subprocesses the editor detaches: only those the fresh plan
	// still lists as empty and that the build does not place there itself.
	if len(dec.Detach) > 0 {
		empty := map[string]bool{}
		for _, e := range res.EmptySubs {
			if !e.InFile {
				empty[e.ProcessID+"|"+e.SubprocessID] = true
			}
		}
		written := map[string]responsibility.Node{}
		for _, n := range nodes {
			written[n.ID] = n
		}
		for _, d := range dec.Detach {
			if !empty[d.Process+"|"+d.Subprocess] {
				continue
			}
			n, ok := written[d.Subprocess]
			if !ok {
				var err error
				if n, err = deps.Catalog.Get(ctx, d.Subprocess); err != nil {
					return out, fmt.Errorf("detach %s: %w", d.Subprocess, err)
				}
			}
			var keep []string
			for _, pid := range n.ParentIDs() {
				if pid != d.Process {
					keep = append(keep, pid)
				}
			}
			n.SetParents(keep)
			written[n.ID] = n
			if err := deps.Catalog.Update(ctx, n.ID, bson.M{
				"parent_id": n.ParentID, "extra_parent_ids": n.ExtraParentIDs, "updated_at": now, "updated_by": actor,
			}); err != nil {
				return out, fmt.Errorf("detach %s: %w", d.Subprocess, err)
			}
			out.Nodes.Detached++
		}
	}

	// --- documents ------------------------------------------------------
	for _, dr := range res.Docs {
		if dr.New != nil {
			if err := deps.Docs.Insert(ctx, *dr.New); err != nil {
				return out, fmt.Errorf("document insert: %w", err)
			}
			out.Documents.Written++
			continue
		}
		set := bson.M{"updated_at": now, "updated_by": actor}
		switch dr.State {
		case StateUnchanged:
			set["graph.imported_at"] = now
			out.Documents.Skipped++
		case StateConflict:
			if overwrite[dr.ID] || dr.KeptGraph == nil {
				set["graph"] = dr.Graph
				set["title"] = dr.Title
				out.Documents.Written++
			} else {
				set["graph"] = dr.KeptGraph
				out.Documents.Kept++
			}
		default:
			set["graph"] = dr.Graph
			if dr.Title != "" {
				set["title"] = dr.Title
			}
			out.Documents.Written++
		}
		if err := deps.Docs.Update(ctx, dr.ID, set); err != nil {
			return out, fmt.Errorf("document %s: %w", dr.ID, err)
		}
	}

	// --- concepts, directions, defects ----------------------------------
	var concepts []Concept
	for _, cr := range res.Concepts {
		switch cr.State {
		case StateUnchanged:
			concepts = append(concepts, cr.Concept)
			out.Concepts.Skipped++
		case StateConflict:
			if overwrite[cr.Concept.ID] || cr.Kept == nil {
				concepts = append(concepts, cr.Concept)
				out.Concepts.Written++
			} else {
				concepts = append(concepts, *cr.Kept)
				out.Concepts.Kept++
			}
		default:
			concepts = append(concepts, cr.Concept)
			out.Concepts.Written++
		}
	}
	if err := deps.Graph.BulkUpsertConcepts(ctx, concepts); err != nil {
		return out, fmt.Errorf("concepts: %w", err)
	}
	var dirs []Direction
	for _, dr := range res.Dirs {
		switch dr.State {
		case StateUnchanged:
			dirs = append(dirs, dr.Dir)
			out.Directions.Skipped++
		case StateConflict:
			if overwrite[dr.Dir.ID] || dr.Kept == nil {
				dirs = append(dirs, dr.Dir)
				out.Directions.Written++
			} else {
				dirs = append(dirs, *dr.Kept)
				out.Directions.Kept++
			}
		default:
			dirs = append(dirs, dr.Dir)
			out.Directions.Written++
		}
	}
	if err := deps.Graph.BulkUpsertDirections(ctx, dirs); err != nil {
		return out, fmt.Errorf("directions: %w", err)
	}
	var defects []Defect
	var dropDefects []string
	for _, dr := range res.Defects {
		switch dr.State {
		case StateMissing:
			if deleteMissing {
				dropDefects = append(dropDefects, dr.Defect.ID)
				out.Defects.Deleted++
			} else {
				out.Defects.Skipped++
			}
		case StateUnchanged:
			defects = append(defects, dr.Defect)
			out.Defects.Skipped++
		case StateConflict:
			if overwrite[dr.Defect.ID] {
				if dr.Kept != nil && dr.Kept.Status == DefectResolved && len(dr.Kept.Procs) == 0 && dr.Defect.Text == "" {
					// Conflict of the "missing but resolved" shape: overwrite
					// means drop it along with the file.
					dropDefects = append(dropDefects, dr.Defect.ID)
					out.Defects.Deleted++
					continue
				}
				defects = append(defects, dr.Defect)
				out.Defects.Written++
			} else if dr.Kept != nil {
				defects = append(defects, *dr.Kept)
				out.Defects.Kept++
			} else {
				// A missing-but-locally-edited defect kept as is.
				out.Defects.Kept++
			}
		default:
			defects = append(defects, dr.Defect)
			out.Defects.Written++
		}
	}
	if err := deps.Graph.BulkUpsertDefects(ctx, defects); err != nil {
		return out, fmt.Errorf("defects: %w", err)
	}
	if _, err := deps.Graph.DeleteDefectsByID(ctx, dropDefects); err != nil {
		return out, fmt.Errorf("defects delete: %w", err)
	}

	// --- edges ----------------------------------------------------------
	var edges []Edge
	var dropEdges []string
	for _, er := range res.Edges {
		switch er.State {
		case StateMissing:
			if deleteMissing {
				dropEdges = append(dropEdges, er.Edge.ID)
				out.Edges.Deleted++
			} else {
				out.Edges.Skipped++
			}
		case StateUnchanged:
			edges = append(edges, er.Edge)
			out.Edges.Skipped++
		case StateConflict:
			switch {
			case overwrite[er.Edge.Identity()] && er.Kept == nil:
				// Missing + locally edited, overwrite → drop with the file.
				dropEdges = append(dropEdges, er.Edge.ID)
				out.Edges.Deleted++
			case overwrite[er.Edge.Identity()]:
				edges = append(edges, er.Edge)
				out.Edges.Written++
			case er.Kept != nil:
				edges = append(edges, *er.Kept)
				out.Edges.Kept++
			default:
				out.Edges.Kept++
			}
		default:
			edges = append(edges, er.Edge)
			out.Edges.Written++
		}
	}
	if err := deps.Graph.BulkUpsertEdges(ctx, edges); err != nil {
		return out, fmt.Errorf("edges: %w", err)
	}
	if _, err := deps.Graph.DeleteEdgesByID(ctx, dropEdges); err != nil {
		return out, fmt.Errorf("edges delete: %w", err)
	}

	// --- id map and meta ------------------------------------------------
	if err := deps.Graph.BulkUpsertIDs(ctx, res.IDs); err != nil {
		return out, fmt.Errorf("ids: %w", err)
	}
	out.IDs = len(res.IDs)
	imports := 1
	if prev, err := deps.Graph.GetMeta(ctx); err == nil && prev != nil {
		imports = prev.Imports + 1
	}
	meta := Meta{
		Passport: res.Passport, Legend: res.Legend, ImportedAt: now, ImportedBy: actor,
		Consistency: res.Mismatch, NextIDs: res.NextIDs, Imports: imports,
		Corrections: res.Corrections,
	}
	if err := deps.Graph.SetMeta(ctx, meta); err != nil {
		return out, fmt.Errorf("meta: %w", err)
	}
	note := fmt.Sprintf("build %s (v %s): nodes %d, rows %d, documents %d, concepts %d, directions %d, defects %d, edges %d written; %d kept, %d deleted, %d detached; %d sheet duplicate rows dropped, %d empty subprocesses detached",
		res.Passport.Built, res.Passport.V,
		out.Nodes.Written, out.Rows.Written, out.Documents.Written, out.Concepts.Written, out.Directions.Written, out.Defects.Written, out.Edges.Written,
		out.Nodes.Kept+out.Rows.Kept+out.Documents.Kept+out.Concepts.Kept+out.Directions.Kept+out.Defects.Kept+out.Edges.Kept,
		out.Defects.Deleted+out.Edges.Deleted, out.Rows.Detached, out.Rows.Deleted, out.Nodes.Detached)
	if err := deps.Graph.AppendHistory(ctx, History{At: now, By: actor, Action: "import", Kind: "import", Key: res.Passport.Built, Note: note}); err != nil {
		return out, fmt.Errorf("history: %w", err)
	}
	return out, nil
}
