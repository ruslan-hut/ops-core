package onecaudit

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves /onec-audit/*. Every route sits behind
// sections.Require(sections.OneCAudit); the MCP tools replay the same routes
// as the agent, all but /resolve.
type Handler struct {
	svc   *Service
	names *CachedResolver
}

// NewHandler wires the handler; names may be unconfigured.
func NewHandler(svc *Service, names *CachedResolver) *Handler {
	return &Handler{svc: svc, names: names}
}

func actor(r *http.Request) (Actor, bool) {
	c, ok := httpx.FromContext(r.Context())
	if !ok || c == nil || c.Email == "" {
		return Actor{}, false
	}
	return Actor{Email: c.Email, Agent: auth.IsAgent(c)}, true
}

// fail maps a service error onto the answer.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var inv ErrInvalid
	switch {
	case errors.As(err, &inv):
		httpx.Error(w, http.StatusBadRequest, "invalid_args", inv.Reason, nil)
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "no such object or check", nil)
	case errors.Is(err, ErrOwnerOnly):
		httpx.Error(w, http.StatusForbidden, "owner_only", "the owner's decision is not taken by an agent's account", nil)
	case errors.Is(err, ErrAgentOnly):
		httpx.Error(w, http.StatusForbidden, "agent_only", "the audit's work is written by the agent's account", nil)
	case errors.Is(err, ErrChecksPending):
		httpx.Error(w, http.StatusConflict, "checks_pending", "approved checks have no verdict yet", nil)
	case errors.Is(err, ErrBadStatus):
		httpx.Error(w, http.StatusConflict, "bad_status", "not allowed in the object's current status", nil)
	case errors.Is(err, ErrConflict):
		httpx.Error(w, http.StatusConflict, "state_changed", "changed meanwhile, read it again", nil)
	default:
		slog.Error("onec_audit", "path", r.URL.Path, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "store failed", nil)
	}
}

// reply writes the answer. To an agent's account it goes without the people
// behind the records — every "by" and "…By" field is dropped — whichever way
// it came in: the agent works from UUIDs and roles, never from names.
func reply(w http.ResponseWriter, r *http.Request, status int, v any) {
	if a, ok := actor(r); ok && a.Agent {
		raw, err := json.Marshal(v)
		if err == nil {
			var tree any
			if err = json.Unmarshal(raw, &tree); err == nil {
				v = dropPeople(tree)
			}
		}
		if err != nil {
			slog.Error("onec_audit.reply", "err", err)
			httpx.Error(w, http.StatusInternalServerError, "encode_error", "answer failed", nil)
			return
		}
	}
	httpx.JSON(w, status, v)
}

func dropPeople(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if k == "by" || strings.HasSuffix(k, "By") {
				delete(t, k)
				continue
			}
			t[k] = dropPeople(x)
		}
	case []any:
		for i, x := range t {
			t[i] = dropPeople(x)
		}
	}
	return v
}

func withActor(w http.ResponseWriter, r *http.Request) (Actor, bool) {
	a, ok := actor(r)
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
	}
	return a, ok
}

// Queue handles GET /onec-audit/objects: the queue, waiting for the owner
// first, and the agent's next step.
func (h *Handler) Queue(w http.ResponseWriter, r *http.Request) {
	rows, next, err := h.svc.Queue(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"objects": rows, "next": next})
}

// Enqueue handles POST /onec-audit/objects: 201 with a new object, 200 with
// the one already in the queue — dropped true when the owner took it off.
func (h *Handler) Enqueue(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in EnqueueIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	o, created, err := h.svc.Enqueue(r.Context(), a, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	reply(w, r, status, map[string]any{"object": o, "created": created, "dropped": o.Status == StatusDropped})
}

// Card handles GET /onec-audit/objects/{id}; id is AO… or Type.Name.
func (h *Handler) Card(w http.ResponseWriter, r *http.Request) {
	card, err := h.svc.Card(r.Context(), httpx.PathParam(r, "id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, card)
}

// Patch handles PATCH /onec-audit/objects/{id}: priority, linked tasks.
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in PatchIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	o, err := h.svc.Patch(r.Context(), a, httpx.PathParam(r, "id"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"object": o})
}

// Drop handles POST /onec-audit/objects/{id}/drop {reason}: the owner takes
// the object off the queue.
func (h *Handler) Drop(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	o, err := h.svc.Drop(r.Context(), a, httpx.PathParam(r, "id"), in.Reason)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"object": o})
}

// Restore handles POST /onec-audit/objects/{id}/restore: a dropped object
// goes back to the status it was dropped from.
func (h *Handler) Restore(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	o, err := h.svc.Restore(r.Context(), a, httpx.PathParam(r, "id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"object": o})
}

// StageVersions handles GET /onec-audit/objects/{id}/reports/{stage}.
func (h *Handler) StageVersions(w http.ResponseWriter, r *http.Request) {
	stage, err := strconv.Atoi(httpx.PathParam(r, "stage"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "stage is a number", nil)
		return
	}
	reps, err := h.svc.StageVersions(r.Context(), httpx.PathParam(r, "id"), stage)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"reports": reps})
}

// WriteReport handles POST /onec-audit/objects/{id}/reports.
func (h *Handler) WriteReport(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in WriteReportIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	rep, o, err := h.svc.WriteReport(r.Context(), a, httpx.PathParam(r, "id"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusCreated, map[string]any{"report": rep, "object": o})
}

// ProposeChecks handles POST /onec-audit/objects/{id}/checks.
func (h *Handler) ProposeChecks(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in struct {
		Checks []ProposeIn `json:"checks"`
		RunID  string      `json:"runId"`
	}
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	checks, o, err := h.svc.ProposeChecks(r.Context(), a, httpx.PathParam(r, "id"), in.Checks, in.RunID)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusCreated, map[string]any{"checks": checks, "object": o})
}

// Accept handles POST /onec-audit/objects/{id}/acceptance.
func (h *Handler) Accept(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in AcceptIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	o, err := h.svc.Accept(r.Context(), a, httpx.PathParam(r, "id"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"object": o})
}

// Decide handles POST /onec-audit/checks/{id}/decision.
func (h *Handler) Decide(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in DecideIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	c, o, err := h.svc.Decide(r.Context(), a, httpx.PathParam(r, "id"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"check": c, "object": o})
}

// Comment handles POST /onec-audit/checks/{id}/comments.
func (h *Handler) Comment(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	c, err := h.svc.CommentCheck(r.Context(), a, httpx.PathParam(r, "id"), in.Text)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusCreated, map[string]any{"check": c})
}

// Verdict handles POST /onec-audit/checks/{id}/verdict.
func (h *Handler) Verdict(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in VerdictIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	c, err := h.svc.SetVerdict(r.Context(), a, httpx.PathParam(r, "id"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"check": c})
}

// maxRuns caps GET /onec-audit/runs.
const maxRuns = 500

// Runs handles GET /onec-audit/runs?object=&limit=.
func (h *Handler) Runs(w http.ResponseWriter, r *http.Request) {
	limit := int64(100)
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			limit = min(n, maxRuns)
		}
	}
	runs, err := h.svc.Runs(r.Context(), r.URL.Query().Get("object"), limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusOK, map[string]any{"runs": runs})
}

// LogRun handles POST /onec-audit/runs.
func (h *Handler) LogRun(w http.ResponseWriter, r *http.Request) {
	a, ok := withActor(w, r)
	if !ok {
		return
	}
	var in RunIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	run, err := h.svc.LogRun(r.Context(), a, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, r, http.StatusCreated, map[string]any{"run": run})
}

// maxResolveRefs caps one POST /onec-audit/resolve.
const maxResolveRefs = 1000

// Resolve handles POST /onec-audit/resolve {refs:["Catalog.X:uuid", …]}:
// the names 1C shows for them, for the web. A reference with no name is
// left out (the web shows its UUID); configured false means no resolver is
// set up, degraded true that it failed this time. Never replayed for MCP.
func (h *Handler) Resolve(w http.ResponseWriter, r *http.Request) {
	if a, ok := withActor(w, r); !ok {
		return
	} else if a.Agent {
		httpx.Error(w, http.StatusForbidden, "agent_forbidden", "names are not given to an agent's account", nil)
		return
	}
	var in struct {
		Refs []string `json:"refs"`
	}
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	if len(in.Refs) > maxResolveRefs {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "at most 1000 refs", nil)
		return
	}
	refs := make([]Ref, 0, len(in.Refs))
	for _, s := range in.Refs {
		if ref, ok := ParseRef(s); ok {
			refs = append(refs, ref)
		}
	}
	got, err := h.names.Resolve(r.Context(), refs)
	if err != nil {
		slog.Warn("onec_audit.resolve", "err", err, "refs", len(refs))
	}
	names := make(map[string]string, len(got))
	for ref, n := range got {
		names[ref.String()] = n
	}
	reply(w, r, http.StatusOK, map[string]any{
		"names": names, "configured": h.names.Configured(), "degraded": err != nil,
	})
}
