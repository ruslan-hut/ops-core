package onecaudit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const runnerKey = "runner-key-0123456789abcdefghij"

// The machine route as main.go mounts it: key middleware, then the handler.
func TestRunnerLogRun(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	svc := NewService(NewRepo(db), nil, nil)
	users := auth.NewRepo(db)
	for _, u := range []auth.User{
		{ID: "U1", Email: "hermes-auditor@x", SystemRole: auth.SysAgent},
		{ID: "U2", Email: "person@x", SystemRole: auth.SysUser},
		{ID: "U3", Email: "gone-agent@x", SystemRole: auth.SysAgent, AccountState: auth.AccountInactive},
	} {
		if err := users.Insert(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	o, _, err := svc.Enqueue(ctx, Actor{Email: "owner@x"}, EnqueueIn{Type: AuditTypes[0], Name: "ПриходнаяНакладная"})
	if err != nil {
		t.Fatal(err)
	}

	valid := `{"step":"study","object":"` + o.Key + `","model":"claude-opus-5-5","tokensIn":1200,"tokensOut":340,"costUsd":0.42,"durationMs":61000,"outcome":"ok"}`
	tests := []struct {
		name    string
		account string
		key     string
		body    string
		status  int
		code    string
	}{
		{"no key", "hermes-auditor@x", "", valid, http.StatusUnauthorized, "invalid_api_key"},
		{"wrong key", "hermes-auditor@x", "wrong-key-0123456789abcdefghij", valid, http.StatusUnauthorized, "invalid_api_key"},
		{"account unset", "", runnerKey, valid, http.StatusServiceUnavailable, "runner_not_configured"},
		{"unknown account", "nobody@x", runnerKey, valid, http.StatusServiceUnavailable, "runner_not_configured"},
		{"not an agent", "person@x", runnerKey, valid, http.StatusServiceUnavailable, "runner_not_configured"},
		{"inactive agent", "gone-agent@x", runnerKey, valid, http.StatusServiceUnavailable, "runner_not_configured"},
		{"bad outcome", "hermes-auditor@x", runnerKey, `{"step":"study","outcome":"done"}`, http.StatusBadRequest, "invalid_args"},
		{"unknown object", "hermes-auditor@x", runnerKey, `{"step":"study","object":"Document.Нет","outcome":"ok"}`, http.StatusBadRequest, "invalid_args"},
		{"valid", "hermes-auditor@x", runnerKey, valid, http.StatusCreated, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewRunnerHandler(svc, users, func() string { return tc.account })
			srv := httpx.RequireAPIKey(func() string { return runnerKey })(http.HandlerFunc(h.LogRun))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/onec-audit/runs", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.key != "" {
				req.Header.Set("X-API-Key", tc.key)
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			var out struct {
				Code string         `json:"code"`
				Run  map[string]any `json:"run"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if tc.code != "" && out.Code != tc.code {
				t.Errorf("code: %s", rec.Body)
			}
			if tc.status == http.StatusCreated {
				if out.Run["id"] == nil || out.Run["objectId"] != o.ID {
					t.Errorf("run: %v", out.Run)
				}
				if _, ok := out.Run["by"]; ok {
					t.Errorf("the answer names the account: %v", out.Run)
				}
			}
		})
	}

	runs, err := svc.Runs(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs: %d, want only the valid one", len(runs))
	}
	r := runs[0]
	if r.By != "hermes-auditor@x" || r.ObjectID != o.ID || r.Step != "study" || r.Model != "claude-opus-5-5" ||
		r.TokensIn != 1200 || r.TokensOut != 340 || r.CostUSD != 0.42 || r.DurationMs != 61000 || r.Outcome != OutcomeOK {
		t.Errorf("stored run: %+v", r)
	}
}
