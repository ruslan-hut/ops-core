package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// GraphWriter performs knowledge-graph writes as the caller by replaying
// each call through the /graph REST handlers in-process — validation, the
// graph_editor gate, history and realtime stay the UI's. Satisfied by
// mcpGraphWriter in main.go. A refused call is a *WriteError.
type GraphWriter interface {
	Do(ctx context.Context, c *httpx.Claims, method, path string, body any) (json.RawMessage, error)
}

// WithGraphWriter enables the graph write tools (mcp.graph_write).
func (t *Tools) WithGraphWriter(w GraphWriter) *Tools {
	t.graphWriter = w
	return t
}

type linkDocumentIn struct {
	Document string `json:"document" jsonschema:"document key (DC…) or pipeline id (R015)"`
	Task     string `json:"task" jsonschema:"task key (T0016 or a TN:… key from graph_search_tasks)"`
	Class    string `json:"class" jsonschema:"link class: describes | describes_media | tool | concerns | wrong"`
	Origin   string `json:"origin,omitempty" jsonschema:"where the link comes from: reg | tool | flow | child; default manual"`
	Why      string `json:"why,omitempty" jsonschema:"one sentence justifying the class"`
}

type unlinkDocumentIn struct {
	Document string `json:"document" jsonschema:"document key or pipeline id"`
	Task     string `json:"task" jsonschema:"task key"`
}

type setLinkClassIn struct {
	Document string `json:"document" jsonschema:"document key or pipeline id"`
	Task     string `json:"task" jsonschema:"task key"`
	Class    string `json:"class" jsonschema:"new class: describes | describes_media | tool | concerns | wrong"`
	Why      string `json:"why,omitempty" jsonschema:"one sentence justifying the change"`
}

type setOwnerIn struct {
	Process  string `json:"process" jsonschema:"process key (PC…) or pipeline id (P005)"`
	Position string `json:"position" jsonschema:"position key (PS:… from graph_find/graph_whoami) or the position name as written"`
}

type dependencyIn struct {
	Document string `json:"document" jsonschema:"the document that relies on another (key or pipeline id)"`
	ReliesOn string `json:"reliesOn" jsonschema:"the document it relies on (key or pipeline id)"`
	Evidence string `json:"evidence,omitempty" jsonschema:"where in the document the dependency shows"`
}

type upsertConceptIn struct {
	ID      string   `json:"id,omitempty" jsonschema:"existing concept key (GC…) or pipeline id (C363) to update; omit to create"`
	Name    string   `json:"name,omitempty" jsonschema:"canonical name"`
	Kind    string   `json:"kind,omitempty" jsonschema:"form | procedure | criterion | role | system | document | term | classifier | metric"`
	Aliases []string `json:"aliases,omitempty" jsonschema:"other spellings, both languages"`
}

type linkConceptIn struct {
	Document string `json:"document" jsonschema:"document key or pipeline id"`
	Concept  string `json:"concept" jsonschema:"concept key or pipeline id"`
	Relation string `json:"relation" jsonschema:"defines (the document explains the concept) | assumes (uses it without explaining)"`
}

type attachDirectionIn struct {
	Document  string `json:"document" jsonschema:"document key or pipeline id"`
	Direction string `json:"direction" jsonschema:"direction key (GD…), pipeline id (DIR07) or name"`
}

type addDefectIn struct {
	Key       string   `json:"key" jsonschema:"one of the nine: оунер | класифікація | без_посади | без_регламенту | помилкові | порожнє_джерело | дублі | версії | без_посилання"`
	Object    string   `json:"object" jsonschema:"what the defect is about: a node key / pipeline id, or a free description"`
	Text      string   `json:"text" jsonschema:"what exactly is wrong"`
	Effect    string   `json:"effect" jsonschema:"what stops working because of it — a defect without a consequence is not a defect"`
	Processes []string `json:"processes,omitempty" jsonschema:"process keys or pipeline ids the defect touches"`
}

type resolveDefectIn struct {
	ID         string `json:"id" jsonschema:"defect id (DF…)"`
	Resolution string `json:"resolution" jsonschema:"what was done"`
}

type renameNodeIn struct {
	Key  string `json:"key" jsonschema:"document, concept or direction key (or pipeline id)"`
	Name string `json:"name" jsonschema:"the new name / title, verbatim"`
}

type addAliasIn struct {
	Key   string `json:"key" jsonschema:"document or concept key (or pipeline id)"`
	Alias string `json:"alias" jsonschema:"another spelling the sources use"`
}

type documentFieldsIn struct {
	Document    string `json:"document" jsonschema:"document key or pipeline id"`
	DocType     string `json:"docType,omitempty" jsonschema:"reg | instr | flow | form | tool | train | tmpl | tracker | registry | report | checklist | other"`
	DocStatus   string `json:"docStatus,omitempty" jsonschema:"document state as the owner words it"`
	Sensitivity string `json:"sensitivity,omitempty" jsonschema:"low | med | high — only low documents are ever read by get_document_content"`
	StructRead  string `json:"structRead,omitempty" jsonschema:"read | unread | unknown — whether the step order was machine-read"`
}

// graphWriteDefs are the opt-in write tools (mcp.graph_write). Each one
// replays a /graph REST call as the caller, then rebuilds the index so the
// returned card already reflects the change.
func (t *Tools) graphWriteDefs() []ToolDef {
	if t.graphWriter == nil || !t.on().GraphWrite {
		return nil
	}
	const note = " Requires the graph_editor grant (or admin); otherwise E-FORBIDDEN. Replies with the updated card."
	return notForGuideFrom([]ToolDef{
		def("link_document", "Attach a document to a matrix task with a link class (describes | describes_media | tool | concerns | wrong)."+note,
			func(ctx context.Context, in linkDocumentIn) Envelope { return t.linkDocument(ctx, in) }),
		def("unlink_document", "Remove the link between a document and a task."+note,
			func(ctx context.Context, in unlinkDocumentIn) Envelope { return t.unlinkDocument(ctx, in) }),
		def("set_link_class", "Change the class of an existing document↔task link."+note,
			func(ctx context.Context, in setLinkClassIn) Envelope { return t.setLinkClass(ctx, in) }),
		def("set_process_owner", "Set the owner position of a process (the escalation point)."+note,
			func(ctx context.Context, in setOwnerIn) Envelope { return t.setProcessOwner(ctx, in) }),
		def("add_dependency", "Record that one document relies on another ('спирається на'), confirmed by the caller."+note,
			func(ctx context.Context, in dependencyIn) Envelope { return t.dependency(ctx, in, "add") }),
		def("confirm_dependency", "Confirm an existing machine-found 'relies on' edge between two documents."+note,
			func(ctx context.Context, in dependencyIn) Envelope { return t.dependency(ctx, in, "confirm") }),
		def("reject_dependency", "Reject (remove) a 'relies on' edge between two documents."+note,
			func(ctx context.Context, in dependencyIn) Envelope { return t.dependency(ctx, in, "reject") }),
		def("upsert_concept", "Create a concept, or update its name, kind and aliases when id is given."+note,
			func(ctx context.Context, in upsertConceptIn) Envelope { return t.upsertConcept(ctx, in) }),
		def("link_concept", "Record that a document defines or assumes a concept."+note,
			func(ctx context.Context, in linkConceptIn) Envelope { return t.linkConcept(ctx, in) }),
		def("attach_direction", "Put a document into a training direction."+note,
			func(ctx context.Context, in attachDirectionIn) Envelope { return t.attachDirection(ctx, in) }),
		def("add_defect", "Register a defect of the sources under one of the nine keys, with object, text, effect and the processes it touches."+note,
			func(ctx context.Context, in addDefectIn) Envelope { return t.addDefect(ctx, in) }),
		def("resolve_defect", "Mark a defect resolved with a note."+note,
			func(ctx context.Context, in resolveDefectIn) Envelope { return t.resolveDefect(ctx, in) }),
		def("rename_node", "Rename a document, concept or direction."+note,
			func(ctx context.Context, in renameNodeIn) Envelope { return t.renameNode(ctx, in) }),
		def("add_alias", "Add another spelling to a document or concept."+note,
			func(ctx context.Context, in addAliasIn) Envelope { return t.addAlias(ctx, in) }),
		def("set_document_fields", "Set a document's type, status, sensitivity or structure-read mark."+note,
			func(ctx context.Context, in documentFieldsIn) Envelope { return t.setDocumentFields(ctx, in) }),
	}, 0)
}

// gwrite replays one REST call and maps refusals onto envelope codes.
// ok=false means e already carries the error.
func (t *Tools) gwrite(ctx context.Context, e *Envelope, method, path string, body any) (json.RawMessage, bool) {
	claims, ok := httpx.FromContext(ctx)
	if t.graphWriter == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "graph writes are not wired on this server")
		return nil, false
	}
	raw, err := t.graphWriter.Do(ctx, claims, method, path, body)
	var we *WriteError
	switch {
	case err == nil:
		slog.Info("mcp.graph.write", "method", method, "path", path, "caller", claims.Email)
		return raw, true
	case errors.As(err, &we) && we.Status == http.StatusNotFound:
		e.Fail(ErrNotFound, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status == http.StatusForbidden:
		e.Fail(ErrForbidden, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status < http.StatusInternalServerError:
		e.Fail(ErrRejected, we.Code+": "+we.Message)
	default:
		slog.Error("mcp.graph.write", "err", err, "method", method, "path", path, "caller", claims.Email)
		e.Fail(ErrUnavailable, "graph write failed")
	}
	return nil, false
}

// refreshed rebuilds the index after a write so the card returned reflects
// it; a failed rebuild still returns the (stale) card with E-INDEX-STALE.
func (t *Tools) refreshed(ctx context.Context) {
	if err := t.svc.Refresh(ctx); err != nil {
		slog.Warn("mcp.graph.refresh", "err", err)
	}
}

func (t *Tools) startWrite(key, typ string) (*wikigraph.Index, Envelope, bool) {
	idx := t.svc.Index()
	if idx == nil {
		e := Envelope{Key: key, Type: typ, List: []map[string]any{}, Defects: []string{}}
		e.Fail(ErrUnavailable, "no index has been built yet")
		return nil, e, false
	}
	return idx, idx.NewEnvelope(key, typ, ""), true
}

// regEdgeID finds the stored reg edge between a document and a task.
func regEdgeID(idx *wikigraph.Index, doc, task string) (string, bool) {
	d := idx.Docs[idx.Resolve(doc)]
	tk := idx.Resolve(task)
	if d == nil {
		return "", false
	}
	for _, l := range d.TaskLinks {
		if l.Key == tk {
			return l.EdgeID, true
		}
	}
	return "", false
}

func (t *Tools) linkDocument(ctx context.Context, in linkDocumentIn) Envelope {
	_, e, ok := t.startWrite(in.Task, wikigraph.TypeTask)
	if !ok {
		return e
	}
	body := map[string]any{"r": graph.EdgeReg, "from": in.Document, "to": in.Task, "class": in.Class, "origin": in.Origin, "why": in.Why}
	if _, ok := t.gwrite(ctx, &e, http.MethodPost, "/graph/edges", body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.SearchTasks(ctx, in.Task, 0)
}

func (t *Tools) unlinkDocument(ctx context.Context, in unlinkDocumentIn) Envelope {
	idx, e, ok := t.startWrite(in.Task, wikigraph.TypeTask)
	if !ok {
		return e
	}
	id, found := regEdgeID(idx, in.Document, in.Task)
	if !found {
		e.Fail(ErrNotFound, "no link between this document and this task")
		return e
	}
	if _, ok := t.gwrite(ctx, &e, http.MethodDelete, "/graph/edges/"+id, nil); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.SearchTasks(ctx, in.Task, 0)
}

func (t *Tools) setLinkClass(ctx context.Context, in setLinkClassIn) Envelope {
	idx, e, ok := t.startWrite(in.Task, wikigraph.TypeTask)
	if !ok {
		return e
	}
	id, found := regEdgeID(idx, in.Document, in.Task)
	if !found {
		e.Fail(ErrNotFound, "no link between this document and this task; use link_document")
		return e
	}
	body := map[string]any{"class": in.Class}
	if in.Why != "" {
		body["why"] = in.Why
	}
	if _, ok := t.gwrite(ctx, &e, http.MethodPatch, "/graph/edges/"+id, body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.SearchTasks(ctx, in.Task, 0)
}

func (t *Tools) setProcessOwner(ctx context.Context, in setOwnerIn) Envelope {
	idx, e, ok := t.startWrite(in.Process, wikigraph.TypeProcess)
	if !ok {
		return e
	}
	raw, unit := strings.TrimSpace(in.Position), ""
	if pos := idx.Positions[idx.Resolve(raw)]; pos != nil {
		raw, unit = pos.Name, pos.UnitID
	} else {
		for _, pos := range idx.Positions {
			if strings.EqualFold(pos.Name, raw) {
				raw, unit = pos.Name, pos.UnitID
				break
			}
		}
	}
	body := map[string]any{"owner": map[string]string{"raw": raw, "unitId": unit}}
	if _, ok := t.gwrite(ctx, &e, http.MethodPatch, "/graph/node/"+idx.Resolve(in.Process), body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.GetProcess(ctx, in.Process)
}

func (t *Tools) dependency(ctx context.Context, in dependencyIn, op string) Envelope {
	idx, e, ok := t.startWrite(in.Document, wikigraph.TypeDocument)
	if !ok {
		return e
	}
	if op == "add" {
		body := map[string]any{"r": graph.EdgeReq, "from": in.Document, "to": in.ReliesOn, "evidence": in.Evidence}
		if _, ok := t.gwrite(ctx, &e, http.MethodPost, "/graph/edges", body); !ok {
			return e
		}
	} else {
		d := idx.Docs[idx.Resolve(in.Document)]
		target := idx.Resolve(in.ReliesOn)
		id := ""
		if d != nil {
			for _, r := range d.Req {
				if r.Key == target {
					id = r.ID
				}
			}
		}
		if id == "" {
			e.Fail(ErrNotFound, "no 'relies on' edge between these documents; use add_dependency")
			return e
		}
		body := map[string]any{"evidence": in.Evidence}
		if _, ok := t.gwrite(ctx, &e, http.MethodPost, "/graph/edges/"+id+"/"+op, body); !ok {
			return e
		}
	}
	t.refreshed(ctx)
	return t.m.GetDependencies(ctx, in.Document)
}

func (t *Tools) upsertConcept(ctx context.Context, in upsertConceptIn) Envelope {
	idx, e, ok := t.startWrite(in.ID, wikigraph.TypeConcept)
	if !ok {
		return e
	}
	body := map[string]any{}
	if in.Name != "" {
		body["name"] = in.Name
	}
	if in.Kind != "" {
		body["kind"] = in.Kind
	}
	if in.Aliases != nil {
		body["aliases"] = in.Aliases
	}
	var raw json.RawMessage
	if in.ID == "" {
		raw, ok = t.gwrite(ctx, &e, http.MethodPost, "/graph/concepts", body)
	} else {
		raw, ok = t.gwrite(ctx, &e, http.MethodPatch, "/graph/concepts/"+idx.Resolve(in.ID), body)
	}
	if !ok {
		return e
	}
	var c graph.Concept
	_ = json.Unmarshal(raw, &c)
	t.refreshed(ctx)
	return t.m.GetConcept(ctx, c.ID)
}

func (t *Tools) linkConcept(ctx context.Context, in linkConceptIn) Envelope {
	_, e, ok := t.startWrite(in.Concept, wikigraph.TypeConcept)
	if !ok {
		return e
	}
	if in.Relation != graph.EdgeDefines && in.Relation != graph.EdgeAssumes {
		e.Fail(ErrBadInput, "relation must be defines or assumes")
		return e
	}
	body := map[string]any{"r": in.Relation, "from": in.Document, "to": in.Concept}
	if _, ok := t.gwrite(ctx, &e, http.MethodPost, "/graph/edges", body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.GetConcept(ctx, in.Concept)
}

func (t *Tools) attachDirection(ctx context.Context, in attachDirectionIn) Envelope {
	idx, e, ok := t.startWrite(in.Direction, wikigraph.TypeDirection)
	if !ok {
		return e
	}
	key := idx.Resolve(in.Direction)
	if idx.Dirs[key] == nil {
		if c := idx.Search.Find(in.Direction, wikigraph.TypeDirection); len(c) == 1 {
			key = c[0].Key
		}
	}
	body := map[string]any{"r": graph.EdgeInDir, "from": in.Document, "to": key}
	if _, ok := t.gwrite(ctx, &e, http.MethodPost, "/graph/edges", body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.GetDirection(ctx, key, 0)
}

func (t *Tools) addDefect(ctx context.Context, in addDefectIn) Envelope {
	_, e, ok := t.startWrite(in.Key, wikigraph.TypeDefect)
	if !ok {
		return e
	}
	body := map[string]any{"key": in.Key, "object": in.Object, "text": in.Text, "effect": in.Effect, "processes": in.Processes}
	raw, ok := t.gwrite(ctx, &e, http.MethodPost, "/graph/defects", body)
	if !ok {
		return e
	}
	var d graph.Defect
	_ = json.Unmarshal(raw, &d)
	t.refreshed(ctx)
	return t.m.GetDefects(ctx, d.ID, 0)
}

func (t *Tools) resolveDefect(ctx context.Context, in resolveDefectIn) Envelope {
	_, e, ok := t.startWrite(in.ID, wikigraph.TypeDefect)
	if !ok {
		return e
	}
	body := map[string]any{"status": graph.DefectResolved, "resolution": in.Resolution}
	if _, ok := t.gwrite(ctx, &e, http.MethodPatch, "/graph/defects/"+in.ID, body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.GetDefects(ctx, in.ID, 0)
}

func (t *Tools) renameNode(ctx context.Context, in renameNodeIn) Envelope {
	idx, e, ok := t.startWrite(in.Key, wikigraph.TypeQuery)
	if !ok {
		return e
	}
	key := idx.Resolve(in.Key)
	body := map[string]any{"name": in.Name, "title": in.Name}
	if _, ok := t.gwrite(ctx, &e, http.MethodPatch, "/graph/node/"+key, body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.card(ctx, key)
}

func (t *Tools) addAlias(ctx context.Context, in addAliasIn) Envelope {
	idx, e, ok := t.startWrite(in.Key, wikigraph.TypeQuery)
	if !ok {
		return e
	}
	key := idx.Resolve(in.Key)
	var aliases []string
	switch {
	case idx.Docs[key] != nil:
		aliases = append(aliases, idx.Docs[key].Aliases...)
	case idx.Concepts[key] != nil:
		aliases = append(aliases, idx.Concepts[key].Aliases...)
	default:
		e.Fail(ErrBadInput, "aliases belong to documents and concepts")
		return e
	}
	aliases = append(aliases, strings.TrimSpace(in.Alias))
	if _, ok := t.gwrite(ctx, &e, http.MethodPatch, "/graph/node/"+key, map[string]any{"aliases": aliases}); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.card(ctx, key)
}

func (t *Tools) setDocumentFields(ctx context.Context, in documentFieldsIn) Envelope {
	idx, e, ok := t.startWrite(in.Document, wikigraph.TypeDocument)
	if !ok {
		return e
	}
	key := idx.Resolve(in.Document)
	body := map[string]any{}
	if in.DocType != "" {
		body["docType"] = in.DocType
	}
	if in.DocStatus != "" {
		body["docStatus"] = in.DocStatus
	}
	if in.Sensitivity != "" {
		body["sensitivity"] = in.Sensitivity
	}
	if in.StructRead != "" {
		body["structRead"] = in.StructRead
	}
	if _, ok := t.gwrite(ctx, &e, http.MethodPatch, "/graph/node/"+key, body); !ok {
		return e
	}
	t.refreshed(ctx)
	return t.m.GetDocument(ctx, key)
}

// card returns the method envelope matching a node's kind.
func (t *Tools) card(ctx context.Context, key string) Envelope {
	idx := t.svc.Index()
	if idx == nil {
		e := Envelope{Key: key, List: []map[string]any{}, Defects: []string{}}
		e.Fail(ErrUnavailable, "no index")
		return e
	}
	switch idx.KindOf(key) {
	case wikigraph.TypeDocument:
		return t.m.GetDocument(ctx, key)
	case wikigraph.TypeConcept:
		return t.m.GetConcept(ctx, key)
	case wikigraph.TypeDirection:
		return t.m.GetDirection(ctx, key, 0)
	case wikigraph.TypeProcess:
		return t.m.GetProcess(ctx, key)
	}
	e := idx.NewEnvelope(key, idx.KindOf(key), "")
	e.SetList(nil, 0)
	return e
}
