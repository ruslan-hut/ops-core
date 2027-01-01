# OpsCore — Architecture

## Stack

| Layer    | Tech                                                                                                            |
| -------- | --------------------------------------------------------------------------------------------------------------- |
| Frontend | Angular 19 (standalone components, Signals), Tailwind, CDK, ngx-translate, @angular/material (icons), service-worker |
| Backend  | Go 1.23, `net/http` + chi, JWT (HS256), bcrypt                                                                  |
| DB       | MongoDB 7                                                                                                       |
| Proxy    | Apache2                                                                                                         |

## Frontend design system

OpsCore's UI is built on a single design system that lives under `web/src/ui/`.
All feature components consume it; raw Tailwind colour utilities are not used.

- **Tokens** — CSS custom properties in `web/src/ui/tokens.css` define surfaces (`--surface-canvas/raised/sunken/overlay`), borders, text, accent (single warm sienna), semantic status/priority palettes, spacing aliases, radii, elevation, motion. A `[data-theme="dark"]` block holds the dark variants. Tailwind is configured (`tailwind.config.js`) so utility classes like `bg-surface-canvas`, `text-text-primary`, `text-status-done-fg` resolve to these vars.
- **Typography** — Fira Sans (body) + Fira Sans Condensed (display/numerics), self-hosted under `web/public/assets/fonts/fira-sans/` with latin + cyrillic subsets so PWA users get the right typography offline. Type scale utilities `.ds-display`, `.ds-h1…h3`, `.ds-body`, `.ds-caption`, `.ds-metric`, `.ds-tabular` in `web/src/ui/typography.css`. Two weights are `<link rel="preload">`-ed in `index.html`.
- **Iconography** — Material Symbols Outlined (variable font, self-hosted at `web/public/assets/fonts/material-symbols/`). The font is registered globally and exposed only through `<ds-icon name>`. Project-wide policy (also recorded in `CLAUDE.md`-relevant memory): **no emoji or decorative Unicode block glyphs anywhere in the UI**.
- **Primitives** — `<ds-button>`, `<ds-card>` (+ `header`/`body`/`footer`), `<ds-chip>` (variant=status|priority|neutral), `<ds-icon>`, `<ds-input>`, `<ds-modal>`, `<ds-section>`, `<ds-badge>`, `<ds-skeleton>`, `<ds-toast-host>` + `ToastService`, `t` pipe. All standalone.
- **Theming** — `ThemeService` (`web/src/app/core/theme.service.ts`) holds a `mode = 'system' | 'light' | 'dark'` signal initialised from `prefers-color-scheme`, persisted in `localStorage.opscore.theme`. An `effect()` writes `data-theme` on `<html>` and updates `<meta name="theme-color">`. Live-updates when OS preference changes while in `'system'` mode.
- **i18n** — `@ngx-translate/core` + `@ngx-translate/http-loader` register through `provideTranslateService` in `app.config.ts`. Dictionaries at `web/public/assets/i18n/{en,uk}.json`. `TranslationService` (`web/src/app/core/i18n/translation.service.ts`) wraps `TranslateService` with a signal-driven `lang` and persists in `localStorage.opscore.lang`. Updates `<html lang>` reactively. The shell footer + login page expose toggles.

### In-app wiki

A read-only handbook served from static JSON — no backend, no API. Lives at `/wiki` (index) + `/wiki/:slug` (article). Visible to every authenticated user.

- **Content** — `web/public/assets/wiki/{en,uk}/<slug>.json`, one file per article per language. Schema: top-level metadata (`slug`, `order`, `icon`, `eyebrow`, `title`, `subtitle`, `summary`, `audience`) plus a `sections[]` array. Section `type` is one of `h1 | h2 | p | list | callout | example | quote | note`. The `note` type is the project-link card — `{ icon, title, body, link: { route, label } }` — used to anchor a methodology rule to the part of OpsCore that enforces it (e.g. step-3 escalation note → `/analytics`, 7-point gate note → `/bp`).
- **Loader** — `WikiStore` (`web/src/app/state/wiki.store.ts`) fetches all slugs in parallel via `HttpClient`, reloads on language change, falls back to UK if the EN file is missing. Adding a new article: drop `<slug>.json` into both lang folders and append to `DOC_SLUGS` in the store.
- **Renderer** — `WikiDocComponent` walks `sections[]` with a single `@switch` and renders each type with design-system primitives (`<ds-card>` for note cards, callouts use status/priority tokens). No HTML in the JSON — only typed sections, so dark-mode and translation toggling are automatic.
- **PWA** — `/assets/wiki/**` is in the lazy `assets` group of `ngsw-config.json`, so the handbook is offline-first after first visit.

## PWA

`@angular/service-worker` is registered in production via `provideServiceWorker('ngsw-worker.js')` (dev mode skipped, `registrationStrategy: 'registerWhenStable:30000'`).

- `web/ngsw-config.json` — app shell (`index.html`, `*.css`, `*.js`, `favicon.ico`, `manifest.webmanifest`) prefetched on install; assets group (`/assets/i18n/**`, `/assets/wiki/**`, `/assets/fonts/**`, `/icons/**`) prefetched lazily; `/api/v1/**` uses `freshness` strategy with 10s timeout (network-first, never cached long).
- `web/public/manifest.webmanifest` — name, short_name, start_url, standalone display, full icon set 72→512 + maskable + Apple touch. Branded "OC" monogram in Fira Sans Condensed on warm canvas with sienna underline mark.
- `SwUpdateService` (`web/src/app/core/sw-update.service.ts`) listens to `SwUpdate.versionUpdates` and fires an "Update available · Reload" toast via `ToastService`. Initialised from `AppComponent.ngOnInit`.
- `index.html` carries the manifest link, apple-touch-icon chain, `apple-mobile-web-app-status-bar-style: default` (avoids notch clipping), and a runtime-mutable `theme-color` meta tag.

## Data model (MongoDB collections)

- `users` — auth identities (`email` unique **among rows that have one** — the index is partial on `$gt: ""` so 1C employees with a blank `Емейл` (email) can be stored; `pin_hash` bcrypt, `system_role` ∈ `admin|user`, `org_role` ∈ `manager|employee`, `process_roles[]` of codes from the responsibility map, optional `telegram_chat_id`, `must_change_password`). HR fields are admin-populated: `position`, `department` (free-text org unit — distinct from `process_roles`; drives the dept filter chip on the kanban), `birth_date`, `hire_date`, `phone`, `manager_email`, `contract_type`, `address`, `emergency_*`. 1C-owned fields: `onec_ref` (`Сотрудники.Ref_Key`, employees, unique-partial, the primary match key on sync ahead of email) and `account_state` ∈ `active | no_login | inactive` (empty counts as active, so pre-1C accounts keep working — do not make it required without backfilling). `no_login` means 1C has the person but no email address: they appear in the org tree and headcount but cannot sign in and cannot be assigned work.
- `org_units` — the org tree pushed from 1C (`ШтатноеРасписание`, the staffing schedule). Holds **only what 1C sent**: `parent_id` (zero-GUID normalised to `""`), `name`, `kind` (`department | position` from the parent pointer alone, display-only — clients are shown a kind derived from the structure, so a subunit reads as a group), `is_chief_position` (`Руководитель`, chief), `is_team_lead_position` (`Тимлид`, team lead), `active`, `synced_at`. Deliberately **no materialised path or depth** — subtree closure, "which department is this person in" (the **top-level** unit above their post: a department, whatever subunit the post sits in), "who is their chief" and "what does this team lead lead" are derived in memory by `orgstructure.Build` and cached in an `atomic.Pointer` snapshot. Persisting derived state would go stale on any re-parent and require a repair pass; deriving on read removes that failure class entirely. Soft-delete only (`active: false`) — a retired department still owns closed work. Indexes: `{parent_id, active}`, `{head_ref}`.
- `onec_assignments` — employee↔position bindings (`ДолжностиСотрудников`, employees' posts). `_id` is the composite `employeeRef:positionRef` because 1C sends no `Ref_Key` for this entity. `actual` mirrors `Актуальность` (whether the row is current) and doubles as the soft-delete flag. Indexes: `{employee_ref, actual}`, `{position_ref}`.
- `onec_sync_log` — one row per ingest request (entity, op, counts, source IP, dry-run flag, duration, errors). With incremental unattended pushes there is no snapshot to diff and no human in the loop, so this is the only way to reconstruct why the structure changed. Indexes: `{at desc}`, `{entity, at desc}`.
- `app_settings` — single doc `_id: "current"`. Runtime-adjustable config that must change without a redeploy: the 1C push API key (`onec_api_key` — never returned by any read endpoint) and the welcome-mail switch (`onec_welcome_mail`, default false so a first import can be rehearsed without emailing anyone). Cached in an `atomic.Pointer` so the per-request key read on the ingest path costs nothing.
- `tasks` — main entity with inline `steps[]`, `checkins[]`, `escalations[]`, `comments[]`, `history[]`. `owner_macro_role` persists the resolved owner of `process_macro` at create/unpack time so zone-permission checks don't need a per-request map lookup. Stage-1 fields: `start_date` (optional, surfaced as a range on the calendar), `subprocess` (third tier of the responsibility cascade after `process_macro` → `process_name`), `participants[]` (visibility-only role distinct from `responsible[]`). Phase-L extras: `target_metric` (L2 quantitative goal `{name, value, unit}`), append-only `kudos[]` (L3 public-praise feed) and `learning_note` (L3 lesson captured at move-to-closed). Inbox-sweep dedupe stamps `inbox_deadline_soon_at` / `inbox_deadline_passed_at` are kept separate from the Telegram `notified_*_at` flags so a flake in one channel can't swallow the other. Tasks created via Playbook instantiation also carry `linked_run_id` and `step_id` back-references (Phase M).
- `recurring` — recurring task specs (M2)
- `templates` — task templates (M2)
- `playbooks` — reusable multi-step launch templates (Phase M). Inline `steps[]` carry `offset_days`, `duration_days`, `owner_role`, `priority`, `depends_on[]`, `order`. Indexes: `{created_by}`, `{archived, created_at desc}`. Owns `api/internal/playbooks/`.
- `playbook_runs` — one row per playbook execution. Snapshots `playbook_name`, `task_count` and ordered `launch_steps` at instantiate time. Step references are mapped to task IDs before insertion. Legacy runs use visible linked tasks. The launch snapshot is excluded from list queries and event payloads. Status ∈ `active|completed|cancelled`. Indexes: `{playbook_id, created_at desc}`, `{status, start_date desc}`. Tasks created from a run carry `linked_run_id` + `step_id` (indexed: `tasks.linked_run_id`). Reschedules atomically shift open task deadlines via Mongo `$dateAdd` aggregation; cancel uses bulk `UpdateMany` with `$nin` on status to archive non-closed tasks.
- `business_processes` — 7-point BP checklists (M2). `artifact_url` is validated as an absolute http(s) URL (Phase L1). Done BPs also carry `last_review_at` / `next_review_at` / `notified_review_at` for the 30-day liveness review (TZ §3.2.2).
- `bp_reviews` — append-only audit trail of liveness reviews (`{bp_id, is_alive, notes, reviewed_by, reviewed_at}`). Indexed `{bp_id, reviewed_at desc}`.
- `bp_candidates` — daily Layer-3 hints emitted by `bp.Detector` (Phase L4) when ≥3 similar tasks span ≥2 zones. Stores `{trigger_keywords[], sample_task_ids[], sample_titles[], suggested_owner, keywords_hash, dismissed_by?, dismissed_at?}`. Indexes: `{keywords_hash, created_at desc}` (30-day dedupe window) and `{dismissed_at, created_at desc}` (dashboard listing).
- `process_catalog` — the live process hierarchy (macro → process → subprocess), one doc per node: `kind`, `parent_id` (flat parent-pointer list, tree assembled on read — same philosophy as `org_units`), `name`, `owner {raw, unit_id}` (a 1C position reference; empty `unit_id` = "unlinked", the raw sheet text kept for display), `order`, `source` ∈ `import|manual`. Stable `PC…` ids — matrix rows and future references point at ids, never names. Sourced from the company's process-catalog sheet via the import wizard or edited by hand on `/responsibility`. Indexes: `{parent_id}`, `{kind, name}`.
- `responsibility_rows` — task lines of the responsibility matrix: `process_id`/`subprocess_id` (catalog refs) + denormalized `process_name`/`subprocess_name` that survive unlinking, free-text `task`, `position {raw, unit_id}`, `employee {raw, email}`, link lists `tools[]`/`regulations[]` + `flowchart_url`. A row with raw text and no resolved id renders red and is fixable from a dropdown — never rejected (the import counterpart of the 1C never-block rule). Merge identity across imports is `norm(process)+norm(subprocess)+norm(task)`. Indexes: `{process_id}`, `{subprocess_id}`.
- `process_map` — legacy single doc keyed `_id: "current"`, originally imported from `processes.html`. **Frozen fallback**: `GET /responsibility-map` computes its response from `process_catalog` and reads this doc only while the catalog is empty. No live write path; the seed step that created it is gone, so fresh databases don't have it at all.
- `notifications` — in-app inbox rows (Stage-1 spec 2.5). One row per recipient (`recipient_email`, lower-cased + indexed). Five `kind` values: `mention`, `assigned`, `changed`, `deadline_soon`, `deadline_passed`. Payload is open-shape `{title, taskId, actorEmail?, actorName?, excerpt?}` so adding a kind doesn't need a migration. Read state via `read_at` (null = unread). Visibility is always scoped to the caller's email.
- `files` — inline binary attachments. One blob per row (`data` is a Mongo `binData`). Carries `scope` ∈ `task | comment`, `scope_ref` (parent id), and a denormalised `parent_task_id` so comment-scoped files can be batch-fetched per task in a single indexed query. 10 MiB per file cap; MIME allow-list checked at upload. Cleanup cascades on task delete.
- `project_relations` — typed links between projects (`from`, `to`, `type` ∈ `depends_on | affects | replaces`, `note`, optional milestone on each side). Unique `{from, to, type}`, indexed `to`. `depends_on` never forms a cycle.
- `project_decisions` — the decision log across projects (`project_ids` indexed, `task_ids`, `superseded_by`, the `reviewed_*` stamp). `closed` + `readers` hold the circle of a closed project that was deleted, so the deletion opens nothing. Milestones are not a collection: they sit in `projects.milestones[]` and are written one element at a time. **Rights on all three are computed on read and copied nowhere**, and stored task ids never leave as stored: `Milestone.TaskIDs` and `Decision.TaskIDs` are out of JSON, and each answer is filled per caller. The writes that check other rows first (cycles, hidden tasks, a project being deleted) are serialised by one mutex on `projects.Repo`, which the REST and MCP handlers share.
- `password_reset_tokens` — sha256-hashed reset tokens for the forgot-password flow. TTL index on `expires_at` (Mongo's TTL monitor purges expired rows automatically; 30-min default).
- `tg_link_codes` — sha256-hashed Telegram chat-link verification codes, keyed by `chat_id` (one in-flight code per chat). TTL index on `expires_at` (10-min default), capped at `LinkCodeMaxAttempts = 5` wrong submissions before the row is wiped.

- `section_access` — one rule per restricted section (`_id` = section key from `sections.Registry`): `unit_ids` (org units, each with everything beneath it) and `user_ids`. Edited by system admins on `/admin/access`; read into memory at boot and replaced in memory on every change, so a change applies to the next request rather than the next token. Journal: `section_access_log` (append-only, `{at, actor, section, added_units, removed_units, added_users, removed_users}`).
- `documents` — the document portal (see API «Company documents»). Project materials: `project_ids` (indexed; a document may serve several projects; `$pull`ed when a project is deleted, the document stays) and `category`. `section` closes a document to everyone outside a restricted section — see invariant 13.
- `service_clients` / `service_grants` / `service_access_log` — sign-in to the company's services through OpsCore (OpenID Connect, `internal/svcaccess`). A service is a confidential client an admin registers (`_id` = `client_id`, `secret_hash` = SHA-256 of a 32-byte random secret shown once, exact `redirect_uris`, `roles[]` with en/uk names, `active`). A grant is `_id` = `user|client` → one `role`, with who granted it. The journal holds grants, role changes, revocations and sign-in results, never a token; TTL a year.

## Core invariants (enforced server-side)

1. **Task creation** requires the three fields that make a row actionable: `title`, `deadline`, ≥1 `responsible`. `why` and `successCriteria` are no longer rejected at create — they become required at unpack instead (422 `missing_purpose` if still empty when the task is being unpacked). This lowered the adoption barrier flagged by Nielsen / Capterra without losing the discipline. `process_macro` is resolved against the responsibility map and `owner_macro_role` is persisted on the task.
2. **Status moves** follow the COO workflow model: `draft / awaiting_acceptance / awaiting_start / in_progress / blocked / awaiting_review / closed / archived` (acceptance: the people named responsible accept a handed-over draft or return it — `tasks/acceptance.go`, `POST /tasks/{id}/acceptance`), validated against the `TRANSITIONS` table (`api/internal/tasks/transitions.go`). `archived` is terminal; `closed` re-opens only to `awaiting_review`. Any other move → HTTP 422. A legacy-status boot migration (`api/internal/mongox/migrate_status.go`) remaps old values on `status` and `history[].from/to` idempotently.
3. **Move to `blocked`** requires a non-empty `reason` → stored in `blocked_reason` + history.
4. **Status moves carry a role layer on top of the transition graph.** The base gate is `auth.CanProgressTask` (responsible[], `owner_email`, plus anyone who can manage). On top: final close (`closed`) requires `auth.CanFinalCloseTask` — system admin, the creator, or the chief over the owning unit, but never the assignee accepting their own work. `auth.CanStartTask` still guards `in_progress` / `awaiting_review` but is now an alias of `CanProgressTask`; the name is kept because `stages.json` pins it as gate vocabulary. Moving into `in_progress` is additionally blocked by the **finish-to-start gate** while any `depends_on` task is still open (422 `deps_not_satisfied`). Unrouted tasks fail closed: an empty `unit_id` is in nobody's scope, so only system admin and creator pass. Closing a task with a KPI bonus records a bonus entry (see `bonuses`).
5. **Unpack** (setting `how_to` / `resources` / `report_to`) requires `auth.CanUnpackTask`: system admin, the author, or the chief over **this task's** unit. Scoped to the unit rather than granted to every chief company-wide.
6. **Patch** and **resolve-escalation** use `auth.CanManageTask`.
7. **Delete** uses `auth.CanDeleteTask`: system admin, the creator, or the chief over the owning unit. Delete is a soft archive and a chief can already reach `archived` through an ordinary status move, so the narrower bar only stranded the work of departed employees. `POST /tasks/bulk-delete` stays admin-only.
7b. **Realtime is gated like reads.** Task events (`task.created`, `task.updated`, `task.escalated`) go through `Hub.BroadcastWhere(…, tasks.CanView)` against the claims each socket authenticated with (frozen at connect, like any JWT). Plain `Hub.Broadcast` carries only ids and reload hints.
7c. **Restricted tasks** close the unit and chief paths: only the people attached to the task and system admins see or act on it, no chief is notified, and company reports, analytics, BP detection and digests skip it (`Query.ExcludeRestricted`). Toggling the flag broadcasts `tasks.reload` so clients that lost sight refetch.
7a. **Reads are gated as tightly as writes.** `GET /tasks/{id}` applies `auth.CanViewTask` and answers 404 (never 403) so task ids cannot be enumerated; it must always agree with the `GET /tasks` scoping. `AddCheckin` requires `CanProgressTask`; `AddComment` and `AddEscalation` require `CanViewTask`. The dashboard aggregate, the calendar's task read and `GET /bp/{id}/tasks` all scope through the same `tasks.VisibilityFor` helper, so no aggregate can quietly become a way around the list filter.
8. **Bulk task move** (`POST /tasks/bulk-move`) applies invariants 2-4 per task and returns `{updated, skipped}`. Tasks failing any gate are skipped, not aborted. `len(ids)` is hard-capped at 200.
9. **Playbook write paths** (Create / Patch / Archive / Delete / Instantiate / Reschedule / CancelRun) require `IsSystemAdmin || IsManager`. Edit / archive / delete / reschedule / cancel additionally enforce `auth.CanDeleteOwnedArtifact` (creator OR system admin).
10. **Playbook step validation** rejects duplicate IDs, invalid priorities, dangling/self/cyclic `depends_on` references at create + patch.
11. **Instantiate** is best-effort atomic: on any per-task insert failure the run document and every previously inserted task are rolled back before the 500 returns. Upgrade path: `session.WithTransaction` once a Mongo replica set is mandated.
12. **Reschedule** shifts only non-`closed`, non-`archived` tasks via a `$dateAdd` aggregation pipeline (`unit: "day"`, whole-day delta). **CancelRun** archives all non-`closed`, non-`archived` tasks via a pipeline that captures each task's prior status into `history` (`reason: run_cancelled`).

13. **Restricted sections** (`api/internal/sections`). A section is declared in code (`Registry`: `review`, `influence`, `payment_requests`); who may open it is the admin's rule: org units (with their subtrees, matched against the caller's `UnitID`) plus named users. Only grants — no deny list. **A system admin gets no pass by role**: they manage rules and enter a section only when a rule names them (same stance as payment requests). Routes of a section use `sections.Require(svc, key)` (403 `section_forbidden`); the client asks `GET /me/sections` for the menu and `sectionGuard(key)` for routes. A section with `ManagedByModule` (payment requests, for now) is decided inside its module and the central rule is not consulted. How a person gets in is `Service.Grant` (role, named, or through which unit); `Allowed` is just its yes/no, and the admin console's access matrix (`GET /admin/access`, `internal/admin`) reads the same `Grant` — and `paymentreq.NewViewer(...).CanOpenSection()` for payment requests — per person, so the matrix and the gates cannot disagree. A **document with `section`** is part of that section: outside it, `GET /documents` leaves it out, `GET/PATCH/DELETE /documents/{id}` and the bind routes answer 404, its images (`scope=document` files) are unreadable, realtime events go through `BroadcastWhere` to the section only, and `Repo.ListMeta` — the source of the knowledge-graph indexes, MCP and the link inventory — never returns it. A document is put into a section only by someone the section is open to; a `review` report defaults to the `review` section. The **review screen** (`/review`, `GET /reviews[/{id}]`, also behind `sections.Require(review)`) reads those reports through a table of contents derived on every read (`documents.BuildReviewOutline`): headings and numbered findings get anchors from their text and number, never from their position, so a task's link to a finding (`wikiLinks` `doc:<id>#f-2-1`) survives the report being uploaded again. Nothing about the outline is stored, and the link between a finding and its tasks lives only on the task — `GET /tasks?wiki_doc=` finds them under the ordinary task visibility.

Permission helpers live in `api/internal/auth/perm.go`. Handlers MUST go through them; never compare `claims.SystemRole` / `OrgRole` / `Role` directly. The Angular client duplicates the `TRANSITIONS` table in `web/src/app/shared/models.ts` for pre-validation only — the server is the source of truth. The frontend mirror of `CanManageTask` lives in `web/src/app/core/permissions.service.ts` and exists only to hide UI affordances; the server still re-validates and returns 403 if the UI was wrong.

## Auth flow

1. `POST /auth/login { email, password }` → bcrypt-verifies the password → issues an HS256 access token (15 min) and refresh token (30 days). Access claims also carry `mcp` (must-change-password) so the server can block feature endpoints until the user has rotated an admin-issued password.
2. Access token carries `{ uid, email, name, sys, org, proc, mcp }`: the two-axis role pair plus the user's process-role codes (so per-request zone checks are a slice scan, not a DB hit). The client sends it as `Authorization: Bearer …`. While `mcp` is true, every authenticated endpoint except `/auth/me`, `/auth/logout`, and `/auth/change-password` returns 403 `password_change_required`. Refresh re-fetches the user and re-mints the access token, so admin-issued role changes propagate within the access TTL (~15 min) without a re-login.
3. On 401 the Angular interceptor clears the session and redirects to `/login` — except for the public auth endpoints (`/auth/login`, `/auth/forgot-password`, `/auth/reset-password`), where the component renders the inline error itself.
4. **Self-service password reset.** `POST /auth/forgot-password { email }` is rate-limited and always 204. If the email matches a real user, a 32-byte random token is generated; only its sha256 hex lives in `password_reset_tokens` (TTL index purges 30-min later). The plaintext goes into the `password-reset` mail template, embedded in `${PUBLIC_URL}/reset-password?token=…`. Issuing a fresh token marks any prior live token for that user as used. `POST /auth/reset-password { token, newPassword }` is single-use and atomic via `FindOneAndUpdate`; 401 `invalid_token` covers not-found / expired / already-used so attackers can't distinguish the three.
5. `POST /auth/logout` is a no-op on the server for now; adding a refresh-token blocklist is M3 work.

### Services (OpenID Connect)

The OAuth server that serves MCP connectors also signs people in to the
company's own services (`docs/OIDC_SERVICES.md`). The two never mix:

- A service's tokens are **ES256** under a key file on the server
  (`oidc.key_files`, published at `/api/v1/oauth/jwks`, `kid` = thumbprint,
  rotation = a second key in the list). A service can verify a token but holds
  nothing that mints one; OpsCore's HS256 secret stays OpsCore's.
- They carry only identity and the person's role **in that service** —
  nothing of OpsCore's authority, and the OpsCore API rejects them.
- The refresh token is OpsCore's own (HS256, `scp: "svc"`, `cid`, `sv`), so the
  existing machinery ends a service session: `SessionVersion` (password change,
  1C deactivation via `UpdateAndRevoke`, an admin's "end sessions"), the
  revoked list (RFC 7009 sign-out, and rotation: each refresh spends the token
  it was given). Every refresh also re-reads the grant, so
  a revoked access or a changed role applies within `oidc.access_ttl`.
- An MCP client's flow is untouched: a service is looked up first by
  `client_id`; anything else is a dynamically registered public client as
  before, and each refresh path refuses the other's tokens.

Single sign-on across services (skipping the password form while signed in to
OpsCore) is the next step, not built: it needs a browser session at the
authorization server, which OpsCore — a token-in-memory SPA — doesn't have.

## Mail service

The mailer (`api/internal/mailer/`) is a thin abstraction over Brevo's REST API (`POST https://api.brevo.com/v3/smtp/email`, auth via `api-key` header). No Go SDK exists, and the transactional surface is one endpoint, so we talk to it directly with `net/http`.

- **Provider-agnostic shape.** `mailer.Client` exposes `Send(ctx, Message)` and `SendTemplate(ctx, name, recipients, data, tags...)`. The provider lives behind a `Transport` interface; swapping Brevo for another vendor is one struct.
- **Nil-safe degradation.** `New(Config)` returns `(nil, nil)` when disabled or unconfigured. Every method is a logged no-op on a nil receiver — the same posture as `tg.Bot`. `mailer.Enabled()` is a nil-safe getter callers branch on. The boot does NOT fail when SMTP is missing; features that require mail (password reset, Telegram chat-link verification) just degrade with a `slog.Warn`.
- **Templates live in this repo** under `api/internal/mailer/templates/<name>.{subject,html,txt}.tmpl`, embedded via `embed.FS`. Convention is one template = three files (subject as `text/template`, body as `html/template` for HTML and `text/template` for plain text). Renderer parses everything at construction time. Current templates: `password-reset` (J3), `tg-verify` (J6), `ping` (smoke test).
- **Tags** are passed through to Brevo for tracking — the call sites use `password-reset`, `tg-verify`, `smoke-test`.
- **Sender** is configured globally (`mailer.sender_email` + `mailer.sender_name`) rather than per-call to keep DKIM / SPF alignment trivially correct. Production sender: `ops@example.com`.
- **Operator visibility.** `GET /health/mailer` (loopback) reports `{enabled, provider, sender, templates[]}`; the API key is never exposed. `POST /health/mailer/test {to}` ships the `ping` template for end-to-end DKIM / inbox-placement smoke tests after a deploy.

### Telegram chat-link verification

Linking a Telegram chat to an OpsCore account requires email-based proof of ownership (was a vector before — anyone who knew a colleague's email could claim their chat).

- User sends an email to the bot → bot looks up the user → `tg.LinkCodeRepo.Issue` generates a 6-digit numeric code, stores `sha256(code)` in `tg_link_codes` keyed by `chat_id` (one in-flight code per chat), and sends the plaintext via the `tg-verify` mail template.
- User pastes the code back → `tg.LinkCodeRepo.Verify` looks the row up by `chat_id`, checks expiry / attempt cap (`LinkCodeMaxAttempts = 5`) / hash match, and on success deletes the row + binds the chat. On failure all distinct outcomes (no-pending / expired / locked / wrong-code) surface as a coarse Ukrainian message — attackers can't tell the difference.
- "Email not found" is replied to identically to "code sent", so the bot can't be used to enumerate accounts.
- Before binding, the bot calls `auth.Repo.UnlinkChat` to clear `telegram_chat_id` from any other user that previously claimed this chat — without that, two user docs could both point at the same chat after a Telegram-account recycle and notifications would fan out twice.

## Seed

`SEED_ON_BOOT=true` runs `internal/mongox/seed.Run` on startup. It's idempotent
— each step checks the target collection for emptiness before writing — so
leaving the flag enabled in production is safe.

- **Bootstrap admin** — when `users` is empty AND `OPSCORE_ADMIN_EMAIL` is
  set, the API creates **one** admin (`system_role=admin`, `org_role=manager`,
  empty `process_roles`) with an auto-generated 12-char password. The
  password is logged once at WARN level on first boot — capture it from the
  systemd journal, sign in, and the forced password-change flow rotates it
  before any other authenticated request lands. Set `OPSCORE_ADMIN_NAME` to
  customise the display name (default "OpsCore Admin"). Empty admin email +
  empty users collection logs a warning and skips: the API still boots, but
  no one can sign in until an admin is created (set the env var and restart).
  After the bootstrap, the operator creates the rest of the team via
  `POST /users` from the admin UI; subsequent boots see a non-empty users
  collection and skip this step entirely.

The process-map seed step was removed with the process-catalog rework: live
responsibility data is imported from the company's sheets via
`/responsibility/*/import`, and existing databases keep their `process_map`
doc only as a read-only fallback.

## Config (cleanenv)

The Go API loads its config from a YAML file via
[`ilyakaznacheev/cleanenv`](https://github.com/ilyakaznacheev/cleanenv). Env
vars override individual fields at runtime (a cleanenv
convention). Two files ship:

- **`api/config.yml`** — dev defaults, committed. `go run ./cmd/api` picks it up.
- **`api/opscore.yml`** — production template with `${VAR}` placeholders. CI
  (`.github/workflows/deploy.yml`) substitutes the placeholders with GitHub
  secrets/vars before `scp`'ing the rendered file to `/etc/conf/opscore.yml`.

Config schema in `api/internal/config/config.go`. Validation happens in
`MustLoad` (fatal on weak JWT secret / missing file).

Notable blocks:

- `public_url` (env `OPSCORE_PUBLIC_URL`) — origin used to build absolute URLs in outbound email (password-reset link, etc.). Defaults to `http://localhost:4200` for dev.
- `telegram.bot_token` (env `OPSCORE_TELEGRAM_BOT_TOKEN`) — empty string disables the bot and all DM notifiers.
- `mailer.{enabled, provider, api_key, sender_email, sender_name, reply_to}` (env overrides `OPSCORE_MAILER_ENABLED`, `OPSCORE_BREVO_API_KEY`, `OPSCORE_MAIL_FROM`, `OPSCORE_MAIL_FROM_NAME`, `OPSCORE_MAIL_REPLY_TO`). Disabled by default in `config.yml` so dev environments without SMTP boot cleanly. Production renders these from GitHub Actions vars/secrets.

## Dev loop

```
web/  →  npx ng serve (4200) → /api/* proxies to api/ :8081
api/  →  go run ./cmd/api -conf=config.yml   :8081 → MongoDB :27017
```

## Production (Ubuntu server)

```
client ⇄ Apache2 :80/443 ──┬── /var/www/opscore         (Angular dist)
                           └── /api/*  →  127.0.0.1:8081 (opscore-api binary)

                                         └── MongoDB  → 127.0.0.1:27017
```

- `opscore-api` runs as a dedicated `opscore` system user under
  `systemd/opscore-api.service` (hardened with `ProtectSystem=strict`,
  `PrivateTmp`, capability-bound).
- Angular static files served straight from disk by Apache2 with long cache on
  hashed chunks and no cache on `index.html`. SPA fallback via `mod_rewrite`.
- TLS certs issued and renewed by `acme.sh` (not certbot); the vhost includes a
  commented `<VirtualHost *:443>` template to uncomment after the first issue.
- CI re-deploys by rewriting `/etc/conf/opscore.yml`, dropping a new binary,
  syncing `/var/www/opscore`, and `systemctl restart opscore-api`.

## Server paths

| Path                                       | Owner               | Purpose                                   |
| ------------------------------------------ | ------------------- | ----------------------------------------- |
| `/etc/conf/opscore.yml`                    | `root:opscore 640`  | Rendered production config                |
| `/usr/local/bin/opscore-api`               | `root:root 755`     | Go binary                                 |
| `/var/www/opscore/`                        | `www-data:www-data` | Angular dist/browser contents             |
| `/var/log/opscore/`                        | `opscore:opscore`   | Daily API log files `api-YYYY-MM-DD.log`  |
| `/var/log/apache2/opscore-*.log`           | `root:adm`          | Apache2 vhost access + error logs         |
| `/etc/systemd/system/opscore-api.service`  | `root`              | systemd unit                              |
| `/etc/apache2/sites-available/opscore.conf`| `root`              | Apache2 vhost (enabled via `a2ensite`)    |
| `/etc/apache2/ssl/ops-*.pem`               | `root:root 640`     | TLS cert/key installed by `acme.sh`       |

## Document content search (`documents.ContentIndex`)

`GET /documents/search` answers from an in-memory full-text index over the
text of the portal documents' sections, built the way `wikigraph.Index` is:
loaded in one pass, immutable, published through an `atomic.Pointer` and
replaced whole — on start, two seconds after any document write
(`broadcastDoc` marks it stale), and every five minutes. Mongo's `$text` was
ruled out because it has no Ukrainian stemming; matching is every query word as
a substring of a normalised spelling (lower case, no apostrophes, Cyrillic yo → ye), the
same normalisation as the wiki's client-side search.

The index holds **closed documents too**, and decides nothing about who reads
them. The handler re-reads the candidates' access from Mongo on every request
and runs `readView.canRead` on it — the same rule as the reader and the list —
so an access change applies at once, not at the next rebuild, and a snippet is
only ever cut from a document the caller may open. Because it holds closed
text, the index has exactly one consumer: never hand it to the knowledge graph,
MCP or the bot-guide, which take only what is open to all.

## Knowledge graph (`graph` + `wikigraph`)

The company knowledge graph is a first-class, editable model of the portal.
Two packages share it:

- `api/internal/graph` — the **write side and storage**: the typed edge
  layer (`graph_edges`), concepts (`graph_concepts`), training directions
  (`graph_directions`), the defects registry (`graph_defects`), the map from
  the pipeline's ids to portal keys (`graph_ids`), the import passport
  (`graph_meta`), the mutation history (`graph_history`); the graph.json
  decoder, the import planner and apply, the Drive pull, the CRUD handlers.
- `api/internal/wikigraph` — the **read model**: an immutable in-memory
  `Index` built in one pass from the portal's records, the 16 access
  methods of spec No. 4 v2.2 §5, the neighborhood query behind `/graph`, the
  graph.json export.

Decisions, in the same spirit as the org tree:

- **Nodes are the portal's real records.** A process or subprocess is a
  `process_catalog` node, a task is the group of `responsibility_rows`
  sharing one `graph_task_id`, a position is a 1C unit (`PS:<unitId>`, or
  `PSR:<raw>` while unlinked), an employee a user (`WK:<email>`), a document
  a `documents` record with a graph card (`documents.graph`: type, status,
  sensitivity, structure-read mark, aliases, catalog position). Only
  concepts, directions and defects are new collections. One source per
  fact: the graph screen shows the same record the matrix screen edits.
- **Structural edges are derived, the knowledge layer is stored.** Task →
  process/subprocess (rows), task → position/employee (row cells),
  subprocess → process (catalog parents), process → owner (catalog owner),
  employee → position (1C tree) are never stored twice. `graph_edges` holds
  only what no other record carries: document ↔ task with its **link class**
  (describes · describes_media · tool · concerns · wrong — the field the
  bot-guide's answers hinge on), document → process regulation, document →
  document "relies on" with its confirmation, document → concept
  (defines / assumes), document → direction. One edge per `(type, from,
  to)`, enforced by a unique index.
- **Import is a reviewed diff; the portal owns the truth afterwards.** The
  architect's `graph.json` (Contract v1.3, decoder refuses any other
  edition) is staged server-side; `BuildPlan` is pure and compares the file
  with a snapshot of the portal: per record `new`, `linked` (an existing
  record matched by name or URL for the first time), `unchanged`,
  `changed`, `conflict` (changed in the file **and** edited in the portal
  since the last import stamp — the editor chooses keep or overwrite),
  `missing` (gone from the file). Document summaries in the file are never
  decoded. The plan also runs the Contract §6 self-check on the file (its
  counters vs its own edges) and surfaces the mismatches to the architect.
  Every record the import writes carries `imported_at`; every portal
  mutation sets `local_edit` — that pair is what makes the next preview
  honest. `graph_ids` keeps the pipeline's ids so tools accept `P005` /
  `R015` / `C363` and the export writes them back; portal-created nodes
  get the next free id in the same namespace, persisted in `graph_meta`.
- **The Sheets import stays the owner of structure, never of the graph.**
  `planMatrixImport` / `planCatalogImport` carry graph-owned fields over on
  re-import (`BulkUpsert` replaces whole documents); `replace` keeps rows and
  nodes the graph addresses (`keptGraphBacked`); `wipe` is refused while any
  such record exists (409 `graph_backed`).
- **Derive, don't store (read side).** `wikigraph.Build(Input)` produces
  adjacency in both directions and every aggregate the Contract names
  (process coverage with the three "no document" numbers — no link / none
  but wrong / no covering class; document impact without wrong links;
  concept orphans; defects by key and by node) once per rebuild, published
  through an `atomic.Pointer`. Methods answer in O(result); lists are
  capped at 50 with `completeness {shown,total}`. Invalidation is the
  `mcpTee` broadcast wrapper: `responsibility.changed`, `document.*` and
  `graph.changed` mark the snapshot stale; a 2-second debounce batches
  bursts, a 5-minute ticker covers drift. A failed rebuild keeps the
  previous snapshot and flags `E-INDEX-STALE` after three cycles.
- **The map is a placement, not a layout.** `wikigraph.BuildMap` puts
  every node of the snapshot into exactly one cluster of a grouping tree
  (process catalog, 1C org chain read live from `orgstructure.Resolver` —
  never stored in the index —, directions, or one flat cluster) by fixed
  rules, then lets what the rules left unplaced take its neighbours'
  majority cluster, then drops wrappers that hold one child and nothing of
  their own. It is deterministic (ties broken by key, also in the index's
  `Counted` lists) and memoised per index version behind an ETag. The
  geometry is the client's: `d3-hierarchy.pack` into nested circles on a
  `<canvas>`, and which clusters are drawn open is decided per frame from
  their on-screen size and how crowded their children would be — so there
  is no expand/collapse state anywhere. Edges are merged onto the nearest
  visible circle of each end; containment edges (`in_sub`, `in_proc`,
  `sub_of` inside one cluster chain) are not drawn, the nesting shows them.
- **Closed data is absent by construction.** The index sees document
  metadata and graph cards, never sections; task bodies from the `tasks`
  collection never enter it. `get_document_content` (M-15) is the one live
  read: address from the index only, sensitivity card checked before
  reading (only `low` is served, else `E-CLOSED`), paged, every call logged
  with the caller. It is always registered (the first-schema reader,
  gated here by the sensitivity card).
- **Writes have one path.** `/graph/*` handlers (behind
  `RequireGraphEditor`: system admin or the explicit `graph_editor` grant,
  carried in the JWT as `ge`) validate, write through the owning package's
  repo, append `graph_history` and broadcast `graph.changed`. The MCP write
  tools (`mcp.graph_write`) replay those handlers in-process as the caller
  (`mcpGraphWriter`, same shape as `mcpTaskWriter`) and rebuild the index
  synchronously before answering — the agent never has a write path of its
  own, and a rule added to a handler reaches it untouched.
- **The export is a projection.** `wikigraph.Export` writes Contract v1.3
  `graph.json` from the index: ids from the map, structural edges
  reconstructed from the records, the stored layer with classes and
  confirmations, counters and `stats` recomputed. Re-importing an export
  onto the same portal plans as all-unchanged — the round trip is a test.

### MCP endpoint (`mcpserver`)

`api/internal/mcpserver` is the transport: `ToolSet` (one table of tool
definitions with JSON schemas derived from the input structs) serves both
the streamable-HTTP MCP server at `/api/v1/mcp` and the in-process
consumers (the guide engine). The 16 graph methods delegate to
`wikigraph.Methods`; the opt-in work-task tools read the `tasks` collection
live through `mcpTaskAdapter` with exactly the caller's `GET /tasks`
visibility, and the work-task writes replay the tasks REST handlers. Errors
travel inside the uniform envelope, never as protocol errors.

### Bot-guide (`guide` + `tg`)

The bot-guide is a thin, transport-independent engine over the same
`ToolSet`. It owns no key: `ai.Service` is the single gateway to the
Anthropic API, and the guide takes the live key from it (`Key`, present
only while AI is switched on) and answers to its accounting — one unit of
the per-person hourly allowance per question (`Allow`) and one `ai_usage`
row per question (`RecordCall`, feature `guide`). The guide's own switch,
model (from the AI allow-list) and limits are runtime settings
(`app_settings.guide`, admin AI screen) read on every question
through a cached atomic load; the client is rebuilt only when the key
changes. The
instruction is a file on the server (`guide.prompt_path`, in production
`/etc/conf/brain.md`, re-read on change; neither kept in the repository nor
shipped by CI)
unless an admin saved an override on the same screen; the override is
stored in the settings document and wins until reverted, so a new
file never silently replaces an edit made in the portal. Each save or revert
appends to `guide_prompt_versions` (full text on saves) after the setting
is written, so the history never describes a change that did not happen;
restoring is an ordinary save that names its source version. With
neither override nor file, the engine refuses to call the model. Mechanics: `guide.Engine.Ask(ctx, user, sessionKey, text)` builds the
user's claims with `auth.ClaimsFor` (so the tools see exactly the
authority a login would grant), applies the pre-model rules (spec No. 6 §2
closed data → canned refusal, no model call; obvious out-of-zone HR
stems), then runs a manual Messages API loop: system = the guide's
instruction file (cache breakpoint) + a runtime note with the date —
and deliberately not the asker: the account only authorises the tools,
the guide never works out who is behind it (test T-41) and asks for a
position instead, so neither the name nor the email reaches the model and
`graph_whoami` is not in its view — tools = the ToolSet definitions,
history = the session's text turns. Tool results go back as one user turn; `E-UNAVAILABLE` ends the
loop with an outage sentence. The final text is what the surface shows;
the Telegram surface (`tg/guide.go`) renders light Markdown as Telegram
HTML, splits at 4 000 characters, keeps one question in flight per chat
and shows the typing indicator. Sessions (`guide_sessions`) hold text
turns only — tool calls are never replayed, the graph is re-read each
time. The request registry (`guide_requests`) is written after every
question and served to admins at `/guide/requests` + `/guide/stats`; it
is never an input to an answer. A future web dialog adds a surface
(`POST /guide/ask`), not a second engine.

### Two generations of MCP graph tools

The first MCP schema (before the knowledge graph) is a contract with
agents outside this repo, so its 14 graph tools keep answering exactly as
before: they run on the original engine, restored verbatim as
`legacygraph` (matrix-row tasks, matrix-cell document links, connectivity
against the document portal, derived defects, hub-page directions), under
their original names, inputs, descriptions and instructions. The knowledge
graph is served by new tools (`graph_*`) over `wikigraph`. A concept the
first schema did not have gets a new tool; it never takes over an old
tool's name or field. Both indexes are rebuilt by the same broadcast tee.
The bot-guide reads through `Tools.GraphOnly()`: the graph tools, the
shared content reader and the work-task tools, without the first-schema
duplicates.
