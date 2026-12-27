package auth

import (
	"strings"
	"sync"
	"time"
)

// Lockout tracks consecutive failed login attempts per email and applies an
// exponential backoff that runs *on top of* the existing IP-based rate limit.
//
// Why per-email and not per-IP only: with 7 known accounts, an attacker
// rotating IPs can still spray a known address. Per-email lockout makes
// password guessing pointless without affecting honest users on a shared
// network.
//
// Why in-memory: single-process internal tool; a restart clearing the map is
// acceptable (and any real attack survives a restart by simply continuing).
//
// We apply the lockout regardless of whether the email exists in the users
// collection — otherwise an attacker could enumerate accounts by observing
// which addresses *can* get locked. A typo'd email locks the same way a real
// one does.
type Lockout struct {
	mu      sync.Mutex
	entries map[string]*lockoutEntry
	now     func() time.Time // injectable for tests
}

type lockoutEntry struct {
	fails     int
	lockedAt  time.Time
	lockedFor time.Duration
	lastTouch time.Time
}

// NewLockout returns a fresh tracker. Safe for concurrent use.
func NewLockout() *Lockout {
	return &Lockout{
		entries: make(map[string]*lockoutEntry),
		now:     time.Now,
	}
}

// Tunables. Kept package-private — change here, not in callers. The schedule
// is "first two fails are free, then 30s, 1m, 5m, 15m, 1h capped" — long
// enough to make password guessing useless, short enough that a fat-finger
// during a real login isn't crippling.
var lockoutSchedule = []time.Duration{
	0,                // fail #1 — no lock
	0,                // fail #2 — no lock
	30 * time.Second, // fail #3
	1 * time.Minute,  // fail #4
	5 * time.Minute,  // fail #5
	15 * time.Minute, // fail #6
	60 * time.Minute, // fail #7+
}

// idleTTL controls when an unused entry is forgotten so the map doesn't grow
// without bound under sustained spray. Anything older than this with no fails
// in flight is dropped on the next read.
const idleTTL = 24 * time.Hour

// Check returns (locked, retryAfter). When locked is true, callers should
// reject the request with 429 and surface retryAfter to the client.
func (l *Lockout) Check(email string) (bool, time.Duration) {
	key := normalize(email)
	if key == "" {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	if e == nil {
		return false, 0
	}
	if e.lockedFor > 0 {
		until := e.lockedAt.Add(e.lockedFor)
		if remain := until.Sub(l.now()); remain > 0 {
			return true, remain
		}
	}
	return false, 0
}

// RecordFail increments the fail count for email and locks the account for
// the next bucket in lockoutSchedule. Returns the lock duration applied (zero
// if the new count is still under the threshold).
func (l *Lockout) RecordFail(email string) time.Duration {
	key := normalize(email)
	if key == "" {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.entries[key]
	if e == nil {
		e = &lockoutEntry{}
		l.entries[key] = e
	}
	e.fails++
	e.lastTouch = now
	idx := e.fails - 1
	if idx >= len(lockoutSchedule) {
		idx = len(lockoutSchedule) - 1
	}
	dur := lockoutSchedule[idx]
	if dur > 0 {
		e.lockedAt = now
		e.lockedFor = dur
	}
	l.gcLocked(now)
	return dur
}

// Reset clears the fail count for email — call on successful login.
func (l *Lockout) Reset(email string) {
	key := normalize(email)
	if key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// gcLocked drops idle entries. Caller holds l.mu.
func (l *Lockout) gcLocked(now time.Time) {
	for k, e := range l.entries {
		// Skip entries currently in an active lock window.
		if e.lockedFor > 0 && now.Before(e.lockedAt.Add(e.lockedFor)) {
			continue
		}
		if now.Sub(e.lastTouch) > idleTTL {
			delete(l.entries, k)
		}
	}
}

func normalize(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
