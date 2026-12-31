package onecaudit

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// EventChanged is the realtime hint that an object changed; the payload is
// its id only, so it may go to every socket.
const EventChanged = "onec_audit.changed"

// Broadcaster is the realtime hub.
type Broadcaster interface {
	Broadcast(typ string, payload any)
}

// Notifier tells the owners that something waits for them. Best effort: it
// is called off the request and its failures are its own to log.
type Notifier interface {
	PlanProposed(ctx context.Context, o Object, checks int)
	ConclusionsWritten(ctx context.Context, o Object)
}

// Actor is who writes: their e-mail and whether it is an agent's account.
type Actor struct {
	Email string
	Agent bool
}

// Role is how the actor is shown to the agent.
func (a Actor) Role() string {
	if a.Agent {
		return RoleAgent
	}
	return RoleOwner
}

// ErrOwnerOnly refuses an owner's decision to an agent's account.
var ErrOwnerOnly = errors.New("owner decisions are not taken by an agent")

// ErrAgentOnly refuses the agent's work — reports, the plan, verdicts, runs —
// to a person: whoever accepts the conclusions must not be who wrote them.
var ErrAgentOnly = errors.New("the audit's work is written by the agent's account")

// ErrChecksPending refuses conclusions while approved checks are not run.
var ErrChecksPending = errors.New("approved checks are not run yet")

// ErrInvalid is a write whose content does not pass.
type ErrInvalid struct{ Reason string }

func (e ErrInvalid) Error() string { return e.Reason }

// Service holds the section's rules over the repo.
type Service struct {
	repo   *Repo
	bus    Broadcaster
	notify Notifier
	// locks serialise the writes of one object: a status move reads the
	// object and its checks before it writes.
	locks sync.Map // object id → *sync.Mutex
	now   func() time.Time
}

// NewService wires the service; bus and notify may be nil.
func NewService(repo *Repo, bus Broadcaster, notify Notifier) *Service {
	return &Service{repo: repo, bus: bus, notify: notify, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) lock(objectID string) func() {
	v, _ := s.locks.LoadOrStore(objectID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// notifyTimeout bounds one notification: a hung inbox or Telegram call must
// not keep a goroutine for good.
const notifyTimeout = 30 * time.Second

// notifyAsync runs f off the request, bounded in time, and keeps a panic in
// it from taking the API down.
func (s *Service) notifyAsync(ctx context.Context, f func(ctx context.Context)) {
	if s.notify == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), notifyTimeout)
	go func() {
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("onec_audit.notify_panic", "panic", r)
			}
		}()
		f(ctx)
	}()
}

func (s *Service) changed(id string) {
	if s.bus != nil {
		s.bus.Broadcast(EventChanged, map[string]string{"id": id})
	}
}

// ResolveObject finds an object by its id (AO…) or its Type.Name key.
func (s *Service) ResolveObject(ctx context.Context, ref string) (Object, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "AO") && !strings.Contains(ref, ".") {
		return s.repo.Object(ctx, ref)
	}
	typ, name, err := SplitKey(ref)
	if err != nil {
		return Object{}, ErrNotFound
	}
	return s.repo.ObjectByKey(ctx, typ+"."+name)
}

// QueueRow is an object as the queue lists it, with its check counts.
type QueueRow struct {
	Object
	Checks map[string]int `json:"checks"`
}

// Queue lists every object with its check counts, those waiting for the
// owner first, and the next step of the agent.
func (s *Service) Queue(ctx context.Context) ([]QueueRow, Step, error) {
	objs, err := s.repo.Objects(ctx)
	if err != nil {
		return nil, Step{}, err
	}
	ids := make([]string, len(objs))
	for i, o := range objs {
		ids[i] = o.ID
	}
	checks, err := s.repo.ChecksIn(ctx, ids, CheckProposed, CheckApproved, CheckRejected, CheckDone)
	if err != nil {
		return nil, Step{}, err
	}
	byObj := map[string][]Check{}
	for _, c := range checks {
		byObj[c.ObjectID] = append(byObj[c.ObjectID], c)
	}
	rows := make([]QueueRow, len(objs))
	items := make([]QueueItem, len(objs))
	for i, o := range objs {
		counts := map[string]int{}
		var pending []Check
		for _, c := range byObj[o.ID] {
			counts[c.Status]++
			if c.Status == CheckApproved {
				pending = append(pending, c)
			}
		}
		rows[i] = QueueRow{Object: o, Checks: counts}
		items[i] = QueueItem{Object: o, Pending: pending}
	}
	slices.SortStableFunc(rows, func(a, b QueueRow) int {
		return rank(a.Object) - rank(b.Object)
	})
	return rows, NextStep(items), nil
}

// rank orders the queue for the owner: waiting for them, then in work, then
// queued, then accepted, dropped last.
func rank(o Object) int {
	switch {
	case o.Waiting():
		return 0
	case o.Status == StatusStudying || o.Status == StatusChecking:
		return 1
	case o.Status == StatusQueued:
		return 2
	case o.Status == StatusAccepted:
		return 3
	}
	return 4
}

// Card is an object with everything written about it.
type Card struct {
	Object Object `json:"object"`
	// Reports holds the latest version of each stage, with its text.
	Reports []Report `json:"reports"`
	// Versions lists every version of every stage, without the text.
	Versions []Report `json:"versions"`
	Checks   []Check  `json:"checks"`
	Runs     []Run    `json:"runs"`
}

// cardRuns is how many runs a card carries.
const cardRuns = 50

// Card reads an object with its reports, checks and recent runs.
func (s *Service) Card(ctx context.Context, ref string) (Card, error) {
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	versions, err := s.repo.Reports(ctx, o.ID, -1, false)
	if err != nil {
		return Card{}, err
	}
	latest := map[int]Report{}
	for _, v := range versions {
		if v.Version > latest[v.Stage].Version {
			latest[v.Stage] = v
		}
	}
	reports := []Report{}
	for _, stage := range ReportStages {
		v, ok := latest[stage]
		if !ok {
			continue
		}
		full, err := s.repo.Report(ctx, v.ID)
		if err != nil {
			return Card{}, err
		}
		reports = append(reports, full)
	}
	checks, err := s.repo.Checks(ctx, o.ID)
	if err != nil {
		return Card{}, err
	}
	runs, err := s.repo.Runs(ctx, o.ID, cardRuns)
	if err != nil {
		return Card{}, err
	}
	return Card{Object: o, Reports: reports, Versions: versions, Checks: checks, Runs: runs}, nil
}

// StageVersions lists every version of one stage's report, with the text.
func (s *Service) StageVersions(ctx context.Context, ref string, stage int) ([]Report, error) {
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ReportStages, stage) {
		return nil, ErrInvalid{"stage is one of 0, 1, 2, 3, 4, 6"}
	}
	return s.repo.Reports(ctx, o.ID, stage, true)
}

var auditTypesReason = "type is one of " + strings.Join(AuditTypes, ", ") + " and name the object's name in the configuration"

// EnqueueIn is what puts an object in the queue.
type EnqueueIn struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	Reason     string `json:"reason"`
	FromObject string `json:"fromObject"`
	Priority   int    `json:"priority"`
}

// Enqueue puts an object in the queue. An object already there is returned
// as it is (created false): the agent may meet the same link twice.
func (s *Service) Enqueue(ctx context.Context, a Actor, in EnqueueIn) (Object, bool, error) {
	key, err := ObjectKey(in.Type, in.Name)
	if err != nil {
		return Object{}, false, ErrInvalid{auditTypesReason}
	}
	// An object already in the store is answered as it is, a dropped one
	// included: enqueueing does not bring back what the owner took off.
	if existing, err := s.repo.ObjectByKey(ctx, key); err == nil {
		return existing, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Object{}, false, err
	}
	if typ, _, _ := strings.Cut(key, "."); !slices.Contains(AuditTypes, typ) {
		return Object{}, false, ErrInvalid{typ + " holds no data to audit; " + auditTypesReason}
	}
	prio := in.Priority
	if prio == 0 {
		prio = DefaultObjectPriority
	}
	if prio < MinObjectPriority || prio > MaxObjectPriority {
		return Object{}, false, ErrInvalid{"priority is 1–99, lower goes first"}
	}
	origin := Origin{Kind: OriginOwner, Reason: trimTo(in.Reason, MaxComment)}
	if a.Agent || in.FromObject != "" {
		origin.Kind = OriginFound
	}
	if in.FromObject != "" {
		from, err := s.ResolveObject(ctx, in.FromObject)
		if errors.Is(err, ErrNotFound) {
			return Object{}, false, ErrInvalid{"fromObject names no object of the queue"}
		} else if err != nil {
			return Object{}, false, err
		}
		origin.FromObject = from.ID
	}
	typ, name, _ := strings.Cut(key, ".")
	now := s.now()
	o := Object{
		ID: "AO" + uuid.NewString(), Key: key, MetaType: typ, MetaName: name,
		Status: StatusQueued, Priority: prio, Origin: origin,
		StagesDone: []int{}, TaskIDs: []string{},
		CreatedAt: now, CreatedBy: a.Email, UpdatedAt: now,
	}
	if err := s.repo.InsertObject(ctx, o); err != nil {
		if errors.Is(err, ErrDuplicate) {
			existing, gerr := s.repo.ObjectByKey(ctx, key)
			return existing, false, gerr
		}
		return Object{}, false, err
	}
	s.changed(o.ID)
	return o, true, nil
}

// PatchIn is the owner's edit of an object.
type PatchIn struct {
	Priority *int      `json:"priority"`
	TaskIDs  *[]string `json:"taskIds"`
}

// Patch changes an object's queue priority or its linked tasks.
func (s *Service) Patch(ctx context.Context, a Actor, ref string, in PatchIn) (Object, error) {
	if a.Agent {
		return Object{}, ErrOwnerOnly
	}
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return Object{}, err
	}
	defer s.lock(o.ID)()
	if o, err = s.repo.Object(ctx, o.ID); err != nil {
		return Object{}, err
	}
	set := bson.M{}
	if in.Priority != nil {
		if *in.Priority < MinObjectPriority || *in.Priority > MaxObjectPriority {
			return Object{}, ErrInvalid{"priority is 1–99, lower goes first"}
		}
		set["priority"] = *in.Priority
		o.Priority = *in.Priority
	}
	if in.TaskIDs != nil {
		ids := cleanIDs(*in.TaskIDs)
		set["task_ids"] = ids
		o.TaskIDs = ids
	}
	if len(set) == 0 {
		return o, nil
	}
	if err := s.repo.UpdateObject(ctx, o.ID, nil, set); err != nil {
		return Object{}, err
	}
	s.changed(o.ID)
	return o, nil
}

// Drop takes an object off the queue: the agent is no longer sent to it and
// cannot write to it. What it wrote stays; Restore puts it back.
func (s *Service) Drop(ctx context.Context, a Actor, ref, reason string) (Object, error) {
	if a.Agent {
		return Object{}, ErrOwnerOnly
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > MaxComment {
		return Object{}, ErrInvalid{"reason is required, at most 5000 bytes"}
	}
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return Object{}, err
	}
	defer s.lock(o.ID)()
	if o, err = s.repo.Object(ctx, o.ID); err != nil {
		return Object{}, err
	}
	if o.Status == StatusDropped || o.Status == StatusAccepted {
		return Object{}, ErrBadStatus
	}
	d := &Drop{Reason: reason, By: a.Email, At: s.now(), From: o.Status}
	if err := s.repo.UpdateObject(ctx, o.ID, []string{o.Status}, bson.M{"status": StatusDropped, "drop": d}); err != nil {
		return Object{}, err
	}
	o.Status, o.Drop = StatusDropped, d
	s.changed(o.ID)
	return o, nil
}

// Restore puts a dropped object back in the status it was dropped from.
func (s *Service) Restore(ctx context.Context, a Actor, ref string) (Object, error) {
	if a.Agent {
		return Object{}, ErrOwnerOnly
	}
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return Object{}, err
	}
	defer s.lock(o.ID)()
	if o, err = s.repo.Object(ctx, o.ID); err != nil {
		return Object{}, err
	}
	if o.Status != StatusDropped {
		return Object{}, ErrBadStatus
	}
	back := StatusQueued
	if o.Drop != nil && o.Drop.From != "" {
		back = o.Drop.From
	}
	if err := s.repo.UpdateObject(ctx, o.ID, []string{StatusDropped}, bson.M{"status": back, "drop": nil}); err != nil {
		return Object{}, err
	}
	o.Status, o.Drop = back, nil
	s.changed(o.ID)
	return o, nil
}

// WriteReportIn is a new version of a stage's report.
type WriteReportIn struct {
	Stage    int    `json:"stage"`
	Markdown string `json:"markdown"`
	RunID    string `json:"runId"`
}

// WriteReport stores a new version of a stage's report. The first report
// starts the study; the conclusions (stage 6) put the object before the
// owner, once every approved check has its verdict.
func (s *Service) WriteReport(ctx context.Context, a Actor, ref string, in WriteReportIn) (Report, Object, error) {
	if !a.Agent {
		return Report{}, Object{}, ErrAgentOnly
	}
	if !slices.Contains(ReportStages, in.Stage) {
		return Report{}, Object{}, ErrInvalid{"stage is one of 0, 1, 2, 3, 4, 6 — stage 5 is the checks"}
	}
	md := strings.TrimSpace(in.Markdown)
	if md == "" || len(md) > MaxMarkdown {
		return Report{}, Object{}, ErrInvalid{"markdown is required, at most 200000 bytes"}
	}
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return Report{}, Object{}, err
	}
	defer s.lock(o.ID)()
	if o, err = s.repo.Object(ctx, o.ID); err != nil {
		return Report{}, Object{}, err
	}
	if o.Status == StatusAccepted || o.Status == StatusDropped {
		return Report{}, Object{}, ErrBadStatus
	}
	var next string
	switch {
	case in.Stage == StageConclusions:
		if o.Status != StatusChecking && o.Status != StatusConclusionsReview {
			return Report{}, Object{}, ErrBadStatus
		}
		n, err := s.repo.CountChecks(ctx, o.ID, CheckApproved)
		if err != nil {
			return Report{}, Object{}, err
		}
		if n > 0 {
			return Report{}, Object{}, ErrChecksPending
		}
		next = StatusConclusionsReview
	case o.Status == StatusQueued:
		next = StatusStudying
	}
	rep, err := s.repo.InsertReport(ctx, Report{
		ID: "AR" + uuid.NewString(), ObjectID: o.ID, Stage: in.Stage, Markdown: md,
		By: a.Email, ByRole: a.Role(), RunID: strings.TrimSpace(in.RunID), At: s.now(),
	})
	if err != nil {
		return Report{}, Object{}, err
	}
	if !slices.Contains(o.StagesDone, in.Stage) {
		o.StagesDone = append(o.StagesDone, in.Stage)
	}
	if next == o.Status {
		next = ""
	}
	if next != "" {
		set := bson.M{"status": next}
		if next == StatusConclusionsReview {
			acc := &Acceptance{State: AcceptancePending}
			set["acceptance"] = acc
			o.Acceptance = acc
		}
		if err := s.repo.UpdateObject(ctx, o.ID, []string{o.Status}, set); err != nil {
			return Report{}, Object{}, err
		}
		o.Status = next
	}
	s.changed(o.ID)
	// A rewrite while the owner is already reading them is not news.
	if next == StatusConclusionsReview {
		obj := o
		s.notifyAsync(ctx, func(ctx context.Context) { s.notify.ConclusionsWritten(ctx, obj) })
	}
	return rep, o, nil
}

// ProposeIn is one hypothesis of the plan.
type ProposeIn struct {
	Hypothesis string `json:"hypothesis"`
	Rationale  string `json:"rationale"`
	Priority   int    `json:"priority"`
}

// ProposeChecks adds hypotheses to the plan and puts it before the owner.
func (s *Service) ProposeChecks(ctx context.Context, a Actor, ref string, in []ProposeIn, runID string) ([]Check, Object, error) {
	if !a.Agent {
		return nil, Object{}, ErrAgentOnly
	}
	if len(in) == 0 || len(in) > MaxChecksPerWrite {
		return nil, Object{}, ErrInvalid{"checks: 1–30 hypotheses"}
	}
	now := s.now()
	checks := make([]Check, len(in))
	for i, p := range in {
		h := strings.TrimSpace(p.Hypothesis)
		if h == "" || len(h) > MaxHypothesis || len(p.Rationale) > MaxRationale {
			return nil, Object{}, ErrInvalid{"every check needs a hypothesis (at most 2000 bytes), rationale at most 10000"}
		}
		if p.Priority != 0 && !ValidCheckPriority(p.Priority) {
			return nil, Object{}, ErrInvalid{"priority is 1 high, 2 normal, 3 low"}
		}
		checks[i] = Check{
			ID: "AC" + uuid.NewString(), Hypothesis: h, Rationale: strings.TrimSpace(p.Rationale),
			AgentPriority: p.Priority, Status: CheckProposed,
			ProposedBy: a.Email, ProposedAt: now, RunID: strings.TrimSpace(runID),
			History: []Event{{At: now, By: a.Email, ByRole: a.Role(), What: CheckProposed}},
		}
	}
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return nil, Object{}, err
	}
	defer s.lock(o.ID)()
	if o, err = s.repo.Object(ctx, o.ID); err != nil {
		return nil, Object{}, err
	}
	switch o.Status {
	case StatusStudying, StatusChecking, StatusPlanReview:
	default:
		return nil, Object{}, ErrBadStatus
	}
	checks, err = s.repo.InsertChecks(ctx, o.ID, checks)
	if err != nil {
		return nil, Object{}, err
	}
	moved := o.Status != StatusPlanReview
	if moved {
		if err := s.repo.UpdateObject(ctx, o.ID, []string{o.Status}, bson.M{"status": StatusPlanReview}); err != nil {
			// Without the move the plan would sit unseen, and a retry would
			// write it twice: take it back.
			ids := make([]string, len(checks))
			for i, c := range checks {
				ids[i] = c.ID
			}
			if derr := s.repo.DeleteChecks(context.WithoutCancel(ctx), ids); derr != nil {
				slog.Error("onec_audit.plan_rollback", "object", o.ID, "err", derr)
			}
			return nil, Object{}, err
		}
		o.Status = StatusPlanReview
	}
	s.changed(o.ID)
	// While the plan is already before the owner, more checks join it quietly.
	if moved {
		obj, n := o, len(checks)
		s.notifyAsync(ctx, func(ctx context.Context) { s.notify.PlanProposed(ctx, obj, n) })
	}
	return checks, o, nil
}

// DecideIn is the owner's decision on a check: approve or reject it, and/or
// set its priority.
type DecideIn struct {
	Status   string `json:"status"`
	Priority *int   `json:"priority"`
}

// Decide records the owner's decision on a check. Once no proposed check is
// left, the plan is settled and the object goes to checking.
func (s *Service) Decide(ctx context.Context, a Actor, checkID string, in DecideIn) (Check, Object, error) {
	if a.Agent {
		return Check{}, Object{}, ErrOwnerOnly
	}
	if in.Status != "" && in.Status != CheckApproved && in.Status != CheckRejected {
		return Check{}, Object{}, ErrInvalid{"status is approved or rejected"}
	}
	if in.Priority != nil && !ValidCheckPriority(*in.Priority) {
		return Check{}, Object{}, ErrInvalid{"priority is 1 high, 2 normal, 3 low"}
	}
	if in.Status == "" && in.Priority == nil {
		return Check{}, Object{}, ErrInvalid{"nothing to decide"}
	}
	c, err := s.lockedCheck(ctx, checkID)
	if err != nil {
		return Check{}, Object{}, err
	}
	defer c.unlock()
	o, err := s.repo.Object(ctx, c.ObjectID)
	if err != nil {
		return Check{}, Object{}, err
	}
	if o.Status != StatusPlanReview && o.Status != StatusChecking {
		return Check{}, Object{}, ErrBadStatus
	}
	now := s.now()
	set := bson.M{}
	var evs []Event
	if in.Status != "" {
		set["status"] = in.Status
		set["decided_by"] = a.Email
		set["decided_at"] = now
		c.Status, c.DecidedBy, c.DecidedAt = in.Status, a.Email, &now
		evs = append(evs, Event{At: now, By: a.Email, ByRole: RoleOwner, What: in.Status})
	}
	if in.Priority != nil {
		set["owner_priority"] = *in.Priority
		c.OwnerPriority = *in.Priority
		evs = append(evs, Event{At: now, By: a.Email, ByRole: RoleOwner, What: "priority", Value: strconv.Itoa(*in.Priority)})
	}
	from := []string{CheckProposed, CheckApproved, CheckRejected}
	if err := s.repo.UpdateCheck(ctx, c.ID, from, set, evs, nil); err != nil {
		return Check{}, Object{}, err
	}
	c.History = append(c.History, evs...)
	ret := c.Check
	if o.Status == StatusPlanReview {
		n, err := s.repo.CountChecks(ctx, o.ID, CheckProposed)
		if err != nil {
			return Check{}, Object{}, err
		}
		if n == 0 {
			if err := s.repo.UpdateObject(ctx, o.ID, []string{StatusPlanReview}, bson.M{"status": StatusChecking}); err != nil {
				return Check{}, Object{}, err
			}
			o.Status = StatusChecking
		}
	}
	s.changed(o.ID)
	return ret, o, nil
}

// CommentCheck adds the owner's remark to a check. The agent reads it as
// written — the web says so next to the field.
func (s *Service) CommentCheck(ctx context.Context, a Actor, checkID, text string) (Check, error) {
	if a.Agent {
		return Check{}, ErrOwnerOnly
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > MaxComment {
		return Check{}, ErrInvalid{"text is required, at most 5000 bytes"}
	}
	c, err := s.lockedCheck(ctx, checkID)
	if err != nil {
		return Check{}, err
	}
	defer c.unlock()
	cm := Comment{ID: "cm" + uuid.NewString(), By: a.Email, ByRole: RoleOwner, At: s.now(), Text: text}
	if err := s.repo.UpdateCheck(ctx, c.ID, nil, nil, nil, &cm); err != nil {
		return Check{}, err
	}
	c.Comments = append(c.Comments, cm)
	s.changed(c.ObjectID)
	return c.Check, nil
}

// VerdictIn is the outcome of a check.
type VerdictIn struct {
	Verdict    string `json:"verdict"`
	Conclusion string `json:"conclusion"`
	TaskID     string `json:"taskId"`
	RunID      string `json:"runId"`
}

// SetVerdict records the outcome of an approved check. A check that already
// has one may be given a new one while the object is in checking; the
// history keeps the old.
func (s *Service) SetVerdict(ctx context.Context, a Actor, checkID string, in VerdictIn) (Check, error) {
	if !a.Agent {
		return Check{}, ErrAgentOnly
	}
	if !slices.Contains(Verdicts, in.Verdict) {
		return Check{}, ErrInvalid{"verdict is one of " + strings.Join(Verdicts, ", ")}
	}
	concl := strings.TrimSpace(in.Conclusion)
	if concl == "" || len(concl) > MaxMarkdown {
		return Check{}, ErrInvalid{"conclusion is required, at most 200000 bytes"}
	}
	c, err := s.lockedCheck(ctx, checkID)
	if err != nil {
		return Check{}, err
	}
	defer c.unlock()
	o, err := s.repo.Object(ctx, c.ObjectID)
	if err != nil {
		return Check{}, err
	}
	if o.Status != StatusChecking || (c.Status != CheckApproved && c.Status != CheckDone) {
		return Check{}, ErrBadStatus
	}
	now := s.now()
	set := bson.M{"status": CheckDone, "verdict": in.Verdict, "conclusion": concl,
		"task_id": strings.TrimSpace(in.TaskID), "verdict_at": now}
	if run := strings.TrimSpace(in.RunID); run != "" {
		set["run_id"] = run
		c.RunID = run
	}
	ev := Event{At: now, By: a.Email, ByRole: a.Role(), What: "verdict", Value: in.Verdict}
	if err := s.repo.UpdateCheck(ctx, c.ID, []string{CheckApproved, CheckDone}, set, []Event{ev}, nil); err != nil {
		return Check{}, err
	}
	c.Status, c.Verdict, c.Conclusion, c.TaskID, c.VerdictAt = CheckDone, in.Verdict, concl, strings.TrimSpace(in.TaskID), &now
	c.History = append(c.History, ev)
	s.changed(o.ID)
	return c.Check, nil
}

// AcceptIn is the owner's answer to the conclusions.
type AcceptIn struct {
	Version int    `json:"version"`
	Accept  bool   `json:"accept"`
	Comment string `json:"comment"`
}

// Accept closes the object, or returns the conclusions to checking with the
// owner's comment, which the agent reads next run.
func (s *Service) Accept(ctx context.Context, a Actor, ref string, in AcceptIn) (Object, error) {
	if a.Agent {
		return Object{}, ErrOwnerOnly
	}
	if in.Version < 1 {
		return Object{}, ErrInvalid{"conclusions version is required"}
	}
	comment := strings.TrimSpace(in.Comment)
	if len(comment) > MaxComment || (!in.Accept && comment == "") {
		return Object{}, ErrInvalid{"returning the conclusions needs a comment, at most 5000 bytes"}
	}
	o, err := s.ResolveObject(ctx, ref)
	if err != nil {
		return Object{}, err
	}
	defer s.lock(o.ID)()
	versions, err := s.repo.Reports(ctx, o.ID, StageConclusions, false)
	if err != nil {
		return Object{}, err
	}
	if len(versions) == 0 || versions[len(versions)-1].Version != in.Version {
		return Object{}, ErrConflict
	}
	now := s.now()
	acc := &Acceptance{State: AcceptanceAccepted, Version: in.Version, By: a.Email, At: &now, Comment: comment}
	next := StatusAccepted
	if !in.Accept {
		acc.State, next = AcceptanceReturned, StatusChecking
	}
	if err := s.repo.UpdateObject(ctx, o.ID, []string{StatusConclusionsReview}, bson.M{"status": next, "acceptance": acc}); err != nil {
		if errors.Is(err, ErrConflict) {
			return Object{}, ErrBadStatus
		}
		return Object{}, err
	}
	o.Status, o.Acceptance = next, acc
	s.changed(o.ID)
	return o, nil
}

// RunIn is a run record as the agent writes it.
type RunIn struct {
	Object     string   `json:"object"`
	Check      string   `json:"check"`
	Step       string   `json:"step"`
	Model      string   `json:"model"`
	TokensIn   int64    `json:"tokensIn"`
	TokensOut  int64    `json:"tokensOut"`
	CostUSD    float64  `json:"costUsd"`
	DurationMs int64    `json:"durationMs"`
	Outcome    string   `json:"outcome"`
	Note       string   `json:"note"`
	Created    []string `json:"created"`
}

// LogRun stores a run record. The object and check, when named, must exist.
func (s *Service) LogRun(ctx context.Context, a Actor, in RunIn) (Run, error) {
	if !a.Agent {
		return Run{}, ErrAgentOnly
	}
	if !slices.Contains([]string{OutcomeOK, OutcomeLimit, OutcomeError}, in.Outcome) {
		return Run{}, ErrInvalid{"outcome is ok, limit or error"}
	}
	step := strings.TrimSpace(in.Step)
	if step == "" || len(step) > 64 || len(in.Model) > 128 || len(in.Note) > MaxComment {
		return Run{}, ErrInvalid{"step is required (at most 64 bytes); model at most 128, note at most 5000"}
	}
	if in.TokensIn < 0 || in.TokensOut < 0 || in.CostUSD < 0 || in.DurationMs < 0 {
		return Run{}, ErrInvalid{"tokens, cost and duration are not negative"}
	}
	run := Run{
		ID: "RN" + uuid.NewString(), At: s.now(), By: a.Email, Step: step,
		Model: strings.TrimSpace(in.Model), TokensIn: in.TokensIn, TokensOut: in.TokensOut,
		CostUSD: in.CostUSD, DurationMs: in.DurationMs, Outcome: in.Outcome,
		Note: strings.TrimSpace(in.Note), Created: cleanIDs(in.Created),
	}
	if in.Object != "" {
		o, err := s.ResolveObject(ctx, in.Object)
		if errors.Is(err, ErrNotFound) {
			return Run{}, ErrInvalid{"object names no object of the queue"}
		} else if err != nil {
			return Run{}, err
		}
		run.ObjectID = o.ID
	}
	if in.Check != "" {
		c, err := s.repo.Check(ctx, strings.TrimSpace(in.Check))
		if errors.Is(err, ErrNotFound) {
			return Run{}, ErrInvalid{"check names no check"}
		} else if err != nil {
			return Run{}, err
		}
		run.CheckID = c.ID
		if run.ObjectID == "" {
			run.ObjectID = c.ObjectID
		}
	}
	if err := s.repo.InsertRun(ctx, run); err != nil {
		return Run{}, err
	}
	if run.ObjectID != "" {
		s.changed(run.ObjectID)
	}
	return run, nil
}

// Runs lists runs newest first, of one object when ref is set.
func (s *Service) Runs(ctx context.Context, ref string, limit int64) ([]Run, error) {
	id := ""
	if ref != "" {
		o, err := s.ResolveObject(ctx, ref)
		if err != nil {
			return nil, err
		}
		id = o.ID
	}
	return s.repo.Runs(ctx, id, limit)
}

// heldCheck is a check read under its object's lock.
type heldCheck struct {
	Check
	unlock func()
}

// lockedCheck takes the lock of a check's object and reads the check again
// under it, so what is returned includes every write before it.
func (s *Service) lockedCheck(ctx context.Context, id string) (heldCheck, error) {
	c, err := s.repo.Check(ctx, id)
	if err != nil {
		return heldCheck{}, err
	}
	unlock := s.lock(c.ObjectID)
	if c, err = s.repo.Check(ctx, id); err != nil {
		unlock()
		return heldCheck{}, err
	}
	return heldCheck{Check: c, unlock: unlock}, nil
}

func trimTo(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = s[:n]
	}
	return strings.ToValidUTF8(s, "")
}

func cleanIDs(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && len(id) <= 128 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
