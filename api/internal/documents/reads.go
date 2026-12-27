package documents

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The read journal of closed documents (G107): every time the content of a
// document that is not open to all is served — the portal, MCP, the bot-guide
// — one row says who read what, when and through which channel. Kept a year.

// ReadRetention is how long a read row is kept (the TTL index on at).
const ReadRetention = 365 * 24 * time.Hour

// Channels a content read comes through.
const (
	ViaWeb   = "web"
	ViaMCP   = "mcp"
	ViaGuide = "guide"
)

// ErrContentRestricted: the caller sees the document's card, not its content.
var ErrContentRestricted = errors.New("document content restricted")

// Read is one row of the journal.
type Read struct {
	ID      string    `bson:"_id"               json:"id"`
	DocID   string    `bson:"doc_id"            json:"docId"`
	Title   string    `bson:"title"             json:"title"`
	Access  string    `bson:"access,omitempty"  json:"access,omitempty"`
	Section string    `bson:"section,omitempty" json:"section,omitempty"`
	By      string    `bson:"by"                json:"by"`
	Via     string    `bson:"via"               json:"via"`
	At      time.Time `bson:"at"                json:"at"`
}

// ReadRepo stores the journal in document_reads.
type ReadRepo struct{ coll *mongo.Collection }

func NewReadRepo(db *mongo.Database) *ReadRepo {
	return &ReadRepo{coll: db.Collection("document_reads")}
}

func (r *ReadRepo) insert(ctx context.Context, row Read) error {
	_, err := r.coll.InsertOne(ctx, row)
	return err
}

// ReadFilter narrows List; empty fields match everything.
type ReadFilter struct {
	DocID string
	By    string
	Limit int
}

// List returns the matching rows, newest first.
func (r *ReadRepo) List(ctx context.Context, f ReadFilter) ([]Read, error) {
	q := bson.M{}
	if f.DocID != "" {
		q["doc_id"] = f.DocID
	}
	if f.By != "" {
		q["by"] = strings.ToLower(strings.TrimSpace(f.By))
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	cur, err := r.coll.Find(ctx, q, options.Find().
		SetSort(bson.D{{Key: "at", Value: -1}, {Key: "_id", Value: 1}}).
		SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	out := make([]Read, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type viaKey struct{}

// WithReadVia marks the reads made under ctx as coming through a channel
// (ViaMCP, ViaGuide); unmarked reads are the portal's.
func WithReadVia(ctx context.Context, via string) context.Context {
	return context.WithValue(ctx, viaKey{}, via)
}

// DefaultReadVia marks ctx with a channel unless it already carries one.
func DefaultReadVia(ctx context.Context, via string) context.Context {
	if _, ok := ctx.Value(viaKey{}).(string); ok {
		return ctx
	}
	return WithReadVia(ctx, via)
}

func readVia(ctx context.Context) string {
	if v, ok := ctx.Value(viaKey{}).(string); ok && v != "" {
		return v
	}
	return ViaWeb
}

// WithReads turns the read journal on.
func (h *Handler) WithReads(r *ReadRepo) *Handler {
	h.reads = r
	return h
}

// journal records that the caller was served the content of a closed
// document. A document open to all is not journaled. A failed write is
// logged, never a reason to refuse the read.
func (h *Handler) journal(ctx context.Context, c *httpx.Claims, d Document) {
	if h.reads == nil || c == nil || d.OpenToAll() {
		return
	}
	row := Read{
		ID: "RD" + uuid.NewString(), DocID: d.ID, Title: d.Title, Access: normAccess(d.Access), Section: d.Section,
		By: callerEmail(c), Via: readVia(ctx), At: time.Now().UTC(),
	}
	if err := h.reads.insert(ctx, row); err != nil {
		slog.Warn("documents.read_journal", "doc", d.ID, "err", err)
	}
}

// ReadContent is the one content gate (G107) for the readers outside the
// portal — MCP and the bot-guide: the caller is whoever ctx carries. It
// returns the whole document and journals the read when the caller reads it;
// the card with ErrContentRestricted when they only see the card; ErrNotFound
// when the document does not exist for them.
func (h *Handler) ReadContent(ctx context.Context, id string) (Document, error) {
	c, _ := httpx.FromContext(ctx)
	if c == nil {
		return Document{}, ErrNotFound
	}
	d, err := h.repo.Get(ctx, id)
	if err != nil {
		return Document{}, err
	}
	ok, err := h.readable(ctx, c, d)
	if err != nil {
		return Document{}, err
	}
	if !ok {
		if d.CardOpen() {
			return d.Card(), ErrContentRestricted
		}
		return Document{}, ErrNotFound
	}
	h.journal(ctx, c, d)
	return d, nil
}

// Reads handles GET /documents/{id}/reads — who read a closed document, for
// whoever edits it.
func (h *Handler) Reads(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	d, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, d) {
		return
	}
	if !h.canEdit(r.Context(), claims, d) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only whoever edits the document sees who read it", nil)
		return
	}
	h.writeReads(w, r, ReadFilter{DocID: d.ID})
}

// AdminReads handles GET /admin/document-reads — the whole journal, for
// system admins; ?doc= and ?by= narrow it, ?limit= caps it (default 200).
func (h *Handler) AdminReads(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	if !auth.IsSystemAdmin(claims) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "admins only", nil)
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	h.writeReads(w, r, ReadFilter{DocID: strings.TrimSpace(q.Get("doc")), By: q.Get("by"), Limit: limit})
}

func (h *Handler) writeReads(w http.ResponseWriter, r *http.Request, f ReadFilter) {
	if h.reads == nil {
		httpx.JSON(w, http.StatusOK, []Read{})
		return
	}
	rows, err := h.reads.List(r.Context(), f)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read journal lookup failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, rows)
}
