package graph

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Resolver answers "does this key name a node, and of what kind" from the
// read model, and lists the matrix rows behind a task key. Satisfied by an
// adapter over wikigraph in main.go — graph never imports wikigraph.
type Resolver interface {
	Resolve(key string) (portalKey, kind string, ok bool)
	TaskRows(key string) []string
}

// Handler owns the graph write endpoints (edges, concepts, directions,
// defects, node fields) and the history read. Every write appends a
// history row and broadcasts graph.changed; the routes sit behind
// RequireGraphEditor.
type Handler struct {
	deps    Deps
	resolve Resolver
	bus     Broadcaster
}

func NewHandler(deps Deps, resolve Resolver, bus Broadcaster) *Handler {
	return &Handler{deps: deps, resolve: resolve, bus: bus}
}

func (h *Handler) changed(kind, key string) {
	if h.bus != nil {
		h.bus.Broadcast(EventChanged, map[string]string{"kind": kind, "key": key})
	}
}

func (h *Handler) history(r *http.Request, action, kind, key, note string, before, after any) {
	claims, _ := httpx.FromContext(r.Context())
	by := ""
	if claims != nil {
		by = claims.Email
	}
	if err := h.deps.Graph.AppendHistory(r.Context(), History{At: time.Now().UTC(), By: by, Action: action, Kind: kind, Key: key, Note: note, Before: before, After: after}); err != nil {
		slog.Warn("graph.history", "err", err, "action", action, "key", key)
	}
}

func actor(r *http.Request) string {
	if c, ok := httpx.FromContext(r.Context()); ok {
		return c.Email
	}
	return ""
}

func manualAudit(by string, now time.Time) Audit {
	return Audit{Source: SourceManual, LocalEdit: true, CreatedAt: now, UpdatedAt: now, UpdatedBy: by}
}

// node resolves a request key and checks it is of one of the kinds.
func (h *Handler) node(w http.ResponseWriter, key string, kinds ...string) (Ref, bool) {
	if h.resolve == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "index_unavailable", "the graph index is not available", nil)
		return Ref{}, false
	}
	pk, kind, ok := h.resolve.Resolve(strings.TrimSpace(key))
	if !ok {
		httpx.Error(w, http.StatusNotFound, "unknown_node", "no node with key "+key, nil)
		return Ref{}, false
	}
	if len(kinds) > 0 {
		allowed := false
		for _, k := range kinds {
			if k == kind {
				allowed = true
			}
		}
		if !allowed {
			httpx.Error(w, http.StatusUnprocessableEntity, "wrong_kind", key+" is a "+kind+", expected "+strings.Join(kinds, "|"), nil)
			return Ref{}, false
		}
	}
	return Ref{Kind: kind, Key: pk}, true
}

// edgeEnds are the endpoint kinds each stored edge type accepts.
var edgeEnds = map[string][2]string{
	EdgeReg:     {KindDocument, KindTask},
	EdgeRegProc: {KindDocument, KindProcess},
	EdgeReq:     {KindDocument, KindDocument},
	EdgeDefines: {KindDocument, KindConcept},
	EdgeAssumes: {KindDocument, KindConcept},
	EdgeInDir:   {KindDocument, KindDirection},
}

type edgeReq struct {
	R      string `json:"r"`
	From   string `json:"from"`
	To     string `json:"to"`
	Class  string `json:"class"`
	Origin string `json:"origin"`
	Why    string `json:"why"`
	// Evidence for a req edge created by hand.
	Evidence string `json:"evidence"`
}

// CreateEdge — POST /graph/edges.
func (h *Handler) CreateEdge(w http.ResponseWriter, r *http.Request) {
	var req edgeReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	ends, ok := edgeEnds[req.R]
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_edge_type", "r must be one of reg, reg_proc, req, defines, assumes, in_dir", nil)
		return
	}
	from, ok := h.node(w, req.From, ends[0])
	if !ok {
		return
	}
	to, ok := h.node(w, req.To, ends[1])
	if !ok {
		return
	}
	if from.Key == to.Key {
		httpx.Error(w, http.StatusUnprocessableEntity, "self_edge", "an edge needs two different nodes", nil)
		return
	}
	if req.R == EdgeReg || req.R == EdgeRegProc {
		if !ValidClass(req.Class) || req.Class == ClassUnconfirmed {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_class", "class must be describes, describes_media, tool, concerns or wrong", nil)
			return
		}
	} else if req.Class != "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_class", "only reg and reg_proc edges carry a class", nil)
		return
	}
	now := time.Now().UTC()
	by := actor(r)
	e := Edge{
		ID: "GE" + uuid.NewString(), R: req.R, From: from, To: to,
		Class: req.Class, Origin: strings.TrimSpace(req.Origin), Src: SrcManual, Conf: 1,
		Why: strings.TrimSpace(req.Why), Evidence: strings.TrimSpace(req.Evidence),
		Audit: manualAudit(by, now),
	}
	if req.R == EdgeReq {
		e.Status = "підтверджено"
		e.By = by
		e.On = now.Format("02.01.2006")
	}
	if err := h.deps.Graph.InsertEdge(r.Context(), e); err != nil {
		if errors.Is(err, ErrDuplicate) {
			httpx.Error(w, http.StatusConflict, "duplicate_edge", "an edge of this type already links these nodes", nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge write failed", nil)
		return
	}
	// A task the pipeline never numbered carries a portal-minted key: stamp
	// its rows so the sheet import keeps them (Row.GraphBacked).
	if to.Kind == KindTask && strings.HasPrefix(to.Key, TaskKeyPrefix) {
		sets := map[string]bson.M{}
		for _, id := range h.resolve.TaskRows(to.Key) {
			sets[id] = bson.M{"graph_task_id": to.Key, "updated_at": now, "updated_by": by}
		}
		if len(sets) > 0 {
			if _, err := h.deps.Rows.UpdateEach(r.Context(), sets); err != nil {
				slog.Warn("graph.edge.stamp_rows", "err", err, "task", to.Key)
			}
		}
	}
	h.history(r, "edge.create", "edge", e.ID, e.R+" "+from.Key+" → "+to.Key, nil, e)
	h.changed("edge", e.ID)
	httpx.JSON(w, http.StatusCreated, e)
}

type edgePatch struct {
	Class  *string `json:"class"`
	Why    *string `json:"why"`
	Origin *string `json:"origin"`
}

// PatchEdge — PATCH /graph/edges/{id}: class, origin, why.
func (h *Handler) PatchEdge(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	e, err := h.deps.Graph.GetEdge(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "edge") {
		return
	}
	var req edgePatch
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	before := e
	set := bson.M{"local_edit": true, "updated_at": time.Now().UTC(), "updated_by": actor(r)}
	if req.Class != nil {
		if e.R != EdgeReg && e.R != EdgeRegProc {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_class", "only reg and reg_proc edges carry a class", nil)
			return
		}
		if !ValidClass(*req.Class) || *req.Class == ClassUnconfirmed {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_class", "class must be describes, describes_media, tool, concerns or wrong", nil)
			return
		}
		set["k"] = *req.Class
		e.Class = *req.Class
	}
	if req.Why != nil {
		set["why"] = strings.TrimSpace(*req.Why)
		e.Why = strings.TrimSpace(*req.Why)
	}
	if req.Origin != nil {
		set["o"] = strings.TrimSpace(*req.Origin)
		e.Origin = strings.TrimSpace(*req.Origin)
	}
	if len(set) == 3 {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "nothing to change", nil)
		return
	}
	if err := h.deps.Graph.UpdateEdge(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge update failed", nil)
		return
	}
	e.LocalEdit = true
	h.history(r, "edge.update", "edge", id, e.R+" "+e.From.Key+" → "+e.To.Key, before, e)
	h.changed("edge", id)
	httpx.JSON(w, http.StatusOK, e)
}

// DeleteEdge — DELETE /graph/edges/{id}.
func (h *Handler) DeleteEdge(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	e, err := h.deps.Graph.GetEdge(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "edge") {
		return
	}
	if err := h.deps.Graph.DeleteEdge(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge delete failed", nil)
		return
	}
	h.history(r, "edge.delete", "edge", id, e.R+" "+e.From.Key+" → "+e.To.Key, e, nil)
	h.changed("edge", id)
	w.WriteHeader(http.StatusNoContent)
}

type confirmReq struct {
	Evidence string `json:"evidence"`
}

// ConfirmEdge — POST /graph/edges/{id}/confirm: a person vouches for a
// "спирається на" edge.
func (h *Handler) ConfirmEdge(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	e, err := h.deps.Graph.GetEdge(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "edge") {
		return
	}
	if e.R != EdgeReq {
		httpx.Error(w, http.StatusUnprocessableEntity, "wrong_kind", "only req (спирається на) edges are confirmed", nil)
		return
	}
	var req confirmReq
	if r.ContentLength != 0 && !httpx.ReadJSON(w, r, &req) {
		return
	}
	now := time.Now().UTC()
	by := actor(r)
	before := e
	set := bson.M{"status": "підтверджено", "by": by, "on": now.Format("02.01.2006"), "local_edit": true, "updated_at": now, "updated_by": by}
	if ev := strings.TrimSpace(req.Evidence); ev != "" {
		set["e"] = ev
		e.Evidence = ev
	}
	if err := h.deps.Graph.UpdateEdge(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge update failed", nil)
		return
	}
	e.Status, e.By, e.On, e.LocalEdit = "підтверджено", by, now.Format("02.01.2006"), true
	h.history(r, "edge.confirm", "edge", id, e.From.Key+" → "+e.To.Key, before, e)
	h.changed("edge", id)
	httpx.JSON(w, http.StatusOK, e)
}

// RejectEdge — POST /graph/edges/{id}/reject: a person refutes a
// "спирається на" edge; it is removed with a history row.
func (h *Handler) RejectEdge(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	e, err := h.deps.Graph.GetEdge(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "edge") {
		return
	}
	if e.R != EdgeReq {
		httpx.Error(w, http.StatusUnprocessableEntity, "wrong_kind", "only req (спирається на) edges are rejected", nil)
		return
	}
	if err := h.deps.Graph.DeleteEdge(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge delete failed", nil)
		return
	}
	h.history(r, "edge.reject", "edge", id, e.From.Key+" → "+e.To.Key, e, nil)
	h.changed("edge", id)
	w.WriteHeader(http.StatusNoContent)
}

// ListEdges — GET /graph/edges?key=: every stored edge touching a node.
func (h *Handler) ListEdges(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_key", "key is required", nil)
		return
	}
	if h.resolve != nil {
		if pk, _, ok := h.resolve.Resolve(key); ok {
			key = pk
		}
	}
	edges, err := h.deps.Graph.EdgesTouching(r.Context(), key)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"edges": edges})
}

// ---------------------------------------------------------------------------
// Concepts and directions
// ---------------------------------------------------------------------------

type conceptReq struct {
	Name    *string   `json:"name"`
	Kind    *string   `json:"kind"`
	Aliases *[]string `json:"aliases"`
}

var conceptKinds = map[string]bool{"form": true, "procedure": true, "criterion": true, "role": true, "system": true, "document": true, "term": true, "classifier": true, "metric": true}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[norm(s)] {
			continue
		}
		seen[norm(s)] = true
		out = append(out, s)
	}
	return out
}

func (h *Handler) ListConcepts(w http.ResponseWriter, r *http.Request) {
	list, err := h.deps.Graph.ListConcepts(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"concepts": list})
}

func (h *Handler) CreateConcept(w http.ResponseWriter, r *http.Request) {
	var req conceptReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Name == nil || strings.TrimSpace(*req.Name) == "" {
		httpx.Error(w, http.StatusBadRequest, "name_required", "name is required", nil)
		return
	}
	kind := "term"
	if req.Kind != nil && *req.Kind != "" {
		kind = *req.Kind
	}
	if !conceptKinds[kind] {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_kind", "kind must be form, procedure, criterion, role, system, document, term, classifier or metric", nil)
		return
	}
	existing, err := h.deps.Graph.ListConcepts(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	name := strings.TrimSpace(*req.Name)
	for _, c := range existing {
		if norm(c.Name) == norm(name) {
			httpx.Error(w, http.StatusConflict, "duplicate_name", "a concept with this name exists: "+c.ID, map[string]string{"id": c.ID})
			return
		}
	}
	c := Concept{ID: "GC" + uuid.NewString(), Name: name, Kind: kind, Audit: manualAudit(actor(r), time.Now().UTC())}
	if req.Aliases != nil {
		c.Aliases = cleanList(*req.Aliases)
	}
	if err := h.deps.Graph.InsertConcept(r.Context(), c); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	h.history(r, "concept.create", KindConcept, c.ID, c.Name, nil, c)
	h.changed(KindConcept, c.ID)
	httpx.JSON(w, http.StatusCreated, c)
}

func (h *Handler) PatchConcept(w http.ResponseWriter, r *http.Request) {
	var req conceptReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	h.patchConceptWith(w, r, httpx.PathParam(r, "id"), req)
}

func (h *Handler) DeleteConcept(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	c, err := h.deps.Graph.GetConcept(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "concept") {
		return
	}
	if err := h.dropEdgesTouching(r, id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge delete failed", nil)
		return
	}
	if err := h.deps.Graph.DeleteConcept(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	_ = h.deps.Graph.DeleteIDsByKey(r.Context(), []string{id})
	h.history(r, "concept.delete", KindConcept, id, c.Name, c, nil)
	h.changed(KindConcept, id)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) dropEdgesTouching(r *http.Request, key string) error {
	edges, err := h.deps.Graph.EdgesTouching(r.Context(), key)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(edges))
	for _, e := range edges {
		ids = append(ids, e.ID)
	}
	_, err = h.deps.Graph.DeleteEdgesByID(r.Context(), ids)
	return err
}

type directionReq struct {
	Name *string `json:"name"`
}

func (h *Handler) ListDirections(w http.ResponseWriter, r *http.Request) {
	list, err := h.deps.Graph.ListDirections(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"directions": list})
}

func (h *Handler) CreateDirection(w http.ResponseWriter, r *http.Request) {
	var req directionReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Name == nil || strings.TrimSpace(*req.Name) == "" {
		httpx.Error(w, http.StatusBadRequest, "name_required", "name is required", nil)
		return
	}
	existing, err := h.deps.Graph.ListDirections(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	name := strings.TrimSpace(*req.Name)
	for _, d := range existing {
		if norm(d.Name) == norm(name) {
			httpx.Error(w, http.StatusConflict, "duplicate_name", "a direction with this name exists: "+d.ID, map[string]string{"id": d.ID})
			return
		}
	}
	d := Direction{ID: "GD" + uuid.NewString(), Name: name, Audit: manualAudit(actor(r), time.Now().UTC())}
	if err := h.deps.Graph.InsertDirection(r.Context(), d); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	h.history(r, "direction.create", KindDirection, d.ID, d.Name, nil, d)
	h.changed(KindDirection, d.ID)
	httpx.JSON(w, http.StatusCreated, d)
}

func (h *Handler) PatchDirection(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	d, err := h.deps.Graph.GetDirection(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "direction") {
		return
	}
	var req directionReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Name == nil || strings.TrimSpace(*req.Name) == "" {
		httpx.Error(w, http.StatusBadRequest, "name_required", "name is required", nil)
		return
	}
	before := d
	d.Name = strings.TrimSpace(*req.Name)
	d.LocalEdit = true
	if err := h.deps.Graph.UpdateDirection(r.Context(), id, bson.M{"name": d.Name, "local_edit": true, "updated_at": time.Now().UTC(), "updated_by": actor(r)}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	h.history(r, "direction.update", KindDirection, id, d.Name, before, d)
	h.changed(KindDirection, id)
	httpx.JSON(w, http.StatusOK, d)
}

func (h *Handler) DeleteDirection(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	d, err := h.deps.Graph.GetDirection(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "direction") {
		return
	}
	if err := h.dropEdgesTouching(r, id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "edge delete failed", nil)
		return
	}
	if err := h.deps.Graph.DeleteDirection(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	_ = h.deps.Graph.DeleteIDsByKey(r.Context(), []string{id})
	h.history(r, "direction.delete", KindDirection, id, d.Name, d, nil)
	h.changed(KindDirection, id)
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Defects
// ---------------------------------------------------------------------------

type defectReq struct {
	Key    string   `json:"key"`
	Obj    string   `json:"object"`
	Text   string   `json:"text"`
	Effect string   `json:"effect"`
	Cls    string   `json:"class"`
	Procs  []string `json:"processes"`
}

// ListDefects — GET /graph/defects?key=|node=: the registry, narrowed.
func (h *Handler) ListDefects(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.deps.Graph.ListDefects(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	key, node := strings.TrimSpace(q.Get("key")), strings.TrimSpace(q.Get("node"))
	if node != "" && h.resolve != nil {
		if pk, _, ok := h.resolve.Resolve(node); ok {
			node = pk
		}
	}
	out := make([]Defect, 0, len(list))
	for _, d := range list {
		if key != "" && d.Key != key {
			continue
		}
		if node != "" && !contains(d.Procs, node) && !contains(d.Tasks, node) && !contains(d.Docs, node) && d.ID != node {
			continue
		}
		out = append(out, d)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"defects": out})
}

// CreateDefect — POST /graph/defects: id = content hash of key + object.
func (h *Handler) CreateDefect(w http.ResponseWriter, r *http.Request) {
	var req defectReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if !ValidDefectKey(req.Key) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_key", "key must be one of the nine: "+strings.Join(DefectKeys, ", "), nil)
		return
	}
	obj, text, eff := strings.TrimSpace(req.Obj), strings.TrimSpace(req.Text), strings.TrimSpace(req.Effect)
	if obj == "" || text == "" || eff == "" {
		httpx.Error(w, http.StatusBadRequest, "fields_required", "object, text and effect are required: a defect without a consequence is not a defect", nil)
		return
	}
	d := Defect{ID: DefectID(req.Key, obj), Key: req.Key, Cls: strings.TrimSpace(req.Cls), Obj: obj, Text: text, Effect: eff, Src: "портал", Status: DefectOpen, Audit: manualAudit(actor(r), time.Now().UTC())}
	for _, p := range req.Procs {
		ref, ok := h.node(w, p, KindProcess)
		if !ok {
			return
		}
		if !contains(d.Procs, ref.Key) {
			d.Procs = append(d.Procs, ref.Key)
		}
	}
	if h.resolve != nil {
		if pk, kind, ok := h.resolve.Resolve(obj); ok {
			switch kind {
			case KindProcess:
				if !contains(d.Procs, pk) {
					d.Procs = append(d.Procs, pk)
				}
			case KindTask:
				d.Tasks = append(d.Tasks, pk)
			case KindDocument:
				d.Docs = append(d.Docs, pk)
			}
		}
	}
	if err := h.deps.Graph.InsertDefect(r.Context(), d); err != nil {
		if errors.Is(err, ErrDuplicate) {
			httpx.Error(w, http.StatusConflict, "duplicate_defect", "this defect is already registered as "+d.ID, map[string]string{"id": d.ID})
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	h.history(r, "defect.create", KindDefect, d.ID, d.Text, nil, d)
	h.changed(KindDefect, d.ID)
	httpx.JSON(w, http.StatusCreated, d)
}

type defectPatch struct {
	Status     *string `json:"status"`
	Resolution *string `json:"resolution"`
	Text       *string `json:"text"`
	Effect     *string `json:"effect"`
}

// PatchDefect — PATCH /graph/defects/{id}: resolve / reopen, edit text.
func (h *Handler) PatchDefect(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	d, err := h.deps.Graph.GetDefect(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "defect") {
		return
	}
	var req defectPatch
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	before := d
	set := bson.M{"local_edit": true, "updated_at": time.Now().UTC(), "updated_by": actor(r)}
	if req.Status != nil {
		if *req.Status != DefectOpen && *req.Status != DefectResolved {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_status", "status must be open or resolved", nil)
			return
		}
		set["status"] = *req.Status
		d.Status = *req.Status
	}
	if req.Resolution != nil {
		set["resolution"] = strings.TrimSpace(*req.Resolution)
		d.Resolution = strings.TrimSpace(*req.Resolution)
	}
	if req.Text != nil && strings.TrimSpace(*req.Text) != "" {
		set["t"] = strings.TrimSpace(*req.Text)
		d.Text = strings.TrimSpace(*req.Text)
	}
	if req.Effect != nil && strings.TrimSpace(*req.Effect) != "" {
		set["eff"] = strings.TrimSpace(*req.Effect)
		d.Effect = strings.TrimSpace(*req.Effect)
	}
	if len(set) == 3 {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "nothing to change", nil)
		return
	}
	if err := h.deps.Graph.UpdateDefect(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	d.LocalEdit = true
	action := "defect.update"
	if req.Status != nil && *req.Status == DefectResolved {
		action = "defect.resolve"
	}
	h.history(r, action, KindDefect, id, d.Text, before, d)
	h.changed(KindDefect, id)
	httpx.JSON(w, http.StatusOK, d)
}

// ---------------------------------------------------------------------------
// Node fields
// ---------------------------------------------------------------------------

type nodePatch struct {
	// process
	Owner *responsibility.PositionRef `json:"owner"`
	// document / concept / direction
	Title   *string   `json:"title"`
	Name    *string   `json:"name"`
	Aliases *[]string `json:"aliases"`
	Kind    *string   `json:"kind"`
	// document card
	DocType     *string `json:"docType"`
	DocStatus   *string `json:"docStatus"`
	Sensitivity *string `json:"sensitivity"`
	StructRead  *string `json:"structRead"`
}

var sensitivities = map[string]bool{"low": true, "med": true, "high": true}
var structReads = map[string]bool{"read": true, "unread": true, "unknown": true}

// PatchNode — PATCH /graph/node/{key}: the editable fields of a process
// (owner), a document (title, aliases, card) or a concept / direction
// (name, aliases, kind). Each writes through the owning package's repo.
func (h *Handler) PatchNode(w http.ResponseWriter, r *http.Request) {
	ref, ok := h.node(w, httpx.PathParam(r, "key"), KindProcess, KindDocument, KindConcept, KindDirection)
	if !ok {
		return
	}
	var req nodePatch
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	now := time.Now().UTC()
	by := actor(r)
	switch ref.Kind {
	case KindProcess:
		if req.Owner == nil {
			httpx.Error(w, http.StatusBadRequest, "empty_patch", "a process takes {owner: {raw, unitId}}", nil)
			return
		}
		node, err := h.deps.Catalog.Get(r.Context(), ref.Key)
		if httpx.LookupError(w, err, responsibility.ErrNodeNotFound, "process") {
			return
		}
		before := node.Owner
		if err := h.deps.Catalog.Update(r.Context(), ref.Key, bson.M{"owner": *req.Owner, "updated_at": now, "updated_by": by}); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
			return
		}
		h.history(r, "node.update", KindProcess, ref.Key, node.Name+": owner", before, *req.Owner)
		if h.bus != nil {
			h.bus.Broadcast(responsibility.EventChanged, map[string]string{"entity": "catalog"})
		}
		h.changed(KindProcess, ref.Key)
		httpx.JSON(w, http.StatusOK, map[string]any{"key": ref.Key, "owner": *req.Owner})
	case KindDocument:
		// Every document's card is the graph's (G107), a closed one's too:
		// the edit touches the card, never the content or the access.
		doc, err := h.deps.Docs.Get(r.Context(), ref.Key)
		if err != nil {
			httpx.Error(w, http.StatusNotFound, "not_found", "document not found", nil)
			return
		}
		set := bson.M{"updated_at": now, "updated_by": by, "graph.local_edit": true}
		changes := map[string]any{}
		if req.Title != nil {
			t := strings.TrimSpace(*req.Title)
			if t == "" {
				httpx.Error(w, http.StatusBadRequest, "missing_title", "title cannot be empty", nil)
				return
			}
			set["title"] = t
			changes["title"] = t
		}
		if req.Aliases != nil {
			set["graph.aliases"] = cleanList(*req.Aliases)
			changes["aliases"] = set["graph.aliases"]
		}
		if req.DocType != nil {
			set["graph.doc_type"] = strings.TrimSpace(*req.DocType)
			changes["docType"] = set["graph.doc_type"]
		}
		if req.DocStatus != nil {
			set["graph.doc_status"] = strings.TrimSpace(*req.DocStatus)
			changes["docStatus"] = set["graph.doc_status"]
		}
		if req.Sensitivity != nil {
			if !sensitivities[*req.Sensitivity] {
				httpx.Error(w, http.StatusUnprocessableEntity, "invalid_sensitivity", "sensitivity must be low, med or high", nil)
				return
			}
			set["graph.sensitivity"] = *req.Sensitivity
			changes["sensitivity"] = *req.Sensitivity
		}
		if req.StructRead != nil {
			if !structReads[*req.StructRead] {
				httpx.Error(w, http.StatusUnprocessableEntity, "invalid_struct", "structRead must be read, unread or unknown", nil)
				return
			}
			set["graph.struct_read"] = *req.StructRead
			changes["structRead"] = *req.StructRead
		}
		if len(changes) == 0 {
			httpx.Error(w, http.StatusBadRequest, "empty_patch", "nothing to change", nil)
			return
		}
		if err := h.deps.Docs.Update(r.Context(), ref.Key, set); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
			return
		}
		h.history(r, "node.update", KindDocument, ref.Key, doc.Title, map[string]any{"title": doc.Title, "graph": doc.Graph}, changes)
		h.changed(KindDocument, ref.Key)
		httpx.JSON(w, http.StatusOK, map[string]any{"key": ref.Key, "changes": changes})
	case KindConcept:
		r2 := r.Clone(r.Context())
		body := conceptReq{Name: req.Name, Kind: req.Kind, Aliases: req.Aliases}
		h.patchConceptWith(w, r2, ref.Key, body)
	case KindDirection:
		if req.Name == nil {
			httpx.Error(w, http.StatusBadRequest, "empty_patch", "a direction takes {name}", nil)
			return
		}
		d, err := h.deps.Graph.GetDirection(r.Context(), ref.Key)
		if httpx.LookupError(w, err, ErrNotFound, "direction") {
			return
		}
		before := d
		d.Name = strings.TrimSpace(*req.Name)
		d.LocalEdit = true
		if err := h.deps.Graph.UpdateDirection(r.Context(), ref.Key, bson.M{"name": d.Name, "local_edit": true, "updated_at": now, "updated_by": by}); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
			return
		}
		h.history(r, "direction.update", KindDirection, ref.Key, d.Name, before, d)
		h.changed(KindDirection, ref.Key)
		httpx.JSON(w, http.StatusOK, d)
	}
}

// patchConceptWith applies a concept patch body to id (shared by
// PATCH /graph/concepts/{id} and PATCH /graph/node/{key}).
func (h *Handler) patchConceptWith(w http.ResponseWriter, r *http.Request, id string, req conceptReq) {
	c, err := h.deps.Graph.GetConcept(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "concept") {
		return
	}
	before := c
	set := bson.M{"local_edit": true, "updated_at": time.Now().UTC(), "updated_by": actor(r)}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" {
			httpx.Error(w, http.StatusBadRequest, "name_required", "name cannot be empty", nil)
			return
		}
		set["name"] = n
		c.Name = n
	}
	if req.Kind != nil {
		if !conceptKinds[*req.Kind] {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_kind", "unknown concept kind", nil)
			return
		}
		set["kind"] = *req.Kind
		c.Kind = *req.Kind
	}
	if req.Aliases != nil {
		c.Aliases = cleanList(*req.Aliases)
		set["aliases"] = c.Aliases
	}
	if len(set) == 3 {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "nothing to change", nil)
		return
	}
	if err := h.deps.Graph.UpdateConcept(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	c.LocalEdit = true
	h.history(r, "concept.update", KindConcept, id, c.Name, before, c)
	h.changed(KindConcept, id)
	httpx.JSON(w, http.StatusOK, c)
}

// History — GET /graph/history?key=&offset=&limit=: newest first.
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	key := strings.TrimSpace(q.Get("key"))
	if key != "" && h.resolve != nil {
		if pk, _, ok := h.resolve.Resolve(key); ok {
			key = pk
		}
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, total, err := h.deps.Graph.ListHistory(r.Context(), key, offset, limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": rows, "total": total, "offset": offset})
}
