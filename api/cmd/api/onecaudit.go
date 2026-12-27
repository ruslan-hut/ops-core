package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/notifications"
	"github.com/ruslan-hut/ops-core/api/internal/onecaudit"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
	"github.com/ruslan-hut/ops-core/api/internal/tg"
)

// mountOneCAudit puts the «Аудит 1С» routes on r, behind the section's gate.
func mountOneCAudit(r chi.Router, h *onecaudit.Handler, svc *sections.Service) {
	r.Group(func(r chi.Router) {
		r.Use(sections.Require(svc, sections.OneCAudit))
		mountOneCAuditRoutes(r, h)
		// Names for the people's screen only: the MCP replay never mounts it.
		r.Post("/onec-audit/resolve", h.Resolve)
	})
}

// mountOneCAuditRoutes are the routes the agent's tools replay.
func mountOneCAuditRoutes(r chi.Router, h *onecaudit.Handler) {
	r.Get("/onec-audit/objects", h.Queue)
	r.Post("/onec-audit/objects", h.Enqueue)
	r.Get("/onec-audit/objects/{id}", h.Card)
	r.Patch("/onec-audit/objects/{id}", h.Patch)
	r.Post("/onec-audit/objects/{id}/drop", h.Drop)
	r.Post("/onec-audit/objects/{id}/restore", h.Restore)
	r.Get("/onec-audit/objects/{id}/reports/{stage}", h.StageVersions)
	r.Post("/onec-audit/objects/{id}/reports", h.WriteReport)
	r.Post("/onec-audit/objects/{id}/checks", h.ProposeChecks)
	r.Post("/onec-audit/objects/{id}/acceptance", h.Accept)
	r.Post("/onec-audit/checks/{id}/decision", h.Decide)
	r.Post("/onec-audit/checks/{id}/comments", h.Comment)
	r.Post("/onec-audit/checks/{id}/verdict", h.Verdict)
	r.Get("/onec-audit/runs", h.Runs)
	r.Post("/onec-audit/runs", h.LogRun)
}

// mcpOneCAudit satisfies mcpserver.AuditBackend by replaying the section's
// routes as the caller, the section's gate included (see mcpTaskWriter).
type mcpOneCAudit struct{ routes http.Handler }

func newMCPOneCAudit(h *onecaudit.Handler, svc *sections.Service) mcpOneCAudit {
	r := chi.NewRouter()
	r.Use(sections.Require(svc, sections.OneCAudit))
	mountOneCAuditRoutes(r, h)
	return mcpOneCAudit{routes: r}
}

func (a mcpOneCAudit) Do(ctx context.Context, c *httpx.Claims, method, path string, body any) ([]byte, error) {
	if body == nil {
		return replayRaw(ctx, a.routes, c, method, path, "application/json", http.NoBody)
	}
	return replayREST(ctx, a.routes, c, method, path, body)
}

// oneCAuditNotifier tells the section's owners — the people its rule names
// one by one, agents' accounts left out — that a plan or conclusions wait
// for them: an inbox row and a Telegram message. People who come in through
// a unit are not notified: that would be a whole department.
type oneCAuditNotifier struct {
	sections *sections.Service
	users    *auth.Repo
	inbox    *notifications.InboxSink
	bot      *tg.Bot
}

func (n oneCAuditNotifier) owners(ctx context.Context) []string {
	var out []string
	for _, id := range n.sections.Rule(sections.OneCAudit).UserIDs {
		u, err := n.users.FindByID(ctx, id)
		if err != nil {
			slog.Warn("onec_audit.notify_owner", "user", id, "err", err)
			continue
		}
		if u.Email == "" || !u.CanLogin() || u.SystemRole == auth.SysAgent {
			continue
		}
		out = append(out, u.Email)
	}
	return out
}

func (n oneCAuditNotifier) send(ctx context.Context, kind notifications.Kind, o onecaudit.Object, plan bool) {
	to := n.owners(ctx)
	if err := n.inbox.WriteOneCAudit(ctx, kind, o.ID, o.Key, to); err != nil {
		slog.Error("onec_audit.notify", "kind", kind, "object", o.ID, "err", err)
	}
	for _, email := range to {
		n.bot.NotifyOneCAudit(ctx, email, o.ID, o.Key, plan)
	}
}

func (n oneCAuditNotifier) PlanProposed(ctx context.Context, o onecaudit.Object, _ int) {
	n.send(ctx, notifications.KindOneCAuditPlan, o, true)
}

func (n oneCAuditNotifier) ConclusionsWritten(ctx context.Context, o onecaudit.Object) {
	n.send(ctx, notifications.KindOneCAuditConclusions, o, false)
}
