// Package onecaudit is the «Аудит 1С» section: the store of the autonomous
// agent that goes through the objects of the 1C configuration stage by stage
// (T6f3c7e15), and the owner's decisions on its work.
//
// An object (Document.ПриходнаяНакладная) is studied in stages — 0 make-up,
// 1 intent, 2 fact, 3 failures — then the agent proposes a plan of checks
// (stage 4), the owner approves or rejects each one, the agent runs the
// approved ones one at a time (stage 5, a verdict each) and writes the
// conclusions (stage 6), which the owner accepts or returns. Every write of
// the agent is a report version, a check or a run record; nothing is
// overwritten.
//
// Records hold only references: a 1C catalog item is Catalog.Контрагенты:UUID,
// an infobase user User:UUID (refs.go). The web shows names in their place
// through a NameResolver; the agent's answers (MCP) never carry a name.
//
// Who may open the section is the admin's rule in sections.OneCAudit. Inside
// it the owner's decisions are taken by anyone who is not an agent's account.
package onecaudit

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Object statuses. The server moves an object between them; nobody sets
// one directly.
const (
	StatusQueued            = "queued"
	StatusStudying          = "studying"           // stages 0–3
	StatusPlanReview        = "plan_review"        // proposed checks wait for the owner
	StatusChecking          = "checking"           // approved checks run, then stage 6
	StatusConclusionsReview = "conclusions_review" // stage 6 waits for the owner
	StatusAccepted          = "accepted"
	// StatusDropped is taken off the queue by the owner; its reports, checks
	// and runs stay, and the owner may put it back where it was.
	StatusDropped = "dropped"
)

// Origin kinds: put in the queue by the owner, or found by the agent while
// auditing another object.
const (
	OriginOwner = "owner"
	OriginFound = "found"
)

// Stages a report is written for. Stage 5 is the checks themselves.
const (
	StageMakeUp      = 0
	StageIntent      = 1
	StageFact        = 2
	StageFailures    = 3
	StagePlan        = 4
	StageConclusions = 6
)

// ReportStages are the stages that take a report.
var ReportStages = []int{StageMakeUp, StageIntent, StageFact, StageFailures, StagePlan, StageConclusions}

// Check statuses.
const (
	CheckProposed = "proposed"
	CheckApproved = "approved"
	CheckRejected = "rejected"
	CheckDone     = "done"
)

// Verdicts of a check.
const (
	VerdictLogicError     = "logic_error"
	VerdictUserError      = "user_error"
	VerdictDesignConflict = "design_conflict"
	VerdictDeadCode       = "dead_code"
	VerdictUndetermined   = "undetermined"
)

// Verdicts lists every verdict.
var Verdicts = []string{VerdictLogicError, VerdictUserError, VerdictDesignConflict, VerdictDeadCode, VerdictUndetermined}

// Run outcomes.
const (
	OutcomeOK    = "ok"
	OutcomeLimit = "limit"
	OutcomeError = "error"
)

// Acceptance states of an object's conclusions.
const (
	AcceptancePending  = "pending"
	AcceptanceAccepted = "accepted"
	AcceptanceReturned = "returned"
)

// Roles a record's author is shown by to the agent: never a name.
const (
	RoleAgent = "agent"
	RoleOwner = "owner"
)

// Priorities. An object's queue priority: lower goes first. A check's owner
// priority: 1 high, 2 normal, 3 low; 0 = not set, read as normal.
const (
	DefaultObjectPriority = 50
	MinObjectPriority     = 1
	MaxObjectPriority     = 99
	CheckPriorityHigh     = 1
	CheckPriorityNormal   = 2
	CheckPriorityLow      = 3
)

// Limits on what one write may carry.
const (
	MaxMarkdown       = 200_000
	MaxHypothesis     = 2_000
	MaxRationale      = 10_000
	MaxComment        = 5_000
	MaxChecksPerWrite = 30
)

// Object is one metadata object of the configuration under audit.
type Object struct {
	ID string `bson:"_id" json:"id"`
	// Key is MetaType.MetaName, unique.
	Key      string `bson:"key" json:"key"`
	MetaType string `bson:"meta_type" json:"metaType"`
	MetaName string `bson:"meta_name" json:"metaName"`
	Status   string `bson:"status" json:"status"`
	Priority int    `bson:"priority" json:"priority"`
	Origin   Origin `bson:"origin" json:"origin"`
	// StagesDone lists the stages with at least one report.
	StagesDone []int    `bson:"stages_done" json:"stagesDone"`
	TaskIDs    []string `bson:"task_ids" json:"taskIds"`
	// Acceptance is set once conclusions are written.
	Acceptance *Acceptance `bson:"acceptance,omitempty" json:"acceptance,omitempty"`
	// Drop is set while the object is dropped.
	Drop      *Drop     `bson:"drop,omitempty" json:"drop,omitempty"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	CreatedBy string    `bson:"created_by" json:"createdBy"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// Origin says where an object came from.
type Origin struct {
	Kind       string `bson:"kind" json:"kind"`
	FromObject string `bson:"from_object,omitempty" json:"fromObject,omitempty"`
	Reason     string `bson:"reason,omitempty" json:"reason,omitempty"`
}

// Acceptance is the owner's answer to the conclusions.
type Acceptance struct {
	Version int        `bson:"version,omitempty" json:"version,omitempty"`
	State   string     `bson:"state" json:"state"`
	By      string     `bson:"by,omitempty" json:"by,omitempty"`
	At      *time.Time `bson:"at,omitempty" json:"at,omitempty"`
	Comment string     `bson:"comment,omitempty" json:"comment,omitempty"`
}

// Drop records who took an object off the queue, why, and the status it
// goes back to.
type Drop struct {
	Reason string    `bson:"reason" json:"reason"`
	By     string    `bson:"by" json:"by"`
	At     time.Time `bson:"at" json:"at"`
	From   string    `bson:"from" json:"from"`
}

// Report is one version of a stage's report. Versions are never rewritten.
type Report struct {
	ID       string    `bson:"_id" json:"id"`
	ObjectID string    `bson:"object_id" json:"objectId"`
	Stage    int       `bson:"stage" json:"stage"`
	Version  int       `bson:"version" json:"version"`
	Markdown string    `bson:"markdown" json:"markdown"`
	By       string    `bson:"by" json:"by"`
	ByRole   string    `bson:"by_role" json:"byRole"`
	RunID    string    `bson:"run_id,omitempty" json:"runId,omitempty"`
	At       time.Time `bson:"at" json:"at"`
}

// Check is one hypothesis of the plan and, once run, its verdict.
type Check struct {
	ID       string `bson:"_id" json:"id"`
	ObjectID string `bson:"object_id" json:"objectId"`
	// N numbers the checks of one object from 1.
	N             int        `bson:"n" json:"n"`
	Hypothesis    string     `bson:"hypothesis" json:"hypothesis"`
	Rationale     string     `bson:"rationale,omitempty" json:"rationale,omitempty"`
	AgentPriority int        `bson:"agent_priority,omitempty" json:"agentPriority,omitempty"`
	OwnerPriority int        `bson:"owner_priority,omitempty" json:"ownerPriority,omitempty"`
	Status        string     `bson:"status" json:"status"`
	DecidedBy     string     `bson:"decided_by,omitempty" json:"decidedBy,omitempty"`
	DecidedAt     *time.Time `bson:"decided_at,omitempty" json:"decidedAt,omitempty"`
	Verdict       string     `bson:"verdict,omitempty" json:"verdict,omitempty"`
	Conclusion    string     `bson:"conclusion,omitempty" json:"conclusion,omitempty"`
	TaskID        string     `bson:"task_id,omitempty" json:"taskId,omitempty"`
	VerdictAt     *time.Time `bson:"verdict_at,omitempty" json:"verdictAt,omitempty"`
	Comments      []Comment  `bson:"comments" json:"comments"`
	History       []Event    `bson:"history" json:"history"`
	ProposedBy    string     `bson:"proposed_by" json:"proposedBy"`
	ProposedAt    time.Time  `bson:"proposed_at" json:"proposedAt"`
	RunID         string     `bson:"run_id,omitempty" json:"runId,omitempty"`
}

// Comment is a remark on a check. The agent reads it as written.
type Comment struct {
	ID     string    `bson:"id" json:"id"`
	By     string    `bson:"by" json:"by"`
	ByRole string    `bson:"by_role" json:"byRole"`
	At     time.Time `bson:"at" json:"at"`
	Text   string    `bson:"text" json:"text"`
}

// Event is one line of a check's history.
type Event struct {
	At     time.Time `bson:"at" json:"at"`
	By     string    `bson:"by" json:"by"`
	ByRole string    `bson:"by_role" json:"byRole"`
	// What: proposed | approved | rejected | priority | verdict.
	What  string `bson:"what" json:"what"`
	Value string `bson:"value,omitempty" json:"value,omitempty"`
}

// Run is one run of the agent: one step of the work.
type Run struct {
	ID         string    `bson:"_id" json:"id"`
	At         time.Time `bson:"at" json:"at"`
	By         string    `bson:"by" json:"by"`
	ObjectID   string    `bson:"object_id,omitempty" json:"objectId,omitempty"`
	CheckID    string    `bson:"check_id,omitempty" json:"checkId,omitempty"`
	Step       string    `bson:"step" json:"step"`
	Model      string    `bson:"model,omitempty" json:"model,omitempty"`
	TokensIn   int64     `bson:"tokens_in" json:"tokensIn"`
	TokensOut  int64     `bson:"tokens_out" json:"tokensOut"`
	CostUSD    float64   `bson:"cost_usd" json:"costUsd"`
	DurationMs int64     `bson:"duration_ms" json:"durationMs"`
	Outcome    string    `bson:"outcome" json:"outcome"`
	Note       string    `bson:"note,omitempty" json:"note,omitempty"`
	Created    []string  `bson:"created" json:"created"`
}

// Errors the handlers map onto answers.
var (
	ErrNotFound    = errors.New("not found")
	ErrConflict    = errors.New("state changed")
	ErrBadStatus   = errors.New("not allowed in this status")
	ErrDuplicate   = errors.New("already exists")
	ErrInvalidMeta = errors.New("invalid metadata name")
)

// MetaTypes are the kinds of metadata objects a key may name: an object of
// any of them already in the store stays readable by its key.
var MetaTypes = []string{
	"Catalog", "Document", "DocumentJournal", "Enum", "Report", "DataProcessor",
	"ChartOfCharacteristicTypes", "ChartOfAccounts", "ChartOfCalculationTypes",
	"InformationRegister", "AccumulationRegister", "AccountingRegister", "CalculationRegister",
	"BusinessProcess", "Task", "ExchangePlan", "CommonModule", "Constant",
}

// AuditTypes are the kinds that hold data and so may be put in the queue —
// the list of rule 6 of the /audit skill (the 1C configuration repo). A journal, a module or a
// report has no data of its own to audit.
var AuditTypes = []string{
	"Document", "Catalog", "InformationRegister", "AccumulationRegister",
	"ChartOfCharacteristicTypes", "BusinessProcess", "Task", "DataProcessor",
}

var metaName = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*$`)

// ObjectKey validates a metadata type and name and returns Type.Name.
func ObjectKey(typ, name string) (string, error) {
	typ, name = strings.TrimSpace(typ), strings.TrimSpace(name)
	if !slices.Contains(MetaTypes, typ) || !metaName.MatchString(name) {
		return "", ErrInvalidMeta
	}
	return typ + "." + name, nil
}

// SplitKey reads "Type.Name" into its parts.
func SplitKey(key string) (typ, name string, err error) {
	typ, name, ok := strings.Cut(strings.TrimSpace(key), ".")
	if !ok {
		return "", "", ErrInvalidMeta
	}
	if _, err := ObjectKey(typ, name); err != nil {
		return "", "", err
	}
	return typ, name, nil
}

// HasStage reports whether the object has a report for stage.
func (o Object) HasStage(stage int) bool { return slices.Contains(o.StagesDone, stage) }

// Waiting reports whether the object waits for the owner.
func (o Object) Waiting() bool {
	return o.Status == StatusPlanReview || o.Status == StatusConclusionsReview
}

// EffectivePriority is the owner's priority, normal when not set.
func (c Check) EffectivePriority() int {
	if c.OwnerPriority == 0 {
		return CheckPriorityNormal
	}
	return c.OwnerPriority
}

// ValidCheckPriority reports whether p is 1–3.
func ValidCheckPriority(p int) bool { return p >= CheckPriorityHigh && p <= CheckPriorityLow }
