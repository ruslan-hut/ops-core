package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/onecaudit"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// The agent's whole cycle over MCP against the real section gate and
// handlers: an agent's account the rule names walks object → reports →
// plan; the owner's decision in the web is what its next read shows; a
// verdict and a run land. An account the rule does not name gets nothing.
// A disposable MongoDB, set OPSCORE_TEST_MONGO_URI to run.
func TestMCPOneCAuditCycle(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("mcponecaudit_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	secs := sections.NewService(sections.NewRepo(db), nil)
	if _, err := secs.Set(ctx, sections.OneCAudit, nil, []string{"u-agent", "u-owner"}, "admin@x"); err != nil {
		t.Fatal(err)
	}
	svc := onecaudit.NewService(onecaudit.NewRepo(db), nil, nil)
	h := onecaudit.NewHandler(svc, onecaudit.NewCachedResolver(nil))
	tools := mcpserver.NewTools(wikigraph.NewService(nil, nil, nil, nil, nil, nil, nil, ""), "https://ops.test").
		WithAudit(newMCPOneCAudit(h, secs), func(c *httpx.Claims) bool { return secs.Allowed(c, sections.OneCAudit) })

	agent := httpx.WithClaims(ctx, &httpx.Claims{UserID: "u-agent", Email: "hermes-auditor@x", SystemRole: auth.SysAgent})
	outsider := httpx.WithClaims(ctx, &httpx.Claims{UserID: "u-x", Email: "x@x", SystemRole: auth.SysAgent})
	call := func(c context.Context, name string, args any) mcpserver.Envelope {
		t.Helper()
		raw, _ := json.Marshal(args)
		e := tools.Call(c, name, raw)
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), "@") {
			t.Errorf("%s leaks an address: %s", name, b)
		}
		return e
	}
	must := func(e mcpserver.Envelope) mcpserver.Envelope {
		t.Helper()
		if e.Error != "" {
			t.Fatalf("%s: %s %s", e.Key, e.Error, e.Hint)
		}
		return e
	}

	if e := call(outsider, "audit_queue", nil); e.Error != mcpserver.ErrForbidden {
		t.Errorf("outsider: %q", e.Error)
	}

	must(call(agent, "audit_enqueue", map[string]any{"type": "Document", "name": "ПриходнаяНакладная"}))
	if e := must(call(agent, "audit_queue", nil)); e.Meta["nextStep"] != "stage0" {
		t.Fatalf("next = %v", e.Meta)
	}
	for stage := 0; stage <= 4; stage++ {
		must(call(agent, "audit_write_report", map[string]any{"object": "Document.ПриходнаяНакладная", "stage": stage,
			"markdown": "Поставщик Catalog.Контрагенты:8f1c2d3e-0000-4000-8000-00000000000a"}))
	}
	e := must(call(agent, "audit_propose_checks", map[string]any{"object": "Document.ПриходнаяНакладная",
		"checks": []map[string]any{{"hypothesis": "склад не заполняется при вводе на основании"}, {"hypothesis": "h2"}}}))
	if e.Meta["status"] != onecaudit.StatusPlanReview || len(e.List) != 2 {
		t.Fatalf("propose: %+v", e)
	}
	checkID := e.List[0]["id"].(string)
	other := e.List[1]["id"].(string)

	// The owner decides in the web (the same handlers, as a person).
	owner := onecaudit.Actor{Email: "owner@x"}
	high := 1
	if _, _, err := svc.Decide(ctx, owner, checkID, onecaudit.DecideIn{Status: onecaudit.CheckApproved, Priority: &high}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Decide(ctx, owner, other, onecaudit.DecideIn{Status: onecaudit.CheckRejected}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CommentCheck(ctx, owner, checkID, "начни с документов ноября"); err != nil {
		t.Fatal(err)
	}
	// The agent cannot take that decision itself.
	raw, _ := json.Marshal(onecaudit.DecideIn{Status: onecaudit.CheckApproved})
	if _, err := newMCPOneCAudit(h, secs).Do(agent, &httpx.Claims{UserID: "u-agent", Email: "hermes-auditor@x", SystemRole: auth.SysAgent},
		"POST", "/onec-audit/checks/"+other+"/decision", json.RawMessage(raw)); err == nil {
		t.Error("an agent's account decided a check")
	}

	if e := must(call(agent, "audit_queue", nil)); e.Meta["nextStep"] != onecaudit.StepCheck || e.Meta["nextCheck"] != checkID {
		t.Fatalf("next after the owner = %v", e.Meta)
	}
	obj := must(call(agent, "audit_get_object", map[string]any{"object": "Document.ПриходнаяНакладная"}))
	var seen bool
	for _, row := range obj.List {
		if row["id"] == checkID {
			cms, _ := json.Marshal(row["comments"])
			seen = row["status"] == onecaudit.CheckApproved && row["ownerPriority"] == 1 &&
				strings.Contains(string(cms), `"by":"owner"`) && strings.Contains(string(cms), "ноября")
		}
	}
	if !seen || obj.Numbers["reports"] != 5 {
		t.Errorf("the owner's decision is not what the agent reads: %+v", obj.List)
	}

	must(call(agent, "audit_set_verdict", map[string]any{"check": checkID, "verdict": "logic_error",
		"conclusion": "ПриходнаяНакладная.МодульОбъекта:120", "taskId": "T1"}))
	if e := must(call(agent, "audit_queue", nil)); e.Meta["nextStep"] != onecaudit.StepConclusions {
		t.Fatalf("next = %v", e.Meta)
	}
	must(call(agent, "audit_write_report", map[string]any{"object": "Document.ПриходнаяНакладная", "stage": 6, "markdown": "выводы"}))
	run := must(call(agent, "audit_log_run", map[string]any{"object": "Document.ПриходнаяНакладная", "step": "stage6",
		"model": "claude-opus-5-5", "tokensIn": 1000, "costUsd": 0.42, "outcome": "ok"}))
	if run.Meta["run"] == "" {
		t.Errorf("run: %+v", run)
	}
	if e := call(agent, "audit_set_verdict", map[string]any{"check": checkID, "verdict": "nope", "conclusion": "x"}); e.Error != mcpserver.ErrRejected {
		t.Errorf("bad verdict: %q", e.Error)
	}

	// A journal is not taken; an object the owner dropped is neither listed
	// nor sent nor brought back by enqueueing it, and the agent can't undo it.
	if e := call(agent, "audit_enqueue", map[string]any{"type": "DocumentJournal", "name": "ПриходнаяНакладная"}); e.Error != mcpserver.ErrRejected {
		t.Errorf("journal: %q", e.Error)
	}
	must(call(agent, "audit_enqueue", map[string]any{"type": "Catalog", "name": "Склады"}))
	if _, err := svc.Drop(ctx, onecaudit.Actor{Email: "owner@x"}, "Catalog.Склады", "не нужен"); err != nil {
		t.Fatal(err)
	}
	q := must(call(agent, "audit_queue", nil))
	if q.Meta["nextStep"] != onecaudit.StepIdle || len(q.List) != 1 {
		t.Errorf("queue after drop: %+v", q)
	}
	if e := must(call(agent, "audit_enqueue", map[string]any{"type": "Catalog", "name": "Склады"})); e.Meta["dropped"] != "true" || e.Meta["created"] != "false" {
		t.Errorf("enqueue dropped: %+v", e.Meta)
	}
	if _, err := newMCPOneCAudit(h, secs).Do(ctx, &httpx.Claims{UserID: "u-agent", Email: "hermes-auditor@x", SystemRole: auth.SysAgent},
		"POST", "/onec-audit/objects/Catalog.Склады/restore", nil); err == nil || !strings.Contains(err.Error(), "owner_only") {
		t.Errorf("agent restore: %v", err)
	}
}
