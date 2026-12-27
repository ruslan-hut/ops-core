package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The whole handover: sent to two people, one accepts, the other sends it
// back, the author sends it again, both accept, and the task is theirs.
func TestAcceptanceRoundTrip(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	author := &httpx.Claims{Email: "boss@x"}
	a := &httpx.Claims{Email: "a@x"}
	b := &httpx.Claims{Email: "b@x"}

	task := Task{
		ID: "A1", Title: "handover", Status: StatusDraft, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}, {Email: "b@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	get := func() Task {
		t.Helper()
		got, err := repo.Get(ctx, "A1")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	expect := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %d, want %d", what, got, want)
		}
	}

	expect("release past acceptance", call(t, h.Move, author, "POST", "A1", `{"status":"awaiting_start"}`), http.StatusForbidden)
	expect("route past acceptance", call(t, h.Move, author, "POST", "A1", `{"status":"in_progress"}`), http.StatusForbidden)
	expect("send", call(t, h.Move, author, "POST", "A1", `{"status":"awaiting_acceptance"}`), http.StatusOK)
	if got := get(); got.Status != StatusAwaitingAcceptance || got.AcceptanceRound() != 1 || len(got.PendingAcceptors()) != 2 {
		t.Fatalf("after send: %s, round %d, pending %v", got.Status, got.AcceptanceRound(), got.PendingAcceptors())
	}

	expect("the author can't accept for them", call(t, h.RespondAcceptance, author, "POST", "A1", `{"decision":"accept"}`), http.StatusForbidden)
	expect("a doer can't take it back", call(t, h.Move, a, "POST", "A1", `{"status":"draft"}`), http.StatusForbidden)
	expect("a doer can't edit it yet", call(t, h.Patch, a, "PATCH", "A1", `{"title":"mine now"}`), http.StatusForbidden)

	expect("a accepts", call(t, h.RespondAcceptance, a, "POST", "A1", `{"decision":"accept"}`), http.StatusOK)
	expect("a accepts again", call(t, h.RespondAcceptance, a, "POST", "A1", `{"decision":"accept"}`), http.StatusForbidden)
	if got := get(); got.Status != StatusAwaitingAcceptance || len(got.PendingAcceptors()) != 1 {
		t.Fatalf("one of two accepted: %s, pending %v", got.Status, got.PendingAcceptors())
	}

	expect("return without a note", call(t, h.RespondAcceptance, b, "POST", "A1", `{"decision":"return","reason":"unclear"}`), http.StatusUnprocessableEntity)
	expect("return with a made-up reason", call(t, h.RespondAcceptance, b, "POST", "A1", `{"decision":"return","reason":"lazy","note":"x"}`), http.StatusUnprocessableEntity)
	expect("b returns", call(t, h.RespondAcceptance, b, "POST", "A1", `{"decision":"return","reason":"missing_data","note":"no access to the server"}`), http.StatusOK)
	got := get()
	if got.Status != StatusDraft || got.AcceptanceReturns != 1 || got.LastReturn() == nil || got.LastReturn().Reason != ReturnMissingData {
		t.Fatalf("after return: %s, returns %d, last %+v", got.Status, got.AcceptanceReturns, got.LastReturn())
	}
	if !got.ReturnedTo("boss@x") {
		t.Errorf("the returned draft is not shown as the author's")
	}

	expect("author edits the draft", call(t, h.Patch, author, "PATCH", "A1", `{"description":"access: ask ops"}`), http.StatusOK)
	expect("resend", call(t, h.Move, author, "POST", "A1", `{"status":"awaiting_acceptance"}`), http.StatusOK)
	if got := get(); got.AcceptanceRound() != 2 || len(got.PendingAcceptors()) != 2 {
		t.Fatalf("a new round waits for everyone again: round %d, pending %v", got.AcceptanceRound(), got.PendingAcceptors())
	}
	expect("a accepts round 2", call(t, h.RespondAcceptance, a, "POST", "A1", `{"decision":"accept"}`), http.StatusOK)
	expect("b accepts round 2", call(t, h.RespondAcceptance, b, "POST", "A1", `{"decision":"accept"}`), http.StatusOK)

	got = get()
	if got.Status != StatusAwaitingStart || got.AcceptedAt == nil {
		t.Fatalf("all accepted: %s, acceptedAt %v", got.Status, got.AcceptedAt)
	}
	last := got.History[len(got.History)-1]
	if last.From != StatusAwaitingAcceptance || last.To != StatusAwaitingStart || last.By != "b@x" {
		t.Errorf("history = %+v", last)
	}
	expect("now it is theirs", call(t, h.Move, a, "POST", "A1", `{"status":"in_progress"}`), http.StatusOK)
	expect("and the author doesn't hand accepted work back", call(t, h.Move, author, "POST", "A1", `{"status":"draft","reason":"mine"}`), http.StatusForbidden)
}

// The author takes a sent task back, and an edit that leaves nobody to wait
// for completes the acceptance.
func TestAcceptanceRecallAndEdit(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	author := &httpx.Claims{Email: "boss@x"}
	a := &httpx.Claims{Email: "a@x"}

	task := Task{
		ID: "A2", Title: "recall", Status: StatusDraft, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}, {Email: "b@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	if got := call(t, h.Move, author, "POST", "A2", `{"status":"awaiting_acceptance"}`); got != http.StatusOK {
		t.Fatalf("send: %d", got)
	}
	if got := call(t, h.Move, author, "POST", "A2", `{"status":"draft"}`); got != http.StatusOK {
		t.Fatalf("recall: %d", got)
	}
	got, _ := repo.Get(ctx, "A2")
	if got.Status != StatusDraft || got.Acceptance[len(got.Acceptance)-1].Kind != AcceptanceRecalled || got.AcceptanceReturns != 0 {
		t.Fatalf("after recall: %s, %+v, returns %d", got.Status, got.Acceptance, got.AcceptanceReturns)
	}

	if got := call(t, h.Move, author, "POST", "A2", `{"status":"awaiting_acceptance"}`); got != http.StatusOK {
		t.Fatalf("send again: %d", got)
	}
	if got := call(t, h.RespondAcceptance, a, "POST", "A2", `{"decision":"accept"}`); got != http.StatusOK {
		t.Fatalf("a accepts: %d", got)
	}
	// b is dropped: a, who has accepted, is all that is left to wait for.
	if got := call(t, h.Patch, author, "PATCH", "A2", `{"responsible":[{"email":"a@x"}]}`); got != http.StatusOK {
		t.Fatalf("drop b: %d", got)
	}
	if got, _ := repo.Get(ctx, "A2"); got.Status != StatusAwaitingStart {
		t.Errorf("nobody left to wait for, still %s", got.Status)
	}
}

// A task only its author does skips acceptance, as releases always have.
func TestNoAcceptanceForOwnWork(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	me := &httpx.Claims{Email: "me@x"}

	task := Task{
		ID: "A3", Title: "own", Status: StatusDraft, CreatedBy: "me@x",
		Responsible: []Person{{Email: "me@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	if got := call(t, h.Move, me, "POST", "A3", `{"status":"awaiting_acceptance"}`); got != http.StatusForbidden {
		t.Errorf("nobody to accept it, yet sent: %d", got)
	}
	if got := call(t, h.Move, me, "POST", "A3", `{"status":"awaiting_start"}`); got != http.StatusOK {
		t.Errorf("own release: %d", got)
	}
}

// A decision is taken on the round its maker read: after a return and a resend
// it no longer lands.
func TestAcceptanceStaleRoundRefused(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	task := Task{
		ID: "A4", Title: "rounds", Status: StatusAwaitingAcceptance, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}, {Email: "b@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
		Acceptance: []AcceptanceEvent{
			{Kind: AcceptanceSent, Round: 1, By: "boss@x", At: now},
			{Kind: AcceptanceReturned, Round: 1, By: "b@x", At: now, Reason: ReturnUnclear},
			{Kind: AcceptanceSent, Round: 2, By: "boss@x", At: now},
		},
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	cond := func(round int) bson.M {
		return bson.M{"status": StatusAwaitingAcceptance, "acceptance": inRound(round)}
	}
	noop := bson.M{"$set": bson.M{"title": "rounds"}}
	if ok, err := repo.UpdateWhere(ctx, "A4", cond(1), noop); err != nil || ok {
		t.Errorf("a round-1 decision landed in round 2: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.UpdateWhere(ctx, "A4", cond(2), noop); err != nil || !ok {
		t.Errorf("the current round refused: ok=%v err=%v", ok, err)
	}
}

// The last acceptance does not carry the task past someone named after it
// computed who was left; and a task left with nobody to wait for is finished by
// the next decision call instead of staying stuck.
func TestAcceptanceCompletionGuards(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	a := &httpx.Claims{Email: "a@x"}

	task := Task{
		ID: "A5", Title: "race", Status: StatusAwaitingAcceptance, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
		Acceptance: []AcceptanceEvent{
			{Kind: AcceptanceSent, Round: 1, By: "boss@x", At: now},
			{Kind: AcceptanceAccepted, Round: 1, By: "a@x", At: now},
		},
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	stale, _ := repo.Get(ctx, "A5")
	// The author names D before the completion lands.
	if err := repo.Update(ctx, "A5", bson.M{"responsible": []Person{{Email: "a@x"}, {Email: "d@x"}}, "updated_at": now.Add(time.Second)}, nil); err != nil {
		t.Fatal(err)
	}
	got, moved, err := h.completeAcceptance(ctx, stale, a)
	if err != nil || moved || got.Status != StatusAwaitingAcceptance {
		t.Fatalf("completed past d@x: moved=%v status=%s err=%v", moved, got.Status, err)
	}

	// Dropped again behind the handler's back: nobody to wait for.
	if err := repo.Update(ctx, "A5", bson.M{"responsible": []Person{{Email: "a@x"}}, "updated_at": now.Add(2 * time.Second)}, nil); err != nil {
		t.Fatal(err)
	}
	// Someone the task is hidden from learns nothing about it, and finishes nothing.
	if code := call(t, h.RespondAcceptance, &httpx.Claims{Email: "x@y"}, "POST", "A5", `{"decision":"accept"}`); code != http.StatusNotFound {
		t.Fatalf("outsider: %d, want 404", code)
	}
	if code := call(t, h.RespondAcceptance, a, "POST", "A5", `{"decision":"accept"}`); code != http.StatusOK {
		t.Fatalf("stuck task not finished: %d", code)
	}
	if got, _ := repo.Get(ctx, "A5"); got.Status != StatusAwaitingStart {
		t.Errorf("status = %s, want awaiting_start", got.Status)
	}
}

// Once accepted, who does the task is settled: only an admin changes it.
func TestResponsibleLockedAfterAcceptance(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	doer := &httpx.Claims{Email: "a@x"}
	chief := &httpx.Claims{Email: "chief@x", Scope: []string{"u1"}}
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}

	task := Task{
		ID: "A6", Title: "locked", Status: StatusInProgress, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		claims *httpx.Claims
		body   string
		want   int
	}{
		{"the doer can't hand it on", doer, `{"responsible":[{"email":"b@x"}]}`, http.StatusForbidden},
		{"nor add a colleague", doer, `{"responsible":[{"email":"a@x"},{"email":"b@x"}]}`, http.StatusForbidden},
		{"nor the chief", chief, `{"responsible":[{"email":"b@x"}]}`, http.StatusForbidden},
		{"the same list saved back is no change", doer, `{"title":"locked","responsible":[{"email":"A@x"}]}`, http.StatusOK},
		{"an admin can", admin, `{"responsible":[{"email":"b@x"}]}`, http.StatusOK},
	} {
		if got := call(t, h.Patch, c.claims, "PATCH", "A6", c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if got, _ := repo.Get(ctx, "A6"); len(got.Responsible) != 1 || got.Responsible[0].Email != "b@x" {
		t.Errorf("responsible = %+v", got.Responsible)
	}
}

// An edit in substance after someone accepted starts the round over: they
// accepted a task that no longer exists. An edit before anyone accepted, or one
// that changes nothing they agreed to, does not.
func TestAcceptanceReopenedByEdit(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	author := &httpx.Claims{Email: "boss@x"}
	a := &httpx.Claims{Email: "a@x"}

	task := Task{
		ID: "A7", Title: "edit", Status: StatusDraft, CreatedBy: "boss@x", Priority: PriorityMedium,
		Responsible: []Person{{Email: "a@x"}, {Email: "b@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	expect := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %d, want %d", what, got, want)
		}
	}
	round := func() int { got, _ := repo.Get(ctx, "A7"); return got.AcceptanceRound() }

	expect("send", call(t, h.Move, author, "POST", "A7", `{"status":"awaiting_acceptance"}`), http.StatusOK)
	expect("edit before anyone accepted", call(t, h.Patch, author, "PATCH", "A7", `{"why":"because"}`), http.StatusOK)
	if r := round(); r != 1 {
		t.Fatalf("nobody had accepted, yet round %d", r)
	}
	expect("a accepts", call(t, h.RespondAcceptance, a, "POST", "A7", `{"decision":"accept"}`), http.StatusOK)
	expect("a tag is not the task they took", call(t, h.Patch, author, "PATCH", "A7", `{"tags":["x"]}`), http.StatusOK)
	expect("the same title saved back", call(t, h.Patch, author, "PATCH", "A7", `{"title":"edit"}`), http.StatusOK)
	if r := round(); r != 1 {
		t.Fatalf("no change in substance, yet round %d", r)
	}

	expect("the author changes what done means", call(t, h.Patch, author, "PATCH", "A7", `{"successCriteria":"all of it","priority":"high"}`), http.StatusOK)
	got, _ := repo.Get(ctx, "A7")
	if got.AcceptanceRound() != 2 || got.Status != StatusAwaitingAcceptance {
		t.Fatalf("after the edit: round %d, %s", got.AcceptanceRound(), got.Status)
	}
	sent, _ := got.roundSent()
	if sent.By != "boss@x" || strings.Join(sent.Edited, ",") != "successCriteria,priority" {
		t.Errorf("new round = %+v", sent)
	}
	if p := got.PendingAcceptors(); len(p) != 2 {
		t.Errorf("a's acceptance should be void: pending %v", p)
	}
	expect("a accepts the new version", call(t, h.RespondAcceptance, a, "POST", "A7", `{"decision":"accept"}`), http.StatusOK)
}

// Anyone puts a task on anyone: it is filed under the doer's unit, waits for
// them, and their own chief manages it — the author's department is not
// involved.
func TestTaskAcrossDepartments(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil).
		WithOrgTree(fakeOrgTree{orgWithHeads{
			units: map[string]string{"a1@x": "UA", "b1@x": "UB"},
			heads: map[string]string{"chiefb@x": "UB"},
			known: map[string]bool{"UA": true, "UB": true},
		}})
	ctx := context.Background()
	a1 := &httpx.Claims{Email: "a1@x", UnitID: "UA", Dept: []string{"UA"}}
	b1 := &httpx.Claims{Email: "b1@x", UnitID: "UB", Dept: []string{"UB"}}
	chiefB := &httpx.Claims{Email: "chiefb@x", Scope: []string{"UB"}}
	deadline := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(
		`{"title":"from marketing to the warehouse","deadline":"`+deadline+`","responsible":[{"email":"b1@x"}]}`))
	h.Create(rec, req.WithContext(httpx.WithClaims(req.Context(), a1)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create across departments: %d %s", rec.Code, rec.Body.String())
	}
	var made Task
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	if made.UnitID != "UB" {
		t.Errorf("unit = %q, want the doer's UB", made.UnitID)
	}
	if got := call(t, h.Move, a1, "POST", made.ID, `{"status":"awaiting_acceptance"}`); got != http.StatusOK {
		t.Fatalf("send: %d", got)
	}
	got, _ := repo.Get(ctx, made.ID)
	if !CanAccept(b1, got) {
		t.Errorf("the doer can't decide on it")
	}
	if !auth.CanManageTask(chiefB, taskZone(got)) {
		t.Errorf("the doer's chief doesn't manage the work filed in their unit")
	}
	if got := call(t, h.RespondAcceptance, b1, "POST", made.ID, `{"decision":"return","reason":"not_mine","note":"it is purchasing's"}`); got != http.StatusOK {
		t.Errorf("not mine: %d", got)
	}
}
