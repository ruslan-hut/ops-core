package projects

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Milestone is a dated point a project means to reach.
type Milestone struct {
	ID     string     `bson:"id"                json:"id"`
	Title  string     `bson:"title"             json:"title"`
	Date   time.Time  `bson:"date"              json:"date"`
	DoneAt *time.Time `bson:"done_at,omitempty" json:"doneAt,omitempty"`
	// TaskIDs never leaves as stored: it may name tasks the reader can't open.
	// Out of JSON, so a raw project — an event above all — can't carry it;
	// withMilestones fills the two fields below per caller.
	TaskIDs      []string `bson:"task_ids,omitempty" json:"-"`
	VisibleTasks []string `bson:"-" json:"taskIds,omitempty"`
	// HiddenTasks counts the tasks that exist out of the caller's sight.
	HiddenTasks int `bson:"-" json:"hiddenTasks,omitempty"`
}

var (
	errMilestoneNotFound = errors.New("milestone not found")
	errMilestoneLimit    = errors.New("milestone limit reached")
)

// ---------- Repo ----------

// AddMilestone appends one milestone. The limit is part of the write's filter,
// so parallel adds can't pass it together.
func (r *Repo) AddMilestone(ctx context.Context, projectID string, m Milestone) error {
	last := "milestones." + strconv.Itoa(maxMilestones-1)
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": projectID, last: bson.M{"$exists": false}},
		bson.M{"$push": bson.M{"milestones": m}, "$set": bson.M{"updated_at": nowUTC()}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		if _, err := r.Get(ctx, projectID); err != nil {
			return err
		}
		return errMilestoneLimit
	}
	return nil
}

// UpdateMilestone sets fields of one milestone, leaving the others alone.
func (r *Repo) UpdateMilestone(ctx context.Context, projectID, id string, fields bson.M) error {
	set := bson.M{"updated_at": nowUTC()}
	for k, v := range fields {
		set["milestones.$[m]."+k] = v
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": projectID, "milestones.id": id},
		bson.M{"$set": set},
		options.UpdateOne().SetArrayFilters([]any{bson.M{"m.id": id}}))
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return errMilestoneNotFound
	}
	return nil
}

// DeleteMilestone removes one milestone and takes it off the relations that
// name it. Reports whether any did.
func (r *Repo) DeleteMilestone(ctx context.Context, projectID, id string) (bool, error) {
	r.planMu.Lock()
	defer r.planMu.Unlock()
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": projectID, "milestones.id": id},
		bson.M{"$pull": bson.M{"milestones": bson.M{"id": id}}, "$set": bson.M{"updated_at": nowUTC()}})
	if err != nil {
		return false, err
	}
	if res.MatchedCount == 0 {
		return false, errMilestoneNotFound
	}
	touched := false
	for _, f := range []string{"from_milestone_id", "to_milestone_id"} {
		res, err := r.relations.UpdateMany(ctx, bson.M{f: id}, bson.M{"$unset": bson.M{f: ""}})
		if err != nil {
			return touched, err
		}
		touched = touched || res.ModifiedCount > 0
	}
	return touched, nil
}

// milestone finds one of the project's milestones.
func (p Project) milestone(id string) (Milestone, bool) {
	i := slices.IndexFunc(p.Milestones, func(m Milestone) bool { return m.ID == id })
	if i < 0 {
		return Milestone{}, false
	}
	return p.Milestones[i], true
}

// ---------- View ----------

// withMilestones returns the projects with their milestones as the caller may
// read them, nearest first. The milestone lists are copied: the originals may
// still be on their way out in an event.
func (h *Handler) withMilestones(ctx context.Context, c *httpx.Claims, ps []Project) ([]Project, error) {
	var ids []string
	for _, p := range ps {
		for _, m := range p.Milestones {
			ids = append(ids, m.TaskIDs...)
		}
	}
	sight, err := h.sightOf(ctx, c, ids)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(ps)
	for i := range out {
		ms := slices.Clone(out[i].Milestones)
		for j := range ms {
			visible, hidden := sight.split(ms[j].TaskIDs)
			ms[j].VisibleTasks, ms[j].HiddenTasks = visible, len(hidden)
		}
		slices.SortFunc(ms, func(a, b Milestone) int {
			return cmp.Or(a.Date.Compare(b.Date), strings.Compare(a.ID, b.ID))
		})
		out[i].Milestones = ms
	}
	return out, nil
}

// withOwnMilestones is withMilestones for one project of a request.
func (h *Handler) withOwnMilestones(w http.ResponseWriter, r *http.Request, c *httpx.Claims, p Project) (Project, bool) {
	ps, err := h.withMilestones(r.Context(), c, []Project{p})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "milestone tasks failed", nil)
		return Project{}, false
	}
	return ps[0], true
}

// ---------- Handlers ----------

type milestoneReq struct {
	Title *string `json:"title"`
	Date  *string `json:"date"`
	// DoneAt — when it was reached; "" reopens it.
	DoneAt *string `json:"doneAt"`
	// TaskIDs replaces the tasks the caller can see; the others stay.
	TaskIDs *[]string `json:"taskIds"`
}

// editableProject loads the project for a change: 404 when the caller can't see
// it, 403 when they can't edit it.
func (h *Handler) editableProject(w http.ResponseWriter, r *http.Request) (*httpx.Claims, Project, bool) {
	c, _ := httpx.FromContext(r.Context())
	p, ok := h.visibleProject(w, r, c, httpx.PathParam(r, "id"))
	if !ok {
		return nil, Project{}, false
	}
	if !CanEdit(c, p) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only who edits the project can change its milestones", nil)
		return nil, Project{}, false
	}
	return c, p, true
}

// CreateMilestone handles POST /projects/{id}/milestones.
func (h *Handler) CreateMilestone(w http.ResponseWriter, r *http.Request) {
	var req milestoneReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	c, p, ok := h.editableProject(w, r)
	if !ok {
		return
	}
	m := Milestone{ID: "ms" + uuid.NewString()}
	if m.Title, ok = planTitle(w, deref(req.Title)); !ok {
		return
	}
	if m.Date, ok = planDate(w, deref(req.Date)); !ok {
		return
	}
	if m.DoneAt, ok = planDoneAt(w, deref(req.DoneAt)); !ok {
		return
	}
	if req.TaskIDs != nil {
		if m.TaskIDs, _, ok = h.planTasks(w, r, c, *req.TaskIDs, nil); !ok {
			return
		}
	}
	err := h.repo.AddMilestone(r.Context(), p.ID, m)
	if errors.Is(err, errMilestoneLimit) {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_milestones", "at most 30 milestones", nil)
		return
	}
	if httpx.LookupError(w, err, ErrNotFound, "project") {
		return
	}
	h.answerMilestone(w, r, c, p.ID, m.ID, http.StatusCreated)
}

// PatchMilestone handles PATCH /projects/{id}/milestones/{mid}.
func (h *Handler) PatchMilestone(w http.ResponseWriter, r *http.Request) {
	var req milestoneReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	h.repo.planMu.Lock()
	defer h.repo.planMu.Unlock()
	c, p, ok := h.editableProject(w, r)
	if !ok {
		return
	}
	cur, found := p.milestone(httpx.PathParam(r, "mid"))
	if !found {
		httpx.LookupError(w, errMilestoneNotFound, errMilestoneNotFound, "milestone")
		return
	}
	set := bson.M{}
	if req.Title != nil {
		if set["title"], ok = planTitle(w, *req.Title); !ok {
			return
		}
	}
	if req.Date != nil {
		if set["date"], ok = planDate(w, *req.Date); !ok {
			return
		}
	}
	if req.DoneAt != nil {
		if set["done_at"], ok = planDoneAt(w, *req.DoneAt); !ok {
			return
		}
	}
	if req.TaskIDs != nil {
		if set["task_ids"], _, ok = h.planTasks(w, r, c, *req.TaskIDs, cur.TaskIDs); !ok {
			return
		}
	}
	if len(set) == 0 {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	if httpx.LookupError(w, h.repo.UpdateMilestone(r.Context(), p.ID, cur.ID, set), errMilestoneNotFound, "milestone") {
		return
	}
	h.answerMilestone(w, r, c, p.ID, cur.ID, http.StatusOK)
}

// DeleteMilestone handles DELETE /projects/{id}/milestones/{mid}.
func (h *Handler) DeleteMilestone(w http.ResponseWriter, r *http.Request) {
	_, p, ok := h.editableProject(w, r)
	if !ok {
		return
	}
	unlinked, err := h.repo.DeleteMilestone(r.Context(), p.ID, httpx.PathParam(r, "mid"))
	if httpx.LookupError(w, err, errMilestoneNotFound, "milestone") {
		return
	}
	p, err = h.repo.Get(r.Context(), p.ID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastProject(EventProjectUpdated, p)
	if unlinked {
		h.broadcastMap()
	}
	w.WriteHeader(http.StatusNoContent)
}

// answerMilestone reloads the project after a write, tells its readers and
// answers with the milestone as the caller sees it.
func (h *Handler) answerMilestone(w http.ResponseWriter, r *http.Request, c *httpx.Claims, projectID, id string, code int) {
	p, err := h.repo.Get(r.Context(), projectID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastProject(EventProjectUpdated, p)
	p, ok := h.withOwnMilestones(w, r, c, p)
	if !ok {
		return
	}
	m, found := p.milestone(id)
	if !found { // deleted in between
		httpx.ReloadError(w, errMilestoneNotFound)
		return
	}
	httpx.JSON(w, code, m)
}

// planDoneAt parses when a milestone was reached; blank is "not yet".
func planDoneAt(w http.ResponseWriter, s string) (*time.Time, bool) {
	at, err := parseProjectDate(s)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_done_date", err.Error(), nil)
		return nil, false
	}
	return at, true
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
