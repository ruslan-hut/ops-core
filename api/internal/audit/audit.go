// Package audit keeps the administration journal: every change an admin made
// through the API — who, when, which route, on what, and what they sent.
//
// It is recorded by one middleware on the admin route groups rather than by
// each handler, so a new admin endpoint is journaled without anyone
// remembering to. What a module keeps about its own changes (a section rule's
// added and removed units, a prompt's versions, the payment grant's log) stays
// there; this is the one list across all of them.
package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Entry is one journaled change.
type Entry struct {
	ID    bson.ObjectID `bson:"_id,omitempty"    json:"id"`
	At    time.Time     `bson:"at"               json:"at"`
	Actor string        `bson:"actor"            json:"actor"`
	// Method and Route name the action: the HTTP method and chi's route
	// pattern without the /api/v1 prefix, e.g. PATCH /users/{id}.
	Method string `bson:"method" json:"method"`
	Route  string `bson:"route"  json:"route"`
	// Params are the route's path parameters: what the action was on.
	Params map[string]string `bson:"params,omitempty" json:"params,omitempty"`
	// Body is what was sent, with secrets masked and long text cut; empty for
	// a file upload or a body that isn't JSON.
	Body   any `bson:"body,omitempty" json:"body,omitempty"`
	Status int `bson:"status"         json:"status"`
}

// Retention is how long an entry is kept (a TTL index on `at`).
const Retention = 365 * 24 * time.Hour

const (
	maxBodyRead = 64 << 10
	maxString   = 200
	maxArray    = 50
	masked      = "***"
	routePrefix = "/api/v1"
)

// secretWords are the name parts that mark a value as a secret: a JSON key
// is split into its camelCase / snake_case / kebab parts and masked when any
// part is one of these — apiKey, refresh_token, X-Auth-Token yes; pinned,
// mapping, keyword no.
var secretWords = map[string]bool{
	"key": true, "apikey": true, "password": true, "pwd": true, "passphrase": true, "pass": true,
	"secret": true, "token": true, "pin": true, "authorization": true, "auth": true, "jwt": true,
	"bearer": true, "credential": true, "credentials": true, "cookie": true, "signature": true,
}

// nameParts splits a JSON key on case changes, digits and separators.
var nameParts = regexp.MustCompile(`[A-Z]?[a-z]+|[A-Z]+(?:[^a-zA-Z]|$)|[A-Z]+`)

// secretKey reports whether a JSON key names a secret.
func secretKey(k string) bool {
	for _, part := range nameParts.FindAllString(k, -1) {
		if secretWords[strings.ToLower(strings.TrimRight(part, "-_0123456789"))] {
			return true
		}
	}
	return false
}

// Repo stores the journal in `admin_audit`.
type Repo struct{ col *mongo.Collection }

// NewRepo returns the journal store.
func NewRepo(db *mongo.Database) *Repo {
	// Bodies come back as maps, not ordered pairs: they are shown as the
	// objects that were sent.
	bsonOpts := &options.BSONOptions{DefaultDocumentM: true}
	return &Repo{col: db.Collection("admin_audit", options.Collection().SetBSONOptions(bsonOpts))}
}

// Record appends one entry.
func (r *Repo) Record(ctx context.Context, e Entry) error {
	_, err := r.col.InsertOne(ctx, e)
	return err
}

// List returns entries newest first; with `before` set, those recorded before
// that entry. Ids are ObjectIDs the driver makes at insert — time-ordered and,
// from the one API process, strictly increasing — so a page never skips or
// repeats entries of the same millisecond.
func (r *Repo) List(ctx context.Context, before bson.ObjectID, actor string, limit int64) ([]Entry, error) {
	filter := bson.M{}
	if !before.IsZero() {
		filter["_id"] = bson.M{"$lt": before}
	}
	if actor != "" {
		filter["actor"] = actor
	}
	cur, err := r.col.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Entry, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ForSubject returns the entries of the given routes whose {id} path
// parameter is the subject, newest first — what was done to one person
// through their own routes.
func (r *Repo) ForSubject(ctx context.Context, subject string, routes []string, limit int64) ([]Entry, error) {
	filter := bson.M{"params.id": subject, "route": bson.M{"$in": routes}}
	cur, err := r.col.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Entry, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Recorder is what the middleware writes to; *Repo satisfies it.
type Recorder interface {
	Record(ctx context.Context, e Entry) error
}

// Middleware journals every successful change made through the routes it
// wraps: a request that isn't GET/HEAD/OPTIONS and answered below 400. Mount
// it after authentication, so the actor is known. A failed write is logged
// and never fails the request — the change has already happened.
func Middleware(rec Recorder) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			body := readBody(r)
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			if status >= 400 {
				return
			}
			e := Entry{At: time.Now().UTC(), Method: r.Method, Status: status, Body: body}
			if c, ok := httpx.FromContext(r.Context()); ok {
				e.Actor = c.Email
			}
			if rc := chi.RouteContext(r.Context()); rc != nil {
				e.Route = strings.TrimPrefix(rc.RoutePattern(), routePrefix)
				if readOnly(e.Route) {
					return
				}
				for i, k := range rc.URLParams.Keys {
					if k == "*" || i >= len(rc.URLParams.Values) {
						continue
					}
					if e.Params == nil {
						e.Params = map[string]string{}
					}
					e.Params[k] = rc.URLParams.Values[i]
				}
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
			defer cancel()
			if err := rec.Record(ctx, e); err != nil {
				slog.Warn("audit.record_failed", "route", e.Route, "actor", e.Actor, "err", err)
			}
		})
	}
}

// readOnly reports a route that is posted to but changes nothing: an import's
// dry run, a preview, the AI key's test call. Journaling them would bury the
// changes.
func readOnly(route string) bool {
	return strings.HasSuffix(route, "/preview") || strings.HasSuffix(route, "-preview") || route == "/admin/ai/test"
}

// readBody returns the request's JSON body made safe to keep, and puts the
// body back for the handler. A file upload, a body over the read limit or
// anything that isn't JSON is left out.
func readBody(r *http.Request) any {
	if r.Body == nil {
		return nil
	}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "" && ct != "application/json" {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBodyRead+1))
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), r.Body))
	if err != nil || len(raw) == 0 || len(raw) > maxBodyRead {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return Sanitize(v)
}

// Sanitize masks every value under a secret-looking key (secretKey), cuts
// long strings and long arrays, and returns the rest as it was.
func Sanitize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if secretKey(k) && val != nil && val != "" {
				out[k] = masked
				continue
			}
			out[k] = Sanitize(val)
		}
		return out
	case []any:
		n := len(t)
		if n > maxArray {
			n = maxArray
		}
		out := make([]any, 0, n)
		for _, val := range t[:n] {
			out = append(out, Sanitize(val))
		}
		return out
	case string:
		if r := []rune(t); len(r) > maxString {
			return string(r[:maxString]) + "…"
		}
		return t
	default:
		return v
	}
}
