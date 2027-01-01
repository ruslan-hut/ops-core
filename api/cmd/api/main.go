package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/admin"
	"github.com/ruslan-hut/ops-core/api/internal/ai"
	"github.com/ruslan-hut/ops-core/api/internal/analytics"
	"github.com/ruslan-hut/ops-core/api/internal/applog"
	"github.com/ruslan-hut/ops-core/api/internal/audience"
	"github.com/ruslan-hut/ops-core/api/internal/audit"
	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/bonuses"
	"github.com/ruslan-hut/ops-core/api/internal/bp"
	"github.com/ruslan-hut/ops-core/api/internal/calendar"
	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/dashboard"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/guide"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/influence"
	"github.com/ruslan-hut/ops-core/api/internal/legacygraph"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/me"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/mongox/seed"
	"github.com/ruslan-hut/ops-core/api/internal/notices"
	"github.com/ruslan-hut/ops-core/api/internal/notifications"
	"github.com/ruslan-hut/ops-core/api/internal/oauth"
	"github.com/ruslan-hut/ops-core/api/internal/onec"
	"github.com/ruslan-hut/ops-core/api/internal/onecaudit"
	"github.com/ruslan-hut/ops-core/api/internal/onecsync"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
	"github.com/ruslan-hut/ops-core/api/internal/playbooks"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
	"github.com/ruslan-hut/ops-core/api/internal/recurring"
	"github.com/ruslan-hut/ops-core/api/internal/reports"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
	"github.com/ruslan-hut/ops-core/api/internal/settings"
	"github.com/ruslan-hut/ops-core/api/internal/sheets"
	"github.com/ruslan-hut/ops-core/api/internal/svcaccess"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
	"github.com/ruslan-hut/ops-core/api/internal/templates"
	"github.com/ruslan-hut/ops-core/api/internal/tg"
	"github.com/ruslan-hut/ops-core/api/internal/timereport"
	"github.com/ruslan-hut/ops-core/api/internal/users"
	"github.com/ruslan-hut/ops-core/api/internal/vacations"
	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
	"github.com/ruslan-hut/ops-core/api/internal/workstations"
)

// projectAccessSyncEvery bounds how long a task's copy of its project's access can
// stay out of step.
const projectAccessSyncEvery = 15 * time.Minute

// The project card and the person profile scope their task lists by
// tasks.VisibilityFor through a type assertion on the org lookup they are
// given; this keeps the resolver able to answer it.
var _ tasks.OrgTree = (*orgstructure.Resolver)(nil)

func main() {
	configPath := flag.String("conf", "config.yml", "path to YAML config file")
	flag.Parse()

	cfg := config.MustLoad(*configPath)
	logLoc, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		logLoc = time.UTC
	}
	logSink := applog.Setup(applog.Options{
		Env:           cfg.Env,
		Path:          cfg.LogPath,
		Location:      logLoc,
		RetentionDays: cfg.LogRetentionDays,
		BufferSize:    cfg.LogBuffer,
	})
	defer logSink.Close()

	slog.Info("starting opscore-api",
		"env", cfg.Env,
		"conf", *configPath,
		"listen", cfg.Listen.BindIP+":"+cfg.Listen.Port,
		"mongo_db", cfg.Mongo.Database)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := mongox.Connect(ctx, cfg.Mongo.URI, cfg.Mongo.Database)
	if err != nil {
		slog.Error("mongo connect", "err", err)
		os.Exit(1)
	}
	defer func() {
		shutdown, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_ = db.Disconnect(shutdown)
	}()

	if err := mongox.EnsureIndexes(ctx, db.DB); err != nil {
		slog.Error("mongo indexes", "err", err)
		os.Exit(1)
	}

	// One-shot, idempotent remap of legacy task statuses to the COO
	// workflow model (backlog→draft, ready→awaiting_start,
	// review→awaiting_review, done→closed). Runs on every boot; after
	// the first pass the filter matches nothing. Logged, non-fatal.
	if n, err := mongox.MigrateTaskStatuses(ctx, db.DB); err != nil {
		slog.Error("task status migration", "err", err)
	} else if n > 0 {
		slog.Info("task status migration applied", "tasks_remapped", n)
	}

	// Lift legacy single `target_metric` into the `target_metrics`
	// array on tasks + projects (multi-KPI per COO spec). Same idempotent
	// shape as the status migration — filter matches only legacy docs.
	if n, err := mongox.MigrateTargetMetrics(ctx, db.DB); err != nil {
		slog.Error("target_metric migration", "err", err)
	} else if n > 0 {
		slog.Info("target_metric migration applied", "docs_lifted", n)
	}

	// Bring every stored copy of a person's name to the current display
	// form ("Ім'я Прізвище"): recover name parts for 1C users who predate
	// them, then rewrite names beside emails in tasks, history, projects,
	// leave and the rest. Also fills history entries written before they
	// carried a name. Same idempotent, non-fatal shape as the two above.
	if n, err := mongox.MigratePersonNames(ctx, db.DB); err != nil {
		slog.Error("person names migration", "err", err)
	} else if n > 0 {
		slog.Info("person names migration applied", "docs_updated", n)
	}

	// Give pre-reviewer tasks the reviewer a new task would get, so work
	// that used to go to its author for sign-off still does. Same
	// idempotent, non-fatal shape as the ones above.
	if n, err := mongox.MigrateTaskReviewer(ctx, db.DB); err != nil {
		slog.Error("task reviewer migration", "err", err)
	} else if n > 0 {
		slog.Info("task reviewer migration applied", "tasks_updated", n)
	}

	// Rows of the deadline and people logs from before they carried the
	// task's status get it from the task's history. Same idempotent,
	// non-fatal shape as the ones above.
	if n, err := mongox.MigrateChangeStatus(ctx, db.DB); err != nil {
		slog.Error("change log status migration", "err", err)
	} else if n > 0 {
		slog.Info("change log status migration applied", "tasks_updated", n)
	}

	// The matrix holds roles only (G101): the sheet's named workers left on
	// old rows are dropped — who does a task is its positions' 1C holders.
	// Same idempotent, non-fatal shape as the ones above.
	if n, err := mongox.MigrateMatrixWorkers(ctx, db.DB, false); err != nil {
		slog.Error("matrix workers migration", "err", err)
	} else if n > 0 {
		slog.Info("matrix workers migration applied", "rows_cleared", n)
	}

	if cfg.Seed.OnBoot {
		if err := seed.Run(ctx, db.DB, seed.Options{
			AdminEmail: cfg.Seed.AdminEmail,
			AdminName:  cfg.Seed.AdminName,
		}); err != nil {
			slog.Error("seed", "err", err)
			os.Exit(1)
		}
	}

	// Realtime pub/sub — shared across all mutating modules.
	hub := realtime.NewHub()

	// Modules.
	authRepo := auth.NewRepo(db.DB)
	// Editor grants as stored now, read per request behind httpx.CurrentGrants:
	// a switch on the admin screen reaches the person's next request, not their
	// next token. A failed first load leaves the tokens in charge until the next
	// tick succeeds.
	grantCache := auth.NewGrantCache(authRepo.List)
	if err := grantCache.Load(ctx); err != nil {
		slog.Warn("auth.grants_load_failed", "err", err)
	}
	go grantCache.Run(ctx, time.Minute)
	taskRepo := tasks.NewRepo(db.DB)

	// Runtime settings (app_settings) — the 1C API key and the
	// welcome-mail switch, both of which must be changeable without a
	// redeploy. Loaded before the integration routes are wired so the
	// key getter is populated on the first request.
	//
	// A load failure is not fatal: NewStore publishes a closed default, so
	// the worst case is the 1C endpoints answering 503 until the next
	// reload tick succeeds. Failing boot here would be worse — the whole
	// API would be down because one optional integration couldn't read a
	// config document.
	settingsStore := settings.NewStore(db.DB)
	if err := settingsStore.Load(ctx); err != nil {
		slog.Error("settings load (integration endpoints stay closed until this succeeds)", "err", err)
	}
	go settingsStore.Run(ctx, settings.ReloadInterval)

	// Org structure pushed from 1C. The tree is derived in memory rather
	// than persisted — see the orgstructure package doc — so the resolver
	// is the single reader every permission check will go through.
	orgRepo := orgstructure.NewRepo(db.DB)
	orgResolver := orgstructure.NewResolver(orgRepo, employeeLinks(authRepo))
	if err := orgResolver.Refresh(ctx); err != nil {
		// Same reasoning as settings: NewResolver already published an
		// empty tree, which grants nobody any scope. Fail closed, stay up.
		slog.Error("org tree load (structure-derived scope is empty until this succeeds)", "err", err)
	}
	go orgResolver.Run(ctx, orgstructure.RefreshInterval)

	// Mailer — one live client whose configuration is the yaml with an
	// admin's runtime overrides (app_settings.mail) laid over it, swapped in
	// place when they change. While it sends nothing every Send is a logged
	// no-op. Constructed before the bot so chat-link verification can email
	// codes.
	mailDefaults := mailer.Config{
		Enabled:     cfg.Mailer.Enabled,
		APIKey:      cfg.Mailer.APIKey,
		SenderEmail: cfg.Mailer.SenderEmail,
		SenderName:  cfg.Mailer.SenderName,
		ReplyTo:     cfg.Mailer.ReplyTo,
	}
	mail, err := mailer.NewSwitchable(cfg.CompanyName)
	if err != nil {
		slog.Error("mailer init", "err", err)
		os.Exit(1)
	}
	// A configuration mail can't go out with leaves it off rather than
	// keeping the API down: the admin fixes it on the Mail page.
	if err := mail.Configure(settingsStore.MailSettings().Resolve(mailDefaults)); err != nil {
		slog.Error("mailer.config_refused", "err", err, "effect", "mail is off until fixed on the Mail page")
	}

	// Telegram bot — optional. If no token configured, New returns (nil, nil)
	// and all notifier methods become no-ops. Linking a chat to an account
	// goes through email-code verification (mailer + tgLinks); without those
	// the bot logs a warning and falls back to legacy direct linking.
	tgLinks := tg.NewLinkCodeRepo(db.DB)
	bpRepo := bp.NewRepo(db.DB)
	bot, err := tg.New(cfg.Telegram.BotToken, authRepo, taskRepo, bpRepo, tgLinks, mail, cfg.TimeZone)
	if err != nil {
		// Telegram unreachable must not take the API down with it: the bot
		// stays off until the next restart, the rest of OpsCore serves.
		slog.Error("telegram init", "err", err, "effect", "bot disabled until restart")
		bot = nil
	}
	// Deep links + DND window for event-driven pushes. Nil-safe when
	// the bot is disabled. The unread-counter for the morning digest is
	// wired further down, once the notifications repo exists.
	// The MCP tool groups in force: an admin's runtime override from
	// app_settings, else the yaml default. Read on every MCP request.
	mcpGroups := func() settings.MCPGroups {
		m := cfg.MCP
		return settingsStore.MCPSettings().Resolve(settings.MCPGroups{
			WorkTasks: m.WorkTasks, WorkTasksWrite: m.WorkTasksWrite,
			Materials: m.Materials, MaterialsWrite: m.MaterialsWrite, GraphWrite: m.GraphWrite,
		})
	}
	// The bot's behaviour in force: an admin's runtime override from
	// app_settings, else the yaml default. Read on every push.
	tgSettings := func() (mentionPush bool, quietFrom, quietTo int) {
		return settingsStore.TelegramSettings().Resolve(cfg.Telegram.MentionPush, cfg.Telegram.QuietFrom, cfg.Telegram.QuietTo)
	}
	bot.WithPublicURL(cfg.PublicURL).
		WithQuietHours(func() (int, int) { _, from, to := tgSettings(); return from, to }).
		WithOrgTree(orgResolver).
		WithScopes(scopeAdapter{orgResolver}).
		WithRealtime(hub)
	tgH := tg.NewHandler(bot, authRepo, tgLinks)
	// Cron notification scheduler — replaces the old single-job deadline
	// reminder. Holds the registered jobs so /health/jobs can list them.
	loc, _ := time.LoadLocation(cfg.TimeZone)
	scheduler := tg.NewScheduler(loc)
	bpCandidates := bp.NewCandidateRepo(db.DB)
	// L4 BP-candidate detector — daily 09:30 alongside the other crons.
	// Registered up-front so it runs even when the Telegram bot is disabled.
	bpDetector := bp.NewDetector(taskRepo, bpCandidates)
	scheduler.Register("daily.bp_candidates", tg.Spec{Hour: 9, Minute: 30}, func(ctx context.Context) {
		n, err := bpDetector.RunOnce(ctx, time.Now())
		if err != nil {
			slog.Error("bp_candidates", "err", err)
			return
		}
		if n > 0 {
			slog.Info("bp_candidates", "created", n)
		}
	})
	if bot != nil {
		go bot.RunScheduler(ctx, scheduler)
	} else {
		// Bot disabled — the detector still needs the scheduler running to
		// fire its daily job, so launch a no-bot runner.
		go scheduler.Run(ctx)
	}

	resetRepo := auth.NewResetRepo(db.DB)
	authH := auth.NewHandler(cfg, authRepo, resetRepo, mail).
		WithScopeResolver(scopeAdapter{orgResolver})
	respRepo := responsibility.NewRepo(db.DB)
	respCatalogRepo := responsibility.NewCatalogRepo(db.DB)
	respMatrixRepo := responsibility.NewMatrixRepo(db.DB)
	respMaps := responsibility.NewMapService(respCatalogRepo, respRepo, respOrgAdapter{orgResolver, authRepo})
	// Rewrites stored copies of people's names after a rename (1C push or
	// admin edit); never two passes at once. See mongox.PersonNameRewriter.
	nameRewriter := mongox.NewPersonNameRewriter(db.DB)
	userH := users.NewHandler(authRepo).WithOrgTree(orgResolver).WithGrantCache(grantCache).WithRenameHook(nameRewriter.Trigger)
	settingsH := settings.NewHandler(settingsStore).WithMail(mailDefaults, mail.Configure)
	orgH := orgstructure.NewHandler(orgResolver, peopleAdapter{authRepo})

	bonusRepo := bonuses.NewRepo(db.DB)
	bonusRecorder := bonuses.NewRecorder(bonusRepo, authRepo).WithOrgTree(orgResolver)
	bonusH := bonuses.NewHandler(bonusRepo).WithAccess(authRepo, orgResolver, taskRepo)
	notifRepo := notifications.NewRepo(db.DB)
	// The morning digest includes the unread inbox: the counter and the
	// newest rows behind it.
	bot.WithNotifications(notifInbox{notifRepo})
	notifSink := notifications.NewInboxSink(notifRepo, hub)
	// Mirror @-mentions to Telegram for any recipient with a chat
	// linked — while the bot is initialised and the mention switch is on
	// (yaml default, admin override in app_settings, read per mention). The hook is
	// best-effort and runs per-recipient in its own goroutine so a
	// slow Telegram round-trip can't block the comment-create
	// response.
	if bot != nil {
		notifSink.WithTelegram(mentionGate{bot: bot, on: func() bool { on, _, _ := tgSettings(); return on }})
	}
	notifH := notifications.NewHandler(notifRepo)

	// Files (attachments on tasks + comments). Permission is gated
	// via the task repo — the resolver walks comments → owning task
	// when scope=comment, then defers to auth.CanManageTask. The
	// cleaner bolts onto tasks.Handler so deleting a task sweeps
	// its attachments.
	fileRepo := files.NewRepo(db.DB)
	// projectsRepo is constructed early so the files resolver can gate
	// scope=project uploads against it (project file attachments).
	projectsRepo := projects.NewRepo(db.DB)
	// Projects written before the product/initiative split are initiatives.
	// Idempotent, non-fatal — same shape as the boot migrations above.
	if n, err := projectsRepo.MigrateKind(ctx); err != nil {
		slog.Error("project kind migration", "err", err)
	} else if n > 0 {
		slog.Info("project kind migration applied", "projects_updated", n)
	}
	// Free-text project departments → units of the 1C tree, by name. Needs
	// the tree, so it waits for one; idempotent, non-fatal.
	if orgResolver.Populated() {
		n, unmatched, err := projectsRepo.MigrateDepartmentUnits(ctx, departmentByName(orgResolver.Tree()))
		switch {
		case err != nil:
			slog.Error("project department migration", "err", err)
		case n > 0 || len(unmatched) > 0:
			slog.Info("project department migration applied", "projects_updated", n, "unmatched", unmatched)
		}
	}
	// Tasks carry their project's access so the view gate runs off the task
	// alone. Backfills tasks written before they did; idempotent, non-fatal —
	// until it has run, a project's circle just doesn't read through it yet.
	if n, err := projects.SyncTaskAccess(ctx, projectsRepo, taskRepo); err != nil {
		slog.Error("project access sync", "err", err, "projects_synced", n)
	}
	// Parts carry who holds the job above them, for the same reason and with
	// the same kind of backfill. Non-fatal: until it has run, a job's holders
	// reach its parts the way they did before — as their author and reviewer.
	if n, err := tasks.SyncParentLeads(ctx, taskRepo); err != nil {
		slog.Error("parent leads sync", "err", err, "jobs_synced", n)
	}
	// Kept up after boot too: a task filed while its project was closing, or a
	// project write that failed after its tasks', leaves the copies out of step.
	go func() {
		tick := time.NewTicker(projectAccessSyncEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if n, err := projects.SyncTaskAccess(ctx, projectsRepo, taskRepo); err != nil {
					slog.Error("project access sync", "err", err, "projects_synced", n)
				}
			}
		}
	}()
	// docRepo is constructed before the resolver so scope=document files
	// (section images of the company document portal) gate against it.
	docRepo := documents.NewRepo(db.DB)
	// The document gate (WithDocuments) is wired once the documents handler
	// exists, below: a document's images follow the document's section.
	fileResolver := files.NewTaskCommentResolver(taskRepo, projectsRepo)
	fileH := files.NewHandler(fileRepo, fileResolver).WithDocumentPreview(func(data []byte) (any, error) {
		return documents.PreviewDOCX(data)
	})

	// AI assistant: one gateway (key, switch, model allow-list, usage log)
	// for every feature that asks a model for a draft. Configured from the
	// admin screen; with no key it stays off and the UI hides its buttons.
	aiSvc := ai.NewService(aiConfigAdapter{settingsStore}, ai.NewUsageRepo(db.DB))
	aiH := ai.NewHandler(aiSvc)

	// The bot only takes direct messages now, but a group linked before that keeps
	// getting its person's digests. Say so: unlinking it is an admin's decision.
	if all, err := authRepo.List(ctx); err == nil {
		for _, u := range all {
			if strings.HasPrefix(u.TelegramChatID, "-") {
				slog.Warn("tg.group_chat_linked", "email", u.Email)
			}
		}
	}

	// Who heads or leads the unit of anyone doing a task manages it too.
	tasks.UseOrg(orgResolver)
	taskH := tasks.NewHandler(taskRepo, hub, bot, respMaps, bonusRecorder).
		WithMentions(notifSink).
		WithAI(aiSvc, loc).
		WithOrgTree(orgResolver).
		WithTeam(userH.TeamEmails).
		WithPersonNames(func(ctx context.Context, email string) string {
			u, err := authRepo.FindByEmail(ctx, email)
			if err != nil {
				return ""
			}
			return u.Name
		}).
		WithProjects(taskProjectAdapter{repo: projectsRepo}).
		WithPurgeHooks(notifRepo.DeleteByTasks, fileRepo.DeleteByTasks, bonusRepo.DeleteByTasks).
		WithDeleteHooks(notifRepo.DeleteByTasks).
		WithCommentDeleteHooks(func(ctx context.Context, commentID string) error {
			return fileRepo.DeleteByScope(ctx, files.ScopeComment, commentID)
		})

	// The bot starts taking clicks only once it can act on them.
	if bot != nil {
		bot.WithTaskMover(tgTaskMover{newMCPTaskWriter(taskH, authRepo)})
		go bot.RunUpdates(ctx)
	}

	// Inbox rows left behind by tasks deleted before deletes cleaned up
	// after themselves. One pass per boot; finds nothing once it has run.
	go func() {
		n, err := notifRepo.DeleteOrphaned(ctx)
		if err != nil {
			slog.Warn("notifications orphan sweep failed", "err", err)
			return
		}
		if n > 0 {
			slog.Info("notifications orphan sweep", "deleted", n)
		}
	}()

	// Time logged on tasks over a period: one's own, a person one answers
	// for, a lead's whole team. Same reporting line as /team/my.
	timeReportH := timereport.NewHandler(taskRepo, userH, authRepo, projectNames(projectsRepo), loc)
	workDay, err := timereport.ParseWorkDay(cfg.TimeReport.WorkStart, cfg.TimeReport.WorkEnd, cfg.TimeReport.WorkDays)
	if err != nil {
		slog.Warn("time_report.work_day", "err", err, "using", "Mon-Fri 09:00-18:00")
		workDay, _ = timereport.ParseWorkDay("09:00", "18:00", []int{1, 2, 3, 4, 5})
	}
	timeReportH.WithWorkDay(workDay)
	// A review's grace and the time a return from review gives back are
	// counted in the same working days.
	tasks.UseWorkCalendar(loc, workDay.Days)
	// Tasks already in review get the time they were handed in, from their
	// history (the reviewer's grace and a return's new deadline count from it);
	// those already late are marked escalated without a message. After the
	// working days are set, before the sweeper starts.
	if n, err := mongox.MigrateReviewRequestedAt(ctx, db.DB); err != nil {
		slog.Error("review requested at migration", "err", err)
	} else if n > 0 {
		slog.Info("review requested at migration applied", "tasks_updated", n)
	}
	// The stopwatch: a cap on one entry, and the end of the working day
	// stopping every clock started during it — at WorkEnd, and once now in
	// case the process was down when the day ended.
	taskH.WithTimerPolicy(tasks.TimerPolicy{
		CapMinutes: cfg.TimeReport.TimerCapHours * 60,
		WorkEnd:    workDay.End, WorkDays: workDay.Days, Loc: loc,
	})
	scheduler.Register("daily.timers_day_end",
		tg.Spec{Hour: int(workDay.End / time.Hour), Minute: int(workDay.End % time.Hour / time.Minute)},
		func(ctx context.Context) { taskH.StopTimersAtDayEnd(ctx, time.Now()) })
	go func() {
		// A scheduler job is recovered by the scheduler; this one runs on its own.
		defer func() {
			if r := recover(); r != nil {
				slog.Error("timers.day_end.boot", "panic", r)
			}
		}()
		taskH.StopTimersAtDayEnd(ctx, time.Now())
	}()
	// MCP graph endpoint for the external "Мозок" agent. When enabled, the
	// responsibility/document handlers broadcast through a tee that also
	// marks the in-memory index stale, so it rebuilds on every mutation.
	// Disabled → nothing is built or mounted; degrade explicitly.
	var respBus responsibility.Broadcaster = hub
	var docBus documents.Broadcaster = hub
	var mcpH http.Handler
	// mcpTools is kept for the wiring that needs handlers built after the
	// MCP block (the material tools replay the documents handler).
	var mcpTools *mcpserver.Tools
	var oauthH *oauth.Handler
	// Restricted sections (Review, Marketing, the knowledge graph, …): one
	// rule per section, edited by admins, read from memory on every request.
	// Built before the bot-guide, which asks it who may use the guide.
	sectionsRepo := sections.NewRepo(db.DB)
	sectionsSvc := sections.NewService(sectionsRepo, func(ids ...string) []string {
		return orgResolver.Tree().Closure(ids...)
	})
	if err := sectionsSvc.Load(ctx); err != nil {
		// Fail closed: without the rules every restricted section is shut.
		slog.Error("sections.load", "err", err)
	}
	guideRepo := guide.NewRepo(db.DB)
	guideH := guide.NewHandler(guideRepo)
	// The web dialog: nil engine (mcp disabled) answers 503 guide_unavailable.
	var guideAsker guide.Asker
	var wikiSvc *wikigraph.Service
	// The graph repo feeds the index whether or not MCP is mounted: the
	// /graph screens read the same snapshot.
	graphRepoForIndex := graph.NewRepo(db.DB)
	oauthClients := oauth.NewClientRepo(db.DB)
	// The first schema's tools; their content read is put behind the
	// documents' content gate once the documents handler exists.
	var legacyTools *legacygraph.Tools
	if cfg.MCP.Enabled {
		// The OAuth authorization server's first audience is MCP clients
		// (claude.ai connectors, inspectors, the Мозок router); with MCP off it
		// mounts only for services (OIDC, below) and refuses MCP clients.
		oauthH = oauth.NewHandler(cfg, authRepo, scopeAdapter{orgResolver}, oauthClients, authH.Lockout())
		// The knowledge-graph read model: catalog + matrix + documents +
		// the graph edge layer, rebuilt on change into one immutable index.
		wikiSvc = wikigraph.NewService(respCatalogRepo, respMatrixRepo, docRepo, graphRepoForIndex,
			wikiUsers{authRepo}, respOrgAdapter{orgResolver, authRepo}, mcpIdentityAdapter{orgResolver}, cfg.PublicURL)
		if err := wikiSvc.Refresh(ctx); err != nil {
			// Non-fatal, same stance as the org resolver: the service
			// serves E-UNAVAILABLE until the first successful rebuild.
			slog.Warn("wikigraph.initial_build", "err", err)
		}
		go wikiSvc.Run(ctx)
		// The first MCP schema's engine: the original graph tools keep
		// answering exactly as before the knowledge graph (agents outside
		// this repo read them). Same sources, its own index.
		legacySvc := legacygraph.NewService(respCatalogRepo, respMatrixRepo, legacyDocs{docRepo},
			respOrgAdapter{orgResolver, authRepo}, legacyIdentityAdapter{mcpIdentityAdapter{orgResolver}}, cfg.PublicURL)
		if err := legacySvc.Refresh(ctx); err != nil {
			slog.Warn("legacygraph.initial_build", "err", err)
		}
		go legacySvc.Run(ctx)
		tee := mcpTee{hub: hub, indexes: []staleMarker{wikiSvc, legacySvc}}
		respBus, docBus = tee, tee
		// Every opt-in tool group is wired; which ones are offered is the
		// runtime switch (an admin's override in app_settings.mcp, else the
		// yaml), read on every request.
		legacyTools = legacygraph.NewTools(legacySvc).WithContentGate(true)
		mcpTools = mcpserver.NewTools(wikiSvc, cfg.PublicURL).
			WithLegacy(legacyTools).
			WithGroups(func() mcpserver.Groups { return mcpserver.Groups(mcpGroups()) })
		projectReplay := newMCPProjectWriter(projects.NewHandler(projectsRepo, taskRepo, hub).WithOrgTree(orgResolver))
		mcpTools.WithTasks(mcpTaskAdapter{repo: taskRepo, org: orgResolver}).
			WithProjects(mcpProjectAdapter{repo: projectsRepo, routes: projectReplay.routes}).
			WithPeople(newMCPPeopleDirectory(userH)).
			WithEmployees(mcpEmployeeRegister{users: authRepo, org: orgResolver}).
			WithTimeReports(newMCPTimeReports(timeReportH)).
			WithTaskWriter(newMCPTaskWriter(taskH, authRepo), loc).
			WithProjectWriter(projectReplay).
			WithProjectMap(projectReplay.plan).
			WithFiles(newMCPFileStore(fileH))
		mcpTools.WithGraphWriter(newMCPGraphWriter(graph.NewHandler(
			graph.Deps{Catalog: respCatalogRepo, Rows: respMatrixRepo, Docs: docRepo, Graph: graphRepoForIndex},
			wikiResolver{wikiSvc}, respBus)))
		mcpH = mcpserver.NewMCPHandler(mcpTools)

		// The bot-guide drives the same toolset in-process as the asking
		// user. It uses the AI module's Anthropic key (one key for the whole
		// system, set on the AI screen) and runs only while that module is
		// on; its own switch, model, limits and the Мозок instruction live
		// in app_settings.guide (Integrations screen) and are read on every
		// question. The instruction is the shipped file unless an admin
		// overrides it; with neither, /guide answers that no instruction is
		// set — the API keeps running.
		eng := guide.New(mcpTools.GraphOnly(), guideRepo,
			func(u auth.User) *httpx.Claims {
				c := auth.ClaimsFor(u, scopeAdapter{orgResolver})
				return &c
			},
			cfg.Guide.PromptPath, guideSettings(settingsStore, aiSvc)).
			WithMeter(aiSvc).
			// In testing: admins and the people the knowledge-graph
			// section names, on every surface.
			WithAccess(func(c *httpx.Claims) bool { return sectionsSvc.Allowed(c, sections.KnowledgeGraph) })
		bot.WithGuide(guideBot{eng})
		guideAsker = eng
		settingsH.WithGuidePromptFile(eng.FilePrompt)
		slog.Info("guide mounted", "prompt", cfg.Guide.PromptPath, "enabled", settingsStore.GuideSettings().Enabled)
	} else {
		slog.Info("mcp disabled (OPSCORE_MCP_ENABLED=false) — bot-guide unavailable")
		wikiSvc = wikigraph.NewService(respCatalogRepo, respMatrixRepo, docRepo, graphRepoForIndex,
			wikiUsers{authRepo}, respOrgAdapter{orgResolver, authRepo}, mcpIdentityAdapter{orgResolver}, cfg.PublicURL)
		if err := wikiSvc.Refresh(ctx); err != nil {
			slog.Warn("wikigraph.initial_build", "err", err)
		}
		go wikiSvc.Run(ctx)
		tee := mcpTee{hub: hub, indexes: []staleMarker{wikiSvc}}
		respBus, docBus = tee, tee
	}
	// Sign-in to the company's services (OpenID Connect): on while a signing
	// key is configured. It needs the OAuth server, so it mounts it when MCP
	// didn't; the MCP-only routes (registration, protected-resource
	// metadata) stay with MCP.
	svcRepo := svcaccess.NewRepo(db.DB)
	oidcKeys, err := oauth.LoadKeySet(cfg.OIDC.KeyFiles)
	if err != nil {
		// Off rather than down: the rest of OpsCore doesn't need it.
		slog.Error("oidc.keys", "err", err)
		oidcKeys = nil
	}
	if oidcKeys != nil {
		if oauthH == nil {
			oauthH = oauth.NewHandler(cfg, authRepo, scopeAdapter{orgResolver}, oauthClients, authH.Lockout())
		}
		oauthH.WithServices(svcRepo, oidcKeys)
	} else {
		slog.Info("oidc.disabled", "reason", "no oidc.key_files")
	}
	svcAccessH := svcaccess.NewHandler(svcRepo, authRepo, svcaccess.Setup{
		Issuer: oauth.Origin(cfg.PublicURL) + oauth.AuthBasePath,
		Ready:  oidcKeys != nil,
	})
	guideWebH := guide.NewWebHandler(guideAsker, authRepo, guideRepo)
	guideSuiteH := guide.NewSuiteHandler(guideRepo)
	wikiH := wikigraph.NewHandler(wikiSvc, graphRepoForIndex).WithOrg(wikiOrg{orgResolver})
	graphH := graph.NewHandler(
		graph.Deps{Catalog: respCatalogRepo, Rows: respMatrixRepo, Docs: docRepo, Graph: graphRepoForIndex},
		wikiResolver{wikiSvc}, respBus)

	respH := responsibility.NewHandler(respMaps)
	respCatalogH := responsibility.NewCatalogHandler(respCatalogRepo, respMatrixRepo, respBus)
	respMatrixH := responsibility.NewMatrixHandler(respMatrixRepo, respCatalogRepo, respOrgAdapter{orgResolver, authRepo}, respBus)
	respImportH := responsibility.NewImportHandler(respCatalogRepo, respMatrixRepo,
		respMatchAdapter{orgResolver, authRepo}, respBus)

	// Knowledge graph: the typed edge layer over catalog, matrix, documents
	// and 1C positions, imported from the architect's graph.json through a
	// reviewed diff. Drive pull is optional — upload always works.
	graphRepo := graphRepoForIndex
	graphImportH := graph.NewImportHandler(
		graph.Deps{Catalog: respCatalogRepo, Rows: respMatrixRepo, Docs: docRepo, Graph: graphRepo},
		respMatchAdapter{orgResolver, authRepo}, respBus, nil)
	if folder := cfg.MCP.Graph.DriveFolderID; folder != "" {
		creds := cfg.MCP.Graph.CredentialsFile
		if creds == "" {
			creds = cfg.Sheets.CredentialsFile
		}
		if creds == "" {
			slog.Warn("graph: drive folder configured without service-account credentials; Drive pull disabled")
		} else {
			graphImportH.WithDrive(graph.NewDriveFetcher(folder, creds))
		}
	}
	analyticsH := analytics.NewHandler(analytics.NewService(taskRepo, bpRepo).WithOrgTree(orgResolver), authRepo)
	reportsH := reports.NewHandler(reports.NewService(taskRepo, bpRepo).WithOrgTree(orgResolver), loc)
	dashH := dashboard.NewHandler(dashboard.NewService(taskRepo, bpRepo, bpCandidates)).
		WithOrgTree(orgResolver).
		WithTeam(userH.TeamEmails)
	tplH := templates.NewHandler(templates.NewRepo(db.DB), hub)
	bpH := bp.NewHandler(bpRepo, bp.NewReviewRepo(db.DB), bpCandidates, hub).
		WithTaskVisibility(func(ctx context.Context, c *httpx.Claims, id string) bool {
			t, err := taskRepo.Get(ctx, id)
			return err == nil && tasks.CanView(c, t)
		})
	pbRepo := playbooks.NewRepo(db.DB)
	pbRunRepo := playbooks.NewRunRepo(db.DB)
	pbH := playbooks.NewHandler(pbRepo, pbRunRepo, hub, taskRepo, orgResolver).
		WithTaskPurger(taskH.PurgeTasks)
	projectsH := projects.NewHandler(projectsRepo, taskRepo, hub).WithOrgTree(orgResolver).WithDocuments(docRepo)
	audienceH := audience.NewHandler(taskRepo, projectsRepo, audienceOrg{orgResolver}, audiencePeople{authRepo})
	sectionsH := sections.NewHandler(sectionsSvc, func(id string) (string, bool) {
		u, ok := orgResolver.Tree().Lookup(id)
		return u.Name, ok
	}, authRepo)
	// Full-text search over the portal documents' content: an in-memory
	// index rebuilt on every document write; who reads a hit is decided per
	// request. Like the graph index, a failed first build is not fatal — the
	// search answers 503 until one succeeds.
	docSearch := documents.NewSearchService(docRepo)
	if err := docSearch.Refresh(ctx); err != nil {
		slog.Warn("documents.content_index_initial_build", "err", err)
	}
	go docSearch.Run(ctx)
	docH := documents.NewHandler(docRepo, fileRepo, respMatrixRepo,
		documents.NewFetcher(cfg.NotionImport.Token, cfg.Miro.Token), docBus).
		WithProjects(projectsRepo).WithSections(sectionsSvc).WithSearch(docSearch).
		WithWiki(documents.NewRubricRepo(db.DB), authRepo).
		WithAudience(audiencePeople{authRepo}, audienceOrg{orgResolver}).
		WithReads(documents.NewReadRepo(db.DB))
	// graph_find and graph_document name the language versions the asker reads.
	wikiSvc.WithVersions(docH)
	if legacyTools != nil {
		// get_document_content serves the content as the caller reads it
		// in the portal, and journals the read of a closed document (G107).
		legacyTools.WithContentReader(docH)
	}
	if mcpTools != nil {
		mat := newMCPMaterials(docH)
		mcpTools.WithMaterials(mat).WithMaterialWriter(mat)
	}
	fileResolver.WithDocuments(docH)
	// «Аудит 1С»: the audit agent's store and the owner's decisions. Names
	// for the references come from onec-mcp when configured, else the web
	// shows the UUIDs; the agent's tools never see a name.
	oneCAuditSvc := onecaudit.NewService(onecaudit.NewRepo(db.DB), hub,
		oneCAuditNotifier{sections: sectionsSvc, users: authRepo, inbox: notifSink, bot: bot})
	var oneCNames onecaudit.NameResolver
	if r := onecaudit.NewOneCResolver(cfg.OneCAudit.ResolverURL, cfg.OneCAudit.ResolverKey, cfg.OneCAudit.ResolverTimeout); r != nil {
		oneCNames = r
		if strings.HasPrefix(cfg.OneCAudit.ResolverURL, "http://") && cfg.OneCAudit.ResolverKey != "" {
			slog.Warn("onec_audit.resolver_plain_http", "reason", "the resolver key travels unencrypted — use https outside the host")
		}
	} else {
		slog.Info("onec_audit.resolver_off", "reason", "onec_audit.resolver_url is empty — references show as UUIDs")
	}
	oneCAuditH := onecaudit.NewHandler(oneCAuditSvc, onecaudit.NewCachedResolver(oneCNames))
	oneCAuditRunnerH := onecaudit.NewRunnerHandler(oneCAuditSvc, authRepo, settingsStore.OneCAuditRunnerEmail)
	settingsH.WithRunnerCheck(func(ctx context.Context, email string) error {
		_, err := onecaudit.RunnerActor(ctx, authRepo, email)
		return err
	})
	if mcpTools != nil {
		mcpTools.WithAudit(newMCPOneCAudit(oneCAuditH, sectionsSvc), func(c *httpx.Claims) bool {
			return sectionsSvc.Allowed(c, sections.OneCAudit)
		})
	}
	vacRepo := vacations.NewRepo(db.DB)
	vacH := vacations.NewHandler(vacRepo, authRepo, hub).WithOrgTree(orgResolver)
	sickRepo := vacations.NewSickRepo(db.DB)
	sickH := vacations.NewSickHandler(sickRepo, authRepo, hub)
	meH := me.NewHandler(authRepo, taskRepo, pbRepo, pbRunRepo, vacRepo, sickRepo, bonusRepo, loc).
		WithOrgTree(orgResolver)
	calH := calendar.NewHandler(authRepo, taskRepo, pbRunRepo, vacRepo, sickRepo).
		WithOrgTree(orgResolver)

	recRepo := recurring.NewRepo(db.DB)
	recH := recurring.NewHandler(recRepo, hub).WithOrgTree(orgResolver)
	go recurring.NewWorker(recRepo, taskRepo, cfg.TimeZone, hub).WithOrgTree(orgResolver).Run(ctx)

	// Auto-escalation sweeper — scans for missed deadlines every 5 min, creates
	// L1/L2/L3 escalation entries, broadcasts task.escalated, and DMs the
	// recipient set via Telegram (no-op if Telegram is disabled).
	go tasks.NewEscalationSweeper(taskRepo, hub, bot, 0).Run(ctx)

	// Finished tasks must carry no open escalations. Move resolves them on
	// close; this catches tasks closed before it did, and any best-effort
	// resolve that failed. Idempotent, so it runs on every boot.
	go func() {
		n, err := taskRepo.ResolveEscalationsOfFinished(ctx)
		if err != nil {
			slog.Error("tasks.resolveEscalationsOfFinished", "err", err)
			return
		}
		if n > 0 {
			slog.Info("tasks.resolveEscalationsOfFinished", "tasks", n)
		}
		// An auto-escalation answered by activity on the task: a comment, a
		// check-in, a move. Handlers resolve it as it happens; this catches the
		// ones from before they did.
		m, err := taskRepo.ResolveAutoEscalationsWithActivity(ctx, loc)
		if err != nil {
			slog.Error("tasks.resolveAutoEscalationsWithActivity", "err", err)
			return
		}
		if m > 0 {
			slog.Info("tasks.resolveAutoEscalationsWithActivity", "escalations", m)
		}
	}()

	// Inbox-deadline sweeper — twin of the escalation sweeper but writes
	// in-app inbox rows (deadline_soon ≤ 24h, deadline_passed) for every
	// responsible. Distinct dedupe stamps from the Telegram channel so a
	// hiccup on one side doesn't silently swallow the other. No-op if
	// notifications are disabled (Run returns immediately on nil sink).
	go tasks.NewInboxDeadlineSweeper(taskRepo, notifSink, 0).Run(ctx)

	// Snooze sweeper — the other half of "defer this until Thursday": clears
	// the snooze when its date arrives, writes the snooze_due inbox row and
	// broadcasts, so the task comes back on its own. First tick is immediate,
	// which catches whatever woke while the process was down.
	go tasks.NewSnoozeSweeper(taskRepo, hub, notifSink, 0).Run(ctx)

	r := httpx.Router(splitCSV(cfg.Listen.CORSOrigins))
	jwtSecret := []byte(cfg.JWT.Secret)

	// /health/jobs — loopback-only operator view of registered cron jobs and
	// their last/next fire times. Sits outside /api/* so it isn't exposed via
	// the public Apache vhost (defence in depth: LoopbackOnly also checks).
	r.Method("GET", "/health/jobs", httpx.LoopbackOnly(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			httpx.JSON(w, http.StatusOK, map[string]any{"jobs": scheduler.Health()})
		},
	)))

	// /health/mailer — loopback-only operator view of mailer config (does not
	// reveal the API key; only sender + provider + loaded template names).
	r.Method("GET", "/health/mailer", httpx.LoopbackOnly(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			httpx.JSON(w, http.StatusOK, mail.Health())
		},
	)))

	// /health/mailer/test — loopback-only smoke send. Renders the `ping`
	// template and ships it to the given address so an operator can verify
	// DKIM/SPF + inbox placement without writing throwaway code.
	r.Method("POST", "/health/mailer/test", httpx.LoopbackOnly(http.HandlerFunc(
		func(w http.ResponseWriter, req *http.Request) {
			var body struct {
				To   string `json:"to"`
				Name string `json:"name"`
			}
			if err := httpx.DecodeJSON(w, req, &body); err != nil {
				httpx.Error(w, http.StatusBadRequest, "bad_json", err.Error(), nil)
				return
			}
			if !strings.Contains(body.To, "@") {
				httpx.Error(w, http.StatusUnprocessableEntity, "missing_to", "to must be an email", nil)
				return
			}
			if !mail.Enabled() {
				httpx.Error(w, http.StatusServiceUnavailable, "mailer_disabled", "mailer is not configured", nil)
				return
			}
			name := body.Name
			if name == "" {
				name = body.To
			}
			err := mail.SendTemplate(req.Context(), "ping",
				[]mailer.Recipient{{Email: body.To, Name: name}},
				map[string]any{
					"Name":   name,
					"SentAt": time.Now().In(loc).Format(time.RFC3339),
				},
				"smoke-test",
			)
			if err != nil {
				httpx.Error(w, http.StatusBadGateway, "send_failed", err.Error(), nil)
				return
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "to": body.To})
		},
	)))

	// ── Integration skeletons (Stage-1) ──────────────────────────
	// Both are loopback-only so a curious user can't trigger a sync
	// without server access. The Service / Importer methods return
	// ErrNotImplemented (501) until the real integration code lands;
	// operators get a clear "stub mode" signal instead of fake
	// success.
	sheetsSvc := sheets.New(*cfg)
	sheetsH := sheets.NewHandler(sheetsSvc)
	r.Method("GET", "/health/sheets", httpx.LoopbackOnly(http.HandlerFunc(sheetsH.Status)))
	r.Method("POST", "/admin/sheets/push", httpx.LoopbackOnly(http.HandlerFunc(sheetsH.Push)))
	r.Method("POST", "/admin/sheets/pull", httpx.LoopbackOnly(http.HandlerFunc(sheetsH.Pull)))

	// /admin/email-move — loopback-only repair for a login that moved before
	// the move carried its references (1C changed the address, everything
	// pointing at the old one stayed behind). Takes {"old":…,"new":…} and
	// answers with how many documents moved. Not on the public vhost; the
	// everyday path is the sync hook below, which needs no operator.
	r.Method("POST", "/admin/email-move", httpx.LoopbackOnly(http.HandlerFunc(
		func(w http.ResponseWriter, req *http.Request) {
			var body struct {
				Old string `json:"old"`
				New string `json:"new"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				httpx.Error(w, http.StatusBadRequest, "bad_json", "old and new addresses required", nil)
				return
			}
			n, err := mongox.MoveEmail(req.Context(), db.DB, body.Old, body.New)
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "move failed", nil)
				return
			}
			nameRewriter.Trigger(req.Context())
			httpx.JSON(w, http.StatusOK, map[string]any{"docsUpdated": n})
		},
	)))

	onecImp := onec.NewImporter(*cfg)
	onecH := onec.NewHandler(onecImp)
	r.Method("GET", "/health/onec", httpx.LoopbackOnly(http.HandlerFunc(onecH.Status)))
	r.Method("POST", "/admin/onec/import", httpx.LoopbackOnly(http.HandlerFunc(onecH.Import)))

	// ── 1C org-structure ingest ───────────────────────────────────
	// The only machine-authenticated surface in the system: no JWT, no
	// user account, authenticated by a shared key in X-API-Key that lives
	// in app_settings and is rotatable from the admin UI. Mounted outside
	// /api/v1's JWT group for exactly that reason.
	//
	// Defence in depth, since this is internet-facing and can write the
	// org structure: constant-time key comparison, an optional source-IP
	// allowlist from config, and a rate limit low enough that a
	// brute-force attempt is hopeless while a legitimate backfill (one
	// batched request per entity) still fits.
	onecSyncLog := onecsync.NewLogRepo(db.DB)
	cardCipher, err := paymentreq.NewCardCipher(cfg.PaymentRequests.CardKey)
	if err != nil {
		slog.Error("paymentreq.card_key_invalid", "err", err)
		os.Exit(1)
	}
	if cardCipher == nil {
		slog.Warn("paymentreq.card_key_not_set", "effect", "card numbers from 1C are not stored")
	}
	paymentRepo := paymentreq.NewRepo(db.DB, cardCipher)
	// The Marketing section: 1C pushes products and stock, the module reads
	// them. Who may open it is the admin's rule in sections.Influence.
	influence.SetBrandPages(cfg.Influence.BrandPages.Main, cfg.Influence.BrandPages.World)
	influenceRepo := influence.NewRepo(db.DB)
	personalCipher, err := influence.NewPersonalCipher(cfg.Influence.PersonalKey)
	if err != nil {
		slog.Error("influence.personal_key_invalid", "err", err)
		os.Exit(1)
	}
	if personalCipher == nil {
		slog.Warn("influence.personal_key_not_set", "effect", "bloggers' delivery details are not stored")
	}
	// The product team's «Є зразок» column: read-only, on a schedule and on
	// demand. Falls back to the Sheets credentials when it has none of its own.
	sampleCreds := cfg.Influence.Samples.CredentialsFile
	if sampleCreds == "" {
		sampleCreds = cfg.Sheets.CredentialsFile
	}
	sampleWorker := influence.NewSampleWorker(
		influence.NewSampleSyncer(
			influence.NewSampleSheet(cfg.Influence.Samples.SpreadsheetID, cfg.Influence.Samples.SheetTitle, sampleCreds),
			influenceRepo),
		influenceRepo, cfg.Influence.Samples.Interval)
	go sampleWorker.Run(ctx)
	go influenceRepo.RunNBURates(ctx)
	influenceH := influence.NewHandler(influenceRepo, personalCipher).WithSamples(sampleWorker)
	onecSyncer := onecsync.NewSyncer(orgRepo, authRepo, mail, settingsStore, orgResolver, onecSyncLog, cfg.PublicURL).
		WithPeopleChangedHook(nameRewriter.Trigger).
		WithEmailMovedHook(func(ctx context.Context, oldEmail, newEmail string) {
			n, err := mongox.MoveEmail(ctx, db.DB, oldEmail, newEmail)
			if err != nil {
				slog.Error("onec.email_move_failed", "old", oldEmail, "new", newEmail, "err", err)
				return
			}
			slog.Info("onec.email_moved", "old", oldEmail, "new", newEmail, "docs_updated", n)
		}).
		WithPaymentRequests(paymentRepo).
		WithInfluence(influenceRepo).
		WithShipments(influence.NewShipmentStore(influenceRepo, personalCipher))
	paymentAccessH := paymentreq.NewAccessHandler(authRepo, paymentRepo, orgResolver).WithJournal(paymentRepo)
	paymentH := paymentreq.NewHandler(paymentRepo, paymentAccessH, authRepo, unitNames{orgResolver}).WithOneCZone(logLoc)
	// The request form: drafts here, the request itself is written by 1C's
	// HTTP service for the author as applicant. With no 1C address the form
	// answers onec_disabled and nothing is sent.
	paymentDraftRepo := paymentreq.NewDraftRepo(db.DB)
	if err := paymentDraftRepo.EnsureIndexes(ctx); err != nil {
		slog.Error("paymentreq.draft_indexes_failed", "err", err)
	}
	paymentOneC := paymentreq.NewOneCClient(cfg.PaymentRequests.OneCURL, cfg.PaymentRequests.OneCUser,
		cfg.PaymentRequests.OneCPassword, cfg.PaymentRequests.OneCTimeout)
	// ZIP archives of the requests (T2bab2d7b): unpacked into files of their
	// own, each read by the model, sent to 1C after the request.
	paymentArchiveRepo := paymentreq.NewArchiveRepo(db.DB)
	if err := paymentArchiveRepo.EnsureIndexes(ctx); err != nil {
		slog.Error("paymentreq.archive_indexes_failed", "err", err)
	}
	paymentArchives := paymentreq.NewArchiveService(ctx, paymentArchiveRepo, fileRepo,
		paymentreq.NewReceiptReader(aiSvc), aiSvc.Allow, paymentOneC)
	paymentSender := paymentreq.NewSender(paymentDraftRepo, paymentOneC, paymentreq.NewFilesSource(fileRepo), paymentOneC.Timeout()).
		WithMirror(paymentRepo).WithArchives(paymentArchives)
	paymentDraftH := paymentreq.NewDraftHandler(paymentDraftRepo, paymentAccessH, paymentOneC, paymentSender,
		func(ctx context.Context, id string) error {
			return fileRepo.DeleteByScope(ctx, files.ScopePaymentRequestDraft, id)
		}).WithSimilar(paymentRepo).
		WithDuplicates(paymentDraftRepo, paymentRepo).
		WithParser(paymentreq.NewDocParser(aiSvc), paymentreq.NewFilesSource(fileRepo)).
		WithArchives(paymentArchives)
	paymentDisputes := paymentreq.NewDisputes(paymentDraftRepo, paymentOneC, paymentreq.NewFilesSource(fileRepo), notifSink)
	paymentDraftH.WithDisputes(paymentDisputes)
	paymentH.WithArchives(paymentArchives)
	fileResolver.WithPaymentRequestDrafts(paymentDraftH)
	fileH.WithDraftFileRemoved(paymentDraftH.DraftFileRemoved).
		WithDraftFileAdded(paymentArchives.DraftFileAdded)
	if paymentOneC.Enabled() {
		// The files of the requests 1C pushes: read into the list as they
		// arrive or change (T7ce2e7ed). Only from this release on — the
		// mirror's old requests are not read all at once.
		if err := paymentRepo.StartFileScan(ctx, time.Now().UTC()); err != nil {
			slog.Error("paymentreq.file_scan_off", "err", err)
		}
		go paymentreq.NewFileScanner(paymentRepo, paymentOneC, paymentArchives).Run(ctx, 30*time.Second)
		go paymentSender.Run(ctx, 30*time.Second)
		go paymentArchives.Run(ctx, 30*time.Second)
		go paymentDisputes.Run(ctx, 2*time.Minute)
	} else {
		slog.Warn("paymentreq.onec_not_configured", "effect", "the payment request form is off")
	}
	paymentNotifier := paymentreq.NewStatusNotifier(authRepo, paymentAccessH, scopeAdapter{orgResolver}, notifSink)
	// The automatic check of accepted requests: their invoice against them,
	// a return to Доработка in 1C, the payment prepared in monobank through
	// the bank gateway. Its history is kept whether it is switched on or not.
	paymentFlows := paymentreq.NewFlowRepo(db.DB)
	if err := paymentFlows.EnsureIndexes(ctx); err != nil {
		slog.Error("paymentreq.flow_indexes_failed", "err", err)
	}
	// Before the worker starts: it saves flows whole.
	if n, err := paymentFlows.DropNoAccess(ctx); err != nil {
		slog.Error("paymentreq.no_access_cleanup_failed", "err", err)
	} else if n > 0 {
		slog.Info("paymentreq.no_access_cleaned", "flows", n)
	}
	paymentH.WithHistory(paymentFlows)
	// The invoice files on the request's page: copied from 1C on first look
	// and kept until 1C changes the request; the check keeps what it reads.
	var paymentDocs *paymentreq.DocCache
	if paymentOneC.Enabled() {
		paymentDocStore := paymentreq.NewDocRepo(db.DB, fileRepo)
		paymentDocs = paymentreq.NewDocCache(paymentDocStore, paymentDocStore, paymentOneC).WithArchives(paymentArchives)
		paymentH.WithDocs(paymentDocs)
	}
	paymentBank := paymentreq.NewBankClient(cfg.PaymentRequests.BankURL, cfg.PaymentRequests.BankKey, cfg.PaymentRequests.BankTimeout)
	paymentH.WithBank(paymentBank)
	paymentPipeline := paymentreq.NewPipeline(paymentFlows, paymentRepo, paymentOneC, paymentreq.NewDocParser(aiSvc),
		paymentBank, cfg.PaymentRequests.BankPoll, 2*paymentOneC.Timeout()+2*time.Minute)
	if paymentDocs != nil {
		paymentPipeline.WithDocs(paymentDocs)
	}
	// Anything but an explicit "act" observes: a typo must not start
	// returning requests to 1C or paying them.
	paymentObserve := cfg.PaymentRequests.CheckMode != "act"
	paymentPipeline.Observing(paymentObserve)
	paymentCheck := cfg.PaymentRequests.Check && paymentOneC.Enabled()
	switch {
	case paymentCheck:
		go paymentPipeline.Run(ctx, time.Minute)
		slog.Info("paymentreq.check_on", "observe", paymentObserve)
		if !paymentBank.Enabled() {
			slog.Warn("paymentreq.bank_not_configured", "effect", "checked requests wait before the bank")
		}
	case cfg.PaymentRequests.Check:
		slog.Warn("paymentreq.check_needs_onec", "effect", "the automatic check is off")
	}
	// 1C's «Передати в банк» (T1bb59f66): only with the check running and
	// the bank configured; otherwise its routes answer 503.
	var paymentHandover *paymentreq.Pipeline
	if paymentCheck && paymentBank.Enabled() {
		paymentHandover = paymentPipeline
	}
	paymentHandoverH := paymentreq.NewHandoverHandler(paymentHandover)
	// An admin's on-demand re-check: observation only, whatever check_mode.
	paymentRecheckH := paymentreq.NewRecheckHandler(ctx, paymentPipeline, paymentFlows, paymentRepo)
	// 1C's status changes wait in the mirror rows' outbox until delivered:
	// history and the check first, then the author's notice (Tb3835f8c).
	paymentOutbox := paymentreq.NewStatusOutbox(paymentRepo, func(ctx context.Context, c paymentreq.StatusChange) error {
		var err error
		if paymentCheck {
			err = paymentPipeline.ObserveOne(ctx, c)
		} else {
			err = paymentPipeline.RecordOne(ctx, c)
		}
		if err != nil {
			return err
		}
		return paymentNotifier.NotifyOne(ctx, c)
	})
	go paymentOutbox.Run(ctx, time.Minute)
	onecSyncer.WithPaymentRequestStatusHook(func(context.Context, []paymentreq.StatusChange) {
		paymentOutbox.Kick()
	})
	// Notices 1C raises (stock back / down to minimum) for the people an
	// admin set per type: inbox + Telegram, repeats of a dedup key dropped.
	noticeRepo := notices.NewRepo(db.DB)
	var noticeTG notices.Telegram
	if bot != nil {
		noticeTG = bot
	}
	noticeSvc := notices.NewService(noticeRepo, authRepo, notifSink, noticeTG)
	noticeH := notices.NewHandler(noticeRepo, authRepo)
	// The office PCs' cleanup reports and the daily check for the runs that
	// didn't happen (package workstations); its notice goes out through
	// noticeSvc to whoever is set for workstation_cleanup.
	wsCheckAt, err := time.Parse("15:04", cfg.Workstations.CheckAt)
	if err != nil {
		slog.Warn("workstations.check_at", "value", cfg.Workstations.CheckAt, "err", err, "using", "09:00")
		wsCheckAt = time.Date(0, 1, 1, 9, 0, 0, 0, time.UTC)
	}
	wsRepo := workstations.NewRepo(db.DB)
	wsSvc := workstations.NewService(wsRepo, noticeSvc, workstations.Config{
		Calendar:       workstations.Calendar{Loc: loc, WorkDays: workDay.Days},
		SilentWorkdays: cfg.Workstations.SilentWorkdays,
		CheckHour:      wsCheckAt.Hour(), CheckMinute: wsCheckAt.Minute(),
		Link: strings.TrimRight(cfg.PublicURL, "/") + "/security",
	})
	wsH := workstations.NewHandler(wsRepo, wsSvc)
	go wsSvc.Run(ctx)
	onecSyncH := onecsync.NewHandler(onecSyncer, orgRepo, authRepo, orgResolver, onecSyncLog).
		WithNotices(noticeSvc)
	logsH := applog.NewHandler(logSink)
	adminH := admin.NewHandler(cfg, bot, mail, oauthClients).WithMailSettings(func() admin.MailSettings {
		m := settingsStore.MailSettings()
		return admin.MailSettings{InForce: settingsH.MailInForce(), Custom: m.Custom(), KeyFromPortal: m.APIKey != "", KeySetAt: m.KeySetAt, KeySetBy: m.KeySetBy}
	}).WithTelegramSettings(func() admin.TelegramSettings {
		on, from, to := tgSettings()
		return admin.TelegramSettings{MentionPush: on, QuietFrom: from, QuietTo: to, Custom: settingsStore.TelegramSettings().Custom()}
	}).WithMCPSettings(func() admin.MCPSettings {
		g := mcpGroups()
		return admin.MCPSettings{WorkTasks: g.WorkTasks, WorkTasksWrite: g.WorkTasksWrite, Materials: g.Materials,
			MaterialsWrite: g.MaterialsWrite, GraphWrite: g.GraphWrite, Custom: settingsStore.MCPSettings().Custom()}
	})
	auditRepo := audit.NewRepo(db.DB)
	auditH := audit.NewHandler(auditRepo)
	// Every change an admin makes is journaled by this one middleware on the
	// admin route groups, so a new admin endpoint can't be left out.
	auditMW := audit.Middleware(auditRepo)
	adminAccessH := admin.NewAccessHandler(authRepo, scopeAdapter{orgResolver}, sectionsSvc, paymentRepo).WithPosts(orgResolver)
	adminHistoryH := admin.NewHistoryHandler(auditRepo, sectionsRepo)

	r.Route("/api/v1/integrations/onec", func(r chi.Router) {
		// One 1C exchange is a burst: a DOWNLOAD reads every list back,
		// deletes what OpsCore has extra one request at a time, then posts
		// the access list — at 1 rps / burst 5 the tail got 429 on every
		// run. The key (32 random chars) and the optional CIDR list are the
		// perimeter; this only caps a runaway client.
		r.Use(httpx.IPRateLimit(20, 100))
		r.Use(httpx.RequireCIDR(splitCSV(cfg.OneC.AllowCIDRs)))
		r.Use(httpx.RequireAPIKey(settingsStore.OneCAPIKey))

		r.Post("/units", onecSyncH.UpsertUnits)
		r.Delete("/units/{ref}", onecSyncH.DeleteUnit)
		r.Post("/employees", onecSyncH.UpsertEmployees)
		r.Delete("/employees/{ref}", onecSyncH.DeleteEmployee)
		r.Post("/assignments", onecSyncH.UpsertAssignments)
		r.Delete("/assignments", onecSyncH.DeleteAssignment)
		r.Post("/payment-requests", onecSyncH.UpsertPaymentRequests)
		r.Delete("/payment-requests/{ref}", onecSyncH.DeletePaymentRequest)
		r.Post("/payment-request-access", onecSyncH.SetPaymentRequestAccess)
		// Finance's «Передати в банк»: may it go, and handing it over.
		r.Get("/payment-requests/{ref}/bank", paymentHandoverH.Ready)
		r.Post("/payment-requests/{ref}/bank", paymentHandoverH.Hand)
		// Influence module: the catalogue and its stock.
		r.Post("/products", onecSyncH.UpsertProducts)
		r.Delete("/products/{ref}", onecSyncH.DeleteProduct)
		r.Post("/stock", onecSyncH.UpsertStock)
		r.Post("/promo-sales", onecSyncH.UpsertPromoSales)
		// The parcel hand-off: 1C pulls what is ready, acknowledges each
		// with the document it made, and pushes that document back.
		r.Get("/shipment-requests", onecSyncH.ShipmentRequests)
		r.Post("/shipment-requests/{id}/accept", onecSyncH.AcceptShipmentRequest)
		r.Post("/shipment-requests/{id}/reject", onecSyncH.RejectShipmentRequest)
		r.Post("/shipment-documents", onecSyncH.UpsertShipmentDocs)
		// Notifications for the team (package notices).
		r.Post("/notifications", onecSyncH.PostNotices)

		// Read-back for reconciliation. Incremental pushes can silently
		// drift if 1C misses a call; there's no way to prevent that
		// server-side, so the fix is to make it findable.
		r.Get("/units", onecSyncH.Units)
		r.Get("/employees", onecSyncH.Employees)
		r.Get("/assignments", onecSyncH.Assignments)
		r.Get("/payment-requests", onecSyncH.PaymentRequests)
		r.Get("/products", onecSyncH.Products)
		r.Get("/stock", onecSyncH.Stock)
		r.Get("/health", onecSyncH.Health)
	})

	// The cleanup script on the office PCs reports each run here. Its own
	// key (app_settings, rotated on /admin/integrations/workstations): it
	// sits in a file the PC's user can read, so it opens only this write.
	// TRANSITIONAL: one key for every PC, until each PC is registered with
	// a key of its own.
	// After a PC was offline its outbox flushes up to 50 reports in a row,
	// and the office sits behind one address — the limit is loose.
	r.Route("/api/v1/integrations/workstations", func(r chi.Router) {
		r.Use(httpx.IPRateLimit(50, 500))
		r.Use(httpx.RequireCIDR(splitCSV(cfg.Workstations.AllowCIDRs)))
		r.Use(httpx.RequireAPIKey(settingsStore.WorkstationAPIKey))
		r.Post("/cleanup-runs", wsH.PostRun)
	})

	// The 1C audit agent's headless runs are logged by their wrapper on the
	// agent's host, which knows tokens, cost and duration and holds no
	// token: its own key (app_settings, /admin/integrations/onec-audit),
	// and the record is written as the agent account set beside it.
	r.Route("/api/v1/integrations/onec-audit", func(r chi.Router) {
		r.Use(httpx.IPRateLimit(5, 50))
		r.Use(httpx.RequireCIDR(splitCSV(cfg.OneCAudit.RunnerAllowCIDRs)))
		r.Use(httpx.RequireAPIKey(settingsStore.OneCAuditRunnerAPIKey))
		r.Post("/runs", oneCAuditRunnerH.LogRun)
	})

	// Rate limit on auth endpoints — 1 req/sec per IP, burst 5. clientIP()
	// takes the entry Apache adds to X-Forwarded-For, so the real client is bucketed.
	authLimit := httpx.IPRateLimit(1, 5)

	// OAuth discovery documents. The issuer carries the /api/v1/oauth path;
	// the primary copies are mounted under /api/v1/oauth/.well-known inside
	// the /api/v1 route block below. The root copies here are
	// required by Claude Code, which probes the RFC 8414 path-inserted URLs
	// (/.well-known/<doc>/api/v1/oauth) first and fails on the SPA's HTML;
	// Apache must proxy them (deploy/apache-opscore.conf).
	if oauthH != nil && cfg.MCP.Enabled {
		r.Get("/.well-known/oauth-protected-resource", oauthH.ProtectedResourceMetadata)
		r.Get("/.well-known/oauth-protected-resource/*", oauthH.ProtectedResourceMetadata)
	}
	if oauthH != nil {
		r.Get("/.well-known/oauth-authorization-server", oauthH.AuthServerMetadata)
		r.Get("/.well-known/oauth-authorization-server/*", oauthH.AuthServerMetadata)
		r.Get("/.well-known/openid-configuration", oauthH.AuthServerMetadata)
		r.Get("/.well-known/openid-configuration/*", oauthH.AuthServerMetadata)
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", httpx.Health(db.Ping))
		// Public: the sign-in page shows it.
		r.Get("/branding", func(w http.ResponseWriter, _ *http.Request) {
			httpx.JSON(w, http.StatusOK, map[string]string{"companyName": cfg.CompanyName})
		})
		// Public, but rate-limited to blunt brute-force.
		r.Group(func(r chi.Router) {
			r.Use(authLimit)
			r.Post("/auth/login", authH.Login)
			r.Post("/auth/refresh", authH.Refresh)
			r.Post("/auth/forgot-password", authH.ForgotPassword)
			r.Post("/auth/reset-password", authH.ResetPassword)
		})

		// OAuth endpoints for MCP clients — public by protocol (the flow
		// itself carries the credentials). A more generous limiter than
		// /auth/login: every user's claude.ai connector refreshes its
		// 15-minute token from claude.ai's SHARED server egress IP, so all
		// refreshes land in one bucket; the tight /auth/login budget would
		// 429 legitimate refreshes. Per-email brute-force protection comes
		// from the lockout (shared with /auth/login), not this limiter.
		if oauthH != nil {
			oauthLimit := httpx.IPRateLimit(10, 40)
			r.Group(func(r chi.Router) {
				r.Use(oauthLimit)
				if cfg.MCP.Enabled {
					r.Post("/oauth/register", oauthH.Register)
				}
				r.Get("/oauth/authorize", oauthH.AuthorizePage)
				r.Post("/oauth/token", oauthH.Token)
				r.Post("/oauth/revoke", oauthH.Revoke)
			})
			// The login form's submit is a person's browser checking a
			// password, not claude.ai's shared egress: /auth/login's budget.
			r.With(authLimit).Post("/oauth/authorize", oauthH.AuthorizeSubmit)
			// Discovery under /api/v1/oauth/.well-known — the canonical,
			// Apache-proxied location a path-carrying issuer resolves to.
			// No rate limit: cacheable public metadata.
			if cfg.MCP.Enabled {
				r.Get("/oauth/.well-known/oauth-protected-resource", oauthH.ProtectedResourceMetadata)
			}
			r.Get("/oauth/jwks", oauthH.JWKS)
			r.Get("/oauth/.well-known/oauth-authorization-server", oauthH.AuthServerMetadata)
			r.Get("/oauth/.well-known/openid-configuration", oauthH.AuthServerMetadata)
		}

		// WebSocket endpoint. Auth happens inline via ?token=<jwt> because the
		// browser can't set Authorization on a WebSocket handshake.
		r.Get("/ws", realtime.ServeWS(hub, jwtSecret))

		// MCP endpoint (streamable HTTP, stateless) — read-only graph
		// queries for the external agent, same open-to-authenticated tier
		// as the catalog/matrix reads. Its own group rather than the big
		// authenticated one so ResourceChallenge wraps the JWT middleware:
		// a 401 here must carry the WWW-Authenticate challenge that points
		// OAuth-capable MCP clients at the discovery metadata.
		if mcpH != nil {
			r.Group(func(r chi.Router) {
				// Point discovery at the /api-mounted PRM so the whole chain
				// stays under the already-proxied /api/* — no root routes,
				// no Apache change.
				r.Use(oauth.ResourceChallenge(oauth.Origin(cfg.PublicURL) + oauth.AuthBasePath + "/.well-known/oauth-protected-resource"))
				// Scoped auth: accepts both a full user token (the Мозок bot
				// forwards one) and an OAuth-issued MCP-only token (claude.ai
				// connectors). The MCP-only token is rejected everywhere else.
				r.Use(httpx.JWTAuthScoped(jwtSecret, httpx.ScopeMCP))
				r.Use(httpx.RequirePasswordChanged)
				r.Use(httpx.CurrentGrants(grantCache))
				r.Handle("/mcp", mcpH)
			})
		}

		// Authenticated.
		r.Group(func(r chi.Router) {
			r.Use(httpx.JWTAuth(jwtSecret))
			r.Use(httpx.RequirePasswordChanged)
			r.Use(httpx.CurrentGrants(grantCache))

			r.Post("/auth/logout", authH.Logout)
			r.Get("/auth/me", authH.Me)

			// What the web app needs from the server config: the
			// short-link domain (s.example.com) it builds /p/<slug> and
			// /t/<ref> links on (empty means "use this origin"), and the
			// brand pages the Marketing section offers.
			r.Get("/app-config", func(w http.ResponseWriter, _ *http.Request) {
				httpx.JSON(w, http.StatusOK, map[string]any{
					"shortUrl":   cfg.ShortURL,
					"brandPages": map[string]string{"main": influence.PageMain, "world": influence.PageWorld},
				})
			})
			r.Post("/auth/change-password", authH.ChangePassword)

			r.Get("/responsibility-map", respH.GetMap)
			r.Get("/responsibility-map/macros/{macro}", respH.GetMacro)
			// Process catalog + responsibility matrix reads — open to every
			// authenticated user (same tier as /responsibility-map, which
			// they will eventually replace). Writes live in the
			// RequireSystemAdminOrChief group below.
			r.Get("/responsibility/catalog", respCatalogH.List)
			r.Get("/responsibility/matrix", respMatrixH.List)
			r.Get("/dashboard", dashH.Get)
			r.Get("/me/dashboard", meH.Get)
			r.Get("/time-report", timeReportH.Person)
			r.Get("/time-report/team", timeReportH.Team)
			r.Get("/time-report/export", timeReportH.Export)
			r.Get("/me/payment-request-access", paymentAccessH.Mine)
			r.Get("/me/sections", sectionsH.Mine)
			// Each answer filters by the caller's own access; payment details
			// have their own route so that viewing them lands in the log.
			r.Get("/payment-requests", paymentH.List)
			r.Get("/payment-requests/applicants", paymentH.Applicants)
			r.Get("/payment-requests/filter-options", paymentH.FilterOptions)
			r.Get("/payment-requests/{ref}", paymentH.Get)
			r.Get("/payment-requests/{ref}/payment-details", paymentH.PaymentDetails)
			r.Get("/payment-requests/{ref}/history", paymentH.History)
			r.Get("/payment-requests/{ref}/files", paymentH.Files)
			r.Get("/payment-requests/{ref}/files/{n}", paymentH.File)
			r.Get("/payment-requests/{ref}/archive", paymentH.RequestArchive)
			r.Get("/payment-requests/{ref}/archive/files/{sha}", paymentH.RequestArchiveFile)
			// The request form: 1C's lists for the caller as applicant, and
			// the caller's own drafts. Send writes the request in 1C.
			r.Get("/payment-request-form/context", paymentDraftH.FormContext)
			r.Get("/payment-request-form/choices/{kind}", paymentDraftH.FormChoices)
			r.Get("/payment-request-form/similar", paymentDraftH.FormSimilar)
			r.Get("/payment-request-form/duplicates", paymentDraftH.FormDuplicates)
			r.Get("/payment-request-form/supplier-check", paymentDraftH.FormSupplierCheck)
			r.Get("/payment-request-form/iban-check", paymentDraftH.FormIBANCheck)
			r.Get("/payment-request-drafts", paymentDraftH.ListDrafts)
			r.Post("/payment-request-drafts", paymentDraftH.CreateDraft)
			r.Get("/payment-request-drafts/{id}", paymentDraftH.GetDraft)
			r.Put("/payment-request-drafts/{id}", paymentDraftH.SaveDraft)
			r.Delete("/payment-request-drafts/{id}", paymentDraftH.DeleteDraft)
			r.Post("/payment-request-drafts/{id}/send", paymentDraftH.SendDraft)
			r.Post("/payment-request-drafts/{id}/cancel", paymentDraftH.CancelDraft)
			r.Post("/payment-request-drafts/{id}/parse", paymentDraftH.ParseDocument)
			r.Get("/payment-request-drafts/{id}/archive", paymentDraftH.DraftArchive)
			r.Post("/payment-request-drafts/{id}/archive/retry", paymentDraftH.RetryArchive)
			r.Get("/payment-request-drafts/{id}/archive/files/{sha}", paymentDraftH.DraftArchiveFile)
			// The caller's own Telegram connection — bot handle for the
			// /me card, link state, and portal-delivered link codes.
			// The Marketing section. Access is the admin's rule alone
			// (sections.Influence) — a system admin is not let in by role.
			r.Group(func(r chi.Router) {
				r.Use(sections.Require(sectionsSvc, sections.Influence))
				influenceH.ContentRoutes(r)
				influenceH.RulesRoutes(r)
				r.Get("/influence/products", influenceH.Products)
				r.Get("/influence/stock", influenceH.Stock)
				r.Get("/influence/warehouses", influenceH.Warehouses)
				// The directories the team keeps itself. Delivery details
				// have a route of their own so reading them is deliberate.
				r.Get("/influence/bloggers", influenceH.Bloggers)
				r.Post("/influence/bloggers", influenceH.CreateBlogger)
				r.Get("/influence/bloggers/{id}", influenceH.Blogger)
				r.Put("/influence/bloggers/{id}", influenceH.UpdateBlogger)
				r.Delete("/influence/bloggers/{id}", influenceH.ArchiveBlogger)
				r.Get("/influence/bloggers/{id}/shipping", influenceH.Shipping)
				r.Put("/influence/bloggers/{id}/shipping", influenceH.SetShipping)
				r.Get("/influence/countries", influenceH.Countries)
				r.Put("/influence/countries/{code}", influenceH.SaveCountry)
				r.Get("/influence/countries/{code}/card", influenceH.CountryCard)
				r.Get("/influence/countries/{code}/partners", influenceH.CountryPartners)
				r.Post("/influence/countries/{code}/partners", influenceH.CountryPartners)
				r.Patch("/influence/countries/{code}/partners/{id}", influenceH.CountryPartners)
				r.Delete("/influence/countries/{code}/partners/{id}", influenceH.CountryPartners)
				r.Get("/influence/plans", influenceH.Plans)
				r.Get("/influence/plans/{month}", influenceH.Plan)
				r.Put("/influence/plans/{month}", influenceH.SavePlan)
				r.Patch("/influence/plans/{month}/rows/{country}", influenceH.PatchGoal)
				r.Delete("/influence/plans/{month}/rows/{country}", influenceH.DeleteGoal)
				r.Put("/influence/plans/{month}/order", influenceH.SetGoalOrder)
				r.Get("/influence/quarters", influenceH.Quarters)
				r.Post("/influence/quarters", influenceH.SaveQuarter)
				r.Get("/influence/country-notes", influenceH.CountryNotes)
				r.Put("/influence/country-notes/{month}/{country}", influenceH.SaveCountryNote)
				r.Get("/influence/samples", influenceH.Samples)
				r.Post("/influence/samples/sync", influenceH.SyncSamples)
				// Putting a parcel together for a blogger: every rule is a
				// warning the manager may override with a reason.
				r.Get("/influence/requests", influenceH.Requests)
				r.Post("/influence/requests", influenceH.CreateRequest)
				r.Get("/influence/requests/check", influenceH.CheckProduct)
				r.Get("/influence/requests/{id}", influenceH.GetRequest)
				r.Put("/influence/requests/{id}", influenceH.UpdateRequest)
				r.Delete("/influence/requests/{id}", influenceH.DeleteRequest)
				r.Post("/influence/requests/{id}/ready", influenceH.ReadyRequest)
				// Ads: plan against fact, and the formulas behind the score.
				r.Get("/influence/ads", influenceH.Ads)
				// The goals block: a row per country, computed where the money is.
				r.Get("/influence/ads/goals", influenceH.AdGoals)
				r.Get("/influence/ads/recommend", influenceH.AdRecommend)
				r.Get("/influence/ads/by-country", influenceH.AdPlanCountries)
				r.Get("/influence/ads/referrals", influenceH.AdReferrals)
				r.Get("/influence/shipments", influenceH.Shipments)
				// The «Динаміка» block and the months the period picker offers.
				r.Get("/influence/ads/dynamics", influenceH.AdDynamics)
				r.Get("/influence/ads/months", influenceH.AdMonths)
				r.Get("/influence/romi", influenceH.ROMI)
				r.Post("/influence/ads", influenceH.CreateAd)
				r.Post("/influence/ads/quick", influenceH.AdQuick)
				r.Put("/influence/ads/{id}", influenceH.UpdateAd)
				r.Delete("/influence/ads/{id}", influenceH.CancelAd)
				r.Post("/influence/ads/{id}/extra", influenceH.AddExtra)
				r.Post("/influence/ads/{id}/decide", influenceH.DecideExtra)
				r.Post("/influence/ads/{id}/page-ok", influenceH.ResolvePage)
				// Moving the MVP's data in, for as long as the move lasts.
				r.Post("/influence/transfer/preview", influenceH.TransferPreview)
				r.Post("/influence/transfer/commit", influenceH.TransferCommit)
			})
			r.Get("/telegram", tgH.Get)
			r.Post("/telegram/pause", tgH.SetPaused)
			r.Delete("/telegram", tgH.Unlink)
			r.Get("/calendar/events", calH.Get)

			// In-app notifications inbox — every authenticated user
			// reads / marks their own. Recipient is taken from the
			// JWT, never from the request body or query.
			r.Get("/notifications", notifH.Get)
			r.Post("/notifications/{id}/read", notifH.MarkRead)
			r.Post("/notifications/read-all", notifH.MarkAllRead)

			// File attachments on tasks + comments. Upload is multi-
			// part with `file` blob + `scope` + `scopeRef`; download
			// streams metadata-checked content. Permission is gated
			// per-scope via the task repo — see files/parent.go.
			r.Post("/files", fileH.Upload)
			r.Get("/files", fileH.List)
			r.Get("/files/archive", fileH.Archive)
			r.Get("/files/{id}", fileH.Download)
			r.Get("/files/{id}/sheets", fileH.Sheets)
			r.Get("/files/{id}/document", fileH.Document)
			r.Delete("/files/{id}", fileH.Delete)

			// Company document portal — every authenticated user reads;
			// the import wizard and all mutations sit in the admin/chief
			// group below. The static route must precede the {id} match.
			r.Get("/documents", docH.List)
			r.Get("/documents/search", docH.Search)
			r.Post("/documents/markdown-preview", docH.MarkdownPreview)
			r.Get("/documents/{id}", docH.Get)
			// Who reads a document and who edits it — for those who edit it.
			r.Post("/documents/audience", docH.AudienceDraft)
			r.Get("/documents/{id}/audience", docH.Audience)
			// Who read a closed document — for whoever edits it.
			r.Get("/documents/{id}/reads", docH.Reads)
			// Project materials: a project's editor writes documents bound to
			// their own project, so create / patch / delete / link are open
			// here and each handler judges the caller (admins do all).
			r.Post("/documents", docH.Create)
			r.Patch("/documents/{id}", docH.Patch)
			r.Delete("/documents/{id}", docH.Delete)
			r.Put("/documents/{id}/versions", docH.SetVersions)
			r.Post("/documents/{id}/translation-confirmed", docH.ConfirmTranslation)
			r.Post("/documents/{id}/projects", docH.Link)
			r.Delete("/documents/{id}/projects/{projectId}", docH.Unlink)
			// Wiki sections: everyone reads the tree; each write judges the
			// caller — an admin, or a holder of the wiki_editor grant on their
			// own sections.
			r.Get("/wiki/rubrics", docH.ListRubrics)
			r.Post("/wiki/rubrics", docH.CreateRubric)
			r.Patch("/wiki/rubrics/{id}", docH.PatchRubric)
			r.Delete("/wiki/rubrics/{id}", docH.DeleteRubric)
			// The review screen: review reports with their table of contents.
			// The reports are documents of the review section; the screen is
			// the section's too.
			r.Group(func(r chi.Router) {
				r.Use(sections.Require(sectionsSvc, sections.Review))
				r.Get("/reviews", docH.Reviews)
				r.Get("/reviews/{id}", docH.Review)
			})
			mountOneCAudit(r, oneCAuditH, sectionsSvc)
			// The security section: the office PCs' cleanup runs.
			r.Group(func(r chi.Router) {
				r.Use(sections.Require(sectionsSvc, sections.Security))
				r.Get("/security/workstations", wsH.List)
				r.Get("/security/workstations/{computer}", wsH.Get)
				r.Patch("/security/workstations/{computer}", wsH.Patch)
			})

			// Vacation requests — every authenticated user can submit
			// their own; managers + admins can decide. Visibility on
			// list/get is enforced inside the handler.
			r.Post("/vacation-requests", vacH.Create)
			r.Get("/vacation-requests", vacH.List)
			r.Get("/vacation-requests/{id}", vacH.Get)
			r.Post("/vacation-requests/{id}/approve", vacH.Approve)
			r.Post("/vacation-requests/{id}/reject", vacH.Reject)
			r.Post("/vacation-requests/{id}/cancel", vacH.Cancel)

			// Sick leave self-report (Phase H2.3) — author-only by
			// design; admin can also delete on behalf via the same
			// route. List returns only the caller's own records.
			r.Post("/sick-records", sickH.Create)
			r.Get("/sick-records", sickH.List)
			r.Delete("/sick-records/{id}", sickH.Delete)

			// Unit labels only — no members, no heads. Every authenticated
			// caller needs these to name the department that owns a task or a
			// business process; the people-bearing /org/tree stays gated.
			r.Get("/org/units", orgH.Units)
			// The staff directory behind every person picker: name, email,
			// post and department of each active account, plus whether the
			// caller may assign them. Open to everyone on purpose (reviewers,
			// participants and mentions can be any colleague); no HR fields,
			// so it is not a second /users.
			r.Get("/people", userH.People)

			r.Get("/tasks", taskH.List)
			r.Post("/tasks", taskH.Create)
			// A task by its id or the leading part of it — /task/{ref} links
			// and ids pasted into chat. Static segment, so /tasks/{id} cannot
			// shadow it.
			r.Get("/tasks/resolve/{ref}", taskH.Resolve)
			r.Post("/tasks/audience", audienceH.TaskDraft)
			r.Get("/tasks/{id}", taskH.Get)
			r.Get("/tasks/{id}/audience", audienceH.Task)
			r.Get("/tasks/{id}/parts", taskH.Parts)
			r.Patch("/tasks/{id}", taskH.Patch)
			r.Post("/tasks/{id}/move", taskH.Move)
			r.Put("/tasks/{id}/blocked-reason", taskH.SetBlockedReason)
			r.Post("/tasks/{id}/unpack", taskH.Unpack)
			r.Post("/tasks/{id}/unpack/suggest", taskH.SuggestUnpack)
			r.Get("/ai/status", aiH.Status)
			r.Post("/tasks/{id}/checkpoints/{cpId}", taskH.SetCheckpoint)
			// Defer a task until a date — it leaves the attention buckets
			// until SnoozeSweeper wakes it and the inbox says why.
			r.Post("/tasks/{id}/snooze", taskH.Snooze)
			r.Delete("/tasks/{id}/snooze", taskH.Unsnooze)
			r.Post("/tasks/{id}/checkins", taskH.AddCheckin)
			r.Post("/tasks/{id}/escalations", taskH.AddEscalation)
			r.Post("/tasks/{id}/escalations/{escId}/resolve", taskH.ResolveEscalation)
			r.Post("/tasks/{id}/comments", taskH.AddComment)
			r.Patch("/tasks/{id}/comments/{commentId}", taskH.EditComment)
			r.Delete("/tasks/{id}/comments/{commentId}", taskH.DeleteComment)
			// Deadline change requests — the assignee asks, the author
			// decides. Needed because responsible[] can no longer move a
			// deadline directly.
			r.Post("/tasks/{id}/acceptance", taskH.RespondAcceptance)
			r.Post("/tasks/{id}/deadline-requests", taskH.RequestDeadlineChange)
			r.Post("/tasks/{id}/deadline-requests/{reqId}/decide", taskH.DecideDeadlineChange)
			r.Post("/tasks/{id}/kudos", taskH.AddKudos)
			// Time tracking. Start/stop drives the stopwatch; the bare
			// POST records an amount typed in after the fact. Both are
			// gated by CanProgressTask — logging time is a progress
			// report, like a check-in.
			// The one read: the caller's own running clock, wherever it
			// is, for the shell's floating indicator. A static segment,
			// so /tasks/{id} cannot shadow it.
			r.Get("/tasks/time/running", taskH.RunningTimer)
			r.Post("/tasks/{id}/time", taskH.AddTimeEntry)
			r.Post("/tasks/{id}/time/start", taskH.StartTimer)
			r.Post("/tasks/{id}/time/stop", taskH.StopTimer)
			r.Patch("/tasks/{id}/time/{entryId}", taskH.PatchTimeEntry)
			r.Delete("/tasks/{id}/time/{entryId}", taskH.DeleteTimeEntry)
			r.Post("/tasks/{id}/steps", taskH.AddStep)
			r.Patch("/tasks/{id}/steps/{stepId}", taskH.PatchStep)
			r.Delete("/tasks/{id}/steps/{stepId}", taskH.DeleteStep)
			r.Post("/tasks/{id}/steps/reorder", taskH.ReorderSteps)
			r.Delete("/tasks/{id}", taskH.Delete)
			r.Post("/tasks/bulk-move", taskH.BulkMove)
			r.Post("/tasks/bulk-priority", taskH.BulkPriority)

			r.Get("/templates", tplH.List)
			r.Post("/templates", tplH.Create)
			r.Patch("/templates/{id}", tplH.Patch)
			r.Delete("/templates/{id}", tplH.Delete)

			r.Get("/playbooks", pbH.List)
			r.Post("/playbooks", pbH.Create)
			r.Get("/playbooks/{id}", pbH.Get)
			r.Patch("/playbooks/{id}", pbH.Patch)
			r.Post("/playbooks/{id}/archive", pbH.Archive)
			r.Delete("/playbooks/{id}", pbH.Delete)
			r.Post("/playbooks/{id}/instantiate", pbH.Instantiate)
			r.Get("/runs", pbH.ListRuns)
			r.Get("/runs/{id}", pbH.GetRun)
			r.Patch("/runs/{id}/reschedule", pbH.Reschedule)
			r.Post("/runs/{id}/cancel", pbH.CancelRun)

			// Projects — the manual "playbook-run" — a user-built
			// container that groups tasks under one umbrella. CRUD is
			// available to every authenticated user; edit / delete is
			// gated to creator-or-admin inside the handler.
			r.Get("/projects", projectsH.List)
			r.Post("/projects", projectsH.Create)
			r.Post("/projects/audience", audienceH.ProjectDraft)
			projectsH.RoutePlan(r)
			r.Get("/projects/{id}", projectsH.Get)
			r.Get("/projects/{id}/tasks", projectsH.Tasks)
			r.Get("/projects/{id}/audience", audienceH.Project)
			r.Patch("/projects/{id}", projectsH.Patch)
			r.Delete("/projects/{id}", projectsH.Delete)

			r.Get("/bp", bpH.List)
			r.Post("/bp", bpH.Create)
			r.Get("/bp/{id}", bpH.Get)
			r.Patch("/bp/{id}", bpH.Patch)
			r.Post("/bp/{id}/move", bpH.Move)
			r.Post("/bp/{id}/review", bpH.Review)
			r.Get("/bp/{id}/tasks", taskH.ListByBP)
			r.Delete("/bp/{id}", bpH.Delete)

			r.Get("/recurring", recH.List)
			r.Post("/recurring", recH.Create)
			r.Patch("/recurring/{id}", recH.Patch)
			r.Patch("/recurring/{id}/active", recH.SetActive)
			r.Delete("/recurring/{id}", recH.Delete)

			// Responsibility-matrix + process-catalog writes (admins and the
			// matrix_editor grant) and the document portal's (admins only).
			mountResponsibilityWrites(r, auditMW, respCatalogH, respMatrixH, respImportH)
			mountDocumentAdminWrites(r, auditMW, docH)

			// The knowledge graph and the bot-guide's web dialog are in
			// testing: admins and the people the knowledge_graph section
			// names (admin screen "Доступ", /admin/access). Import and edits additionally
			// take the graph_editor grant (or admin). The MCP graph tools are
			// not behind this gate.
			r.Group(func(r chi.Router) {
				r.Use(sections.Require(sectionsSvc, sections.KnowledgeGraph))
				r.Get("/graph/import/last", graphImportH.Last)
				r.Get("/graph/overview", wikiH.Overview)
				r.Get("/graph/search", wikiH.Search)
				r.Get("/graph/node/{key}", wikiH.Node)
				r.Get("/graph/map", wikiH.Map)
				r.Get("/graph/edges", graphH.ListEdges)
				r.Get("/graph/concepts", graphH.ListConcepts)
				r.Get("/graph/directions", graphH.ListDirections)
				r.Get("/graph/defects", graphH.ListDefects)
				r.Get("/graph/history", graphH.History)
				r.Post("/guide/ask", guideWebH.Ask)
				r.Post("/guide/reset", guideWebH.Reset)
				r.Get("/guide/test-results", guideWebH.Results)
				r.Put("/guide/test-results/{test}", guideWebH.SaveResult)
				r.Get("/guide/tests", guideSuiteH.Tests)
				r.Group(func(r chi.Router) {
					r.Use(httpx.RequireGraphEditor)
					// The acceptance suite is the architect's file: whoever
					// may edit the graph loads its new edition.
					r.Post("/guide/tests/import", guideSuiteH.Import)
					r.Post("/graph/import/preview", graphImportH.Preview)
					r.Post("/graph/import/commit", graphImportH.Commit)
					r.Get("/graph/export", wikiH.Export)
					mountGraphWrites(r, graphH)
				})
			})

			r.Group(func(r chi.Router) {
				r.Use(httpx.RequireSystemAdminOrChief)
				r.Get("/analytics/exec-dashboard", analyticsH.ExecDashboard)
				r.Get("/analytics/workload", analyticsH.Workload)
				r.Get("/analytics/performance", analyticsH.Performance)
				r.Get("/analytics/person/{email}", analyticsH.Person)
				r.Get("/analytics/person/{email}/tasks", analyticsH.PersonTasks)
				r.Get("/analytics/trends", analyticsH.Trends)
				r.Get("/analytics/task-changes", analyticsH.TaskChanges)
				r.Post("/reports/meeting-protocol", reportsH.MeetingProtocol)
				// The reporting line, derived from the 1C tree over `users`.
				// The hand-maintained `team_members` directory that used to
				// live at /team is gone: it was a second roster nobody kept in
				// step with 1C, and every screen that showed it now reads the
				// tree instead.
				r.Get("/team/my", userH.MyTeam)
				r.Get("/users", userH.List)
				// Org tree, gated the same way as /users because it carries
				// the same staff-directory information (names, who reports
				// where). Widening it to every authenticated user is a
				// deliberate product decision for the phase that rebuilds
				// /team on top of it, not something to do by accident here.
				r.Get("/org/tree", orgH.Tree)
				r.Get("/bp-candidates/{id}", bpH.GetCandidate)
				r.Post("/bp-candidates/{id}/dismiss", bpH.DismissCandidate)
				r.Get("/bonuses", bonusH.Get)
				r.Get("/kudos/leaderboard", meH.Leaderboard)
			})
			r.Group(func(r chi.Router) {
				r.Use(httpx.RequireSystemAdmin)
				r.Use(auditMW)
				r.Get("/analytics/management-health", analyticsH.ManagementHealth)
				// Bot-guide request registry (graph spec 6 §5): offline reporting only.
				r.Get("/guide/requests", guideH.Requests)
				r.Get("/guide/stats", guideH.Stats)
				r.Post("/users", userH.Create)
				r.Patch("/users/{id}", userH.Patch)
				if paymentOneC.Enabled() {
					r.Get("/admin/payment-requests/recheck", paymentRecheckH.Status)
					r.Post("/admin/payment-requests/recheck", paymentRecheckH.Bulk)
					r.Post("/admin/payment-requests/{ref}/recheck", paymentRecheckH.One)
				}
				r.Get("/users/{id}/payment-request-access", paymentAccessH.Get)
				r.Put("/users/{id}/payment-request-access", paymentAccessH.Set)
				r.Get("/users/{id}/wiki-editor", docH.WikiEditor)
				r.Put("/users/{id}/wiki-editor", docH.SetWikiEditor)
				// Who may open each restricted section (sections.Registry).
				r.Get("/admin/sections", sectionsH.List)
				r.Put("/admin/sections/{key}", sectionsH.Put)
				r.Put("/admin/sections/{key}/people/{id}", sectionsH.PutPerson)
				r.Get("/admin/sections/{key}/log", sectionsH.Log)
				// Everyone's access across sections and grants, with the way in.
				r.Get("/admin/access", adminAccessH.Access)
				r.Get("/admin/access/{id}/history", adminHistoryH.History)
				r.Post("/users/{id}/reset-password", userH.ResetPassword)
				r.Post("/users/{id}/revoke-sessions", userH.RevokeSessions)
				r.Post("/users/{id}/telegram/pause", userH.SetTelegramPaused)
				r.Delete("/users/{id}/telegram", userH.UnlinkTelegram)
				r.Delete("/users/{id}", userH.Delete)
				// Fold a 1C-created duplicate into an existing account —
				// moves the 1C link without touching the target's admin
				// rights or credentials.
				r.Post("/users/{id}/merge", userH.Merge)
				// Hard task delete is admin-only by design — destructive
				// cleanup tool (test data before release), not part of the
				// everyday flow. The ordinary DELETE /tasks/{id} (above) is a
				// soft archive with the broader creator-or-admin gate.
				r.Post("/tasks/bulk-delete", taskH.BulkDelete)
				r.Delete("/tasks/{id}/purge", taskH.Purge)
				// Same cleanup tool for a playbook run: the run and every
				// task it spawned, any status. POST /runs/{id}/cancel is the
				// everyday path.
				r.Delete("/runs/{id}", pbH.DeleteRun)

				// Runtime integration settings. The 1C key is generated
				// server-side and returned exactly once by the rotate
				// endpoint — there is deliberately no read path for it.
				r.Get("/admin/settings", settingsH.Get)
				r.Patch("/admin/settings", settingsH.Patch)
				r.Post("/admin/settings/onec-key", settingsH.RotateOneCKey)
				r.Post("/admin/settings/workstation-key", settingsH.RotateWorkstationKey)
				r.Post("/admin/settings/onec-audit-runner-key", settingsH.RotateOneCAuditRunnerKey)
				// Bot-guide instruction editor and its history. The key is
				// the AI module's (below), not the guide's own.
				r.Get("/admin/settings/guide-prompt", settingsH.GuidePrompt)
				r.Put("/admin/settings/guide-prompt", settingsH.SetGuidePrompt)
				r.Delete("/admin/settings/guide-prompt", settingsH.RevertGuidePrompt)
				r.Get("/admin/settings/guide-prompt/versions", settingsH.PromptVersions)
				r.Get("/admin/settings/guide-prompt/versions/{id}", settingsH.PromptVersion)
				// AI assistant. The Anthropic key is write-only: PUT sets or
				// (empty) clears it, nothing reads it back.
				r.Get("/admin/ai", aiH.AdminGet)
				r.Patch("/admin/ai", aiH.AdminPatch)
				r.Put("/admin/ai/key", aiH.AdminSetKey)
				r.Post("/admin/ai/test", aiH.AdminTest)
				r.Get("/admin/onec/health", onecSyncH.Health)
				r.Get("/admin/onec/log", onecSyncH.Log)
				// Who receives each notice type 1C raises, and the recent trace.
				r.Get("/admin/notices", noticeH.List)
				r.Put("/admin/notices/{type}/recipients", noticeH.SetRecipients)
				r.Get("/admin/notices/events", noticeH.Events)
				r.Get("/admin/logs", logsH.List)
				// The installation itself: bot health, mail, MCP switches.
				r.Get("/admin/system", adminH.System)
				r.Get("/admin/oauth-clients", adminH.OAuthClients)
				// Access to services (OpenID Connect): the services, who holds
				// which role in each, and the journal of grants and sign-ins.
				r.Get("/admin/services", svcAccessH.List)
				r.Post("/admin/services", svcAccessH.Create)
				r.Get("/admin/services/{id}", svcAccessH.Get)
				r.Patch("/admin/services/{id}", svcAccessH.Patch)
				r.Post("/admin/services/{id}/secret", svcAccessH.RotateSecret)
				r.Put("/admin/services/{id}/grants/{userId}", svcAccessH.PutGrant)
				r.Delete("/admin/services/{id}/grants/{userId}", svcAccessH.DeleteGrant)
				r.Get("/admin/service-grants", svcAccessH.UserGrants)
				r.Get("/admin/service-log", svcAccessH.Log)
				// Outgoing mail: the write-only Brevo key and a test message to
				// the caller. The rest of the mail block is PATCH /admin/settings.
				r.Put("/admin/mail/key", settingsH.SetMailKey)
				r.Post("/admin/mail/test", adminH.TestMail)
				r.Get("/admin/audit", auditH.List)
				// The read journal of closed documents (G107).
				r.Get("/admin/document-reads", docH.AdminReads)
			})
		})
	})

	srv := &http.Server{
		Addr:              cfg.Listen.BindIP + ":" + cfg.Listen.Port,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		// WriteTimeout intentionally exceeds the chi middleware.Timeout(30s) so
		// the per-request timeout fires first and lets the handler flush a 503
		// before the connection is killed.
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		slog.Info("api listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server", "err", err)
			cancel()
		}
	}()
	<-stop
	slog.Info("shutting down")
	shutdown, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	_ = srv.Shutdown(shutdown)
}

// mentionGate passes @-mentions on to Telegram only while the mention switch
// is on, so an admin's change applies to the next mention.
type mentionGate struct {
	bot *tg.Bot
	on  func() bool
}

func (g mentionGate) NotifyMention(ctx context.Context, recipientEmail, taskID, taskTitle, actorEmail, actorName, text string) {
	if g.on() {
		g.bot.NotifyMention(ctx, recipientEmail, taskID, taskTitle, actorEmail, actorName, text)
	}
}

// employeeLinks adapts auth.Repo onto orgstructure.EmployeeRefsFunc. The two
// packages describe the same rows with their own types so neither has to
// import the other.
func employeeLinks(repo *auth.Repo) orgstructure.EmployeeRefsFunc {
	return func(ctx context.Context) ([]orgstructure.Employee, error) {
		links, err := repo.OneCLinks(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]orgstructure.Employee, 0, len(links))
		for _, l := range links {
			out = append(out, orgstructure.Employee{Ref: l.Ref, Email: l.Email, Inactive: l.Inactive})
		}
		return out, nil
	}
}

// aiConfigAdapter exposes the AI fields of the settings document as
// ai.ConfigStore, keeping `ai` free of a dependency on `settings`.
type aiConfigAdapter struct{ store *settings.Store }

func (a aiConfigAdapter) AIConfig() ai.Config {
	s := a.store.Current()
	return ai.Config{
		Enabled:      s.AIEnabled,
		APIKey:       s.AIAPIKey,
		DefaultModel: s.AIDefaultModel,
		HourlyLimit:  s.AIHourlyLimit,
		KeySetAt:     s.AIKeySetAt,
		KeySetBy:     s.AIKeySetBy,
	}
}

func (a aiConfigAdapter) SetAIKey(ctx context.Context, key, actor string) error {
	return a.store.SetAIKey(ctx, key, actor)
}

func (a aiConfigAdapter) SetAIOptions(ctx context.Context, o ai.Options, actor string) error {
	return a.store.SetAIOptions(ctx, o.Enabled, o.DefaultModel, o.HourlyLimit, actor)
}

// scopeAdapter exposes the org tree as an auth.ScopeResolver, so the token
// issuer can bake a caller's unit and chief scope into their claims.
//
// Lives here rather than as a method on Resolver to keep the dependency
// one-way: `auth` consults the tree, `orgstructure` never imports `auth`.
type scopeAdapter struct{ resolver *orgstructure.Resolver }

// unitNames labels payment requests with their department.
type unitNames struct{ resolver *orgstructure.Resolver }

func (a unitNames) UnitName(id string) string {
	u, _ := a.resolver.Tree().Lookup(id)
	return u.Name
}

// ExpandUnits flattens admin-granted departments to their full subtrees, so a
// grant behaves exactly like heading the unit.
func (a scopeAdapter) ExpandUnits(unitIDs []string) []string {
	return a.resolver.Tree().Closure(unitIDs...)
}

func (a scopeAdapter) ScopeFor(onecRef string) auth.OrgScope {
	t := a.resolver.Tree()
	return auth.OrgScope{
		UnitID: t.UnitOf(onecRef),
		Scope:  t.ScopeOf(onecRef),
		Dept:   t.DepartmentUnitsOf(onecRef),
		Lead:   t.LeadScopeOf(onecRef),
	}
}

// staleMarker is an in-memory index rebuilt on change: the knowledge graph
// (wikigraph) and, with MCP on, the first-schema engine (legacygraph).
type staleMarker interface{ MarkStale() }

// eventHub is the realtime hub as the tee forwards to it.
type eventHub interface {
	Broadcast(typ string, payload any)
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

// legacyDocs feeds the first MCP schema's index the cards everyone sees:
// closed documents come without their content (documents.Repo.ListOpenCards),
// and their content goes out only through the content gate.
type legacyDocs struct{ *documents.Repo }

func (d legacyDocs) ListMeta(ctx context.Context) ([]documents.Meta, error) {
	return d.ListOpenCards(ctx)
}

// mcpTee forwards realtime broadcasts to the hub and marks the graph indexes
// stale on responsibility/document/graph mutations — the cross-package glue
// that lets the indexes rebuild on every change without the packages knowing
// about each other. Satisfies both responsibility.Broadcaster and
// documents.Broadcaster.
type mcpTee struct {
	hub     eventHub
	indexes []staleMarker
}

// BroadcastWhere carries the events of closed documents too: a document
// closed by this write must leave the graph indexes now, not at their next
// periodic rebuild.
func (t mcpTee) BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool) {
	t.hub.BroadcastWhere(typ, payload, allow)
	t.touch(typ)
}

func (t mcpTee) Broadcast(typ string, payload any) {
	t.hub.Broadcast(typ, payload)
	t.touch(typ)
}

func (t mcpTee) touch(typ string) {
	if typ == responsibility.EventChanged || typ == graph.EventChanged || strings.HasPrefix(typ, "document.") {
		for _, x := range t.indexes {
			x.MarkStale()
		}
	}
}

// respOrgAdapter satisfies responsibility.OrgInfo: the computed
// responsibility map labels owners with the live position name and fills its
// glossary with the position's current holder. Same one-way dependency rule
// as the adapters above — responsibility imports neither orgstructure nor auth.
// wikiOrg is the org tree as the graph map's org grouping reads it.
type wikiOrg struct{ r *orgstructure.Resolver }

func (o wikiOrg) ContainerOf(id string) string { return o.r.ContainerOf(id) }
func (o wikiOrg) BuiltAt() time.Time           { return o.r.BuiltAt() }
func (o wikiOrg) UnitName(id string) string {
	if u, ok := o.r.Tree().Lookup(id); ok {
		return u.Name
	}
	return ""
}

type respOrgAdapter struct {
	resolver *orgstructure.Resolver
	users    *auth.Repo
}

func (a respOrgAdapter) PositionName(id string) string {
	u, ok := a.resolver.Tree().Lookup(id)
	if !ok {
		return ""
	}
	return u.Name
}

func (a respOrgAdapter) PositionHolders(ctx context.Context, id string) []responsibility.Holder {
	// Совместитель holders included: a matrix row owned by a post someone holds
	// part-time is still theirs.
	refs := a.resolver.Tree().HoldersOf(id)
	if len(refs) == 0 {
		return nil
	}
	users, err := a.users.FindManyByOneCRef(ctx, refs)
	if err != nil {
		return nil
	}
	out := make([]responsibility.Holder, 0, len(users))
	for _, usr := range users {
		if usr.AccountState == auth.AccountInactive {
			continue
		}
		out = append(out, responsibility.Holder{Name: usr.Name, Email: usr.Email})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// mcpIdentityAdapter satisfies mcpserver.OrgIdentity: whoami maps the
// caller's JWT email onto their 1C posts through it. Same one-way dependency
// rule as the adapters above — mcpserver imports neither orgstructure nor auth.
type mcpIdentityAdapter struct {
	resolver *orgstructure.Resolver
}

func (a mcpIdentityAdapter) PostsForEmail(email string) []wikigraph.CallerPost {
	ref := a.resolver.RefForEmail(email)
	if ref == "" {
		return nil
	}
	tree := a.resolver.Tree()
	posts := tree.PostsOf(ref)
	out := make([]wikigraph.CallerPost, 0, len(posts))
	for _, p := range posts {
		cp := wikigraph.CallerPost{
			PositionID:   p.PositionID,
			DepartmentID: p.DepartmentID,
			Secondary:    p.Secondary,
		}
		if u, ok := tree.Lookup(p.PositionID); ok {
			cp.PositionName = u.Name
		}
		if u, ok := tree.Lookup(p.DepartmentID); ok {
			cp.DepartmentName = u.Name
		}
		out = append(out, cp)
	}
	return out
}

// mcpProjectAdapter satisfies mcpserver.ProjectSource from the projects repo,
// scoped to the caller: a closed project exists only for its circle. No caller
// in the context reads as nobody, so it fails closed.
type mcpProjectAdapter struct {
	repo   *projects.Repo
	routes http.Handler
}

func (a mcpProjectAdapter) GetProject(ctx context.Context, c *httpx.Claims, id string) (mcpserver.ProjectDetail, error) {
	var p mcpserver.ProjectDetail
	raw, err := replayREST(ctx, a.routes, c, http.MethodGet, "/projects/"+url.PathEscape(id), nil)
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(raw, &p)
	return p, err
}

func (a mcpProjectAdapter) ListProjects(ctx context.Context) ([]mcpserver.Project, error) {
	ps, err := a.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	claims, _ := httpx.FromContext(ctx)
	out := make([]mcpserver.Project, 0, len(ps))
	for _, p := range ps {
		if projects.CanView(claims, p) {
			out = append(out, mcpProjectOf(p))
		}
	}
	return out, nil
}

// mountGraphWrites registers the knowledge-graph write routes on r — the
// same table serves the HTTP API and the in-process MCP replay, so the two
// can never offer different operations.
func mountGraphWrites(r chi.Router, h *graph.Handler) {
	r.Post("/graph/edges", h.CreateEdge)
	r.Patch("/graph/edges/{id}", h.PatchEdge)
	r.Delete("/graph/edges/{id}", h.DeleteEdge)
	r.Post("/graph/edges/{id}/confirm", h.ConfirmEdge)
	r.Post("/graph/edges/{id}/reject", h.RejectEdge)
	r.Post("/graph/concepts", h.CreateConcept)
	r.Patch("/graph/concepts/{id}", h.PatchConcept)
	r.Delete("/graph/concepts/{id}", h.DeleteConcept)
	r.Post("/graph/directions", h.CreateDirection)
	r.Patch("/graph/directions/{id}", h.PatchDirection)
	r.Delete("/graph/directions/{id}", h.DeleteDirection)
	r.Post("/graph/defects", h.CreateDefect)
	r.Patch("/graph/defects/{id}", h.PatchDefect)
	r.Patch("/graph/node/{key}", h.PatchNode)
}

// wikiResolver answers the graph handlers' "is this a node" question from
// the read model, so graph never imports wikigraph.
type wikiResolver struct{ svc *wikigraph.Service }

func (a wikiResolver) Resolve(key string) (string, string, bool) {
	idx := a.svc.Index()
	if idx == nil {
		return "", "", false
	}
	pk := idx.Resolve(key)
	kind := idx.KindOf(pk)
	return pk, kind, kind != ""
}

func (a wikiResolver) TaskRows(key string) []string {
	idx := a.svc.Index()
	if idx == nil {
		return nil
	}
	if t := idx.Tasks[key]; t != nil {
		return t.RowIDs
	}
	return nil
}

// mountResponsibilityWrites mounts the process-catalog and
// responsibility-matrix writes and their Sheets import. Everyone reads them;
// admins and holders of the matrix_editor grant maintain them — replace mode
// deletes rows the sheet no longer has, which is exactly what the grant hands
// out. A function of its own so routes_gate_test.go walks the same routes.
func mountResponsibilityWrites(r chi.Router, audit func(http.Handler) http.Handler,
	catalog *responsibility.CatalogHandler, matrix *responsibility.MatrixHandler, imp *responsibility.ImportHandler) {
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireMatrixEditor)
		r.Use(audit)
		r.Post("/responsibility/catalog", catalog.Create)
		r.Patch("/responsibility/catalog/{id}", catalog.Patch)
		r.Delete("/responsibility/catalog/{id}", catalog.Delete)
		r.Post("/responsibility/matrix", matrix.Create)
		r.Post("/responsibility/matrix/batch", matrix.CreateBatch)
		r.Patch("/responsibility/matrix/{id}", matrix.Patch)
		r.Post("/responsibility/matrix/relink", matrix.Relink)
		r.Delete("/responsibility/matrix/{id}", matrix.Delete)
		r.Post("/responsibility/catalog/import/preview", imp.PreviewCatalog)
		r.Post("/responsibility/catalog/import/commit", imp.CommitCatalog)
		r.Post("/responsibility/matrix/import/preview", imp.PreviewMatrix)
		r.Post("/responsibility/matrix/import/commit", imp.CommitMatrix)
	})
}

// mountDocumentAdminWrites mounts the document portal's admin-only writes and
// the import wizard: the whole company's, so admins maintain them. The
// matrix_editor grant gives nothing here.
func mountDocumentAdminWrites(r chi.Router, audit func(http.Handler) http.Handler, docs *documents.Handler) {
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireSystemAdmin)
		r.Use(audit)
		r.Get("/documents/link-inventory", docs.Inventory)
		r.Post("/documents/fetch-preview", docs.FetchPreview)
		r.Post("/documents/parse-preview", docs.ParsePreview)
		r.Post("/documents/import", docs.Import)
	})
}

// mcpGraphWriter satisfies mcpserver.GraphWriter: each graph write tool is
// replayed through the /graph handlers in-process, behind the same
// RequireGraphEditor gate the HTTP routes carry.
type mcpGraphWriter struct{ routes http.Handler }

func newMCPGraphWriter(h *graph.Handler) mcpGraphWriter {
	r := chi.NewRouter()
	r.Use(httpx.RequireGraphEditor)
	mountGraphWrites(r, h)
	return mcpGraphWriter{routes: r}
}

func (a mcpGraphWriter) Do(ctx context.Context, c *httpx.Claims, method, path string, body any) (json.RawMessage, error) {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = b
	}
	ctx = context.WithValue(ctx, chi.RouteCtxKey, nil)
	req, err := http.NewRequestWithContext(httpx.WithClaims(ctx, c), method, path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = int64(len(payload))
	}
	rec := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	a.routes.ServeHTTP(rec, req)
	if rec.status >= 300 {
		var eb struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(rec.body.Bytes(), &eb)
		return nil, &mcpserver.WriteError{Status: rec.status, Code: eb.Code, Message: eb.Error}
	}
	return json.RawMessage(rec.body.Bytes()), nil
}

// wikiUsers lists accounts for the index's employee names and the whoami
// match — email, name, state; never the full record.
type wikiUsers struct{ users *auth.Repo }

func (a wikiUsers) ListUsers(ctx context.Context) ([]wikigraph.UserRef, error) {
	list, err := a.users.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]wikigraph.UserRef, 0, len(list))
	for _, u := range list {
		out = append(out, wikigraph.UserRef{Email: u.Email, Name: u.Name, Active: u.AccountState != auth.AccountInactive, Position: u.Position})
	}
	return out, nil
}

func mcpProjectOf(p projects.Project) mcpserver.Project {
	return mcpserver.Project{ID: p.ID, Slug: p.Slug, Name: p.Name, Kind: p.Kind, ParentID: p.ParentID, Status: p.Status, Restricted: p.Restricted, Direction: p.Direction}
}

// mcpProjectWriter satisfies mcpserver.ProjectWriter by replaying POST
// /projects through the projects handler as the caller — the same gates and
// validation as the UI (see mcpTaskWriter).
type mcpProjectWriter struct{ routes http.Handler }

func newMCPProjectWriter(h *projects.Handler) mcpProjectWriter {
	r := chi.NewRouter()
	h.RoutePlan(r)
	r.Get("/projects/{id}", h.Get)
	r.Post("/projects", h.Create)
	r.Patch("/projects/{id}", h.Patch)
	return mcpProjectWriter{routes: r}
}

func (a mcpProjectWriter) plan(ctx context.Context, c *httpx.Claims, method, path string, body any) ([]byte, error) {
	return replayREST(ctx, a.routes, c, method, path, body)
}

func (a mcpProjectWriter) CreateProject(ctx context.Context, c *httpx.Claims, body map[string]any) (mcpserver.Project, error) {
	raw, err := replayREST(ctx, a.routes, c, http.MethodPost, "/projects", body)
	if err != nil {
		return mcpserver.Project{}, err
	}
	var p projects.Project
	if err := json.Unmarshal(raw, &p); err != nil {
		return mcpserver.Project{}, fmt.Errorf("decode project: %w", err)
	}
	return mcpProjectOf(p), nil
}

func (a mcpProjectWriter) UpdateProject(ctx context.Context, c *httpx.Claims, id string, body map[string]any) (mcpserver.Project, error) {
	raw, err := replayREST(ctx, a.routes, c, http.MethodPatch, "/projects/"+url.PathEscape(id), body)
	if err != nil {
		return mcpserver.Project{}, err
	}
	var p projects.Project
	if err := json.Unmarshal(raw, &p); err != nil {
		return mcpserver.Project{}, fmt.Errorf("decode project: %w", err)
	}
	return mcpProjectOf(p), nil
}

// mcpMaterials satisfies mcpserver.MaterialSource and MaterialWriter by
// replaying the documents routes as the caller (see mcpTaskWriter): a
// restricted section, project editing rights and the Markdown parser are
// exactly the UI's.
type mcpMaterials struct{ routes http.Handler }

func newMCPMaterials(h *documents.Handler) mcpMaterials {
	r := chi.NewRouter()
	r.Get("/documents", h.List)
	r.Get("/documents/{id}", h.Get)
	r.Post("/documents", h.Create)
	r.Patch("/documents/{id}", h.Patch)
	r.Post("/documents/{id}/projects", h.Link)
	r.Delete("/documents/{id}/projects/{projectId}", h.Unlink)
	return mcpMaterials{routes: r}
}

func (a mcpMaterials) ListMaterials(ctx context.Context, c *httpx.Claims, f mcpserver.MaterialFilter) ([]mcpserver.Material, error) {
	q := url.Values{}
	for k, v := range map[string]string{"projectId": f.ProjectID, "category": f.Category, "search": f.Search} {
		if v != "" {
			q.Set(k, v)
		}
	}
	raw, err := replayRaw(ctx, a.routes, c, http.MethodGet, "/documents?"+q.Encode(), "application/json", http.NoBody)
	if err != nil {
		return nil, err
	}
	var metas []documents.Meta
	if err := json.Unmarshal(raw, &metas); err != nil {
		return nil, fmt.Errorf("decode documents: %w", err)
	}
	out := make([]mcpserver.Material, 0, len(metas))
	for _, m := range metas {
		out = append(out, materialOf(m))
	}
	return out, nil
}

func (a mcpMaterials) GetMaterial(ctx context.Context, c *httpx.Claims, id string) (mcpserver.Material, error) {
	raw, err := replayRaw(documents.WithReadVia(ctx, documents.ViaMCP), a.routes, c, http.MethodGet, "/documents/"+url.PathEscape(id), "application/json", http.NoBody)
	if err != nil {
		return mcpserver.Material{}, err
	}
	var d documents.Document
	if err := json.Unmarshal(raw, &d); err != nil {
		return mcpserver.Material{}, fmt.Errorf("decode document: %w", err)
	}
	m := materialOf(documents.MetaOf(d))
	m.Markdown = documents.ToMarkdown(d.Sections)
	return m, nil
}

func (a mcpMaterials) CreateMaterial(ctx context.Context, c *httpx.Claims, body map[string]any) (mcpserver.Material, []string, error) {
	return a.write(ctx, c, http.MethodPost, "/documents", body)
}

func (a mcpMaterials) UpdateMaterial(ctx context.Context, c *httpx.Claims, id string, body map[string]any) (mcpserver.Material, []string, error) {
	return a.write(ctx, c, http.MethodPatch, "/documents/"+url.PathEscape(id), body)
}

func (a mcpMaterials) LinkMaterial(ctx context.Context, c *httpx.Claims, id, projectID string, unlink bool) (mcpserver.Material, error) {
	path := "/documents/" + url.PathEscape(id) + "/projects"
	method, body := http.MethodPost, any(map[string]string{"projectId": projectID})
	if unlink {
		method, path, body = http.MethodDelete, path+"/"+url.PathEscape(projectID), nil
	}
	m, _, err := a.write(ctx, c, method, path, body)
	return m, err
}

// write replays one document write; every one answers {document, warnings?}.
func (a mcpMaterials) write(ctx context.Context, c *httpx.Claims, method, path string, body any) (mcpserver.Material, []string, error) {
	raw, err := replayREST(ctx, a.routes, c, method, path, body)
	if err != nil {
		return mcpserver.Material{}, nil, err
	}
	var res struct {
		Document documents.Document `json:"document"`
		Warnings []string           `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return mcpserver.Material{}, nil, fmt.Errorf("decode document: %w", err)
	}
	return materialOf(documents.MetaOf(res.Document)), res.Warnings, nil
}

func materialOf(m documents.Meta) mcpserver.Material {
	out := mcpserver.Material{
		ID: m.ID, Title: m.Title, Category: m.Category, Summary: m.Summary,
		Status: m.Status, ProjectIDs: m.ProjectIDs, UpdatedAt: m.UpdatedAt,
	}
	if m.Source != nil {
		out.SourceURL = m.Source.URL
	}
	return out
}

// mcpTaskAdapter satisfies mcpserver.TaskSource: the work-task tools read
// through it with exactly the visibility of GET /tasks and GET /tasks/{id}.
type mcpTaskAdapter struct {
	repo *tasks.Repo
	org  tasks.OrgTree
}

func (a mcpTaskAdapter) ListTasks(ctx context.Context, c *httpx.Claims, q tasks.Query) ([]tasks.Task, int64, error) {
	q.Visibility = tasks.VisibilityFor(c, a.org)
	total, err := a.repo.Count(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	ts, err := a.repo.List(ctx, q)
	return ts, total, err
}

func (a mcpTaskAdapter) VisibleTaskIDs(ctx context.Context, c *httpx.Claims, ids []string) ([]string, error) {
	return a.repo.MatchingIDs(ctx, tasks.Query{IDs: ids, Visibility: tasks.VisibilityFor(c, a.org)})
}

func (a mcpTaskAdapter) GetTask(ctx context.Context, c *httpx.Claims, id string) (tasks.Task, error) {
	t, err := a.repo.Get(ctx, id)
	if err != nil {
		return t, err
	}
	if !tasks.CanView(c, t) {
		return tasks.Task{}, tasks.ErrNotFound
	}
	return t, nil
}

// mcpTaskWriter satisfies mcpserver.TaskWriter by replaying each MCP write
// through the tasks REST handlers in-process, with the caller's claims on the
// request context. Validation, permissions, history, inbox, Telegram and
// realtime therefore stay exactly what the UI gets — the MCP layer cannot
// drift from the API because it has no write path of its own.
type mcpTaskWriter struct {
	routes http.Handler
	users  *auth.Repo
}

func newMCPTaskWriter(h *tasks.Handler, users *auth.Repo) mcpTaskWriter {
	r := chi.NewRouter()
	r.Post("/tasks", h.Create)
	r.Patch("/tasks/{id}", h.Patch)
	r.Post("/tasks/{id}/move", h.Move)
	r.Post("/tasks/{id}/acceptance", h.RespondAcceptance)
	r.Post("/tasks/{id}/comments", h.AddComment)
	r.Patch("/tasks/{id}/comments/{commentId}", h.EditComment)
	r.Delete("/tasks/{id}/comments/{commentId}", h.DeleteComment)
	r.Post("/tasks/{id}/checkins", h.AddCheckin)
	r.Post("/tasks/{id}/escalations", h.AddEscalation)
	r.Post("/tasks/{id}/escalations/{escId}/resolve", h.ResolveEscalation)
	r.Post("/tasks/{id}/snooze", h.Snooze)
	r.Delete("/tasks/{id}/snooze", h.Unsnooze)
	r.Post("/tasks/{id}/steps", h.AddStep)
	r.Patch("/tasks/{id}/steps/{stepId}", h.PatchStep)
	r.Get("/tasks/time/running", h.RunningTimer)
	r.Post("/tasks/{id}/time", h.AddTimeEntry)
	r.Post("/tasks/{id}/time/start", h.StartTimer)
	r.Post("/tasks/{id}/time/stop", h.StopTimer)
	r.Delete("/tasks/{id}/time/{entryId}", h.DeleteTimeEntry)
	return mcpTaskWriter{routes: r, users: users}
}

// RunningTimer replays GET /tasks/time/running as the caller: nil when their
// clock isn't running anywhere (the route's 204).
func (a mcpTaskWriter) RunningTimer(ctx context.Context, c *httpx.Claims) (*mcpserver.RunningTimer, error) {
	raw, err := replayRaw(ctx, a.routes, c, http.MethodGet, "/tasks/time/running", "application/json", http.NoBody)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var rt mcpserver.RunningTimer
	if err := json.Unmarshal(raw, &rt); err != nil {
		return nil, fmt.Errorf("decode running timer: %w", err)
	}
	return &rt, nil
}

func (a mcpTaskWriter) Do(ctx context.Context, c *httpx.Claims, method, path string, body any) (tasks.Task, error) {
	raw, err := replayREST(ctx, a.routes, c, method, path, body)
	if err != nil {
		return tasks.Task{}, err
	}
	var t tasks.Task
	if err := json.Unmarshal(raw, &t); err != nil {
		return tasks.Task{}, fmt.Errorf("decode task: %w", err)
	}
	return t, nil
}

// replayREST sends body as JSON to method+path on routes as the caller and
// returns the response body; a refusal (status ≥ 300) is a
// *mcpserver.WriteError carrying the API's error code and message.
func replayREST(ctx context.Context, routes http.Handler, c *httpx.Claims, method, path string, body any) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return replayRaw(ctx, routes, c, method, path, "application/json", bytes.NewReader(b))
}

// replayRaw is replayREST for a body that is already encoded.
func replayRaw(ctx context.Context, routes http.Handler, c *httpx.Claims, method, path, contentType string, body io.Reader) ([]byte, error) {
	// Drop the outer /mcp request's chi routing state: a mux that finds a
	// route context already present routes on *its* path and 404s.
	ctx = context.WithValue(ctx, chi.RouteCtxKey, nil)
	req, err := http.NewRequestWithContext(httpx.WithClaims(ctx, c), method, path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	rec := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	routes.ServeHTTP(rec, req)
	if rec.status >= 300 {
		var eb struct {
			Error   string          `json:"error"`
			Code    string          `json:"code"`
			Details json.RawMessage `json:"details"`
		}
		_ = json.Unmarshal(rec.body.Bytes(), &eb)
		return nil, &mcpserver.WriteError{Status: rec.status, Code: eb.Code, Message: eb.Error, Details: eb.Details}
	}
	return rec.body.Bytes(), nil
}

// mcpFileStore satisfies mcpserver.FileStore by replaying the files routes as
// the caller, so attach_file and list_files have the UI's rights, type
// allow-list and size cap (see mcpTaskWriter).
type mcpFileStore struct{ routes http.Handler }

func newMCPFileStore(h *files.Handler) mcpFileStore {
	r := chi.NewRouter()
	r.Post("/files", h.Upload)
	r.Get("/files", h.List)
	return mcpFileStore{routes: r}
}

func (s mcpFileStore) Attach(ctx context.Context, c *httpx.Claims, scope, scopeRef, name string, content []byte) (mcpserver.AttachedFile, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("scope", scope); err != nil {
		return mcpserver.AttachedFile{}, err
	}
	if err := form.WriteField("scopeRef", scopeRef); err != nil {
		return mcpserver.AttachedFile{}, err
	}
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		return mcpserver.AttachedFile{}, err
	}
	if _, err := part.Write(content); err != nil {
		return mcpserver.AttachedFile{}, err
	}
	if err := form.Close(); err != nil {
		return mcpserver.AttachedFile{}, err
	}
	raw, err := replayRaw(ctx, s.routes, c, http.MethodPost, "/files", form.FormDataContentType(), &body)
	if err != nil {
		return mcpserver.AttachedFile{}, err
	}
	var f files.File
	if err := json.Unmarshal(raw, &f); err != nil {
		return mcpserver.AttachedFile{}, fmt.Errorf("decode file: %w", err)
	}
	return attachedFile(f), nil
}

func (s mcpFileStore) List(ctx context.Context, c *httpx.Claims, scope, scopeRef string) ([]mcpserver.AttachedFile, error) {
	q := url.Values{"scope": {scope}, "scopeRef": {scopeRef}}
	raw, err := replayRaw(ctx, s.routes, c, http.MethodGet, "/files?"+q.Encode(), "application/json", http.NoBody)
	if err != nil {
		return nil, err
	}
	var fs []files.File
	if err := json.Unmarshal(raw, &fs); err != nil {
		return nil, fmt.Errorf("decode files: %w", err)
	}
	out := make([]mcpserver.AttachedFile, 0, len(fs))
	for _, f := range fs {
		out = append(out, attachedFile(f))
	}
	return out, nil
}

func attachedFile(f files.File) mcpserver.AttachedFile {
	return mcpserver.AttachedFile{
		ID: f.ID, Name: f.Name, MimeType: f.MimeType, SizeBytes: f.SizeBytes,
		UploadedBy: f.UploadedBy, UploadedAt: f.UploadedAt,
	}
}

// tgTaskMover satisfies tg.TaskMover through the same replay as MCP writes.
type tgTaskMover struct{ writer mcpTaskWriter }

func (m tgTaskMover) Move(ctx context.Context, c *httpx.Claims, taskID, status string) (tasks.Task, error) {
	t, err := m.writer.Do(ctx, c, http.MethodPost, "/tasks/"+url.PathEscape(taskID)+"/move",
		map[string]string{"status": status})
	var refused *mcpserver.WriteError
	if errors.As(err, &refused) {
		return tasks.Task{}, &tg.MoveRefused{Code: refused.Code}
	}
	return t, err
}

func (m tgTaskMover) Accept(ctx context.Context, c *httpx.Claims, taskID string) (tasks.Task, error) {
	t, err := m.writer.Do(ctx, c, http.MethodPost, "/tasks/"+url.PathEscape(taskID)+"/acceptance",
		map[string]string{"decision": "accept"})
	var refused *mcpserver.WriteError
	if errors.As(err, &refused) {
		return tasks.Task{}, &tg.MoveRefused{Code: refused.Code}
	}
	return t, err
}

func (a mcpTaskWriter) People(ctx context.Context, emails []string) ([]tasks.Person, []string, error) {
	var found []tasks.Person
	var unknown []string
	for _, e := range emails {
		u, err := a.users.FindByEmail(ctx, e)
		if errors.Is(err, auth.ErrNotFound) || (err == nil && !u.CanLogin()) {
			unknown = append(unknown, e)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		found = append(found, tasks.Person{Email: u.Email, Name: u.Name})
	}
	return found, unknown, nil
}

// mcpPeopleDirectory serves find_people from GET /people, replayed as the
// caller — the directory and its assignable flags are exactly what the web
// person pickers get.
type mcpPeopleDirectory struct {
	routes http.Handler
}

func newMCPPeopleDirectory(h *users.Handler) mcpPeopleDirectory {
	r := chi.NewRouter()
	r.Get("/people", h.People)
	return mcpPeopleDirectory{routes: r}
}

func (d mcpPeopleDirectory) People(ctx context.Context, c *httpx.Claims) ([]mcpserver.Person, error) {
	raw, err := replayREST(ctx, d.routes, c, http.MethodGet, "/people", nil)
	if err != nil {
		return nil, err
	}
	var out []mcpserver.Person
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode people: %w", err)
	}
	return out, nil
}

// mcpEmployeeRegister satisfies mcpserver.EmployeeRegister: every user row
// carrying a 1C ref — no_login and inactive included, unlike GET /people —
// placed through the live tree. Same narrow shape as onecsync's GET
// /integrations/onec/employees: no contact or HR fields leave here.
type mcpEmployeeRegister struct {
	users interface {
		List(ctx context.Context) ([]auth.User, error)
	}
	org interface{ Tree() *orgstructure.Tree }
}

func (a mcpEmployeeRegister) Employees(ctx context.Context) ([]mcpserver.Employee, error) {
	us, err := a.users.List(ctx)
	if err != nil {
		return nil, err
	}
	tree := a.org.Tree()
	type keyed struct {
		key string
		emp mcpserver.Employee
	}
	rows := make([]keyed, 0, len(us))
	for _, u := range us {
		if u.OneCRef == "" {
			continue
		}
		state := u.AccountState
		if state == "" {
			state = auth.AccountActive
		}
		emp := mcpserver.Employee{Ref: u.OneCRef, Name: u.Name, Email: u.Email, AccountState: state}
		for _, p := range tree.PostsOf(u.OneCRef) {
			post := mcpserver.EmployeePost{PartTime: p.Secondary}
			if unit, ok := tree.Lookup(p.PositionID); ok {
				post.Position = unit.Name
			}
			if unit, ok := tree.Lookup(p.DepartmentID); ok {
				post.Department = unit.Name
			}
			post.DepartmentPath = unitPath(tree, p.DepartmentID)
			emp.Posts = append(emp.Posts, post)
		}
		key := strings.ToLower(u.Name)
		if u.LastName != "" {
			key = strings.ToLower(u.LastName + " " + u.FirstName)
		}
		rows = append(rows, keyed{key: key, emp: emp})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].key < rows[j].key })
	out := make([]mcpserver.Employee, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.emp)
	}
	return out, nil
}

// unitPath is "Root / … / Unit" for a nested unit and "" for a top-level one.
// Walks the tree's normalised parents, which carry no cycles.
func unitPath(tree *orgstructure.Tree, id string) string {
	var names []string
	for range 32 {
		unit, ok := tree.Lookup(id)
		if !ok {
			break
		}
		names = append(names, unit.Name)
		parent := tree.ContainerOf(id)
		if parent == id {
			break
		}
		id = parent
	}
	if len(names) < 2 {
		return ""
	}
	slices.Reverse(names)
	return strings.Join(names, " / ")
}

// bufferedResponse is the minimal http.ResponseWriter mcpTaskWriter needs.
type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header         { return b.header }
func (b *bufferedResponse) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *bufferedResponse) WriteHeader(status int)      { b.status = status }

// respMatchAdapter feeds the import matcher: every 1C position (with its
// department trail as Path) and every user with a name. Same dependency
// direction as respOrgAdapter above.
type respMatchAdapter struct {
	resolver *orgstructure.Resolver
	users    *auth.Repo
}

func (a respMatchAdapter) PositionOptions(context.Context) ([]responsibility.UnitOption, error) {
	tree := a.resolver.Tree()
	out := make([]responsibility.UnitOption, 0, tree.Size())
	var walk func(id string, trail string)
	walk = func(id string, trail string) {
		u, ok := tree.Lookup(id)
		if !ok {
			return
		}
		path := u.Name
		if trail != "" {
			path = trail + " / " + u.Name
		}
		if u.Kind == orgstructure.KindPosition {
			out = append(out, responsibility.UnitOption{
				ID: u.ID, Name: u.Name, Path: path, Active: u.Active,
			})
		}
		for _, child := range tree.ChildrenOf(id) {
			walk(child, path)
		}
	}
	for _, root := range tree.Roots() {
		walk(root, "")
	}
	return out, nil
}

func (a respMatchAdapter) UserOptions(ctx context.Context) ([]responsibility.UserOption, error) {
	users, err := a.users.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]responsibility.UserOption, 0, len(users))
	for _, u := range users {
		if u.Name == "" && u.Email == "" {
			continue
		}
		out = append(out, responsibility.UserOption{
			Email:  u.Email,
			Name:   u.Name,
			Active: u.AccountState != auth.AccountInactive,
		})
	}
	return out, nil
}

// peopleAdapter exposes auth.Repo as an orgstructure.PeopleLookup, so the
// org tree can render names against employee refs. Lives in main for the
// same reason the other adapters do: it keeps the dependency one-way.
// orgstructure must not import auth, because auth will shortly import
// orgstructure to resolve a caller's scope.
type peopleAdapter struct{ repo *auth.Repo }

func (a peopleAdapter) ByOneCRef(ctx context.Context, refs []string) (map[string]orgstructure.Person, error) {
	users, err := a.repo.FindManyByOneCRef(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]orgstructure.Person, len(users))
	for _, u := range users {
		out[u.OneCRef] = orgstructure.Person{Ref: u.OneCRef, Name: u.Name, Email: u.Email}
	}
	return out, nil
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// audienceOrg gives the audience handler unit names on top of the resolver.
type audienceOrg struct{ *orgstructure.Resolver }

func (o audienceOrg) DepartmentOf(unitID string) string { return o.Tree().DepartmentOf(unitID) }

func (o audienceOrg) UnitName(unitID string) string {
	u, ok := o.Tree().Lookup(unitID)
	if !ok {
		return ""
	}
	return u.Name
}

// audiencePeople gives the audience handler people's names, by lower-cased email.
type audiencePeople struct{ repo *auth.Repo }

func (p audiencePeople) NamesByEmail(ctx context.Context) (map[string]string, error) {
	users, err := p.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(users))
	for _, u := range users {
		out[strings.ToLower(u.Email)] = u.Name
	}
	return out, nil
}

func (p audiencePeople) IsAgent(ctx context.Context, email string) (bool, error) {
	u, err := p.repo.FindByEmail(ctx, email)
	if errors.Is(err, auth.ErrNotFound) {
		return false, nil
	}
	return err == nil && u.SystemRole == auth.SysAgent, err
}

// taskProjectAdapter lets the task handler see the project a task is filed
// under. projects imports tasks, so the bridge lives here.
type taskProjectAdapter struct{ repo *projects.Repo }

func (a taskProjectAdapter) ProjectRef(ctx context.Context, id string) (tasks.ProjectRef, error) {
	p, err := a.repo.Get(ctx, id)
	if errors.Is(err, projects.ErrNotFound) {
		return tasks.ProjectRef{}, tasks.ErrNotFound
	}
	if err != nil {
		return tasks.ProjectRef{}, err
	}
	ref := tasks.ProjectRef{UnitID: p.OwnerUnitID, Visibility: p.Visibility, Zone: p.Zone()}
	for _, person := range p.Responsible {
		ref.Responsible = append(ref.Responsible, tasks.Person{Email: person.Email, Name: person.Name})
	}
	return ref, nil
}

// departmentByName matches a free-text department to a department of the
// tree by name, ignoring case and outer spaces. A name two departments share
// matches neither — guessing would file projects under the wrong unit.
func departmentByName(tree *orgstructure.Tree) func(string) string {
	byName := map[string]string{}
	dup := map[string]bool{}
	for _, u := range tree.Units() {
		if u.Kind != orgstructure.KindDepartment {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(u.Name))
		if _, ok := byName[key]; ok {
			dup[key] = true
		}
		byName[key] = u.ID
	}
	return func(name string) string {
		key := strings.ToLower(strings.TrimSpace(name))
		if dup[key] {
			return ""
		}
		return byName[key]
	}
}

// guideBot adapts the guide engine to the bot's narrower interface: the
// bot renders text; the answer kind and counters stay in the registry.
type guideBot struct{ eng *guide.Engine }

func (g guideBot) Enabled() bool                               { return g.eng.Enabled() }
func (g guideBot) Allowed(u auth.User) bool                    { return g.eng.Allowed(u) }
func (g guideBot) Active(ctx context.Context, key string) bool { return g.eng.Active(ctx, key) }
func (g guideBot) Start(ctx context.Context, key string, u auth.User) error {
	return g.eng.Start(ctx, key, u)
}
func (g guideBot) Stop(ctx context.Context, key string) error  { return g.eng.Stop(ctx, key) }
func (g guideBot) Reset(ctx context.Context, key string) error { return g.eng.Reset(ctx, key) }
func (g guideBot) Ask(ctx context.Context, u auth.User, key, text string) (string, error) {
	a, err := g.eng.Ask(ctx, u, key, text)
	return a.Text, err
}

// guideSettings exposes the admin-owned guide block of app_settings to the
// engine as a live read: a cached atomic load per question, so a change on
// the Integrations screen applies to the next message.
// The key comes from the AI module and only while it is on; the guide runs
// when both switches are on. An unset guide model follows the AI default.
func guideSettings(s *settings.Store, a *ai.Service) guide.SettingsFunc {
	return func() guide.Settings {
		g := s.GuideSettings()
		key, aiOn := a.Key()
		model := ai.CurrentModel(g.Model)
		if model == "" {
			model = a.DefaultModel()
		}
		return guide.Settings{
			Enabled: g.Enabled && aiOn,
			APIKey:  key,
			Prompt:  g.Prompt,
			Options: guide.Options{
				Model:         model,
				MaxTurns:      g.MaxTurns,
				MaxIterations: g.MaxIterations,
				Timeout:       time.Duration(g.TimeoutSec) * time.Second,
			},
		}
	}
}

// legacyIdentityAdapter gives the first schema's engine the caller's 1C
// posts in its own type (whoami).
type legacyIdentityAdapter struct{ inner mcpIdentityAdapter }

func (a legacyIdentityAdapter) PostsForEmail(email string) []legacygraph.CallerPost {
	posts := a.inner.PostsForEmail(email)
	out := make([]legacygraph.CallerPost, 0, len(posts))
	for _, p := range posts {
		out = append(out, legacygraph.CallerPost{
			PositionID: p.PositionID, PositionName: p.PositionName,
			DepartmentID: p.DepartmentID, DepartmentName: p.DepartmentName,
			Secondary: p.Secondary,
		})
	}
	return out
}

// projectNames resolves project ids to names for the time report. One list
// read per report: the projects collection is small.
func projectNames(repo *projects.Repo) timereport.ProjectNames {
	return func(ctx context.Context, ids []string) (map[string]string, error) {
		ps, err := repo.List(ctx)
		if err != nil {
			return nil, err
		}
		want := make(map[string]bool, len(ids))
		for _, id := range ids {
			want[id] = true
		}
		out := make(map[string]string, len(ids))
		for _, p := range ps {
			if want[p.ID] {
				out[p.ID] = p.Name
			}
		}
		return out, nil
	}
}

// mcpTimeReports serves time_report from GET /time-report and
// /time-report/team, replayed as the caller: the profile's and the team
// screen's numbers and rights, nothing of its own.
type mcpTimeReports struct{ routes http.Handler }

func newMCPTimeReports(h *timereport.Handler) mcpTimeReports {
	r := chi.NewRouter()
	r.Get("/time-report", h.Person)
	r.Get("/time-report/team", h.Team)
	return mcpTimeReports{routes: r}
}

func (m mcpTimeReports) Person(ctx context.Context, c *httpx.Claims, person, from, to string) (timereport.PersonReport, error) {
	q := url.Values{}
	for k, v := range map[string]string{"person": person, "from": from, "to": to} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var out timereport.PersonReport
	raw, err := replayREST(ctx, m.routes, c, http.MethodGet, "/time-report?"+q.Encode(), nil)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

func (m mcpTimeReports) Team(ctx context.Context, c *httpx.Claims, from, to string) (timereport.TeamReport, error) {
	q := url.Values{}
	for k, v := range map[string]string{"from": from, "to": to} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var out timereport.TeamReport
	raw, err := replayREST(ctx, m.routes, c, http.MethodGet, "/time-report/team?"+q.Encode(), nil)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}
