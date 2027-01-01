package guide

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Asker is the slice of Engine the web dialog drives — an interface so the
// handler is testable without a model.
type Asker interface {
	Start(ctx context.Context, key string, u auth.User) error
	Reset(ctx context.Context, key string) error
	Ask(ctx context.Context, u auth.User, key, text string) (Answer, error)
}

// UserLookup resolves the caller's stored record: the engine authorises
// the tools against claims minted from the user, never from the request's
// token, exactly as the Telegram surface does.
type UserLookup interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
}

// ResultStore keeps the test-suite verdicts of the web dialog's run mode.
type ResultStore interface {
	ListResults(ctx context.Context) ([]TestResult, error)
	SaveResult(ctx context.Context, r TestResult, base *time.Time) error
}

// WebHandler is the web surface of the bot-guide: the same engine, limit,
// usage log and request registry as Telegram, with a session per browser
// dialog keyed "web:<email>:<sessionId>" — the email in the key is the
// caller's own, so a session id cannot reach another person's dialog.
// Mount under RequireSystemAdmin (first stage: the test-suite run).
type WebHandler struct {
	eng     Asker // nil: the guide is not mounted (mcp disabled)
	users   UserLookup
	results ResultStore
	now     func() time.Time
}

func NewWebHandler(eng Asker, users UserLookup, results ResultStore) *WebHandler {
	return &WebHandler{eng: eng, users: users, results: results, now: time.Now}
}

// MaxQuestionRunes caps one question — a Telegram message is 4 096.
const MaxQuestionRunes = 4000

// askWriteDeadline outlasts the longest guide timeout an admin can set
// (600 s) so the answer is never cut by the server's write deadline.
const askWriteDeadline = 11 * time.Minute

var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// WebSessionKey is the session key of a web dialog.
func WebSessionKey(email, sessionID string) string {
	return "web:" + strings.ToLower(email) + ":" + sessionID
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type askIn struct {
	SessionID string `json:"sessionId"`
	Text      string `json:"text"`
}

// AskOut is the answer as the web dialog renders it.
type AskOut struct {
	SessionID  string    `json:"sessionId"`
	Text       string    `json:"text"`
	Kind       string    `json:"kind"`
	ModelCalls int       `json:"modelCalls"`
	ToolCalls  int       `json:"toolCalls"`
	DurationMS int64     `json:"durationMs"`
	At         time.Time `json:"at"`
}

// caller resolves the token to the stored user; false → the response is
// written.
func (h *WebHandler) caller(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	if h.eng == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "guide_unavailable", "the bot-guide is not mounted (mcp disabled)", nil)
		return auth.User{}, false
	}
	c, ok := httpx.FromContext(r.Context())
	if !ok || c.UserID == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return auth.User{}, false
	}
	u, err := h.users.FindByID(r.Context(), c.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized", "user not found", nil)
			return auth.User{}, false
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not load user", nil)
		return auth.User{}, false
	}
	return u, true
}

// Ask — POST /guide/ask {sessionId?, text}. An empty sessionId opens a new
// dialog and the answer carries its id; a known one continues it. The
// answer text is always readable — a disabled guide, a spent limit or an
// outage come back as 200 with the matching kind, as in Telegram.
func (h *WebHandler) Ask(w http.ResponseWriter, r *http.Request) {
	var in askIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		httpx.Error(w, http.StatusBadRequest, "text_required", "text is required", nil)
		return
	}
	if utf8.RuneCountInString(in.Text) > MaxQuestionRunes {
		httpx.Error(w, http.StatusBadRequest, "text_too_long", "question is too long", map[string]int{"max": MaxQuestionRunes})
		return
	}
	if in.SessionID != "" && !sessionIDRe.MatchString(in.SessionID) {
		httpx.Error(w, http.StatusBadRequest, "bad_session", "sessionId must be 1-64 of [A-Za-z0-9_-]", nil)
		return
	}
	u, ok := h.caller(w, r)
	if !ok {
		return
	}
	if in.SessionID == "" {
		in.SessionID = newSessionID()
	}
	key := WebSessionKey(u.Email, in.SessionID)
	// Start is an upsert that keeps the turns: it opens a new dialog and is
	// a no-op for a running one.
	if err := h.eng.Start(r.Context(), key, u); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not open the dialog", nil)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(h.now().Add(askWriteDeadline))
	a, err := h.eng.Ask(r.Context(), u, key, in.Text)
	if err != nil {
		slog.Warn("guide.web.ask", "email", u.Email, "kind", a.Kind, "err", err)
	}
	httpx.JSON(w, http.StatusOK, AskOut{
		SessionID: in.SessionID, Text: a.Text, Kind: a.Kind,
		ModelCalls: a.ModelCalls, ToolCalls: a.ToolCalls,
		DurationMS: a.Duration.Milliseconds(), At: h.now(),
	})
}

type resetIn struct {
	SessionID string `json:"sessionId"`
}

// Reset — POST /guide/reset {sessionId}: drops the dialog's turns, as
// /reset does in Telegram. 204.
func (h *WebHandler) Reset(w http.ResponseWriter, r *http.Request) {
	var in resetIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	if !sessionIDRe.MatchString(in.SessionID) {
		httpx.Error(w, http.StatusBadRequest, "bad_session", "sessionId must be 1-64 of [A-Za-z0-9_-]", nil)
		return
	}
	u, ok := h.caller(w, r)
	if !ok {
		return
	}
	if err := h.eng.Reset(r.Context(), WebSessionKey(u.Email, in.SessionID)); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not reset the dialog", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Verdicts of a test-suite result.
const (
	VerdictPass = "pass"
	VerdictFail = "fail"
)

var testIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// TestResult is the latest verdict on one test of the suite
// (guide_test_results, keyed by the test id): the question as asked, the
// answer as judged, and who judged it. A re-run overwrites it — the
// protocol is the current state; the request registry keeps every run.
type TestResult struct {
	TestID   string    `bson:"_id" json:"testId"`
	Question string    `bson:"q" json:"question"`
	Answer   string    `bson:"a" json:"answer"`
	Kind     string    `bson:"kind,omitempty" json:"kind,omitempty"`
	Verdict  string    `bson:"verdict,omitempty" json:"verdict,omitempty"`
	Comment  string    `bson:"comment,omitempty" json:"comment,omitempty"`
	AskedAt  time.Time `bson:"asked_at,omitempty" json:"askedAt,omitempty"`
	By       string    `bson:"by" json:"by"`
	At       time.Time `bson:"at" json:"at"`
}

// Results — GET /guide/test-results → {results}, ordered by test id.
func (h *WebHandler) Results(w http.ResponseWriter, r *http.Request) {
	rows, err := h.results.ListResults(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not list results", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"results": rows})
}

type resultIn struct {
	BaseAt   *time.Time `json:"baseAt"`
	Question string     `json:"question"`
	Answer   string     `json:"answer"`
	Kind     string     `json:"kind"`
	Verdict  string     `json:"verdict"`
	Comment  string     `json:"comment"`
	AskedAt  time.Time  `json:"askedAt"`
}

// SaveResult — PUT /guide/test-results/{test}: records the latest verdict
// on a test. Verdict ∈ pass | fail | "" (answer kept, not judged yet).
func (h *WebHandler) SaveResult(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "test")
	if !testIDRe.MatchString(id) {
		httpx.Error(w, http.StatusBadRequest, "bad_test", "test id must be 1-32 of [A-Za-z0-9._-]", nil)
		return
	}
	var in resultIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	switch in.Verdict {
	case "", VerdictPass, VerdictFail:
	default:
		httpx.Error(w, http.StatusBadRequest, "bad_verdict", "verdict must be pass, fail or empty", nil)
		return
	}
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	res := TestResult{
		TestID: id, Question: in.Question, Answer: in.Answer, Kind: in.Kind,
		Verdict: in.Verdict, Comment: strings.TrimSpace(in.Comment), AskedAt: in.AskedAt,
		By: c.Email, At: h.now(),
	}
	res.At = res.At.Truncate(time.Millisecond)
	if in.BaseAt != nil && !res.At.After(*in.BaseAt) {
		res.At = in.BaseAt.Truncate(time.Millisecond).Add(time.Millisecond)
	}
	if err := h.results.SaveResult(r.Context(), res, in.BaseAt); errors.Is(err, errResultChanged) {
		httpx.Error(w, http.StatusConflict, "result_changed", "test or result changed", nil)
		return
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not save the result", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
