package tg

import (
	"net/http"
	"path"
	"sync"
	"time"
)

// failureWindow is how far back Status counts failed Bot API calls.
const failureWindow = 24 * time.Hour

// maxFailures caps the failure timestamps kept; past it the count reads as
// "at least this many", which is all a status board needs.
const maxFailures = 1000

// apiHealth records what the Bot API answered, as the bot's HTTP client sees
// every call. It lives in memory: a restart starts it over, which is the
// honest answer — the process that would know about earlier calls is gone.
type apiHealth struct {
	mu        sync.Mutex
	lastPoll  time.Time
	lastOK    time.Time
	lastErr   string
	lastErrAt time.Time
	lastErrOp string
	failures  []time.Time
}

// record notes one call. A transport error and any non-2xx answer are
// failures — Telegram reports refusals (rate limit, bad request) as 4xx with
// ok:false — except 403: that is a person who blocked the bot or left the
// chat, their decision rather than the bot's health, and counting it would
// keep the status amber for as long as one such person exists.
func (h *apiHealth) record(req *http.Request, resp *http.Response, err error, now time.Time) {
	if h == nil {
		return
	}
	op := path.Base(req.URL.Path)
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case err != nil:
		h.fail(op, err.Error(), now)
	case resp.StatusCode == http.StatusForbidden:
		// Not a failure of the bot; see above.
	case resp.StatusCode >= 300:
		h.fail(op, resp.Status, now)
	default:
		h.lastOK = now
		if op == "getUpdates" {
			h.lastPoll = now
		}
	}
}

func (h *apiHealth) fail(op, msg string, now time.Time) {
	h.lastErr, h.lastErrAt, h.lastErrOp = msg, now, op
	h.failures = append(h.failures, now)
	h.trim(now)
}

// trim drops failures older than the window and keeps the cap.
func (h *apiHealth) trim(now time.Time) {
	cut := 0
	for cut < len(h.failures) && now.Sub(h.failures[cut]) > failureWindow {
		cut++
	}
	if over := len(h.failures) - cut - maxFailures; over > 0 {
		cut += over
	}
	if cut > 0 {
		h.failures = append(h.failures[:0], h.failures[cut:]...)
	}
}

// Status is the bot's state for the admin console.
type Status struct {
	// Enabled is false when no token is configured; nothing else is set then.
	Enabled  bool   `json:"enabled"`
	Username string `json:"username,omitempty"`
	// LastPollAt is the last getUpdates Telegram answered. The long poll
	// returns at least every 30 s, so a minute without one means the bot is
	// not receiving messages.
	LastPollAt *time.Time `json:"lastPollAt,omitempty"`
	// LastOKAt is the last call of any kind that succeeded.
	LastOKAt        *time.Time `json:"lastOkAt,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
	LastErrorAt     *time.Time `json:"lastErrorAt,omitempty"`
	LastErrorMethod string     `json:"lastErrorMethod,omitempty"`
	// Failures24h counts failed calls in the last 24 hours of this process.
	Failures24h int `json:"failures24h"`
	// Since is when this process started counting.
	Since *time.Time `json:"since,omitempty"`
}

// Status reports the bot's state; nil-safe (a disabled bot is Enabled:false).
func (b *Bot) Status(now time.Time) Status {
	if b == nil || b.health == nil {
		return Status{}
	}
	h := b.health
	h.mu.Lock()
	defer h.mu.Unlock()
	h.trim(now)
	st := Status{
		Enabled:         true,
		Username:        b.ownerName,
		LastError:       h.lastErr,
		LastErrorMethod: h.lastErrOp,
		Failures24h:     len(h.failures),
		Since:           timePtr(b.started),
	}
	st.LastPollAt = timePtr(h.lastPoll)
	st.LastOKAt = timePtr(h.lastOK)
	st.LastErrorAt = timePtr(h.lastErrAt)
	return st
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
