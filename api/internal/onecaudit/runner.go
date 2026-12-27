package onecaudit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// UserLookup finds an account by e-mail; *auth.Repo satisfies it.
type UserLookup interface {
	FindByEmail(ctx context.Context, email string) (auth.User, error)
}

// ErrRunnerNotConfigured is a run wrapper's account that is unset, unknown,
// not active or not an agent's: the run is refused, never written as anyone
// else.
type ErrRunnerNotConfigured struct{ Reason string }

func (e ErrRunnerNotConfigured) Error() string { return e.Reason }

// RunnerActor resolves the account the server-side run wrapper writes as. It
// must exist, be active and be an agent's.
func RunnerActor(ctx context.Context, users UserLookup, email string) (Actor, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return Actor{}, ErrRunnerNotConfigured{"the run wrapper's account is not set"}
	}
	u, err := users.FindByEmail(ctx, email)
	if errors.Is(err, auth.ErrNotFound) {
		return Actor{}, ErrRunnerNotConfigured{"no account with this e-mail"}
	} else if err != nil {
		return Actor{}, err
	}
	if u.SystemRole != auth.SysAgent {
		return Actor{}, ErrRunnerNotConfigured{"the account is not an agent's"}
	}
	if !u.CanLogin() {
		return Actor{}, ErrRunnerNotConfigured{"the account is not active"}
	}
	return Actor{Email: u.Email, Agent: true}, nil
}

// RunnerHandler serves the machine route POST
// /integrations/onec-audit/runs: the wrapper around the agent's headless run
// logs it with what only the wrapper knows — tokens, cost, duration. The key
// is checked by the route's middleware; the record is the agent's own, written
// through the same Service.LogRun as audit_log_run.
type RunnerHandler struct {
	svc   *Service
	users UserLookup
	email func() string
}

// NewRunnerHandler wires the machine route; email reads the configured
// account per request.
func NewRunnerHandler(svc *Service, users UserLookup, email func() string) *RunnerHandler {
	return &RunnerHandler{svc: svc, users: users, email: email}
}

// LogRun handles POST /integrations/onec-audit/runs with a RunIn body.
func (h *RunnerHandler) LogRun(w http.ResponseWriter, r *http.Request) {
	a, err := RunnerActor(r.Context(), h.users, h.email())
	var nc ErrRunnerNotConfigured
	if errors.As(err, &nc) {
		slog.Error("onec_audit.runner_not_configured", "reason", nc.Reason)
		httpx.Error(w, http.StatusServiceUnavailable, "runner_not_configured", nc.Reason, nil)
		return
	} else if err != nil {
		fail(w, r, err)
		return
	}
	var in RunIn
	if !httpx.ReadJSON(w, r, &in) {
		return
	}
	run, err := h.svc.LogRun(r.Context(), a, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	// The wrapper writes as the agent and is answered as the agent is.
	var tree any
	raw, err := json.Marshal(map[string]any{"run": run})
	if err == nil {
		err = json.Unmarshal(raw, &tree)
	}
	if err != nil {
		slog.Error("onec_audit.runner_reply", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "encode_error", "answer failed", nil)
		return
	}
	httpx.JSON(w, http.StatusCreated, dropPeople(tree))
}
