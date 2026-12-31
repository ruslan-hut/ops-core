package onecaudit

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/mongox"
)

// testService needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run.
// It works in a uniquely named database, with the production indexes, and
// drops it afterwards.
func testService(t *testing.T, n Notifier) *Service {
	t.Helper()
	return NewService(NewRepo(testDB(t)), nil, n)
}

func testDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("onecaudit_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	if err := mongox.EnsureIndexes(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

type recNotifier struct {
	mu          sync.Mutex
	plans       []string
	conclusions []string
	done        chan struct{}
}

func (r *recNotifier) PlanProposed(_ context.Context, o Object, _ int) {
	r.mu.Lock()
	r.plans = append(r.plans, o.Key)
	r.mu.Unlock()
	r.done <- struct{}{}
}

func (r *recNotifier) ConclusionsWritten(_ context.Context, o Object) {
	r.mu.Lock()
	r.conclusions = append(r.conclusions, o.Key)
	r.mu.Unlock()
	r.done <- struct{}{}
}

// Only data-holding types go in the queue, for the owner and the agent alike.
func TestEnqueueType(t *testing.T) {
	s := testService(t, nil)
	ctx := context.Background()
	for _, a := range []Actor{{Email: "owner@x"}, {Email: "agent@x", Agent: true}} {
		for _, typ := range []string{"DocumentJournal", "CommonModule", "Report", "Enum", "Constant"} {
			if _, _, err := s.Enqueue(ctx, a, EnqueueIn{Type: typ, Name: "ПриходнаяНакладная"}); !isInvalid(err) {
				t.Errorf("%s by %s: %v", typ, a.Email, err)
			}
		}
	}
	for _, typ := range AuditTypes {
		if _, created, err := s.Enqueue(ctx, Actor{Email: "owner@x"}, EnqueueIn{Type: typ, Name: "X"}); err != nil || !created {
			t.Errorf("%s: %v %v", typ, created, err)
		}
	}
}

// The owner drops an object mid-study: the agent is no longer sent to it,
// cannot write to it or enqueue it back; restoring puts it where it was.
func TestDropRestore(t *testing.T) {
	s := testService(t, nil)
	ctx := context.Background()
	agent := Actor{Email: "hermes-auditor@x", Agent: true}
	owner := Actor{Email: "owner@x"}

	o, _, err := s.Enqueue(ctx, owner, EnqueueIn{Type: "Document", Name: "ПриходнаяНакладная", Priority: 1})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.Enqueue(ctx, owner, EnqueueIn{Type: "Catalog", Name: "Склады"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 0, Markdown: "# 0"}); err != nil {
		t.Fatal(err)
	}
	if _, next, _ := s.Queue(ctx); next.ObjectID != o.ID {
		t.Fatalf("before drop: %+v", next)
	}

	if _, err := s.Drop(ctx, agent, o.ID, "журнал"); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("agent drop: %v", err)
	}
	if _, err := s.Drop(ctx, owner, o.ID, " "); !isInvalid(err) {
		t.Errorf("no reason: %v", err)
	}
	d, err := s.Drop(ctx, owner, o.Key, "не тот объект")
	if err != nil || d.Status != StatusDropped || d.Drop == nil || d.Drop.From != StatusStudying || d.Drop.By != owner.Email {
		t.Fatalf("drop: %+v %v", d, err)
	}
	if _, err := s.Drop(ctx, owner, o.ID, "again"); !errors.Is(err, ErrBadStatus) {
		t.Errorf("drop twice: %v", err)
	}

	rows, next, err := s.Queue(ctx)
	if err != nil || next.Kind != "stage0" || next.ObjectID != other.ID {
		t.Fatalf("next after drop: %+v %v", next, err)
	}
	if last := rows[len(rows)-1]; last.ID != o.ID || last.Drop == nil || last.Drop.Reason != "не тот объект" {
		t.Errorf("dropped is not last: %+v", last)
	}
	if _, _, err := s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 1, Markdown: "# 1"}); !errors.Is(err, ErrBadStatus) {
		t.Errorf("report on dropped: %v", err)
	}
	again, created, err := s.Enqueue(ctx, agent, EnqueueIn{Type: "Document", Name: "ПриходнаяНакладная"})
	if err != nil || created || again.ID != o.ID || again.Status != StatusDropped {
		t.Errorf("enqueue dropped: %+v %v %v", again, created, err)
	}
	if card, err := s.Card(ctx, o.ID); err != nil || len(card.Reports) != 1 {
		t.Errorf("reports kept: %d %v", len(card.Reports), err)
	}

	if _, err := s.Restore(ctx, agent, o.ID); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("agent restore: %v", err)
	}
	if _, err := s.Restore(ctx, owner, other.ID); !errors.Is(err, ErrBadStatus) {
		t.Errorf("restore not dropped: %v", err)
	}
	back, err := s.Restore(ctx, owner, o.ID)
	if err != nil || back.Status != StatusStudying || back.Drop != nil {
		t.Fatalf("restore: %+v %v", back, err)
	}
	if stored, _ := s.repo.Object(ctx, o.ID); stored.Status != StatusStudying || stored.Drop != nil {
		t.Errorf("stored: %+v", stored)
	}
	if _, next, _ := s.Queue(ctx); next.Kind != "stage1" || next.ObjectID != o.ID {
		t.Errorf("next after restore: %+v", next)
	}
}

// The whole cycle: queue → stages 0–3 → plan → owner's decisions → checks →
// conclusions → returned → accepted, with every refusal on the way.
func TestCycle(t *testing.T) {
	n := &recNotifier{done: make(chan struct{}, 4)}
	s := testService(t, n)
	ctx := context.Background()
	agent := Actor{Email: "hermes-auditor@x", Agent: true}
	owner := Actor{Email: "owner@x"}

	o, created, err := s.Enqueue(ctx, owner, EnqueueIn{Type: "Document", Name: "ПриходнаяНакладная"})
	if err != nil || !created || o.Status != StatusQueued || o.Origin.Kind != OriginOwner || o.Priority != DefaultObjectPriority {
		t.Fatalf("enqueue: %+v %v %v", o, created, err)
	}
	again, created, err := s.Enqueue(ctx, agent, EnqueueIn{Type: "Document", Name: "ПриходнаяНакладная"})
	if err != nil || created || again.ID != o.ID {
		t.Fatalf("enqueue again: %+v %v %v", again, created, err)
	}
	if _, _, err := s.Enqueue(ctx, agent, EnqueueIn{Type: "Doc", Name: "X"}); !isInvalid(err) {
		t.Errorf("bad type: %v", err)
	}
	found, _, err := s.Enqueue(ctx, agent, EnqueueIn{Type: "Catalog", Name: "Контрагенты", FromObject: o.Key, Reason: "реквизит"})
	if err != nil || found.Origin.Kind != OriginFound || found.Origin.FromObject != o.ID {
		t.Fatalf("found: %+v %v", found, err)
	}

	_, next, _ := s.Queue(ctx)
	if next.Kind != "stage0" || next.ObjectID != o.ID {
		t.Fatalf("next = %+v", next)
	}

	// Stage 6 is refused before checking; stage 5 is not a report.
	if _, _, err := s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 6, Markdown: "x"}); !errors.Is(err, ErrBadStatus) {
		t.Errorf("early conclusions: %v", err)
	}
	if _, _, err := s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 5, Markdown: "x"}); !isInvalid(err) {
		t.Errorf("stage 5: %v", err)
	}
	for stage := 0; stage <= 3; stage++ {
		rep, obj, err := s.WriteReport(ctx, agent, o.Key, WriteReportIn{Stage: stage, Markdown: "# этап"})
		if err != nil || rep.Version != 1 || obj.Status != StatusStudying || rep.ByRole != RoleAgent {
			t.Fatalf("stage %d: %+v %+v %v", stage, rep, obj, err)
		}
	}
	// A re-run is a new version; the old one stays.
	rep, _, err := s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 0, Markdown: "# этап v2"})
	if err != nil || rep.Version != 2 {
		t.Fatalf("v2: %+v %v", rep, err)
	}
	vs, _ := s.StageVersions(ctx, o.ID, 0)
	if len(vs) != 2 || vs[0].Markdown != "# этап" {
		t.Errorf("versions: %+v", vs)
	}
	if _, next, _ = s.Queue(ctx); next.Kind != "stage4" {
		t.Errorf("next after 0-3 = %+v", next)
	}

	checks, obj, err := s.ProposeChecks(ctx, agent, o.ID, []ProposeIn{
		{Hypothesis: "h1", Priority: 1}, {Hypothesis: "h2"}, {Hypothesis: "h3"},
	}, "")
	if err != nil || len(checks) != 3 || checks[2].N != 3 || obj.Status != StatusPlanReview {
		t.Fatalf("propose: %+v %+v %v", checks, obj, err)
	}
	<-n.done
	// While the plan waits, the agent studies the next object.
	if _, next, _ = s.Queue(ctx); next.ObjectID != found.ID || next.Kind != "stage0" {
		t.Errorf("next while plan waits = %+v", next)
	}

	// The agent cannot take the owner's decisions; verdicts wait for checking.
	if _, _, err := s.Decide(ctx, agent, checks[0].ID, DecideIn{Status: CheckApproved}); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("agent decides: %v", err)
	}
	if _, err := s.SetVerdict(ctx, agent, checks[0].ID, VerdictIn{Verdict: VerdictDeadCode, Conclusion: "c"}); !errors.Is(err, ErrBadStatus) {
		t.Errorf("verdict before checking: %v", err)
	}
	high := CheckPriorityHigh
	if _, obj, err = s.Decide(ctx, owner, checks[1].ID, DecideIn{Status: CheckApproved, Priority: &high}); err != nil || obj.Status != StatusPlanReview {
		t.Fatalf("decide 1: %+v %v", obj, err)
	}
	if _, obj, err = s.Decide(ctx, owner, checks[0].ID, DecideIn{Status: CheckApproved}); err != nil || obj.Status != StatusPlanReview {
		t.Fatalf("decide 2: %+v %v", obj, err)
	}
	c3, obj, err := s.Decide(ctx, owner, checks[2].ID, DecideIn{Status: CheckRejected})
	if err != nil || obj.Status != StatusChecking || c3.DecidedBy != owner.Email {
		t.Fatalf("decide 3: %+v %+v %v", c3, obj, err)
	}
	c2, err := s.CommentCheck(ctx, owner, checks[1].ID, "смотри Catalog.Склады:8f1c2d3e-0000-4000-8000-00000000000a")
	if err != nil || len(c2.Comments) != 1 || c2.Comments[0].ByRole != RoleOwner {
		t.Fatalf("comment: %+v %v", c2, err)
	}

	// The owner's high priority goes first.
	if _, next, _ = s.Queue(ctx); next.Kind != StepCheck || next.CheckID != checks[1].ID {
		t.Errorf("next check = %+v", next)
	}
	if _, err := s.SetVerdict(ctx, agent, checks[2].ID, VerdictIn{Verdict: VerdictDeadCode, Conclusion: "c"}); !errors.Is(err, ErrBadStatus) {
		t.Errorf("verdict on a rejected check: %v", err)
	}
	// The agent's work is the agent's: an owner can't write it and then accept it.
	if _, err := s.SetVerdict(ctx, owner, checks[1].ID, VerdictIn{Verdict: VerdictDeadCode, Conclusion: "c"}); !errors.Is(err, ErrAgentOnly) {
		t.Errorf("owner verdict: %v", err)
	}
	if _, _, err := s.WriteReport(ctx, owner, o.ID, WriteReportIn{Stage: 1, Markdown: "x"}); !errors.Is(err, ErrAgentOnly) {
		t.Errorf("owner report: %v", err)
	}
	if _, _, err := s.ProposeChecks(ctx, owner, o.ID, []ProposeIn{{Hypothesis: "h"}}, ""); !errors.Is(err, ErrAgentOnly) {
		t.Errorf("owner plan: %v", err)
	}
	if _, err := s.LogRun(ctx, owner, RunIn{Step: "x", Outcome: OutcomeOK}); !errors.Is(err, ErrAgentOnly) {
		t.Errorf("owner run: %v", err)
	}
	if _, err := s.SetVerdict(ctx, agent, checks[1].ID, VerdictIn{Verdict: "nope", Conclusion: "c"}); !isInvalid(err) {
		t.Errorf("bad verdict: %v", err)
	}
	if _, err := s.SetVerdict(ctx, agent, checks[1].ID, VerdictIn{Verdict: VerdictLogicError, Conclusion: "Модуль:12", TaskID: "T1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 6, Markdown: "выводы"}); !errors.Is(err, ErrChecksPending) {
		t.Errorf("conclusions with a check left: %v", err)
	}
	if _, err := s.SetVerdict(ctx, agent, checks[0].ID, VerdictIn{Verdict: VerdictUserError, Conclusion: "c"}); err != nil {
		t.Fatal(err)
	}
	if _, next, _ = s.Queue(ctx); next.Kind != StepConclusions || next.ObjectID != o.ID {
		t.Errorf("next = %+v", next)
	}
	_, obj, err = s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 6, Markdown: "выводы"})
	if err != nil || obj.Status != StatusConclusionsReview || obj.Acceptance.State != AcceptancePending {
		t.Fatalf("conclusions: %+v %v", obj, err)
	}
	<-n.done

	if _, err := s.Accept(ctx, agent, o.ID, AcceptIn{Accept: true}); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("agent accepts: %v", err)
	}
	if _, err := s.Accept(ctx, owner, o.ID, AcceptIn{Version: 1}); !isInvalid(err) {
		t.Errorf("return without a comment: %v", err)
	}
	obj, err = s.Accept(ctx, owner, o.ID, AcceptIn{Version: 1, Comment: "уточни вывод 2"})
	if err != nil || obj.Status != StatusChecking || obj.Acceptance.State != AcceptanceReturned {
		t.Fatalf("return: %+v %v", obj, err)
	}
	if _, obj, err = s.WriteReport(ctx, agent, o.ID, WriteReportIn{Stage: 6, Markdown: "выводы v2"}); err != nil || obj.Status != StatusConclusionsReview {
		t.Fatalf("conclusions v2: %+v %v", obj, err)
	}
	<-n.done
	if _, err := s.Accept(ctx, owner, o.ID, AcceptIn{Accept: true}); !isInvalid(err) {
		t.Errorf("missing version: %v", err)
	}
	for _, accept := range []bool{true, false} {
		if _, err := s.Accept(ctx, owner, o.ID, AcceptIn{Version: 1, Accept: accept, Comment: "old"}); !errors.Is(err, ErrConflict) {
			t.Errorf("stale decision: %v", err)
		}
	}
	if obj, err = s.Accept(ctx, owner, o.ID, AcceptIn{Version: 2, Accept: true}); err != nil || obj.Status != StatusAccepted || obj.Acceptance.Version != 2 {
		t.Fatalf("accept: %+v %v", obj, err)
	}
	if _, err := s.Accept(ctx, owner, o.ID, AcceptIn{Version: 2, Accept: true}); !errors.Is(err, ErrBadStatus) {
		t.Errorf("accept twice: %v", err)
	}

	run, err := s.LogRun(ctx, agent, RunIn{Check: checks[0].ID, Step: "check", Model: "claude-opus-5-5", TokensIn: 10, CostUSD: 0.5, Outcome: OutcomeOK, Created: []string{checks[0].ID}})
	if err != nil || run.ObjectID != o.ID {
		t.Fatalf("run: %+v %v", run, err)
	}
	if _, err := s.LogRun(ctx, agent, RunIn{Step: "x", Outcome: "fine"}); !isInvalid(err) {
		t.Errorf("bad outcome: %v", err)
	}

	card, err := s.Card(ctx, o.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(card.Reports) != 5 || len(card.Versions) != 7 || len(card.Checks) != 3 || len(card.Runs) != 1 {
		t.Errorf("card: reports=%d versions=%d checks=%d runs=%d", len(card.Reports), len(card.Versions), len(card.Checks), len(card.Runs))
	}
	if card.Reports[0].Version != 2 || card.Reports[4].Markdown != "выводы v2" {
		t.Errorf("latest: %+v", card.Reports)
	}
	if n.plans[0] != o.Key || len(n.conclusions) != 2 {
		t.Errorf("notified: %v %v", n.plans, n.conclusions)
	}
	rows, _, _ := s.Queue(ctx)
	if rows[0].Status == StatusAccepted || rows[len(rows)-1].ID != o.ID || rows[len(rows)-1].Checks[CheckDone] != 2 {
		t.Errorf("queue order: %+v", rows)
	}
}

// Writers racing on one stage get versions 1…n, never a clash.
func TestReportVersionsRace(t *testing.T) {
	s := testService(t, nil)
	ctx := context.Background()
	a := Actor{Email: "a@x", Agent: true}
	o, _, err := s.Enqueue(ctx, a, EnqueueIn{Type: "Catalog", Name: "Склады"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.WriteReport(ctx, a, o.ID, WriteReportIn{Stage: 1, Markdown: "x"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	vs, _ := s.repo.Reports(ctx, o.ID, 1, false)
	for i, v := range vs {
		if v.Version != i+1 {
			t.Errorf("versions = %+v", vs)
			break
		}
	}
}

// Writers racing past the service's lock (another process) still get
// versions 1…n: the unique index and the retry in InsertReport hold it.
func TestRepoReportVersionsRace(t *testing.T) {
	s := testService(t, nil)
	ctx := context.Background()
	o, _, err := s.Enqueue(ctx, Actor{Email: "a@x", Agent: true}, EnqueueIn{Type: "Catalog", Name: "Склады"})
	if err != nil {
		t.Fatal(err)
	}
	const writers = 5
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.repo.InsertReport(ctx, Report{ID: "AR" + uuid.NewString(), ObjectID: o.ID, Stage: 2, Markdown: "x", At: time.Now()})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	vs, _ := s.repo.Reports(ctx, o.ID, 2, false)
	if len(vs) != writers {
		t.Fatalf("versions = %+v", vs)
	}
	for i, v := range vs {
		if v.Version != i+1 {
			t.Errorf("versions = %+v", vs)
			break
		}
	}
}

// A plan that fails half-way leaves nothing behind: a retry must not write it twice.
func TestInsertChecksAllOrNothing(t *testing.T) {
	s := testService(t, nil)
	ctx := context.Background()
	id := "AC" + uuid.NewString()
	if _, err := s.repo.InsertChecks(ctx, "AOx", []Check{{ID: id, Hypothesis: "h"}}); err != nil {
		t.Fatal(err)
	}
	// The second check reuses an id that exists: the first one of the batch
	// goes in, the second fails.
	_, err := s.repo.InsertChecks(ctx, "AOy", []Check{{ID: "AC" + uuid.NewString(), Hypothesis: "a"}, {ID: id, Hypothesis: "b"}})
	if err == nil {
		t.Fatal("want an error")
	}
	if left, _ := s.repo.Checks(ctx, "AOy"); len(left) != 0 {
		t.Errorf("left behind: %+v", left)
	}
}

func isInvalid(err error) bool {
	var inv ErrInvalid
	return errors.As(err, &inv)
}
