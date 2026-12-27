// Package sheets is the Stage-1 skeleton for bidirectional Google
// Sheets sync. The shape is in place — config, Service struct,
// endpoint wiring, error vocabulary — but the actual integration
// (service-account auth, range read/write via the Sheets v4 API) is
// deferred to the follow-up commit that lands the real client.
//
// Why a skeleton instead of waiting for the real thing: keeping the
// dependency graph honest matters more than the code that ships
// today. The admin endpoints, config keys, and operator playbook
// settle in one piece; the next iteration only fills in Push/Pull
// without churning callers or settings.
//
// Wired as a loopback-only operator surface (see /admin/sheets/* in
// main.go) — same pattern as /health/mailer/test. Real sync usage
// will likely move to a scheduled job once the integration lands.
package sheets

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/config"
)

// ErrNotConfigured is returned by every Service method when the
// integration is disabled (no credentials, or sheets.enabled=false).
// Callers should treat it as "skip silently" rather than "fail
// loudly" — the typical dev / staging environment runs without
// Sheets access.
var ErrNotConfigured = errors.New("sheets integration not configured")

// ErrNotImplemented is the Stage-1-skeleton sentinel: the operator
// invoked the endpoint, config is valid, but the underlying
// Push/Pull code hasn't landed yet. Surfaced to the loopback caller
// as 501 so the script knows to retry once the real integration is
// deployed.
var ErrNotImplemented = errors.New("sheets push/pull not implemented yet")

// SyncStats is the small payload every successful sync emits to the
// caller (and the slog line). Helps an operator verify "the right
// number of rows moved" without opening the spreadsheet.
type SyncStats struct {
	StartedAt time.Time `json:"startedAt"`
	Rows      int       `json:"rows"`
	Direction string    `json:"direction"` // "push" | "pull"
	// Detail carries a short freeform message for the operator (e.g.
	// "stub mode — no rows written"). Cleared when the real
	// integration lands and starts producing structured output.
	Detail string `json:"detail,omitempty"`
}

// Service owns the lifetime of the Sheets client (a single shared
// instance kept behind a mutex so the goroutine-y endpoint handlers
// don't trample on each other). The Stage-1 skeleton holds the
// config + a `ready` flag and returns ErrNotImplemented on every
// real call.
type Service struct {
	cfg config.Config
	mu  sync.Mutex
	// ready toggles once the real client lands. Today it stays false,
	// which keeps the endpoints honest (501 instead of fake 200s).
	ready bool
}

// New wires the service from config. The integration is "enabled" at
// the config level when sheets.enabled = true AND both
// SpreadsheetID and CredentialsFile are non-empty. The service
// itself isn't bothered by validation — Push/Pull check via
// IsConfigured.
func New(cfg config.Config) *Service {
	return &Service{cfg: cfg}
}

// IsConfigured reports whether the operator filled in the required
// config (enabled + spreadsheet + creds). The HTTP handler reads
// this to choose between 503 (not configured) and 501 (configured
// but not implemented yet).
func (s *Service) IsConfigured() bool {
	return s.cfg.Sheets.Enabled &&
		s.cfg.Sheets.SpreadsheetID != "" &&
		s.cfg.Sheets.CredentialsFile != ""
}

// Push writes the local tasks state out to the configured
// spreadsheet. Real impl will:
//  1. Read tasks via the repo (passed in once the integration lands),
//  2. Project them into the spreadsheet's column shape,
//  3. Replace the named range via the Sheets v4 client.
//
// Today returns ErrNotImplemented when configured, ErrNotConfigured
// otherwise.
func (s *Service) Push(ctx context.Context) (SyncStats, error) {
	if !s.IsConfigured() {
		return SyncStats{}, ErrNotConfigured
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	slog.Warn("sheets.push: stub mode — real integration not yet wired",
		"spreadsheet", s.cfg.Sheets.SpreadsheetID,
		"title", s.cfg.Sheets.SheetTitle)
	return SyncStats{
		StartedAt: time.Now().UTC(),
		Direction: "push",
		Detail:    "stub mode — no rows written",
	}, ErrNotImplemented
}

// Pull reads the spreadsheet back and reconciles its diff against the
// local tasks state. Real impl will need a tighter contract around
// which fields "win" on conflict (last-write-wins by updatedAt? or
// sheet-authoritative?). Documented in the integration plan; left
// for the follow-up commit.
func (s *Service) Pull(ctx context.Context) (SyncStats, error) {
	if !s.IsConfigured() {
		return SyncStats{}, ErrNotConfigured
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	slog.Warn("sheets.pull: stub mode — real integration not yet wired",
		"spreadsheet", s.cfg.Sheets.SpreadsheetID,
		"title", s.cfg.Sheets.SheetTitle)
	return SyncStats{
		StartedAt: time.Now().UTC(),
		Direction: "pull",
		Detail:    "stub mode — no rows read",
	}, ErrNotImplemented
}

// Status returns a small operator-facing snapshot the /health
// endpoint can render. Mirrors the mailer pattern.
func (s *Service) Status() map[string]any {
	out := map[string]any{
		"enabled":    s.cfg.Sheets.Enabled,
		"configured": s.IsConfigured(),
		"ready":      s.ready,
	}
	if s.cfg.Sheets.SpreadsheetID != "" {
		out["spreadsheet"] = s.cfg.Sheets.SpreadsheetID
	}
	if s.cfg.Sheets.SheetTitle != "" {
		out["title"] = s.cfg.Sheets.SheetTitle
	}
	return out
}
