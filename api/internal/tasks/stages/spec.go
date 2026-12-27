// Package stages is the canonical "what happens at each task stage"
// specification — the single source of truth behind the in-panel
// guidance strip ("your next move"), and eventually the auto-generated
// wiki reference. The spec is data, not code: stages.json describes,
// per status, what the stage means, which copy each task-role sees,
// and which actions are offered (each guarded by the same permission
// gate names the server enforces on the corresponding mutation).
//
// The JSON is embedded here for validation (spec_test.go pins it to
// the live Transitions graph so a status rename can't silently strand
// the guidance) and copied verbatim to web/public/assets/stages.json
// for the Angular client (CI compares the two files byte-for-byte).
// Labels are i18n keys, never literal text — translations stay in the
// web i18n bundles.
package stages

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed stages.json
var rawSpec []byte

// Spec is the parsed stages.json.
type Spec struct {
	Version string           `json:"version"`
	Stages  map[string]Stage `json:"stages"`
}

// Stage describes one status: the explainer line, per-role copy, and
// the ordered action list (first gate-passing action renders as the
// primary button client-side).
type Stage struct {
	MeaningKey string            `json:"meaningKey"`
	Lines      map[string]string `json:"lines"`
	Actions    []Action          `json:"actions"`
}

// Action is one offered move. Kind "move" transitions the task (To
// must be legal per the Transitions graph); kind "tab" jumps to a
// task-panel tab (the unpack form, the activity feed, …). Composer, only
// with tab "activity", also picks what the feed's composer is set to post —
// that is how "make a check-in" lands on the check-in form, not a comment.
//
// Gate names the permission cluster that must pass before the button
// renders — they map 1:1 onto the auth.Can* helpers the server
// enforces on the corresponding mutation, so the UI can never offer a
// move the server would reject on authority grounds:
//
//	any        → always shown
//	progress   → auth.CanProgressTask
//	manage     → auth.CanManageTask
//	start      → auth.CanStartTask
//	finalClose → auth.CanFinalCloseTask
//	unpack     → auth.CanUnpackTask
//	accept     → auth.CanAcceptTask
//	returnToPrep → auth.CanReturnToPrep
//	recall     → auth.CanRecallReview
//
// When restricts visibility by task shape: "" (always), "unpacked",
// "notUnpacked", "hasReviewer", "noReviewer" (Task.Reviewer — whether
// finishing goes through review or closes directly), "needsAcceptance",
// "noAcceptance" (tasks.ReleaseNeedsAcceptance with the viewer as the sender —
// whether releasing the draft waits for someone else to accept it).
//
// Kinds "accept" and "return" are the acceptance decision
// (POST /tasks/{id}/acceptance), not moves: they carry no To.
type Action struct {
	Kind     string `json:"kind"`
	To       string `json:"to,omitempty"`
	Tab      string `json:"tab,omitempty"`
	Composer string `json:"composer,omitempty"`
	LabelKey string `json:"labelKey"`
	Gate     string `json:"gate"`
	When     string `json:"when"`
}

// Role slots every stage must define copy for. Mirrors auth.TaskRole.
var RequiredLineSlots = []string{"creator", "responsible", "manager", "participant", "bystander"}

// Known vocabularies — spec_test rejects anything outside these so the
// client-side switch statements stay a closed surface.
var (
	KnownGates = map[string]bool{"any": true, "progress": true, "manage": true, "start": true, "finalClose": true, "unpack": true, "accept": true, "returnToPrep": true, "recall": true}
	KnownWhens = map[string]bool{"": true, "unpacked": true, "notUnpacked": true, "hasReviewer": true, "noReviewer": true, "needsAcceptance": true, "noAcceptance": true}
	KnownKinds = map[string]bool{"move": true, "tab": true, "accept": true, "return": true}
	// Only the panel's real tabs. "checkins" / "escalations" were folded
	// into Activity; a button still pointing at one silently opened
	// Overview, which is exactly what this list now refuses.
	KnownTabs      = map[string]bool{"overview": true, "activity": true, "unpack": true}
	KnownComposers = map[string]bool{"": true, "comment": true, "checkin": true, "escalation": true}
)

// Load parses the embedded spec. Errors only on malformed JSON — the
// semantic validation lives in spec_test.go so a bad edit fails CI
// rather than panicking a production boot.
func Load() (Spec, error) {
	var s Spec
	if err := json.Unmarshal(rawSpec, &s); err != nil {
		return Spec{}, fmt.Errorf("stages.json: %w", err)
	}
	return s, nil
}

// Raw returns the embedded bytes — used by the CI parity check and any
// future endpoint that wants to serve the spec without re-marshalling.
func Raw() []byte { return rawSpec }
