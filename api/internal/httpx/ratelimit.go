package httpx

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// IPRateLimit returns middleware that enforces a token-bucket quota per
// client IP. Use on hot public endpoints like /auth/login to slow brute-force.
//
//	rps:     tokens refilled per second (e.g. 1)
//	burst:   max tokens in the bucket (e.g. 5)
//	prunes every 10 minutes to bound memory growth.
func IPRateLimit(rps float64, burst int) func(http.Handler) http.Handler {
	reg := &ipRegistry{
		limit:   rate.Limit(rps),
		burst:   burst,
		entries: make(map[string]*ipEntry),
	}
	// Prune idle buckets so a long-running process doesn't accumulate state.
	go reg.prune()

	// Retry-After advertises the worst-case wait to recover a full burst of
	// quota (burst tokens / rps), rounded up and floored at 1s — derived from
	// the bucket params so it stays honest if rps/burst change.
	retryAfter := "1"
	if rps > 0 {
		if secs := int(math.Ceil(float64(burst) / rps)); secs > 1 {
			retryAfter = strconv.Itoa(secs)
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r)
			if !reg.get(ip).Allow() {
				w.Header().Set("Retry-After", retryAfter)
				Error(w, http.StatusTooManyRequests, "rate_limited",
					"too many requests — try again shortly", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type ipEntry struct {
	lim  *rate.Limiter
	seen time.Time
}

type ipRegistry struct {
	mu      sync.Mutex
	limit   rate.Limit
	burst   int
	entries map[string]*ipEntry
}

func (r *ipRegistry) get(ip string) *rate.Limiter {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[ip]
	if !ok {
		e = &ipEntry{lim: rate.NewLimiter(r.limit, r.burst)}
		r.entries[ip] = e
	}
	e.seen = time.Now()
	return e.lim
}

func (r *ipRegistry) prune() {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for range t.C {
		cutoff := time.Now().Add(-30 * time.Minute)
		r.mu.Lock()
		for ip, e := range r.entries {
			if e.seen.Before(cutoff) {
				delete(r.entries, ip)
			}
		}
		r.mu.Unlock()
	}
}

// clientIP is the address the rate limits, the CIDR gate and audit records go by.
//
// The peer is the answer unless it is the local reverse proxy. Behind Apache it
// is the last X-Forwarded-For entry, the one Apache appended itself: whatever
// stands before it, X-Real-IP included, came from the client as sent. Trusting
// the first entry let anyone pick a new address per request and walk past every
// limit. Holds for one proxy in front of the API; another one needs its hop
// skipped here.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return host
	}
	values := r.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return host
	}
	last := values[len(values)-1]
	if comma := strings.LastIndexByte(last, ','); comma != -1 {
		last = last[comma+1:]
	}
	if last = strings.TrimSpace(last); last != "" {
		return last
	}
	return host
}
