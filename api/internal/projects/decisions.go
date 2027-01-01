package projects

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const (
	DecisionActive     = "active"
	DecisionSuperseded = "superseded"
)

// Decision is an entry of the decision log: what was decided and which projects
// and tasks it changes. It exists only for whoever may read every one of its
// projects.
type Decision struct {
	ID         string    `bson:"_id"            json:"id"`
	Date       time.Time `bson:"date"           json:"date"`
	Title      string    `bson:"title"          json:"title"`
	Text       string    `bson:"text,omitempty" json:"text,omitempty"`
	ProjectIDs []string  `bson:"project_ids"    json:"projectIds"`
	// TaskIDs, VisibleTasks, HiddenTasks — as on Milestone.
	TaskIDs      []string `bson:"task_ids,omitempty" json:"-"`
	VisibleTasks []string `bson:"-" json:"taskIds,omitempty"`
	HiddenTasks  int      `bson:"-" json:"hiddenTasks,omitempty"`
	// Status is never stored: a decision is superseded while SupersededBy names
	// its successor. A successor closed to the reader is left out of the answer,
	// the status stays.
	Status       string `bson:"-"                       json:"status"`
	SupersededBy string `bson:"superseded_by,omitempty" json:"supersededBy,omitempty"`
	// ReviewedAt and ReviewedBy: the tasks it touches were gone over. Changing
	// what the decision says or covers clears them.
	ReviewedAt *time.Time `bson:"reviewed_at,omitempty" json:"reviewedAt,omitempty"`
	ReviewedBy string     `bson:"reviewed_by,omitempty" json:"reviewedBy,omitempty"`
	// Closed narrows the decision to Readers (and admins) on top of its
	// projects: it also named a closed project that was deleted since, and losing
	// that project must not open it to people who were outside its circle.
	Closed    bool      `bson:"closed,omitempty"  json:"-"`
	Readers   []reader  `bson:"readers,omitempty" json:"-"`
	CreatedBy string    `bson:"created_by" json:"createdBy"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// reader is an address in a document of its own, the shape mongox.MoveEmail
// rewrites.
type reader struct {
	Email string `bson:"email"`
}

var errDecisionNotFound = errors.New("decision not found")

// ---------- Repo ----------

// ListDecisions returns every decision, latest first.
func (r *Repo) ListDecisions(ctx context.Context) ([]Decision, error) {
	cur, err := r.decisions.Find(ctx, bson.M{}, options.Find().SetSort(
		bson.D{{Key: "date", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Decision, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) insertDecision(ctx context.Context, d Decision) error {
	_, err := r.decisions.InsertOne(ctx, d)
	return err
}

func (r *Repo) replaceDecision(ctx context.Context, d Decision) error {
	res, err := r.decisions.ReplaceOne(ctx, bson.M{"_id": d.ID}, d)
	if err == nil && res.MatchedCount == 0 {
		return errDecisionNotFound
	}
	return err
}

// deleteDecision removes a decision; the ones it superseded stand again.
func (r *Repo) deleteDecision(ctx context.Context, id string) error {
	if _, err := r.decisions.UpdateMany(ctx, bson.M{"superseded_by": id},
		bson.M{"$unset": bson.M{"superseded_by": ""}}); err != nil {
		return err
	}
	_, err := r.decisions.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// dropFromDecisions takes a project being deleted off its decisions. One left
// with no project goes too. The caller holds planMu.
func (r *Repo) dropFromDecisions(ctx context.Context, p Project) error {
	cur, err := r.decisions.Find(ctx, bson.M{"project_ids": p.ID})
	if err != nil {
		return err
	}
	var ds []Decision
	if err := cur.All(ctx, &ds); err != nil {
		return err
	}
	// The ones to delete go last: that also takes them off the decisions they
	// superseded, which a later write of the copies read above would undo.
	var orphans []string
	for _, d := range ds {
		d.ProjectIDs = slices.DeleteFunc(d.ProjectIDs, func(id string) bool { return id == p.ID })
		if len(d.ProjectIDs) == 0 {
			orphans = append(orphans, d.ID)
			continue
		}
		if p.Restricted {
			d.closeTo(p.Zone().Circle())
		}
		if err := r.replaceDecision(ctx, d); err != nil {
			return err
		}
	}
	for _, id := range orphans {
		if err := r.deleteDecision(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// closeTo narrows the decision's readers to the circle.
func (d *Decision) closeTo(circle []string) {
	var keep []reader
	for _, e := range circle {
		if !d.Closed || d.names(e) {
			keep = append(keep, reader{Email: e})
		}
	}
	d.Closed, d.Readers = true, keep
}

func (d Decision) names(email string) bool {
	return slices.ContainsFunc(d.Readers, func(r reader) bool { return strings.EqualFold(r.Email, email) })
}

// ---------- View ----------

// reads reports whether the caller may read the decision: all of its projects,
// and its own list when it has one.
func (s scope) reads(d Decision) bool {
	if d.Closed && !isAdmin(s.claims) && (s.claims == nil || !d.names(s.claims.Email)) {
		return false
	}
	return !slices.ContainsFunc(d.ProjectIDs, func(id string) bool { return !s.sees(id) })
}

// writes reports whether the caller may change a decision they read: its
// author, an admin, or whoever edits one of its projects.
func (s scope) writes(d Decision) bool {
	return isAdmin(s.claims) || isAuthor(s.claims, d.CreatedBy) || slices.ContainsFunc(d.ProjectIDs, s.edits)
}

// viewDecisions renders the decisions of ds the caller may read. all is the
// whole log, where successors are looked up.
func (h *Handler) viewDecisions(ctx context.Context, s scope, ds, all []Decision) ([]Decision, error) {
	out := make([]Decision, 0, len(ds))
	var ids []string
	for _, d := range ds {
		if s.reads(d) {
			out = append(out, d)
			ids = append(ids, d.TaskIDs...)
		}
	}
	sight, err := h.sightOf(ctx, s.claims, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		d := &out[i]
		visible, hidden := sight.split(d.TaskIDs)
		d.VisibleTasks, d.HiddenTasks = visible, len(hidden)
		d.Status = DecisionActive
		if d.SupersededBy != "" {
			d.Status = DecisionSuperseded
			if next, ok := findDecision(all, d.SupersededBy); !ok || !s.reads(next) {
				d.SupersededBy = ""
			}
		}
	}
	return out, nil
}

func findDecision(all []Decision, id string) (Decision, bool) {
	i := slices.IndexFunc(all, func(d Decision) bool { return d.ID == id })
	if i < 0 {
		return Decision{}, false
	}
	return all[i], true
}

// supersedeCycle reports whether making next the successor of id closes a loop.
func supersedeCycle(all []Decision, id, next string) bool {
	for range all {
		if next == id {
			return true
		}
		d, ok := findDecision(all, next)
		if !ok || d.SupersededBy == "" {
			return false
		}
		next = d.SupersededBy
	}
	return true
}

// ---------- Handlers ----------

type decisionReq struct {
	Date       *string   `json:"date"`
	Title      *string   `json:"title"`
	Text       *string   `json:"text"`
	ProjectIDs *[]string `json:"projectIds"`
	// TaskIDs replaces the tasks the caller can see; the others stay.
	TaskIDs *[]string `json:"taskIds"`
}

type decisionPatch struct {
	decisionReq
	// Reviewed — true stamps who and when, false takes the stamp off.
	Reviewed *bool `json:"reviewed"`
	// SupersededBy — "" puts the decision back in force.
	SupersededBy *string `json:"supersededBy"`
}

// CreateDecision handles POST /projects/decisions: whoever may read all of its
// projects and edits at least one.
func (h *Handler) CreateDecision(w http.ResponseWriter, r *http.Request) {
	var req decisionReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	h.repo.planMu.Lock()
	defer h.repo.planMu.Unlock()
	s, ok := h.loadScope(w, r)
	if !ok {
		return
	}
	now := nowUTC()
	d := Decision{ID: "pd" + uuid.NewString(), CreatedBy: s.claims.Email, CreatedAt: now, UpdatedAt: now}
	// A new decision lacks what a patch may leave out.
	blank, none := "", []string{}
	if req.Date == nil {
		req.Date = &blank
	}
	if req.Title == nil {
		req.Title = &blank
	}
	if req.ProjectIDs == nil {
		req.ProjectIDs = &none
	}
	if _, ok := h.applyDecision(w, r, s, &d, req); !ok {
		return
	}
	if !slices.ContainsFunc(d.ProjectIDs, s.edits) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only who edits one of the projects can record a decision", nil)
		return
	}
	if err := h.repo.insertDecision(r.Context(), d); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcastMap()
	h.answerDecision(w, r, s, d, nil, http.StatusCreated)
}

// PatchDecision handles PATCH /projects/decisions/{did}.
func (h *Handler) PatchDecision(w http.ResponseWriter, r *http.Request) {
	var req decisionPatch
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	h.repo.planMu.Lock()
	defer h.repo.planMu.Unlock()
	s, d, all, ok := h.editableDecision(w, r)
	if !ok {
		return
	}
	if req == (decisionPatch{}) {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	changed, ok := h.applyDecision(w, r, s, &d, req.decisionReq)
	if !ok {
		return
	}
	if !s.writes(d) { // moved to projects the caller only reads
		httpx.Error(w, http.StatusForbidden, "forbidden", "a decision stays with at least one project you edit", nil)
		return
	}
	now := nowUTC()
	if changed || (req.Reviewed != nil && !*req.Reviewed) {
		d.ReviewedAt, d.ReviewedBy = nil, ""
	}
	if req.Reviewed != nil && *req.Reviewed {
		d.ReviewedAt, d.ReviewedBy = &now, s.claims.Email
	}
	if req.SupersededBy != nil {
		next := strings.TrimSpace(*req.SupersededBy)
		if next != "" && !checkSuccessor(w, s, all, d.ID, next) {
			return
		}
		d.SupersededBy = next
	}
	d.UpdatedAt = now
	if httpx.LookupError(w, h.repo.replaceDecision(r.Context(), d), errDecisionNotFound, "decision") {
		return
	}
	h.broadcastMap()
	h.answerDecision(w, r, s, d, all, http.StatusOK)
}

// DeleteDecision handles DELETE /projects/decisions/{did}.
func (h *Handler) DeleteDecision(w http.ResponseWriter, r *http.Request) {
	h.repo.planMu.Lock()
	defer h.repo.planMu.Unlock()
	_, d, _, ok := h.editableDecision(w, r)
	if !ok {
		return
	}
	if err := h.repo.deleteDecision(r.Context(), d.ID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcastMap()
	w.WriteHeader(http.StatusNoContent)
}

// editableDecision loads the decision for a change, with the whole log: 404
// unless the caller may read it, 403 unless they may change it.
func (h *Handler) editableDecision(w http.ResponseWriter, r *http.Request) (scope, Decision, []Decision, bool) {
	s, ok := h.loadScope(w, r)
	if !ok {
		return scope{}, Decision{}, nil, false
	}
	all, err := h.repo.ListDecisions(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "decision list failed", nil)
		return scope{}, Decision{}, nil, false
	}
	d, found := findDecision(all, httpx.PathParam(r, "did"))
	if !found || !s.reads(d) {
		httpx.LookupError(w, errDecisionNotFound, errDecisionNotFound, "decision")
		return scope{}, Decision{}, nil, false
	}
	if !s.writes(d) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only its author or who edits one of its projects can change a decision", nil)
		return scope{}, Decision{}, nil, false
	}
	return s, d, all, true
}

// applyDecision lays the request over d, answering it when something is
// refused. changed says that what the decision says or covers is different now.
func (h *Handler) applyDecision(w http.ResponseWriter, r *http.Request, s scope, d *Decision, req decisionReq) (changed, ok bool) {
	if req.Title != nil {
		title, ok := planTitle(w, *req.Title)
		if !ok {
			return false, false
		}
		changed = changed || title != d.Title
		d.Title = title
	}
	if req.Date != nil {
		if d.Date, ok = planDate(w, *req.Date); !ok {
			return false, false
		}
	}
	if req.Text != nil {
		text := strings.TrimSpace(*req.Text)
		if utf8.RuneCountInString(text) > maxDecisionText {
			httpx.Error(w, http.StatusUnprocessableEntity, "text_too_long", "text: at most 5000 characters", nil)
			return false, false
		}
		changed = changed || text != d.Text
		d.Text = text
	}
	if req.ProjectIDs != nil {
		ids := cleanIDs(*req.ProjectIDs)
		if len(ids) == 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_projects", "a decision needs at least one project", nil)
			return false, false
		}
		if len(ids) > maxDecisionScope {
			httpx.Error(w, http.StatusUnprocessableEntity, "too_many_projects", "at most 20 projects", nil)
			return false, false
		}
		if slices.ContainsFunc(ids, func(id string) bool { return !s.sees(id) }) {
			writeInvalidProject(w)
			return false, false
		}
		changed = changed || !sameIDs(ids, d.ProjectIDs)
		d.ProjectIDs = ids
	}
	if req.TaskIDs != nil {
		ids, moved, ok := h.planTasks(w, r, s.claims, *req.TaskIDs, d.TaskIDs)
		if !ok {
			return false, false
		}
		changed = changed || moved
		d.TaskIDs = ids
	}
	return changed, true
}

// checkSuccessor validates the decision that supersedes id. One the caller
// can't read answers like a missing one.
func checkSuccessor(w http.ResponseWriter, s scope, all []Decision, id, next string) bool {
	if next == id {
		httpx.Error(w, http.StatusUnprocessableEntity, "decision_self", "a decision can't supersede itself", nil)
		return false
	}
	if d, ok := findDecision(all, next); !ok || !s.reads(d) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_decision", "decision not found", nil)
		return false
	}
	if supersedeCycle(all, id, next) {
		httpx.Error(w, http.StatusUnprocessableEntity, "decision_cycle", "these decisions would supersede each other", nil)
		return false
	}
	return true
}

// answerDecision writes the decision as the caller sees it.
func (h *Handler) answerDecision(w http.ResponseWriter, r *http.Request, s scope, d Decision, all []Decision, code int) {
	ds, err := h.viewDecisions(r.Context(), s, []Decision{d}, all)
	if err != nil || len(ds) == 0 {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "decision view failed", nil)
		return
	}
	httpx.JSON(w, code, ds[0])
}
