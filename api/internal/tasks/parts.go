package tasks

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// A task split between people: the parent is the whole job, each part a
// subtask with one doer, its own deadline and its own status. Parts are
// ordinary tasks — this is not a second kind of record — so every gate they
// pass is the ordinary one. What lives here is the one question a part raises
// that a lone task doesn't: how far along is the job, and is anything still
// open underneath it.

// partsResp answers GET /tasks/{id}/parts.
//
// Parts holds the parts the caller may read; Total, Done and Open count every
// part there is, and Hidden is the difference. The two diverge whenever a part
// sits where the caller cannot see — a part is filed in its doer's department,
// so a chief over the job's own unit reads the job but not the part beneath it
// in another one. The counts have to be the whole truth all the same: progress
// and a "the job is finished" offer computed from a filtered list tell the one
// person who can act that there is nothing left to wait for. A count gives
// away nothing the job didn't; titles, doers and the rest stay behind
// CanViewTask.
type partsResp struct {
	Parts  []Task `json:"parts"`
	Total  int    `json:"total"`
	Done   int    `json:"done"`
	Open   int    `json:"open"`
	Hidden int    `json:"hidden"`
}

// Parts answers GET /tasks/{id}/parts. A job the caller can't read answers
// 404, as GET /tasks/{id} does, so task ids stay unguessable.
func (h *Handler) Parts(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	claims, _ := httpx.FromContext(r.Context())
	t, err := h.repo.Get(r.Context(), id)
	if err != nil || !CanView(claims, t) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return
	}
	kids, err := h.repo.ListByParentID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "parts lookup failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, partsSummary(kids, func(k Task) bool { return CanView(claims, k) }))
}

// partsSummary counts the parts and keeps the ones canSee admits. Archived
// parts are off the job entirely — deleting a part is a soft archive, and what
// was taken off the plan must neither hold the job open nor count against it.
func partsSummary(kids []Task, canSee func(Task) bool) partsResp {
	out := partsResp{Parts: make([]Task, 0, len(kids))}
	for _, k := range kids {
		if k.Status == StatusArchived {
			continue
		}
		out.Total++
		if k.Status == StatusClosed {
			out.Done++
		} else {
			out.Open++
		}
		if canSee(k) {
			out.Parts = append(out.Parts, k)
		}
	}
	out.Hidden = out.Total - len(out.Parts)
	return out
}

// openPartCount is how many parts of a task nobody has finished — what
// finishing the whole job right now would leave behind. Counted on the
// server because the answer must not depend on who is asking: the client
// sees only the parts it may read, and the one person entitled to close a
// job is often not the one who can see every part of it. A lookup failure
// counts as nothing open: a close must not hang on a read that didn't come
// back.
func openPartCount(ctx context.Context, repo *Repo, parentID string) int {
	kids, err := repo.ListByParentID(ctx, parentID)
	if err != nil {
		return 0
	}
	open := 0
	for _, k := range kids {
		if k.Status != StatusClosed && k.Status != StatusArchived {
			open++
		}
	}
	return open
}

// jobHolders is who holds a job, lower-cased: its responsible, or its author
// when nobody is responsible for it (the same fallback responsibleFor makes on
// a task of its own). This is what a part copies into ParentLeads, so the
// subordination can be read off the part alone.
func jobHolders(job Task) []string {
	out := personEmails(job.Responsible)
	if len(out) == 0 && job.CreatedBy != "" {
		out = []string{strings.ToLower(strings.TrimSpace(job.CreatedBy))}
	}
	return out
}

// parentLeads is jobHolders for an optional parent: nil when the task is
// nobody's part, so the field stays absent on an ordinary task.
func parentLeads(job *Task) []string {
	if job == nil {
		return nil
	}
	return jobHolders(*job)
}

// partReviewer is who signs a part off: the job's holder, whoever filed the
// part. One rule of subordination — without it, adding a part to somebody
// else's job would make whoever clicked its reviewer, and who checks a part
// would depend on who happened to open the task. A holder doing the part
// themselves signs nothing off, as nobody signs off their own work, and the
// job's own reviewer is the next one asked. Nil leaves the ordinary default.
func partReviewer(job Task, doers []Person) *Person {
	for _, p := range job.Responsible {
		if !isAmong(p.Email, doers) {
			return &Person{Email: p.Email, Name: p.Name}
		}
	}
	if job.Reviewer != nil && !isAmong(job.Reviewer.Email, doers) {
		return job.Reviewer
	}
	return nil
}

// jobGainedPart is what happens to a job when a part of it is created: its
// doer follows it. One read, one write, one event.
//
// Following: whoever does a piece reads the whole and its comments, without
// being responsible for it — so nobody is handed a piece of something they
// can't open. Called only for a caller who manages the job, since this widens
// its audience.
//
// The job keeps the sign-off it has: a coordinator's own job is closed by the
// coordinator, as any task without a reviewer is (DefaultReviewer).
//
// Best-effort: the part is saved and carries its own rights, and this may not
// undo it.
func (h *Handler) jobGainedPart(ctx context.Context, jobID string, doers []Person) {
	job, err := h.repo.Get(ctx, jobID)
	if err != nil || job.Status == StatusClosed || job.Status == StatusArchived {
		return
	}
	set := bson.M{}
	if add := doersToFollow(job, doers); len(add) > 0 {
		people := cleanPeople(append(append([]Person{}, job.Participants...), add...))
		set["participants"] = people
		job.Participants = people
	}
	if len(set) == 0 {
		return
	}
	set["updated_at"] = nowUTC()
	if err := h.repo.Update(ctx, job.ID, set, nil); err != nil {
		slog.Warn("job not updated for its new part", "task_id", job.ID, "err", err)
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, job)
}

// doersToFollow is who of doers isn't on the job yet — nobody named on it in
// any role reads it any better for being listed twice.
func doersToFollow(p Task, doers []Person) []Person {
	on := map[string]bool{}
	for _, e := range namedOnTask(p) {
		on[strings.ToLower(strings.TrimSpace(e))] = true
	}
	out := make([]Person, 0, len(doers))
	for _, d := range doers {
		e := strings.ToLower(strings.TrimSpace(d.Email))
		if e == "" || on[e] {
			continue
		}
		on[e] = true
		out = append(out, d)
	}
	return out
}

// SyncParentLeads stamps every job's holders onto its parts. Run at boot: it
// backfills the subtasks written before parts carried the field, and is
// idempotent. Returns the number of jobs synced. A part whose job is gone is
// left as it is — nothing above it to inherit from.
func SyncParentLeads(ctx context.Context, repo *Repo) (int, error) {
	ids, err := repo.ParentIDs(ctx)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		job, err := repo.Get(ctx, id)
		if err != nil {
			continue
		}
		if err := repo.SetParentLeads(ctx, id, jobHolders(job)); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}
