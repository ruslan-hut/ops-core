# Integrations

One integration is live: the **1C org-structure push**, documented below.

Two others ship as **skeletons** — Google Sheets sync and the 1C CSV upload. For those, the wiring, config, admin endpoints, and operator playbook are in place; the real client code lands in follow-up commits as the team confirms the data shape with the source systems. Each skeleton returns a clear "stub mode" signal (HTTP 501 `sheets_stub` / `onec_*` errors) rather than fake success, so an operator who triggers the path during testing knows immediately whether the work has landed.

The two skeletons are loopback-only at the HTTP layer — no end-user-facing buttons, no public routes; an operator runs them from a shell on the production box. The 1C push is the exception: it is reachable from the internet by design, authenticated by a shared key rather than by loopback.

---

## Google Sheets sync (`api/internal/sheets/`)

Bidirectional sync: push the OpsCore tasks state out to a configured spreadsheet, pull the spreadsheet back to reconcile. Designed to mirror the "manager touches a Google Sheet during a planning meeting → OpsCore reflects the change" workflow without forcing the manager into the OpsCore UI.

### Config

```yaml
sheets:
  enabled: false
  spreadsheet_id: ""
  credentials_file: ""
  sheet_title: "Tasks"
```

Env-var overrides: `OPSCORE_SHEETS_ENABLED`, `OPSCORE_SHEETS_SPREADSHEET_ID`, `OPSCORE_SHEETS_CREDENTIALS`, `OPSCORE_SHEETS_TITLE`.

`credentials_file` is the path to a Google service-account JSON keyfile readable by the API process. The file is loaded lazily on first sync — the server doesn't open it at boot.

### Endpoints (loopback)

| Method | Path | Notes |
|---|---|---|
| `GET` | `/health/sheets` | Operator snapshot: `{enabled, configured, ready, spreadsheet, title}`. |
| `POST` | `/admin/sheets/push` | Writes the local tasks state to the spreadsheet. Returns `{startedAt, rows, direction, detail}`. |
| `POST` | `/admin/sheets/pull` | Reads the spreadsheet back into OpsCore. Same response shape. |

### Status codes

- `200` — sync ran, body carries the SyncStats.
- `501` `sheets_stub` — config is fine but the real Push/Pull client hasn't landed yet (Stage-1 default).
- `503` `sheets_disabled` — integration is off (no creds, or `enabled: false`).
- `500` — anything else (auth failure, network, malformed range, …).

### TODO before V1.1

- Service-account auth wiring (`golang.org/x/oauth2/google`).
- Column shape: agree which task fields map to which spreadsheet columns + the named range to write into.
- Conflict resolution on Pull: last-write-wins by `updatedAt`, or sheet-authoritative? Pick one and document.
- Scheduled hourly Push via the existing scheduler (`api/internal/tg/scheduler.go`).

---

## 1C CSV ingest (`api/internal/onec/`)

Accept a CSV exported from 1C (accounting / inventory) and project the rows onto OpsCore entities — typically users or business-process artifacts the team mirrors out of 1C for visibility.

### Config

```yaml
onec:
  enabled: false
  encoding: "utf-8"
```

Env-var overrides: `OPSCORE_ONEC_ENABLED`, `OPSCORE_ONEC_ENCODING`.

The skeleton only supports `utf-8`. Real 1C exports default to `windows-1251` in the UA market — the follow-up commit wraps the input reader in a transcoder when encoding ≠ utf-8 (likely via `golang.org/x/text/encoding/charmap`).

### Endpoints (loopback)

| Method | Path | Notes |
|---|---|---|
| `GET` | `/health/onec` | Operator snapshot: `{enabled, encoding, maxBytes}`. |
| `POST` | `/admin/onec/import` | Multipart upload with field `file`. 5 MiB cap. Returns `ImportStats {rowsParsed, mapped, errors, sample}`. |

### Status codes

- `200` — CSV parsed, body carries the stats (Stage-1: `mapped` stays empty).
- `413` `too_large` — > 5 MiB.
- `400` `missing_file` — multipart didn't include the `file` field.
- `422` `empty_csv` — header parsed but no data rows.
- `503` `onec_disabled` — `enabled: false`.
- `500` — anything else.

### TODO before V1.1

The employee-directory half of this is **superseded by the 1C org-structure push
below**, which is a live push integration rather than a manual CSV upload. What
remains open here is only the inventory/assets idea:

- Column map for the `assets` mode (inventory → tasks for inventory-related processes).
- Transcoding: handle `windows-1251` source.
- Idempotency: dedupe by a 1C-side key (`Code` for assets) so re-runs don't create duplicates.

---

## 1C org-structure push (`api/internal/onecsync/`, `api/internal/orgstructure/`)

The live 1C integration. 1C owns the company org structure and pushes it into
OpsCore whenever it changes; OpsCore never writes back and has no UI for editing
structure.

This supersedes the CSV skeleton above for the org-structure use case. The CSV
importer remains for the unrelated inventory/assets idea and is untouched.

### The three entities

| 1C entity | OpsCore | Key |
|---|---|---|
| `ШтатноеРасписание` (staffing schedule) | `org_units` | `Ref_Key` |
| `Сотрудники` (employees) | `users` (`onec_ref`) | `Ref_Key` |
| `ДолжностиСотрудников` (employees' posts) | `onec_assignments` | composite `(Сотрудник_Key, Должность_Key)` |

`ШтатноеРасписание` is read as one tree: a row whose `Parent_Key` is the
zero-GUID is a **department**, a row with a real parent is a **position inside
it**. `ДолжностиСотрудников.Должность_Key` therefore points at a position row,
whose parent is the employee's department.

That reading is an assumption about how the staffing schedule is actually
organised. It is worth verifying against a real export before trusting it —
`GET /integrations/onec/units?dryRun=1` followed by the rendered tree on the
admin screen is the check. The permission model degrades gracefully if the tree
turns out to nest deeper (a person's unit is always the parent of the node they
are assigned to), but the `kind` label would be wrong.

### Nothing derived is stored

`org_units` holds exactly what 1C sent: `parent_id`, `name`, `kind`, `head_ref`,
`active`. No materialised path, no depth, and no `unit_id` on the user. Subtree
closure, "which department is this person in", and "who is their chief" are all
derived in memory by `orgstructure.Build` into an immutable snapshot, published
through an `atomic.Pointer` and rebuilt after every write plus every 5 minutes.

This is the load-bearing design decision, and three properties follow from it:

1. **Order-independence is free.** A position can arrive before its department,
   an assignment before its employee. Nothing needs reconciling because nothing
   was derived — the next tree build simply resolves more.
2. **No write lock is needed.** Every upsert touches one document by `_id` and
   computes nothing, so concurrent pushes can't corrupt each other.
3. **There is no repair path to get wrong.** A stored `path[]` would go stale on
   any re-parent, which buys a repair pass, a reindex endpoint, and the problem
   of detecting that the repair didn't run.

The cost is a full in-memory rebuild per refresh. The tree is dozens of nodes —
low hundreds even after growth — so that is microseconds, and the subtree
closure is precomputed once per build so the permission hot path stays a map
read.

### Reporting, not repairing

Broken references are never fixed on the way in. They are collected in
`Tree.Problems` and surfaced three ways: `orgtree.<kind>` warnings in
`/var/log/opscore/api.log` (logged when the problem *set* changes, not on every
build, or the 5-minute ticker would reprint them forever), the `problems` array
on `GET /integrations/onec/health` and `GET /org/tree`, and a table on the admin
Integrations screen.

Kinds: `dangling_parent`, `self_parent`, `cycle`, `depth_exceeded`,
`unknown_position`, `unknown_employee`, `unassigned_employee`, `headless_unit`.

While a reference is broken the system **fails closed**: an employee whose unit
can't be resolved gets no department scope (they still see their own work), and a
unit with a missing parent is treated as a root, so its head keeps its own
subtree and gains nothing above it. A cycle in 1C data is recorded and the
affected nodes treated as roots — one bad row must not take down every
permission check in the company.

### Authentication

The only machine-authenticated surface in the system. `X-API-Key`, compared
constant-time, with the key stored in the `app_settings` document rather than
config so it can be rotated from the admin UI without a deploy. An empty key
means the endpoints are closed — there is deliberately no separate `enabled`
flag, so there aren't two switches that can disagree.

```yaml
onec:
  encoding: "utf-8"     # CSV skeleton only
  allow_cidrs: ""       # optional source-IP allowlist for the push endpoints
```

`allow_cidrs` is the one setting that stays in config: it can lock 1C out, and a
typo entered through the admin UI would leave no UI path back. Empty means any
source, guarded by the key alone — a half-configured allowlist that silently
severs the integration is worse than none. Env override:
`OPSCORE_ONEC_ALLOW_CIDRS`.

Rate limited to 1 rps / burst 5. A legitimate backfill is one batched request
per entity, so this is generous for real use and hopeless for brute force.

### Batching

Every `POST` takes one row, a list of rows, or a raw OData response
(`{"value": [...]}`) — whichever 1C already has. Caps: 2000 rows for units and
assignments, **100 for employees**, because provisioning a new account runs
bcrypt at cost 12 (~230 ms per hash, measured on this hardware) against the
server's 30 s request timeout. Roughly 130 new accounts would exhaust it.

Over the cap is a 422 `batch_too_large` carrying `{max, got}`, returned *before
anything is written*. Recovery is to split and re-send, which is safe because
upserts are keyed on `Ref_Key`: rows already applied are no-ops and nobody is
re-mailed.

The welcome mail is dispatched on a detached goroutine so provider latency
never counts against the request — sent inline, a 40-person backfill with mail
on could spend half a minute in Brevo calls and trip the timeout with the
import half applied. `mailed` in the response therefore means "handed to the
mailer", not "delivered", which was always true since provider-side delivery is
async regardless.

### Account provisioning and the mail kill switch

Employees with an email get credentials and `must_change_password`. Employees
without one (1C leaves `Емейл` (email) blank often) become `account_state: no_login`:
present in the tree and headcount, unable to sign in, unassignable. When 1C
later supplies an address they are promoted and mailed.

`onecWelcomeMail` in `app_settings` gates the mail and **defaults to off**, so a
first import can be rehearsed against real data without emailing the company.
Flip it on from the Integrations screen when the structure looks right.

Note the `users.email` unique index is scoped to rows that have an address
(`email_unique_present`, partial on `$gt: ""`). The previous unqualified
`email_unique` would have accepted the first `no_login` row and rejected every
one after it; `mongox.migrateIndexes` drops it on boot.

### Audit

One `onec_sync_log` document per request: entity, op, keys touched, counts,
source IP, dry-run flag, duration, errors. With incremental unattended pushes
there is no snapshot to diff and no human in the loop, so this is the only way
to reconstruct why the structure changed on a given day.

### Drift

Per-entity pushes mean OpsCore can silently diverge if 1C misses a call. That
can't be prevented server-side, so it is made detectable: the `GET` read-back
endpoints return what OpsCore holds for diffing, and `GET .../health` reports
per-entity write age. An entity with no successful write in 7 days reads as
`stale` on the admin screen.

### Operator checklist for a first import

1. Generate a key on the Integrations screen; put it into 1C.
2. Leave the welcome mail **off**.
3. Push with `?dryRun=1` and read the reported counts.
4. Push for real, then check the rendered tree matches the actual org chart and
   that `problems` is empty (or explainable).
5. Turn the welcome mail on, push one test employee, confirm exactly one mail
   arrives and its password works.

---

## Document portal fetchers (`api/internal/documents/`)

The company document portal (`/wiki`, wizard at `/wiki/import`) pulls external
content through two tokens:

- **Notion** — `notion_import.token` (`OPSCORE_NOTION_TOKEN`), the workspace
  integration secret; the yaml key is named after the task importer it used to
  share it with, which is gone. The integration
  must be shared with each page you want to import (Share → Invite → the
  integration), otherwise the fetch reports `not_public`.
- **Miro** — `miro.token` (`OPSCORE_MIRO_TOKEN`, GitHub secret `MIRO_TOKEN`).
  A REST API token from a Miro app installed in the team; the fetch reads
  board name/description and the board `picture` for the diagram preview.
  Boards without a picture (or plans that never set one) fall back to a
  screenshot upload in the wizard. Empty token → `miro_not_configured`, the
  rest of the portal keeps working.

Google Docs/Drive need no token: the fetcher uses the public export endpoints,
which work exactly for documents shared as "anyone with the link". Restricted
documents surface `not_public` and the wizard steers to paste/upload.

---

## Migration script (`api/cmd/migrate`)

Two one-shot maintenance steps, run by hand against a backed-up database. The
Notion user/task import that this binary was built for is gone — the cutover
is done and the team no longer imports from Notion.

```bash
# Patch HR records (matches by email; writes position, department,
# birth_date, hire_date, phone)
MONGO_URI=... go run ./cmd/migrate -import-hr=hr.json

# Drop the legacy process-role axis. Refuses until 1C has pushed org units
# and the role remap is applied; -force overrides the preflight.
MONGO_URI=... go run ./cmd/migrate -migrate-drop-process-roles
```

The HR patch is idempotent — safe to re-run. Records whose email matches no
user are logged at WARN and skipped; create the user first.
