// Package workstations takes the run reports of the cleanup script on the
// office PCs (a separate cleanup agent) and watches for
// the runs that did not happen: a PC that stopped reporting, a PC that was
// switched on but skipped its daily run, a PC left in the test mode, a run
// with errors. A PC is known from its first report; its record holds only
// what an admin decides about it (active or retired, the mode it should run
// in, a note). Everything else is read from its runs.
//
// The page lives in the security section (sections.Security); the daily
// check delivers one grouped notice through package notices.
package workstations

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Modes the script runs in.
const (
	ModeDryRun = "DryRun"
	ModeClean  = "Clean"
)

// Triggers the script is started by.
const (
	TriggerScheduled = "Scheduled"
	TriggerStartup   = "Startup"
	TriggerLogoff    = "Logoff"
	TriggerManual    = "Manual"
)

// Triggers lists every trigger, in the order the page shows them.
var Triggers = []string{TriggerScheduled, TriggerStartup, TriggerLogoff, TriggerManual}

// Scopes are the script's -Scope values.
var scopes = map[string]bool{"AllProfiles": true, "CurrentUser": true}

// Field limits, in characters.
const (
	maxComputer = 64
	maxUser     = 256
	maxVersion  = 64
	maxNote     = 500
)

var runIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Report is one run as the script posts it.
type Report struct {
	RunID         string     `json:"runId"`
	Computer      string     `json:"computer"`
	User          string     `json:"user"`
	Scope         string     `json:"scope"`
	Mode          string     `json:"mode"`
	Trigger       string     `json:"trigger"`
	StartedAt     *time.Time `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt"`
	BootTime      *time.Time `json:"bootTime"`
	Profiles      *int64     `json:"profiles"`
	Deleted       *int64     `json:"deleted"`
	WouldDelete   *int64     `json:"wouldDelete"`
	Errors        *int64     `json:"errors"`
	Skipped       *int64     `json:"skipped"`
	Bytes         *int64     `json:"bytes"`
	ScriptVersion string     `json:"scriptVersion"`
	OSVersion     string     `json:"osVersion"`
}

// Invalid names the field a report was refused for.
type Invalid struct {
	Field  string
	Reason string
}

func (e *Invalid) Error() string { return e.Field + ": " + e.Reason }

// NormalizeComputer is the key a PC is stored under: Windows names are
// case-insensitive, the script sends them upper-case.
func NormalizeComputer(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// Run checks the report and turns it into the stored run. A counter the
// script left out (an older version) reads as 0; a negative one is refused.
func (r Report) Run() (Run, error) {
	run := Run{
		RunID:         strings.TrimSpace(r.RunID),
		Computer:      NormalizeComputer(r.Computer),
		User:          strings.TrimSpace(r.User),
		Scope:         strings.TrimSpace(r.Scope),
		Mode:          strings.TrimSpace(r.Mode),
		Trigger:       strings.TrimSpace(r.Trigger),
		ScriptVersion: strings.TrimSpace(r.ScriptVersion),
		OSVersion:     strings.TrimSpace(r.OSVersion),
	}
	switch {
	case !runIDRe.MatchString(run.RunID):
		return run, &Invalid{"runId", "runId is required: 1–64 letters, digits, - or _"}
	case run.Computer == "":
		return run, &Invalid{"computer", "computer is required"}
	case utf8.RuneCountInString(run.Computer) > maxComputer:
		return run, &Invalid{"computer", fmt.Sprintf("computer is longer than %d characters", maxComputer)}
	case utf8.RuneCountInString(run.User) > maxUser:
		return run, &Invalid{"user", fmt.Sprintf("user is longer than %d characters", maxUser)}
	case run.Scope != "" && !scopes[run.Scope]:
		return run, &Invalid{"scope", "scope must be AllProfiles or CurrentUser"}
	case run.Mode != ModeDryRun && run.Mode != ModeClean:
		return run, &Invalid{"mode", "mode must be DryRun or Clean"}
	case !knownTrigger(run.Trigger):
		return run, &Invalid{"trigger", "trigger must be Scheduled, Startup, Logoff or Manual"}
	case r.StartedAt == nil || r.StartedAt.IsZero():
		return run, &Invalid{"startedAt", "startedAt is required"}
	case r.FinishedAt == nil || r.FinishedAt.IsZero():
		return run, &Invalid{"finishedAt", "finishedAt is required"}
	case r.FinishedAt.Before(*r.StartedAt):
		return run, &Invalid{"finishedAt", "finishedAt is before startedAt"}
	case utf8.RuneCountInString(run.ScriptVersion) > maxVersion:
		return run, &Invalid{"scriptVersion", fmt.Sprintf("scriptVersion is longer than %d characters", maxVersion)}
	case utf8.RuneCountInString(run.OSVersion) > maxVersion:
		return run, &Invalid{"osVersion", fmt.Sprintf("osVersion is longer than %d characters", maxVersion)}
	}
	run.StartedAt = r.StartedAt.UTC()
	run.FinishedAt = r.FinishedAt.UTC()
	if r.BootTime != nil && !r.BootTime.IsZero() {
		b := r.BootTime.UTC()
		run.BootTime = &b
	}
	for _, c := range []struct {
		name string
		v    *int64
		dst  *int64
	}{
		{"profiles", r.Profiles, &run.Profiles},
		{"deleted", r.Deleted, &run.Deleted},
		{"wouldDelete", r.WouldDelete, &run.WouldDelete},
		{"errors", r.Errors, &run.Errors},
		{"skipped", r.Skipped, &run.Skipped},
		{"bytes", r.Bytes, &run.Bytes},
	} {
		if c.v == nil {
			continue
		}
		if *c.v < 0 {
			return run, &Invalid{c.name, c.name + " must not be negative"}
		}
		*c.dst = *c.v
	}
	run.Type = EventCleanupRun
	run.ID = RunKey(run.Computer, run.RunID)
	return run, nil
}

func knownTrigger(t string) bool {
	for _, k := range Triggers {
		if k == t {
			return true
		}
	}
	return false
}

// EventCleanupRun is the type of a cleanup run in `workstation_events`.
// The collection is a PC's event log: what the PC reports about itself and
// the agent's "on line" marks are to join it under types of their own.
const EventCleanupRun = "cleanup_run"

// RunKey is a run's _id: the script's run id is unique per PC only.
func RunKey(computer, runID string) string { return EventCleanupRun + "|" + computer + "|" + runID }

// Run is one cleanup run, stored as an event of type cleanup_run in
// `workstation_events`. Type, Computer (the `workstation` reference to
// `workstations._id`), StartedAt (the event's `at`) and ReceivedAt are the
// fields every event carries; the rest is the run's own.
type Run struct {
	ID            string     `bson:"_id"                      json:"-"`
	Type          string     `bson:"type"                     json:"-"`
	Computer      string     `bson:"workstation"              json:"computer"`
	StartedAt     time.Time  `bson:"at"                       json:"startedAt"`
	ReceivedAt    time.Time  `bson:"received_at"              json:"receivedAt"`
	SourceIP      string     `bson:"source_ip,omitempty"      json:"-"`
	RunID         string     `bson:"run_id"                   json:"runId"`
	User          string     `bson:"user,omitempty"           json:"user,omitempty"`
	Scope         string     `bson:"scope,omitempty"          json:"scope,omitempty"`
	Mode          string     `bson:"mode"                     json:"mode"`
	Trigger       string     `bson:"trigger"                  json:"trigger"`
	FinishedAt    time.Time  `bson:"finished_at"              json:"finishedAt"`
	BootTime      *time.Time `bson:"boot_time,omitempty"      json:"bootTime,omitempty"`
	Profiles      int64      `bson:"profiles"                 json:"profiles"`
	Deleted       int64      `bson:"deleted"                  json:"deleted"`
	WouldDelete   int64      `bson:"would_delete"             json:"wouldDelete"`
	Errors        int64      `bson:"errors"                   json:"errors"`
	Skipped       int64      `bson:"skipped"                  json:"skipped"`
	Bytes         int64      `bson:"bytes"                    json:"bytes"`
	ScriptVersion string     `bson:"script_version,omitempty" json:"scriptVersion,omitempty"`
	OSVersion     string     `bson:"os_version,omitempty"     json:"osVersion,omitempty"`
}

// Workstation is a PC's record (`workstations`, `_id` = the computer name):
// active or retired, the mode it should clean in, a note — what an admin
// decided about it. What the PC did is in its events.
type Workstation struct {
	Computer     string    `bson:"_id"                  json:"computer"`
	Active       bool      `bson:"active"               json:"active"`
	ExpectedMode string    `bson:"expected_mode"        json:"expectedMode"`
	Note         string    `bson:"note,omitempty"       json:"note,omitempty"`
	FirstSeenAt  time.Time `bson:"first_seen_at"        json:"firstSeenAt"`
	UpdatedAt    time.Time `bson:"updated_at,omitempty" json:"updatedAt,omitempty"`
	UpdatedBy    string    `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// Patch is an admin's change to a PC; a nil field is kept.
type Patch struct {
	Active       *bool   `json:"active"`
	ExpectedMode *string `json:"expectedMode"`
	Note         *string `json:"note"`
}

// Validate trims the note and checks the mode.
func (p *Patch) Validate() error {
	if p.ExpectedMode != nil && *p.ExpectedMode != ModeClean && *p.ExpectedMode != ModeDryRun {
		return &Invalid{"expectedMode", "expectedMode must be DryRun or Clean"}
	}
	if p.Note != nil {
		n := strings.TrimSpace(*p.Note)
		if utf8.RuneCountInString(n) > maxNote {
			return &Invalid{"note", fmt.Sprintf("note is longer than %d characters", maxNote)}
		}
		p.Note = &n
	}
	if p.Active == nil && p.ExpectedMode == nil && p.Note == nil {
		return &Invalid{"", "nothing to change"}
	}
	return nil
}
