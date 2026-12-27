package tasks

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A task reference is a task id or its leading part, the way people pass a
// task around in chat and comments: "Tc32d41b2", "c32d41b2", the full
// "Tc32d41b2-f27b-456c-…". Ids are "T" + a lowercase UUID (Create), so the
// leading T and the case are optional.

// minTaskRefHex is the shortest prefix taken as a reference. Shorter hex
// runs ("beef", "2026") are ordinary search words, and a prefix that short
// would match a good part of the collection anyway.
const minTaskRefHex = 6

// minIDFragmentHex is the shortest hex run the task search matches anywhere
// in an id. The Work screens filter in the browser on any part of an id, so
// the server answering that same search must find it too, or the card a
// reader just saw vanishes when the server's page lands. A reference
// (TaskRefPrefix) still means the start of an id and needs minTaskRefHex.
const minIDFragmentHex = 4

// shortTaskRefLen is "T" + 8 hex — the form links and chat use. 32 bits keeps
// a collision unlikely at the company's scale; when one happens the resolver
// lists both instead of guessing.
const shortTaskRefLen = 9

// resolveMaxMatches caps the candidates GET /tasks/resolve/{ref} returns.
const resolveMaxMatches = 10

// TaskRefPrefix normalises a task reference into the id prefix it stands for
// ("T" + lowercase hex and dashes), or "" when the text is not a reference.
// A trailing "…" or ".." — an id shortened in prose — is dropped.
func TaskRefPrefix(ref string) string {
	s := strings.ToLower(strings.TrimSpace(ref))
	s = strings.TrimRight(s, ".…")
	s = strings.TrimPrefix(s, "t")
	if s == "" || len(s) > 36 || s[0] == '-' {
		return ""
	}
	hex := 0
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
			hex++
		case c == '-':
		default:
			return ""
		}
	}
	if hex < minTaskRefHex {
		return ""
	}
	return "T" + s
}

// ShortTaskRef is the short form of a task id used in links: "T" + 8 hex.
func ShortTaskRef(id string) string {
	if len(id) > shortTaskRefLen {
		return id[:shortTaskRefLen]
	}
	return id
}

// newTaskIDAttempts bounds the redraws when a fresh id's short form is
// taken — at 32 bits a second draw is already rare.
const newTaskIDAttempts = 5

// NewTaskID allocates the id of a new task: "T" + a UUID whose short form
// (ShortTaskRef) no other task carries, so the short form names exactly one
// task in links, chat and the MCP tools. Every path that inserts a task takes
// its id from here. A failed check does not block the insert — the resolver
// still lists both tasks of a shared short form.
func NewTaskID(ctx context.Context, coll *mongo.Collection) string {
	return newTaskID(func() string { return "T" + uuid.NewString() }, func(short string) (bool, error) {
		n, err := coll.CountDocuments(ctx, idPrefixFilter(short), options.Count().SetLimit(1))
		return n > 0, err
	})
}

// NewID is NewTaskID on the tasks collection.
func (r *Repo) NewID(ctx context.Context) string { return NewTaskID(ctx, r.coll) }

func newTaskID(gen func() string, taken func(short string) (bool, error)) string {
	id := gen()
	for i := 1; ; i++ {
		busy, err := taken(ShortTaskRef(id))
		if err != nil {
			slog.Error("tasks.new_id", "err", err)
			return id
		}
		if !busy {
			return id
		}
		if i == newTaskIDAttempts {
			slog.Warn("tasks.new_id: short form still taken", "id", id)
			return id
		}
		id = gen()
	}
}

// idFragment normalises a search into the part of a task id it may be, or ""
// when the text is not one: hex and dashes only, the leading T optional, at
// least minIDFragmentHex hex digits.
func idFragment(search string) string {
	s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(search)), "t")
	if len(s) > 36 {
		return ""
	}
	hex := 0
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
			hex++
		case c == '-':
		default:
			return ""
		}
	}
	if hex < minIDFragmentHex {
		return ""
	}
	return s
}

// idFragmentFilter matches the tasks whose id holds fragment anywhere. Not
// anchored, so it scans — as the title search beside it already does.
func idFragmentFilter(fragment string) bson.M {
	return bson.M{"_id": bson.M{"$regex": regexp.QuoteMeta(fragment), "$options": "i"}}
}

// idPrefixFilter matches the tasks whose id starts with prefix. Anchored, so
// Mongo walks the _id index instead of scanning.
func idPrefixFilter(prefix string) bson.M {
	return bson.M{"_id": bson.M{"$regex": "^" + regexp.QuoteMeta(prefix)}}
}

// resolvedTask is one candidate of GET /tasks/resolve/{ref}.
type resolvedTask struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// Resolve turns a task reference into the tasks it may name, within what the
// caller may read: GET /tasks/resolve/{ref} → {"tasks": [...]}. One entry is
// the task; several mean the prefix is shared and the caller picks; none is
// "no such task" — the same answer whether it does not exist or is hidden, as
// on GET /tasks/{id}. A full id wins over the longer ids it prefixes.
func (h *Handler) Resolve(w http.ResponseWriter, r *http.Request) {
	prefix := TaskRefPrefix(httpx.PathParam(r, "ref"))
	if prefix == "" {
		httpx.Error(w, http.StatusBadRequest, "bad_ref", "not a task reference", nil)
		return
	}
	c, _ := httpx.FromContext(r.Context())
	ts, err := h.repo.List(r.Context(), Query{
		Visibility: h.visibilityFor(c),
		IDPrefix:   prefix,
		Limit:      resolveMaxMatches,
	})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "resolve failed", nil)
		return
	}
	out := make([]resolvedTask, 0, len(ts))
	for _, t := range ts {
		if t.ID == prefix {
			out = []resolvedTask{{ID: t.ID, Title: t.Title, Status: string(t.Status)}}
			break
		}
		out = append(out, resolvedTask{ID: t.ID, Title: t.Title, Status: string(t.Status)})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"tasks": out})
}
