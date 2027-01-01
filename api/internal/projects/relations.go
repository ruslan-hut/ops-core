package projects

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Relation* is how one project bears on another, read from From to To.
const (
	// RelationDependsOn: From can't finish before To. Never a cycle.
	RelationDependsOn = "depends_on"
	// RelationAffects: decisions in From change the tasks of To.
	RelationAffects = "affects"
	// RelationReplaces: From replaces To.
	RelationReplaces = "replaces"
)

// ValidRelationType reports whether t is one of the three relation types.
func ValidRelationType(t string) bool {
	return t == RelationDependsOn || t == RelationAffects || t == RelationReplaces
}

// Relation links two projects, with the reason in Note. It exists only for
// whoever may read both.
type Relation struct {
	ID              string    `bson:"_id"                         json:"id"`
	From            string    `bson:"from"                        json:"from"`
	To              string    `bson:"to"                          json:"to"`
	Type            string    `bson:"type"                        json:"type"`
	Note            string    `bson:"note"                        json:"note"`
	FromMilestoneID string    `bson:"from_milestone_id,omitempty" json:"fromMilestoneId,omitempty"`
	ToMilestoneID   string    `bson:"to_milestone_id,omitempty"   json:"toMilestoneId,omitempty"`
	CreatedBy       string    `bson:"created_by"                  json:"createdBy"`
	CreatedAt       time.Time `bson:"created_at"                  json:"createdAt"`
	UpdatedAt       time.Time `bson:"updated_at"                  json:"updatedAt"`
}

var errRelationNotFound = errors.New("relation not found")

// ---------- Repo ----------

// ListRelations returns every relation, oldest first.
func (r *Repo) ListRelations(ctx context.Context) ([]Relation, error) {
	cur, err := r.relations.Find(ctx, bson.M{},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Relation, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) getRelation(ctx context.Context, id string) (Relation, error) {
	var rel Relation
	err := r.relations.FindOne(ctx, bson.M{"_id": id}).Decode(&rel)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return rel, errRelationNotFound
	}
	return rel, err
}

func (r *Repo) insertRelation(ctx context.Context, rel Relation) error {
	_, err := r.relations.InsertOne(ctx, rel)
	return err
}

func (r *Repo) replaceRelation(ctx context.Context, rel Relation) error {
	res, err := r.relations.ReplaceOne(ctx, bson.M{"_id": rel.ID}, rel)
	if err == nil && res.MatchedCount == 0 {
		return errRelationNotFound
	}
	return err
}

func (r *Repo) deleteRelation(ctx context.Context, id string) error {
	_, err := r.relations.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// DeleteWithPlan removes a project with its relations and takes it off the
// decisions that name it. The project is read again under the lock: whether it
// is closed decides who keeps reading those decisions.
func (r *Repo) DeleteWithPlan(ctx context.Context, id string) error {
	r.planMu.Lock()
	defer r.planMu.Unlock()
	p, err := r.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := r.relations.DeleteMany(ctx, bson.M{"$or": []bson.M{{"from": p.ID}, {"to": p.ID}}}); err != nil {
		return err
	}
	if err := r.dropFromDecisions(ctx, p); err != nil {
		return err
	}
	_, err = r.coll.DeleteOne(ctx, bson.M{"_id": p.ID})
	return err
}

// ---------- View ----------

// relation is rel as the caller may read it. A milestone gone from its project
// is left out.
func (s scope) relation(rel Relation) (Relation, bool) {
	if !s.sees(rel.From) || !s.sees(rel.To) {
		return Relation{}, false
	}
	if _, ok := s.projects[rel.From].milestone(rel.FromMilestoneID); !ok {
		rel.FromMilestoneID = ""
	}
	if _, ok := s.projects[rel.To].milestone(rel.ToMilestoneID); !ok {
		rel.ToMilestoneID = ""
	}
	return rel, true
}

func (s scope) relations(rels []Relation) []Relation {
	out := make([]Relation, 0, len(rels))
	for _, rel := range rels {
		if v, ok := s.relation(rel); ok {
			out = append(out, v)
		}
	}
	return out
}

// closesCycle reports whether rel would complete a loop of depends_on links.
func closesCycle(rels []Relation, rel Relation) bool {
	next := map[string][]string{}
	for _, x := range rels {
		if x.Type == RelationDependsOn && x.ID != rel.ID {
			next[x.From] = append(next[x.From], x.To)
		}
	}
	seen := map[string]bool{}
	queue := []string{rel.To}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == rel.From {
			return true
		}
		if !seen[id] {
			seen[id] = true
			queue = append(queue, next[id]...)
		}
	}
	return false
}

// ---------- Handlers ----------

type relationReq struct {
	From            string `json:"from"`
	To              string `json:"to"`
	Type            string `json:"type"`
	Note            string `json:"note"`
	FromMilestoneID string `json:"fromMilestoneId"`
	ToMilestoneID   string `json:"toMilestoneId"`
}

// relationPatch has no from or to: another pair is another relation.
type relationPatch struct {
	Type            *string `json:"type"`
	Note            *string `json:"note"`
	FromMilestoneID *string `json:"fromMilestoneId"` // "" takes it off
	ToMilestoneID   *string `json:"toMilestoneId"`
}

// CreateRelation handles POST /projects/relations: whoever edits from and may
// read to.
func (h *Handler) CreateRelation(w http.ResponseWriter, r *http.Request) {
	var req relationReq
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
	rel := Relation{
		ID: "pr" + uuid.NewString(), From: strings.TrimSpace(req.From), To: strings.TrimSpace(req.To),
		Type: req.Type, Note: req.Note, FromMilestoneID: req.FromMilestoneID, ToMilestoneID: req.ToMilestoneID,
		CreatedBy: s.claims.Email, CreatedAt: now, UpdatedAt: now,
	}
	if !s.sees(rel.From) || !s.sees(rel.To) {
		writeInvalidProject(w)
		return
	}
	if rel.From == rel.To {
		httpx.Error(w, http.StatusUnprocessableEntity, "relation_self", "a project can't be related to itself", nil)
		return
	}
	if !s.edits(rel.From) {
		writeRelationForbidden(w)
		return
	}
	if !h.checkRelation(w, r, s, &rel) {
		return
	}
	if !writeRelationSaved(w, h.repo.insertRelation(r.Context(), rel)) {
		return
	}
	h.broadcastMap()
	httpx.JSON(w, http.StatusCreated, rel)
}

// PatchRelation handles PATCH /projects/relations/{rid}.
func (h *Handler) PatchRelation(w http.ResponseWriter, r *http.Request) {
	var req relationPatch
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	h.repo.planMu.Lock()
	defer h.repo.planMu.Unlock()
	s, rel, ok := h.editableRelation(w, r)
	if !ok {
		return
	}
	if req == (relationPatch{}) {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	for _, f := range []struct{ dst, src *string }{
		{&rel.Type, req.Type}, {&rel.Note, req.Note},
		{&rel.FromMilestoneID, req.FromMilestoneID}, {&rel.ToMilestoneID, req.ToMilestoneID},
	} {
		if f.src != nil {
			*f.dst = *f.src
		}
	}
	if !h.checkRelation(w, r, s, &rel) {
		return
	}
	rel.UpdatedAt = nowUTC()
	if !writeRelationSaved(w, h.repo.replaceRelation(r.Context(), rel)) {
		return
	}
	h.broadcastMap()
	httpx.JSON(w, http.StatusOK, rel)
}

// DeleteRelation handles DELETE /projects/relations/{rid}.
func (h *Handler) DeleteRelation(w http.ResponseWriter, r *http.Request) {
	h.repo.planMu.Lock()
	defer h.repo.planMu.Unlock()
	_, rel, ok := h.editableRelation(w, r)
	if !ok {
		return
	}
	if err := h.repo.deleteRelation(r.Context(), rel.ID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcastMap()
	w.WriteHeader(http.StatusNoContent)
}

// editableRelation loads the relation for a change: 404 unless the caller may
// read both projects, 403 unless they edit the one it starts from.
func (h *Handler) editableRelation(w http.ResponseWriter, r *http.Request) (scope, Relation, bool) {
	s, ok := h.loadScope(w, r)
	if !ok {
		return scope{}, Relation{}, false
	}
	rel, err := h.repo.getRelation(r.Context(), httpx.PathParam(r, "rid"))
	if err == nil {
		if rel, ok = s.relation(rel); !ok {
			err = errRelationNotFound
		}
	}
	if httpx.LookupError(w, err, errRelationNotFound, "relation") {
		return scope{}, Relation{}, false
	}
	if !s.edits(rel.From) {
		writeRelationForbidden(w)
		return scope{}, Relation{}, false
	}
	return s, rel, true
}

// checkRelation tidies and validates everything but the pair. The caller holds
// planMu.
func (h *Handler) checkRelation(w http.ResponseWriter, r *http.Request, s scope, rel *Relation) bool {
	if !ValidRelationType(rel.Type) {
		httpx.Error(w, http.StatusBadRequest, "invalid_relation_type", "type must be depends_on, affects or replaces", nil)
		return false
	}
	rel.Note = strings.TrimSpace(rel.Note)
	if rel.Note == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_note", "say why the projects are related", nil)
		return false
	}
	if utf8.RuneCountInString(rel.Note) > maxNote {
		httpx.Error(w, http.StatusUnprocessableEntity, "note_too_long", "note: at most 500 characters", nil)
		return false
	}
	rel.FromMilestoneID, rel.ToMilestoneID = strings.TrimSpace(rel.FromMilestoneID), strings.TrimSpace(rel.ToMilestoneID)
	for _, end := range []struct{ project, milestone string }{{rel.From, rel.FromMilestoneID}, {rel.To, rel.ToMilestoneID}} {
		if end.milestone == "" {
			continue
		}
		if _, ok := s.projects[end.project].milestone(end.milestone); !ok {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_milestone", "a milestone must belong to its side's project", nil)
			return false
		}
	}
	if rel.Type == RelationDependsOn {
		rels, err := h.repo.ListRelations(r.Context())
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "relation list failed", nil)
			return false
		}
		// The loop may pass through a project closed to the caller: name none.
		if closesCycle(rels, *rel) {
			httpx.Error(w, http.StatusUnprocessableEntity, "relation_cycle", "this dependency would create a cycle", nil)
			return false
		}
	}
	return true
}

func writeRelationForbidden(w http.ResponseWriter) {
	httpx.Error(w, http.StatusForbidden, "forbidden", "only who edits the project a relation starts from can change it", nil)
}

// writeRelationSaved answers a failed save; true means it went through.
func writeRelationSaved(w http.ResponseWriter, err error) bool {
	if mongo.IsDuplicateKeyError(err) {
		httpx.Error(w, http.StatusConflict, "relation_exists", "these projects already have this relation", nil)
		return false
	}
	return !httpx.LookupError(w, err, errRelationNotFound, "relation")
}
