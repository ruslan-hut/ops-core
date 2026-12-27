package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func callEscalation(t *testing.T, fn http.HandlerFunc, c *httpx.Claims, params map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	rctx := chi.NewRouteContext()
	for k, v := range params {
		rctx.URLParams.Add(k, v)
	}
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), c), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec
}

func errorCode(rec *httptest.ResponseRecorder) string {
	var eb struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &eb)
	return eb.Code
}

// Resolving an escalation records who did it; L1/L2 need a new deadline, whose
// log row carries the resolution's own time — the activity feed folds the two
// into one entry by it. A second resolve is already_resolved.
func TestResolveEscalationRecordsResolver(t *testing.T) {
	repo := testRepo(t)
	bus := &recordingBus{}
	h := NewHandler(repo, bus, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x", Name: "Олена"}
	stranger := &httpx.Claims{Email: "stranger@x", Name: "Хтось"}
	past := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Millisecond)
	insertTask(t, repo, Task{
		ID: "T-resolve", Status: StatusInProgress, Deadline: &past,
		Responsible: []Person{{Email: "doer@x", Name: "Олена"}},
		Escalations: []Escalation{
			{ID: "l2", Level: 2, Initiator: SystemInitiator, InitiatorName: SystemInitiatorName, CreatedAt: past},
			{ID: "l3", Level: 3, Initiator: "chief@x", InitiatorName: "Chief", CreatedAt: past},
		},
	})
	params := func(esc string) map[string]string { return map[string]string{"id": "T-resolve", "escId": esc} }

	if rec := callEscalation(t, h.ResolveEscalation, doer, params("l2"), `{"resolution":"new plan"}`); rec.Code != http.StatusUnprocessableEntity || errorCode(rec) != "missing_deadline" {
		t.Fatalf("L2 without a deadline: %d %s", rec.Code, rec.Body.String())
	}
	stale := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if rec := callEscalation(t, h.ResolveEscalation, doer, params("l2"), `{"resolution":"x","newDeadline":"`+stale+`"}`); errorCode(rec) != "stale_deadline" {
		t.Fatalf("L2 with a past deadline: %d %s", rec.Code, rec.Body.String())
	}
	if rec := callEscalation(t, h.ResolveEscalation, stranger, params("l2"), `{"resolution":"x"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("stranger: %d %s", rec.Code, rec.Body.String())
	}

	next := time.Now().Add(7 * 24 * time.Hour).UTC().Truncate(time.Second)
	rec := callEscalation(t, h.ResolveEscalation, doer, params("l2"), `{"resolution":"new plan","newDeadline":"`+next.Format(time.RFC3339)+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	got, err := repo.Get(context.Background(), "T-resolve")
	if err != nil {
		t.Fatal(err)
	}
	e := escalationByID(t, got, "l2")
	if e.ResolvedAt == nil || e.Resolution != "new plan" || e.ResolvedBy != "doer@x" || e.ResolvedByName != "Олена" {
		t.Fatalf("resolved escalation = %+v", e)
	}
	if got.Deadline == nil || !got.Deadline.Equal(next) {
		t.Errorf("deadline = %v, want %v", got.Deadline, next)
	}
	if n := len(got.DeadlineChanges); n != 1 {
		t.Fatalf("deadline changes = %d", n)
	}
	if ch := got.DeadlineChanges[0]; ch.Via != DeadlineViaEscalation || !ch.At.Equal(*e.ResolvedAt) || ch.By != "doer@x" {
		t.Errorf("deadline change = %+v, resolved at %v", ch, e.ResolvedAt)
	}
	if len(bus.tasks) == 0 || escalationByID(t, bus.tasks[len(bus.tasks)-1], "l2").ResolvedBy != "doer@x" {
		t.Error("the broadcast must carry the resolved escalation")
	}

	if rec := callEscalation(t, h.ResolveEscalation, doer, params("l2"), `{"resolution":"again","newDeadline":"`+next.Format(time.RFC3339)+`"}`); rec.Code != http.StatusConflict || errorCode(rec) != "already_resolved" {
		t.Fatalf("second resolve: %d %s", rec.Code, rec.Body.String())
	}

	// L3 takes the resolution alone and leaves the deadline where it is.
	if rec := callEscalation(t, h.ResolveEscalation, doer, params("l3"), `{"resolution":"access granted"}`); rec.Code != http.StatusOK {
		t.Fatalf("L3: %d %s", rec.Code, rec.Body.String())
	}
	got, _ = repo.Get(context.Background(), "T-resolve")
	if l3 := escalationByID(t, got, "l3"); l3.ResolvedBy != "doer@x" || len(got.DeadlineChanges) != 1 {
		t.Errorf("L3 = %+v, deadline changes %d", l3, len(got.DeadlineChanges))
	}
}

// A hand-raised escalation carries its level, reason and author; a stranger
// can't raise one.
func TestAddEscalation(t *testing.T) {
	repo := testRepo(t)
	bus := &recordingBus{}
	h := NewHandler(repo, bus, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x", Name: "Олена"}
	insertTask(t, repo, Task{ID: "T-escalate", Status: StatusInProgress, Escalations: []Escalation{},
		Responsible: []Person{{Email: "doer@x", Name: "Олена"}}})
	params := map[string]string{"id": "T-escalate"}

	if rec := callEscalation(t, h.AddEscalation, doer, params, `{"level":4,"reason":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("level 4: %d", rec.Code)
	}
	if rec := callEscalation(t, h.AddEscalation, &httpx.Claims{Email: "stranger@x"}, params, `{"level":1,"reason":"x"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("stranger: %d %s", rec.Code, rec.Body.String())
	}
	if rec := callEscalation(t, h.AddEscalation, doer, params, `{"level":2,"reason":"no access to the server"}`); rec.Code != http.StatusCreated {
		t.Fatalf("escalate: %d %s", rec.Code, rec.Body.String())
	}
	got, err := repo.Get(context.Background(), "T-escalate")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Escalations) != 1 {
		t.Fatalf("escalations = %+v", got.Escalations)
	}
	if e := got.Escalations[0]; e.Level != 2 || e.Reason != "no access to the server" || e.Initiator != "doer@x" || e.ResolvedAt != nil {
		t.Errorf("escalation = %+v", e)
	}
	if len(bus.tasks) == 0 {
		t.Error("nothing broadcast")
	}
}
