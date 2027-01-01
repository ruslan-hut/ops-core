# OpsCore REST API (v1)

Base URL: `/api/v1`
Auth: `Authorization: Bearer <access-token>` on all routes except `/auth/login` and `/auth/refresh`.
Errors: JSON `{ "error": "human message", "code": "machine_code", "details": ... }` with a sensible HTTP status.

---

## Auth

### `POST /auth/login`
Request: `{ "email": "admin@example.com", "password": "<password>" }`
Response 200:
```json
{
  "token": "<jwt>",
  "refreshToken": "<jwt>",
  "expiresIn": 900,
  "user": {
    "id": "u1",
    "email": "...",
    "name": "...",
    "systemRole": "admin",
    "unitId": "88dff5aa-…",
    "scope": ["88dff5aa-…", "def8ed39-…"],
    "extraUnits": [],
    "onecRef": "1a2b3c…",
    "accountState": "active",
    "createdAt": "..."
  }
}
```
`unitId` and `scope` are **not stored on the user** — they are derived from the
org tree at response time (`auth.ResolveScope`) and mirrored here from the same
values that go into the JWT's `unit` / `scope` claims. So are `dept` (every unit
of the caller's department — the top-level unit their post sits under — whose
work they read; JWT `dept`) and `lead` (every unit they manage as a team lead;
JWT `lead`), both omitted when empty. The token stays the
authority; this copy exists so the client can decide what to render without
decoding it (`isChief` is a length check on `scope`). The server never trusts
what comes back. The same pair rides on `/auth/refresh`, `/auth/change-password`
and `/auth/me`, all through one helper so they cannot drift.

Errors:
- 401 `bad_credentials` — same for missing user + wrong password to prevent enumeration.
- 429 `account_locked` — emitted after consecutive failures exceed the schedule (3rd → 30s, 4th → 1m, 5th → 5m, 6th → 15m, 7th+ → 1h, capped). Body carries `details.retryAfter` (seconds), and the response sets a `Retry-After` header. Lockouts are per-email and applied regardless of whether the address exists in the users collection (so the response can't be used to enumerate accounts). A successful login resets the counter.

### `POST /auth/refresh`
Request: `{ "refreshToken": "<jwt>" }`
Response: `{ "token": "<jwt>", "expiresIn": 900, "user": {...} }`
Errors: 401 `invalid_refresh`, also for an access token and for a refresh token issued through OAuth: this route mints full authority, those renew at `/oauth/token` only.

### `POST /auth/logout`
Request: `{ "refreshToken": "<jwt>" }` (optional).
Response: always 204. Revokes that refresh token if it is the caller's; other sessions and OAuth connections go on. The access token runs to its expiry.

### `POST /auth/forgot-password`
Public, rate-limited (1 rps / IP, burst 5).
Request: `{ "email": "..." }`.
Response: **always 204**, regardless of whether the email maps to a real user. The shape of the response must not differ between "user exists" and "user does not exist", or attackers can enumerate accounts. If the email resolves to a real user the server issues a reset token (sha256-hashed in `password_reset_tokens`, 30-min TTL purged by Mongo's TTL monitor) and emails a `password-reset` template containing a link to `${PUBLIC_URL}/reset-password?token=…`.
Issuing a fresh token marks any prior live token for the same user as used — at most one outstanding link per user.
Requires the mailer to be configured; without it the endpoint silently no-ops (still 204).

### `POST /auth/reset-password`
Public, rate-limited (same group as login).
Request: `{ "token": "...", "newPassword": "..." }`.
Response: 204 on success.
Side effects: writes the new bcrypt hash, clears `must_change_password`, clears the per-email login lockout backoff so the user can sign in immediately. Tokens are single-use; success or any failure marks the row consumed.
Errors:
- 400 `missing_fields`, 400 `weak_password` (< 8 chars).
- 401 `invalid_token` — same code for not-found / expired / already-used so attackers can't distinguish them.

### `POST /auth/change-password` — authenticated
Request: `{ "currentPassword": "...", "newPassword": "..." }`.
- `newPassword` must be ≥ 8 characters and different from `currentPassword`.
- Verifies the current password, writes the new hash, clears `must_change_password`, and returns a fresh token pair so the cleared claim takes effect immediately:
```json
{ "token": "<jwt>", "refreshToken": "<jwt>", "expiresIn": 900, "user": { ... } }
```
Errors: 401 `bad_credentials` (wrong current), 400 `weak_password`, 400 `same_password`.

While `user.mustChangePassword` is true, every authenticated endpoint except `/auth/me`, `/auth/logout`, and `/auth/change-password` returns 403 `password_change_required`. Admin-issued passwords (create + reset) set the flag; the user clears it by completing this flow.

### `GET /auth/me`
Current authenticated user, in the same shape as `login.user` — including the
derived `unitId` / `scope`.

### `GET /branding` — public
The company name shown under the OpsCore name on the sign-in page and in the sidebar: `company_name` (`OPSCORE_COMPANY_NAME`); empty = the client shows its neutral tagline. Outgoing mail and the OAuth sign-in page print the same value.

```json
{ "companyName": "Acme" }
```

### `GET /app-config` — authenticated
What the web app needs from the server config:

```json
{ "shortUrl": "https://s.example.com", "brandPages": { "main": "brand", "world": "brand.world" } }
```

- `shortUrl` — the short-link domain (`short_url`) that `/p/<slug>` and `/t/<ref>` links are built on; empty means "use this origin".
- `brandPages` — the brand's own Instagram pages, without the `@`: `influence.brand_pages.main` / `.world` (`OPSCORE_INFLUENCE_PAGE_MAIN` / `OPSCORE_INFLUENCE_PAGE_WORLD`, defaults `brand` / `brand.world`). A blogger from Ukraine is expected to tag `main`, any other `world`. An ad's `brandPage` stores the page itself, so changing one of them orphans the ads that picked the old value.

---

## People directory (every signed-in user)

### `GET /people`

The staff directory behind every person picker (responsible, reviewer, participants, project people, recurring). Every account that can sign in and hold work (`auth.User.Assignable`), sorted by name. Deliberately narrow — no HR fields, no access fields; `GET /users` stays the full record and stays admin/chief-only.

```json
[{ "email": "jane.doe@example.com", "name": "Jane Doe",
   "positionName": "Product manager", "departmentName": "Product", "assignable": true }]
```

Sorted by surname. `taskAssignable` — whether the caller may put a task on this person (`tasks.AssignableTask`: anyone the org structure places; an admin anyone). `assignable` — the narrower rule for a project's responsible and a routine's doer (`tasks.Assignable`: yourself; a colleague anywhere in your department; the chief of any unit; anyone else as an admin, or as the chief over their unit). Neither knows about projects: inside one, its own people are assignable too, and the pickers add them from the project's circle. Task pickers for `responsible` offer `taskAssignable` people, project and routine pickers `assignable` ones; the server still checks on submit (403 `assign_forbidden`). `positionName` / `departmentName` are derived from the 1C tree and absent when the person isn't placed in it. `chiefEmail` (omitted when unknown) — who the person answers to in the 1C tree (`Tree.ChiefOf`: the head of their unit, or the nearest head above when they head it); the reviewer pickers offer the assignee's chief first. `colleague` (omitted when false) — the person sits in the caller's own unit, so the author may add them to a task as a co-doer (see `PATCH /tasks/{id}`).

MCP reads the same directory, replayed as the caller: the `find_people` tool (every word of the query anywhere in name or email, any order — the web pickers' rule in `web/src/ui/search.ts`, ported to `mcpserver/people.go`), and `responsible` / `reviewer` of `create_work_task` / `update_work_task` accept a name that matches exactly one person in place of the email; several matches are refused with the candidates.

---

## Users (admin / chief)

### `GET /users` — system admin OR chief
Phone, address, dates, emergency contact, contract type, Telegram and `extraUnits` come only to an admin, the person and whoever runs a unit they work in; empty for anyone else.
`lastSeenAt` — the last sign-in or token refresh (`POST /auth/login`, `/auth/refresh`), so when the person last used the portal give or take an access token's life — comes to admins only.

Returns the full directory. `name` is the display form, "First Last"
(`auth.DisplayName`); the parts 1C sent are alongside as `lastName` /
`firstName` / `middleName` (absent for hand-made accounts). Each row is the
stored user plus four fields derived from the 1C tree at read time:

```json
{
  "positionId": "def8ed39-…", "positionName": "Head of IT",
  "departmentId": "88dff5aa-…", "departmentName": "IT department"
}
```

`positionId` is the post the person holds; `departmentId` is the unit containing
it, and the axis permissions derive from. All four are omitted when the user has
no `onecRef`, or has one but no actual assignment — the latter is the same
condition `GET /integrations/onec/health` reports as `unassigned_employee`.

Two more derived fields ride along:

- `chiefName` — who the tree holds accountable for this person: the head of their
  department, or the nearest one above. A person who heads their own department
  gets the head *above* them, never themselves, so a leave request can't route
  back to its requester. Empty means no approver, which the vacation handler
  reads as "send it to the admin queue" rather than "approve it yourself".
- `posts[]` — every position they occupy, primary first, sent **only when there
  is more than one**. Entries flagged `secondary` are 1C's `Совместитель` (part-time holder): a role
  held alongside the main job. Department membership, headcount and the unit
  delete-guard read the primary post, so an ordinary secondary post never widens
  someone's access into a second department. A secondary **chief** post does:
  its holder heads that department, with the same scope as a full-time head.

They are **not stored** on the user document: both are functions of `org_units` +
`onec_assignments`, so persisting them would go stale the moment 1C re-parents a
unit or moves someone. Reading the tree is one atomic pointer load, so they are
recomputed per request. Do not "cache" them onto `users` — see the org-structure
section of `CLAUDE.md`.

Distinct from the free-text `position` / `department` HR fields on the same
object, which an admin may type by hand and which drive the kanban department
filter. The admin UI shows the derived pair in the HR card for a linked user and
the editable free-text pair only for an unlinked one, so the two never appear
under the same label at once. `PATCH /users/:id` and the two Telegram endpoints
return the same decorated shape, so the client can swap a row in place without
losing them.

The response includes rows an admin normally shouldn't see in a directory —
notably the 1C duplicates already folded into an earlier account by
`POST /users/:id/merge`, which end up `accountState: "inactive"` with `onecRef`
cleared. That combination is unique to a merge (`DELETE /users/:id` hard-deletes,
`account_state` is not patchable, and `onecsync` deactivation keeps `onecRef`),
and the users screen and the org chart filter on it (`isMergeLeftover`). A
departed employee keeps their `onecRef` and stays listed, because their tasks and
comments still reference them. A merge also clears the absorbed row's `email`, so
the address 1C holds for the person can move onto the kept account on the next
push.

**1C push and a contested address.** When an employee push moves an address onto
a user and another row already holds it: an inactive row — a merge leftover or
a departed employee — gives it up (its `email` is cleared); a live account keeps it — the push holds back the address
change, applies the rest of the row, and records the reason in the sync log
(`reasons[]`). It no longer fails the whole batch with E11000.

### `GET /team/my` — system admin, chief OR team lead

The people the caller answers for: everyone whose primary position sits in a
unit they head (`scope`, subtree included, plus anything granted via
`extraUnits`) or lead (`lead`) — `auth.ManagesUnit`. A team lead gets the
subunit they lead, not their whole department: reading the department's work
(`auth.InTeam`) is wider than the people they answer for. Same decorated row
shape as `GET /users`. The management-tier group this sits in
(`RequireSystemAdminOrChief`: `/users` read, `/org/tree`, `/analytics/*`,
`/reports/*`, `/bonuses`) admits team leads too; each handler narrows what it
returns to the caller's reach, and HR fields on `/users` stay masked unless
the caller heads the person's unit.

Served by the users handler despite the path. The hand-maintained
`team_members` directory that used to share this prefix has been removed: it
was a second staff roster nobody kept in step with 1C.

Excludes the caller, inactive accounts, and anyone with no 1C link. Returns `[]`
for a caller who heads and leads nothing — including an admin, since the question is "who
reports to me", not "who may I administer".

### `POST /users` — system admin
`{ email, name, systemRole, password?, extraUnits[]? }` → 201.
- `systemRole` ∈ `admin | user` — platform authority. The only stored role axis; org authority is derived from the 1C tree, not assigned here.
- `extraUnits[]` grants chief scope over departments beyond the one the person's position sits in — the "CEO sees every department" case, since 1C departments are flat siblings with no common root to inherit from. Admin-managed; 1C never writes it.
- `password` is optional. If omitted, the server generates a strong 12-char password and returns it once in the response field `generatedPassword`. Generated password is the admin's only chance to read it.
- If supplied, `password` must be at least 8 characters (400 `weak_password` otherwise).
- Errors: 400 `invalid_system_role`, 400 `unknown_unit` (an `extraUnits` entry that isn't in the tree). The legacy `role`, `orgRole` and `processRoles` fields are no longer accepted — see "Permissions" in `CLAUDE.md`.
### `PATCH /users/:id` — system admin
`{ name?, systemRole?, extraUnits?, birthDate?, hireDate?, position?, department?, managerEmail?, phone?, contractType?, address?, emergencyName?, emergencyPhone?, emergencyRelation? }`. Pointer fields distinguish "omit" from "set to empty". String HR fields are trimmed; empty string clears. `position` and `department` are 1C-owned once the person is linked (`onecRef` set): the UI renders the tree-derived values as read-only facts and omits both keys from the patch, so the stored free-text values are left untouched rather than echoed back. For an unlinked account both stay editable, since nothing else can supply a value. `managerEmail` is still accepted but the UI no longer sends it — the reporting line comes from the tree (`chiefName`), and the stored field survives only as a TRANSITIONAL fallback for people 1C hasn't placed.
### `POST /users/:id/revoke-sessions` — admin
Ends every session and OAuth connection the person has, password unchanged. 204, 404 `not_found`. Refresh tokens stop working at once, access tokens already issued run to their expiry (15 minutes). The same happens on a password change or reset, an email change from 1C and deactivation in 1C.

### `POST /users/:id/reset-password` — admin
Request body is optional: `{ password? }`.
- If body is empty (or `password` omitted), the server generates a strong password and returns it as `{ "generatedPassword": "..." }` (200). The plaintext is never persisted and cannot be retrieved later.
- If `password` is supplied, it must be ≥ 8 characters; response is `{}` (200).
### `DELETE /users/:id` — admin

---

## Tasks

### Permission model

Authority derives from the org tree. A token carries `unit` (the unit the
caller's post sits in), `dept` (every unit of their department — the top-level
unit above it, all its subunits included), `scope` (every unit they head,
subtree flattened) and `lead` (every unit they lead as a team lead, subtree
flattened). Reading comes with the department (`auth.InDepartment`); managing
with headship or team leadership over the task's unit (`auth.ManagesUnit`).
Three gates, deliberately distinct:

| Gate | Who | Covers |
|---|---|---|
| `tasks.CanView` (`auth.CanViewTask` + the tree) | admin · anyone attached (creator / responsible / owner / participant / watcher / reviewer) · chief or team lead over the unit · **anyone in the task's department** · whoever heads every root unit, on any task neither restricted nor in a closed project (one filed under no unit included) | reading; one rule for `GET /tasks` (`Visibility.filter`) and `GET /tasks/{id}` |
| `auth.CanProgressTask` | the above minus same-unit, plus responsible / owner | status moves, checklist steps, check-ins |
| `auth.CanManageTask` | admin · responsible · chief or team lead over the unit · **the author while the task is a draft** | title, deadline, priority, reviewer, escalation decisions, unpack, delete |
| `auth.CanFinalCloseTask` | the reviewer · admin; with no reviewer, `CanManageTask` | the sign-off, `awaiting_review → closed` |

The split is the point: **being responsible is not enough to move a deadline.**
The assignee runs the work; re-scoping the commitment belongs to whoever asked
for it. Someone who needs more time uses the deadline-request endpoints below
rather than editing the date.

The named gates on top of these are now aliases, kept because `stages.json`
pins them as gate vocabulary: `CanStartTask` (→ `in_progress` /
`awaiting_review`) is `CanProgressTask`; `CanUnpackTask` and `CanDeleteTask`
are `CanManageTask`. `CanFinalCloseTask` is a real narrowing (table above), and
`CanReturnTask` (`awaiting_review → awaiting_start`) is `CanStartTask` or
`CanFinalCloseTask`; `CanRecallReview` (`awaiting_review → in_progress`) is the
people doing the task only — the responsible, the legacy owner, the agent that
filed it. `CanAssignTask` is the exception that keys off a different
unit: admin, or a chief over the **target** unit.

**A chief has full authority over their subtree.** Over a task owned by a unit
they head, a chief can do everything the author can — start it, send it back,
unpack it, reassign it within scope, and delete it. The sign-off belongs to the
task's reviewer (or an admin); neither the author nor the chief skips a
reviewer the author named, and nobody signs off their own work.

**Unrouted work fails closed.** A task with `unit_id == ""` is in nobody's
scope, so no chief gains anything on it; it stays reachable by its author and
by admins. `/triage` surfaces these for routing.

Authority comes from the tree alone. The legacy process-role fallback described
in earlier revisions of this document no longer exists in `perm.go`.

### `GET /tasks` — scoped per caller

Returns work the caller is attached to, work in their own unit, and work
anywhere in a unit they head. System admins and root-unit heads read unscoped.

This **reverses** the previous contract, where every authenticated user
received every task and "my department" was a browser-side filter — bypassable
by calling the API directly. Clients will now see fewer tasks than before.

**Filters.** `status`, `priority`, `owner_email`, `created_by`, `search`,
`tag`, `linked_bp_id`, `limit`, `offset`, plus the ones that drive the board,
the Work filters and the My Team screen:

| Param | Effect |
|---|---|
| `responsible=<email>` | work assigned to one person — the "what is this person sitting on" lens |
| `done_by=<email,email>` | work any of these people does: responsible or owner (`Query.DoneByAny`) |
| `unit=<id,id>` | work filed under any of these units |
| `zone=1` | adds the units the caller heads (`scope` claim) to `unit` — the Work filter's "my zone" |
| `project=<id,id>` | work of any of these projects; `none` takes the work outside any project |
| `wiki_doc=<DC id>` | work that links to a portal document — `wikiLinks` holds `doc:<id>` or a section of it, `doc:<id>#<anchor>` (the review screen's tasks of a report; index `wiki_links`) |
| `lens=doing` | only the work the caller does: responsible or owner (`tasks.Task.IsDoneBy`, `Query.DoneBy`; web `taskDoneBy`). Participants, watchers and reviewers are left out — that is what `mine` adds |
| `lens=mine` | the caller's own work: owner / responsible / participant / watcher / reviewer (the reviewer in any status, not only `awaiting_review`). Authorship alone does not count. Same rule as `tasks.Task.IsMine` and the web client's `taskIsMine` |
| `lens=team` | "My team" (`auth.InMyUnit`): work filed under the unit of the caller's own post or one they head or lead, or done (owner, responsible) by someone whose post sits in one of those units — the people come from `users.Handler.TeamEmails`, the same set as the dashboard's `scope=team` |
| `status=<s,s>` | any of these statuses; an unknown one → 400 `invalid_status` |
| `priority=<p,p>` | any of these priorities; an unknown one → 400 `invalid_priority` |
| `open=1` | drops `closed` and `archived` |
| `deadline_from`, `deadline_to` | RFC 3339, either may be left out: the task's span — `startDate` (its deadline when it has none) to `deadline` — overlaps the window. A task without a deadline is left out as soon as either is given. Unparseable → 400 `invalid_date` |
| `project=any` | work in any project (`none` beside it cancels it out) |
| `view=summary` | rows instead of whole tasks (`tasks.Summary`, `Repo.ListSummaries`): the same filter, order and page, without `description`, `howTo`, `resources`, `reportTo`, `comments`, `history`, `checkins`, `timeEntries`, `escalations`, `kudos`, `fieldChanges`, `peopleChanges`, `snoozeLog`, and with `commentCount`, `openEscalations` (unresolved), `lastCheckinAt` and `statusSince` (the last move into the current status; absent when none is recorded). The web client's lists read this; the card reads `GET /tasks/:id`. Without it the answer is whole tasks, as MCP and the other readers get it |

Every filter is combined with the visibility clause under `$and`, so a filter
can only narrow what the caller may already read — never widen it. That holds
even for `lens=mine`, which contributes its own top-level `$or`; merging the
two would have silently replaced one with the other. An unrecognised `lens`
value is ignored rather than rejected, degrading to the caller's full visible
set.

`search` is literal text, case-insensitive, matched against the title, the
process, the responsible's name and address, the owner's address and the name
of the unit the task is filed under; a search that reads as a task reference
(`Tc32d41b2`) also matches ids starting with it, and one that may be part of
an id — hex and dashes only, the leading `T` optional, at least four hex
digits (`eb39`, `f825-4eea`) — matches it anywhere in the id, the rule the Work
screens filter by in the browser. (The MCP `list_work_tasks`
tool keeps to titles.)

`tag`, `unit`, `done_by`, `project`, `status` and `priority` are comma lists (up to 50 values each;
any value within a field matches, fields combine) — the vocabulary of the Work
filter sheet. Work loads the newest tasks only; once that list comes back full
(`limit` reached) the board, list and timeline ask again with the picked
filters, so older matches still show.

`X-Total-Count` reflects the same scoped filter as the page, so paging can't
walk past the visible set. Two edge cases worth knowing:

- **No org structure pushed yet** → the list stays unscoped and logs
  `tasks.list_unscoped_no_org_tree`. There is nothing to scope by, and a strict
  empty result would be wrong rather than safe.
- **Caller has no resolvable unit** → no department scope; they see only work
  they're attached to. Fails closed.

Query params are unchanged (`status`, `priority`, `owner_email`, `created_by`,
`search`, `tag`, `linked_bp_id`, `limit`, `offset`).

### `PATCH /tasks/{id}` — auth.CanEditTask (+ auth.CanAssignTask for reassignment)

Two new fields:

```json
{ "responsible": [{ "email": "dev@example.com", "name": "Dev" }],
  "unitId": "88dff5aa-…" }
```

`responsible` is a full replacement and must stay non-empty. Whoever edits the
task (`auth.CanEditTask`) may change it (until accepted — see Acceptance), each newly added person passing `tasks.AssignableTask` (403
`assign_forbidden`). `unitId` moves the task to another department; empty string
clears the routing. That takes `tasks.CanRouteTo` against the **target** unit: an
admin or a chief.

Until now `responsible[]` had no mutation path anywhere in the API: a task's
assignee was fixed at creation, and moving work between people or departments
meant deleting and recreating the task.

**Reviewer on hand-off.** A task its author made for themselves has no reviewer.
When a patch takes the author off `responsible` and leaves the work to others,
the author becomes the reviewer when the new doers are on their team
(`tasks.DefaultReviewer`, below) unless the same patch sends `reviewer`.

Errors: 422 `missing_responsible` (empty list), 403 `forbidden`.

### Who may do what on a task

**Who edits a task** (`auth.CanEditTask`, the gate of `PATCH`): everyone on it but the watchers — the responsible, the author (not an agent's account), the reviewer — and the chief or a team lead over the task's unit **or over the unit of anyone responsible for it** (`TaskZone.ResponsibleUnits`, derived from the org tree per check, never stored — and only on a task they can read: this does not widen who reads), the responsible of its project and of the job it is a part of, and admins. Participants and watchers read and comment. Status bounds: fields and the deadline up to and including `awaiting_review` (not on a task waiting for its doer's acceptance — the doer decides then); the people the same; a `closed` / `archived` task only an admin edits at all (403 `forbidden`) — the responsible no longer either. Restricted tasks are unchanged: only the people on them and admins. Who sees a task (`restricted`, `visibility`) and taking it out of its project or off its job (`linkedProjectId` / `parentId` away from the current one — that drops the leads' rights) still take `auth.CanManageTask` (403 `forbidden`), which is also what moves the task, unpacks it and deletes it: the responsible, the chief or team lead over its unit or over a doer's unit (not on a closed task), the responsible of its project (`projectLeads`; not on a task closed on its own), and admins. A **draft** is its author's to finish and release whatever their post (`TaskZone.Draft`). An agent's account (`systemRole: agent`) also moves a task it filed and works on it (`auth.CanProgressTask`, `auth.CanReleaseTask`): statuses, checklist, check-ins, but not the sign-off and not what `CanEditTask` / `CanManageTask` gate. The sign-off stays with the reviewer: with one on the task, only they or an admin close it. `reviewer` (`auth.CanChangeReviewer`, 403 `reviewer_forbidden`) changes through whoever edits the task **except its doers** — they can't take the check off their own work; with no reviewer yet anyone who edits may name one. A move to `awaiting_review` names nobody.

**Default reviewer** (`tasks.DefaultReviewer`, when `reviewer` is not sent on create): the author, when someone doing the work is on their team — they head that person's unit, or they are a team lead and the person is anywhere in their department. Otherwise the team lead over the doer (the nearest unit above their post with a 1C `Тимлид` (team lead), the doer's department and not the project's; with several doers, the first who has one that isn't doing it too) — not on a task restricted on its own, and on a closed project only one in its circle. Otherwise none: a task one makes for oneself, an agent's task, an ops task, work in a unit with no team lead — the doer closes it. Send `reviewer` to ask for a check anyway. Playbook runs, recurring tasks and the audience preview apply the same rule.

### Acceptance — `awaiting_acceptance`

A draft that names anyone besides its author and the sender is handed over
with `POST /tasks/{id}/move {"status":"awaiting_acceptance"}` (`CanReleaseTask`);
for such a draft the release to `awaiting_start` and the ops shortcut to
`in_progress` answer 403 — and a draft with nobody to wait for answers 403 to
`awaiting_acceptance`. An AI agent's account (`system_role: agent`) releasing a
draft it wrote skips the round by default (`tasks.ReleaseNeedsAcceptance`):
it may release it straight to `awaiting_start` — a bot doesn't answer a task
returned from acceptance. It may still ask for `awaiting_acceptance` explicitly
when someone besides it is named, so that the people asked (or a chief / team
lead over the unit) can change who does the work before it is accepted; a
task returned from that round lands back in draft with the bot, so a team lead
reassigns rather than returns. The people it waits for (`tasks.Task.PendingAcceptors`:
named responsible minus the author, the round's sender and whoever already
accepted) each decide with the endpoint below. While it waits, the task is the
author's (`TaskZone.Pending`): the named responsible don't manage it, the
author does; `awaiting_acceptance → draft` is the author taking it back
(`CanManageTask`, logged as `recalled`). Changing `responsible` while it waits
re-targets it: newly named people are asked too, and dropping the last person
yet to accept completes it. `awaiting_start → draft` no longer exists.

**Who changes the people** (`auth.CanChangeResponsible`, `auth.CanChangeParticipants`): whoever edits the task, from `draft` up to and including `awaiting_review`; a person put on accepted work is not asked to accept it. On a `closed` or `archived` task only a system admin changes anyone on it: the responsible (403 `responsible_locked`), the reviewer (403 `reviewer_forbidden`) and the participants (403 `participants_locked`). A list equal to the current one (any order, case-insensitive) is not a change and passes.

**People log — `peopleChanges[]`.** Every `PATCH` that changes the responsible,
the reviewer (including the one named automatically when the author hands
their task off) or the participants appends one row per list to the task's
`peopleChanges[]` (`people_changes`, append-only): `{field: responsible |
reviewer | participants, added?: Person[], removed?: Person[], by, byName?,
at, status?, role?}` — `status` is the task's status when the change was made,
`role` the editor's (`auth.EditRole`: `responsible | reviewer | author |
project_lead | chief | teamlead | admin`, in that precedence). Rows written
before these were logged got `status` from `history[]` at boot
(`mongox.MigrateChangeStatus`, idempotent); `role` stays absent on them. The web shows them in the Activity feed with the status moves, MCP
`get_work_task` as `kind: "people"` rows. On accepted work (not a draft, not
waiting for acceptance) the people put on it and taken off, the actor
excepted, are told: inbox `assigned` (`args.role`: `responsible`, `reviewer`,
`participant`) or `changed` with key `roleRemoved` (`args.role`), and
Telegram.

An edit in substance (`tasks.EditedFields`: title, description, why,
successCriteria, priority, deadline, startDate, howTo, resources, reportTo,
targetMetrics, checkpoints, kpiBonus — compared by value, so a field saved back
unchanged is no edit) through `PATCH` or `/unpack` while the task waits and
after someone accepted the current round opens a new round from the same
sender: a `sent` event carrying `edited: [fields]`. Everyone is asked again;
the inbox row is `acceptanceReset` (`args.round`, `args.fields`) instead of the
generic `changed`, and Telegram says the task changed and needs accepting
again.

Each round is logged in `acceptance[]` — `{kind: sent|accepted|returned|recalled,
round, by, byName, at, reason?, note?}`, append-only; `acceptanceReturns`
counts returns, `acceptedAt` stamps completion.

### `POST /tasks/{id}/acceptance` — auth.CanAcceptTask

```json
{ "decision": "return", "reason": "missing_data", "note": "no access to the server" }
```

`decision` is `accept` or `return`. A return needs `reason` — `unclear`,
`missing_data`, `no_criteria`, `deadline`, `not_mine`, `other` — and a `note`;
it takes the whole task back to `draft` at once. An accept waits for the
others; the last one moves the task to `awaiting_start` with a `history[]` row
by that person. Only the person the task waits for decides — admins included,
nobody accepts on another's behalf. Returns 200 with the task.

Inbox rows (`kind: changed`): `acceptanceRequested` (`args.round`) to the
people asked, `acceptanceAccepted` / `acceptanceCompleted` / `acceptanceReturned`
(`args.reason`, `args.note`) to the author and the sender, `acceptanceRecalled`
to the people it waited for. Telegram mirrors all but a single acceptance among
several.

Errors: 400 `invalid_decision`, 422 `invalid_reason`, 422 `missing_note`, 422
`not_awaiting_acceptance`, 403 `forbidden` (not waiting for you, or you already
accepted), 409 `acceptance_changed` (it moved meanwhile).

### `POST /tasks/{id}/deadline-requests` — auth.CanProgressTask

The assignee asks for more time. Required because they can no longer move the
deadline themselves.

```json
{ "proposedDeadline": "2026-08-15T00:00:00Z", "reason": "blocked on the supplier" }
```

Returns 201 with the updated task. The request is appended to
`deadlineRequests[]` with `status: "pending"`.

Errors: 422 `missing_deadline`, 422 `missing_reason` (a date change with no
explanation is the silent slip this exists to surface), 409
`deadline_request_pending` (only one open ask at a time — a queue of competing
asks has no meaningful answer), 403 `forbidden`.

### `POST /tasks/{id}/deadline-requests/{reqId}/decide` — auth.CanManageTask

```json
{ "approve": true, "note": "ok, but flag it at standup" }
```

Approving sets the task's `deadline` and logs the move in `deadlineChanges[]`; rejecting
leaves the date alone. Either way the decision is recorded with who made it and
when. `originalDeadline` stays frozen — an approved extension measured against
the first commitment is what makes slippage visible.

Errors: 404 `not_found` (unknown request id), 409 `already_decided`, 403
`forbidden`.

### Deadline log — `deadlineChanges[]`

Every move of a task's deadline after creation is appended to
`deadlineChanges[]`, whichever path moved it: `PATCH /tasks/{id}` with a new
`deadline` (`via: "edit"`), an approved deadline request (`"request"`, with the
requester's reason), resolving an L1/L2 escalation with `newDeadline`
(`"escalation"`, with the resolution). Re-sending the same instant logs nothing.

```json
{ "from": "2026-11-08T16:00:00Z", "to": "2026-11-11T16:00:00Z",
  "by": "b@x", "byName": "B", "at": "2026-11-05T12:00:00Z",
  "via": "request", "reason": "waiting for the supplier",
  "status": "in_progress", "role": "chief" }
```

`status` and `role` as in `peopleChanges[]` above.

`from` is absent when an undated ops task gets its first deadline. Each move
notifies the chief over the task's unit and the chief of whoever does it
(minus whoever moved it): an inbox row with change key `deadlineMoved` /
`deadlineMovedReason` (args `from`, `to`, `count`, `reason`) and a Telegram
message. They are left out of the generic "changed" ping for a patch that only
moved the deadline.


(See also `Auto-escalation ladder` further down.)



### Field log — `fieldChanges[]`

Every `PATCH` (web, MCP `update_work_task`, the Telegram menu — one path) that
changes one of `title`, `description`, `why`, `successCriteria`, `priority`,
`startDate`, `tags`, `project`, `unitId`, `linkedBpId`, `dependsOn` appends a row per field
to `fieldChanges[]` (`field_changes`, append-only):

```json
{ "field": "title", "from": "Old", "to": "New", "by": "b@x", "byName": "B",
  "at": "2026-12-02T10:00:00Z", "status": "in_progress", "role": "author" }
```

Values are text: dates RFC 3339, tags joined with `, `, ids as ids. Texts are
cut at 500 characters (`tasks.FieldTextMax`). A field sent back as it was logs
nothing. The deadline and the people keep their own logs above.

Dependency changes compare sets of task IDs. Shared JSON payloads omit both
snapshots for these rows. MCP `get_work_task` returns the currently visible
IDs in `from` and `to` and counts the others in `fromHidden` and `toHidden`.

### `GET /tasks`
Query: `status`, `priority`, `owner_email`, `created_by`, `search`, `tag`, `linked_bp_id`, `limit`, `view=summary` (see *`GET /tasks` — scoped per caller*).

### `POST /tasks`
Required: `title`, `deadline` (ISO 8601). `responsible[]` defaults to the project's, else the caller. `deadline` is optional when `tags` contains `ops` (case-insensitive) — see *Ops tasks* below. Missing title → 422 `missing_title`; missing deadline → 422 `missing_deadline`; empty responsible → 422 `missing_responsible`.
**Assignment gate for tasks** (`tasks.AssignableTask`, create and patch): anyone may put a task on **anyone the org structure places** (a post or a headed unit), whatever their department — the person accepts it or sends it back (*Acceptance*), and the task is filed under their unit (`tasks.DefaultUnit`), so their chief manages it. A person the structure doesn't place passes only through the narrower rule below or a shared project circle; an admin assigns anyone. Otherwise 403 `assign_forbidden`.

**The narrower rule** (`tasks.Assignable`: projects' responsible, a task's owner; recurring specs use `tasks.AssignableRoutine`): anyone may put work on themselves, on a colleague from their own unit, and on the chief of any unit (heads a unit in the 1C tree).

For work inside a project, the project's own circle counts as a department too (`tasks.AssignableTask` with the circle — it matters only for people the structure doesn't place): a member puts work on a member however far apart their units are — on create against the project's circle, on patch against the circle the task carries (`projectPeople`). The caller must be in that circle themselves; reading an open project, which anyone may do, grants nothing. A routine stays narrow — it files work every day, which is not one request. From someone who runs nothing, the last is a request into that unit: on create the task goes to the first such chief's unit (`tasks.requestUnit`), whoever comes first in `responsible[]`, and that chief hands it on; chiefs and admins keep the ordinary routing (`tasks.DefaultUnit`). A routine is a standing order, so only a chief may point one at another unit's chief. Every other person must pass `auth.CanAssignTask` against their own unit — a system admin anywhere, a chief inside the units they head. A person in no unit can be assigned only by an admin. Otherwise 403 `assign_forbidden`.

**Department** (`unitId`, optional): an admin or any chief may file the task under a department (`tasks.CanRouteTo`; unknown unit or anyone else → 403 `route_forbidden`). Omitted, the unit is the first responsible's — for a responsible who is a chief, the unit they head, so that chief runs the task. Applies equally to the MCP `create_work_task` tool, which replays this endpoint.
Optional:
- `why`, `successCriteria` — accepted but no longer rejected when empty (deferred to unpack — see `POST /tasks/:id/unpack`). The frontend's quick-create overlay relies on this.
- `description` — rich-text body (HTML allow-listed server-side).
- `priority` ∈ `low | medium | high | critical` (default `medium`).
- `color` — a colour mark, one of `slate | blue | teal | green | amber | red | violet | pink` (`tasks.Colors`); omitted or `""` is unmarked, anything else → 400 `invalid_color`. Arbitrary colours are not accepted: each name has a theme-tuned token pair on the client. The mark applies only while the task belongs to **no project** — in one it wears the project's `color`, which the client resolves; nothing is denormalised onto the task, so the value survives being filed into a project and comes back when the task leaves it.
- `kpiBonus` — numeric bonus tied to completion. **Chiefs only**: a caller who heads no unit sending `kpiBonus > 0` is rejected with 403 `kpi_bonus_forbidden` (gate: `auth.IsChief || auth.IsSystemAdmin`).
- `ownerEmail` — only an admin or a chief may name one, since the owner may move the work along; otherwise 403 `owner_forbidden`. The same holds for a recurring spec, which keeps an owner it already has.
- `dependsOn` — a task the caller can't read answers 422 `invalid_dependency`, like a missing one. On `PATCH`, links already on the task are not rechecked.
- `parentId` — a subtask stays in its parent's project. The project's leads pass the assignment gate, and take the work when nobody is named, only for someone who may add to the project or move the parent along.
- `processName`, `processMacro`, `subprocess` — process-map labels. The server resolves `OwnerMacroRole` from `processMacro` against the live responsibility map at write time. `ownerRole` is **no longer accepted**: nothing read it after ownership moved to `unit_id`, and leaving it writable let a new task carry a code no reader consults. New tasks take their unit from the first responsible's department, falling back to the creator's.
- `participants: Person[]` — additional people who see the task and receive @mentions + "added/removed" notifications, but NOT every field-change ping. Distinct from `responsible`: participants have visibility, no authority. Server de-dupes by email.
- `reviewer: Person | null` — who signs the finished work off (see *Review* below). Omitted → the default (`tasks.DefaultReviewer`, *Default reviewer* above): the author over the doer, else the doer's team lead, else none. `null` → no review. A reviewer who is also responsible → 422 `reviewer_is_responsible`; a malformed value → 400 `invalid_reviewer`.
- `notionUrl`, `tags[]` (deduped + trimmed server-side), `linkedBpId`.
- `wikiLinks[]` — /wiki documentation refs, `article:<slug>`, `doc:<DC id>` or a section of a document `doc:<DC id>#<anchor>` (anchor: letters, digits, `-`, up to 80 — see «Review screen»); same rules as on `PATCH /tasks/:id` (trimmed, de-duped, at most 20, 422 `invalid_wiki_link` otherwise).
- `steps[]` — array of titles. Each becomes a `Step{id, title, done:false}` server-side; later mutations go through `/tasks/:id/steps*` (see below).
- `targetMetrics: { name, value, unit }[]` — zero or more quantitative goals. Server drops blank-name entries on write (`cleanTargetMetrics`). Legacy single `target_metric` documents are lifted into this array idempotently on every boot by `mongox.MigrateTargetMetrics`.
- `startDate` — ISO 8601. Optional; the calendar renders a task with both `startDate` and `deadline` as a range across every day work is expected to happen on it. Must be strictly before `deadline` (422 `start_after_deadline`).
- `parentId` — when set, the new task is created as a subtask of the given parent. Server validates existence + rejects cycles.
- `dependsOn[]` — Finish-to-Start dependency task ids. Server dedupes, rejects self-refs (422 `self_dependency`), cycles (422 `dep_cycle`), and missing direct ids (422 `invalid_dependency`). Missing transitive deps further down the chain are tolerated (a vanished link doesn't sink the whole graph).

**Restricted tasks.** `restricted: true` on create (or `PATCH` by whoever manages the task — anyone else gets 403) closes the task: only its creator, owner, responsible, participants, watchers and system admins can read or act on it. Department colleagues, chiefs over the unit and root-unit heads lose view and manage rights, chiefs are left out of change / deadline-request notifications and Telegram zone audiences, and company reports, analytics, BP-candidate detection and digests skip it. Toggling the flag broadcasts `tasks.reload`.

**Visibility level.** `visibility` ∈ `"" | chiefs | all` on create, or on `PATCH` by whoever manages the task (403 otherwise; another value → 400 `invalid_visibility`), adds readers beyond the department rule: `chiefs` — every chief of any unit, `all` — every user. Read access: such a reader can open the task and its attachments and sees it in lists, but cannot give kudos, raise escalations or act on it (`auth.InTaskAudience`), and gets no notifications. Commenting, and editing or deleting one's own comments, is open to the audience plus any chief who can read the task, however they came to (`auth.CanCommentTask`); a non-chief reader cannot comment. A restricted task ignores it, and storing one on it clears `visibility`. A change broadcasts `tasks.reload`.

**A task is never wider than its project.** The project's access is copied onto its tasks (`projectVisibility`, `projectRestricted`, `projectPeople`; kept in step by `tasks.Repo.SetProjectAccess`, backfilled at boot):
- *Level* (`auth.EffectiveVisibility`): a task with no level inherits the project's; its own may narrow it, never exceed it. Asking for more → 422 `visibility_exceeds_project`; an existing task filed under the project comes down to its level.
- *Circle*: the project's author, responsible and participants read all its tasks, read only (a chief among them may also comment), except a task restricted on its own. In an open project the task's unit keeps its access, so a project can span departments.
- *Closed project* (`projectRestricted`): the unit, chiefs and levels give nothing, and being named on the task isn't enough without being in the circle. Putting anyone outside the circle on such a task → 422 `people_outside_project`, `details.people` naming them. A system admin acting on the task doesn't count.
- *Leaving a closed project* (`linkedProjectId` changed or `""`) takes those who edit the project (`auth.CanEditProject`, else 403 `project_forbidden`), and the task stays closed on its own: `restricted: true`.
- *Subtasks*: the parent must be readable (else 422 `invalid_parent`), a subtask with no project takes its parent's without the filing gate, and it inherits the parent's `restricted`. Under a parent in a closed project any other project, on create or re-parent → 422 `parent_project_mismatch`.
- *Parts (subtasks), one level*: a subtask of a subtask → 422 `parent_is_part`, on create and on re-parent. A part is somebody's piece of a job, not a job to split again, and who does what has to stay readable on the task everyone opens.
- *A part is subordinate to its job*: the job's holders (its `responsible`, or its author when nobody is) are copied onto the part as `parentLeads` and have **the rights of the responsible on it** — deadline, who does it, unpack, delete, read — exactly as a project's leads do over the project's tasks (`auth.TaskZone.ParentLeads`, `responsibleFor`). One difference: a restricted part does not cut them off, because its restriction is inherited from the job and the job's holder is not an outsider to what they restricted. A closed project still does. Kept in step by `Repo.SetParentLeads` when the job's `responsible` change, recomputed on re-parent, and backfilled at boot by `tasks.SyncParentLeads`.
- *A part's reviewer is the job's holder*, whoever filed the part — one rule of subordination, instead of the sign-off falling to whoever happened to click "+ Part". A holder doing that part themselves signs nothing off; then the job's own reviewer, then the ordinary default (the author). Ops parts stay without one.
- *A job split between people gains the sign-off it was born without*: a coordinator is the responsible of their own job, so `DefaultReviewer` left it with nobody — nobody signs off their own work. The moment a part exists the work is somebody else's, so the ordinary rule applies and the job goes to the chief of whoever holds it (`chiefOfDoers`, the same rule `awaiting_review` already applies). Never replaces a reviewer already named; `reviewer: null` is indistinguishable from "nobody named" in storage, exactly as at `awaiting_review`.
- *The doer follows the job*: creating a subtask adds its `responsible` to the **parent's** `participants`, so whoever does a piece can read the whole and its comments. Only when the caller may manage the parent (`auth.CanManageTask`) and it isn't closed or archived — a subtask filed by someone who merely reads the parent widens nobody's audience. Best-effort: the subtask stands either way, and the parent's update broadcasts as usual.

**Ops tasks.** A task tagged `ops` is a lightweight operations item (infrastructure, support tickets): it may be created without a deadline (then no escalations, no `original_deadline`), may move `draft → in_progress` without unpacking, and gets no reviewer by default — so it closes straight from work (*Review* below). The full COO workflow stays available. Server: `tasks.OpsTag`, `tasks.OpsTransitions`, `tasks.CanMoveTask`; client mirror `OPS_TAG` / `OPS_TRANSITIONS` in `shared/models.ts`.

**Review.** `Task.reviewer` decides how work finishes. With a reviewer, the doer sends it `in_progress → awaiting_review`; the reviewer (or an admin) signs it off `→ closed` or rejects it `→ awaiting_start` — the author and the chief cannot skip a reviewer the author named. With `reviewer: null`, `in_progress → closed` and `blocked → closed` are open to whoever does the work (`CanStartTask`). A task sent to review without a reviewer is signed off by `CanManageTask`, as before reviewers existed. Moving to `awaiting_review` adds the reviewer to the `changed` inbox ping. Existing tasks are backfilled on boot by `mongox.MigrateTaskReviewer` with the same default; the field is always written (`null` included). Server: `tasks.NoReviewTransitions`, `auth.CanFinalCloseTask`, `auth.CanReturnTask`; client mirror `NO_REVIEW_TRANSITIONS`.

422 on missing mandatories.

### `GET /tasks/:id` — `tasks.CanView`

Returns one task. A caller who may not see it gets **404 `not_found`**, never
403: distinguishing "exists but forbidden" from "does not exist" would let
anyone enumerate task ids. This gate and the `GET /tasks` scoping are the same
rule, and must stay that way — a task readable here but absent from the list is
a bug.

### `GET /tasks/:id/parts` — `auth.CanViewTask`

The parts of a job split between people — its subtasks. 404 `not_found` for a
job the caller may not read, exactly as `GET /tasks/:id` answers.

`{ parts: Task[], total, done, open, hidden }`. **`parts` is what this caller
may read; the counts are of every part there is.** The two differ because a
part is filed in its doer's department: a chief over the job's own unit reads
the job and not the part sitting beneath it in another one. Progress and "the
job is finished" must not be computed from the rows — that told whoever could
not see into another department that a job was done while somebody's part was
still open. `hidden` = `total − parts.length`, so a client can say so.
`open == 0` is the job's own finish gate (see `parts_open` under move).
Archived parts are off the job entirely and counted nowhere: deleting a part is
a soft archive, and what was taken off the plan neither holds the job open nor
counts as done.

### `PATCH /tasks/:id` — `auth.CanEditTask`
Body: `{ title?: string, description?: string, why?: string, successCriteria?: string, priority?: string, color?: string, deadline?: ISO, tags?: string[], linkedBpId?: string, linkedProjectId?: string, targetMetrics?: { name, value, unit }[], startDate?: ISO | null, parentId?: string, participants?: Person[], dependsOn?: string[], wikiLinks?: string[], reviewer?: Person | null }`. `reviewer: null` clears it — the task then closes without review; a reviewer among the responsible (after this patch) → 422 `reviewer_is_responsible`. Fields omitted from the body are left untouched. `title` is trimmed and must stay non-empty (422 `missing_title`). `description` is rich-text HTML, stored as sent like on Create (sanitised at render); `""` clears. `why` / `successCriteria` are trimmed, `""` clears — except on an unpacked task, which must keep both (422 `missing_purpose`). `priority` is validated like Create (400 `invalid_priority`). `deadline` can only be moved, never cleared (it's required at create and the escalation sweeper keys off it); when `deadline` and `startDate` land in one patch, the pair is validated together (`original_deadline` stays frozen for the audit trail). Title / description / why / success criteria / deadline / priority changes fan out via the `changed` inbox ping to responsible[] + creator. `targetMetrics: []` clears every metric; `targetMetrics: [{...}]` replaces the list (server drops blank-name entries). `startDate: null` clears the field; `participants: []` clears the list; `dependsOn: []` clears the FS deps. `parentId: ""` re-roots a subtask; `linkedProjectId: ""` unlinks from a project. `color` is validated like Create (400 `invalid_color`); `""` clears the mark. `wikiLinks` replaces the task's /wiki documentation refs (`[]` clears): each entry is `article:<slug>` (handbook article), `doc:<DC id>` (portal document) or `doc:<DC id>#<anchor>` (a section of one), trimmed and de-duped, at most 20; existence is not checked (a removed page renders as unavailable on the task). Changing `responsible` also runs every *newly added* person through the create-time assignment gate (403 `assign_forbidden`); people already on the task are not re-checked. `unitId` and `responsible` changes need `tasks.CanRouteTo` on the resulting unit (admin, chief over it, or any chief). Hand-off: when a chief adds a responsible who heads a unit outside the chief's scope and sends no `unitId`, the task moves to that unit — its chief then manages it and assigns their own people. Errors: 400 `empty_patch`, 422 `missing_purpose` / `invalid_wiki_link` / `start_after_deadline` / `self_parent` / `cycle` / `invalid_parent` / `parent_is_part` / `self_dependency` / `dep_cycle` / `invalid_dependency`, 404 `not_found`, 403 `forbidden`.

Allowed: see "Who edits a task" above — the responsible, the author, the reviewer, the chief or team lead over the task's unit or a doer's unit, project leads, admins; never a watcher. `restricted` / `visibility` additionally need `auth.CanManageTask`. Each changed field lands in `fieldChanges[]`; so does a priority set through `POST /tasks/bulk-priority`.

### `POST /tasks/:id/move` — `auth.CanProgressTask` (+ layers)
`{ status, reason?, learningNote?, withOpenParts? }`. Validates against TRANSITIONS (gen_ops.py:253-265 port).

`reason` is stored as `blockedReason` on a move to `blocked`; any move that
lands elsewhere clears it (here and in `POST /tasks/bulk-move`), so a task
never carries the reason of a block it has left.

**`status` may be any status the caller can reach, not only one move away**
(`tasks.Route`, mirrored client-side as a hint by `shared/status-route.ts`).
Three cases, in this order: the status the task is already on is refused; a
status **one legal move away** is that move and nothing else — same checks,
same order, same messages as before routes existed, which is also how
`archived` and the deliberate moves below stay reachable while being kept
out of every chain; anything else is the **shortest chain** of ordinary moves,
each one gated as if it had been asked for on its own (`tasks.CanMoveAs` with
the status the task would have at that step). A direct move the caller may not
make is a refusal, never a detour — otherwise an ops task would reach
`awaiting_start` through `in_progress` and so past the release gate. Sending
reviewed work back — a move into `awaiting_review` stamps the hand-in time
`review_requested_at` (JSON `reviewRequestedAt`), in a route too —
(`awaiting_review → awaiting_start` — it waits for the doer
to start it again, so the automatic time count stays off until they do; the
doer gets back the time they had left when they handed it in, counted from the
return and at least one working day — the new `deadline` is
max(current, return + (deadline − `review_requested_at`), return + one working
day), `original_deadline` stays, and a moved deadline is a `deadline_changes`
row with `via: "review_return"` by the reviewer, which is no postponement:
`EffectiveMoves` and the move counters leave it out), the doer taking their
hand-in back (`awaiting_review → in_progress`: the deadline and its log are left
alone, `dependsOn[]` is not asked again, the reviewer gets a `changed` inbox
row) and
reopening a closed
task (`→ awaiting_review`) are never a step on the way, and nothing routes
through or to `archived` beyond its one direct move. 422 `illegal_transition`
when no chain leads there at all, 403 `not_authorized` (with the refusing
step's own words) when one does but a step is not the caller's.

**A chain is one request and one write.** The task lands on the last status,
`history[]` gets a row per step — stamps a millisecond apart, so the activity
feed can order them — and the move's side effects fire once from the route's
ends: one `task.updated` broadcast, one `changed` inbox ping naming the final
status, the released cue decided by the route's **first** step and the
review-requested cue by its target, escalations resolved and the bonus
recorded on a close. The write applies only while the task is still on the
status the route was planned against; when somebody moved it first, the answer
is 200 if they moved it where this caller was going, otherwise 409
`status_changed` with `details.status` naming where it now is.

Authority (`tasks.moveDenied`, shared with bulk-move): out of `awaiting_review`,
`→ closed` needs `CanFinalCloseTask` (the reviewer or an admin; with no
reviewer, whoever manages the task), `→ awaiting_start` needs `CanReturnTask`
and `→ in_progress` needs `CanRecallReview` (bulk-move skips it).
Every other move needs `CanProgressTask`; into `in_progress` /
`awaiting_review` additionally `CanStartTask`; the direct close of a task
without a reviewer `CanStartTask`. Never the assignee signing off their own
work.
Blocked → requires `reason`. Done → the optional `learningNote` is captured into `task.learning_note` so the dashboard can surface it in the "lessons" feed (Phase L3). Empty `learningNote` is fine — the field stays unset. **Finish-to-Start gate**: moving INTO `in_progress` requires every entry in `dependsOn[]` to be in `done|archived`. Otherwise 422 `deps_not_satisfied`. Missing dep ids (deleted tasks) count as satisfied. Other transitions stay free — once started, a task can react to the world regardless of dep state. **Release gate**: `draft → awaiting_start` (or `→ awaiting_acceptance`, see Acceptance) needs `CanReleaseTask` — `CanManageTask` (the responsible, the chief or team lead over the unit, the author of the draft, an admin) or the agent that filed it — unpacking is optional and not checked. The dependency gate is asked once for a whole chain (`DepsSatisfied` reads this task's `dependsOn[]` and the other tasks' statuses, neither of which a step of the chain changes). `POST /tasks/bulk-move` counts denied ids under `skipped`; it stays **one move per task** and does not route.

**Return to preparation.** From `awaiting_start`, `in_progress` or `blocked`
a task may go back to `draft` (its author reworks and sends it again) or to
`awaiting_acceptance` (a new round: everyone named, minus the author and the
caller, accepts it again — what was accepted in the earlier round no longer
counts). Only `auth.CanReturnToPrep`: a system admin, or the chief whose scope
holds the task's unit — not a team lead, the responsible, the author or the
project's responsible, and nobody but an admin on a restricted task or in a
closed project. Checked by `moveDenied` ahead of `CanProgressTask`, so doing
the work gives no way in. 422 `missing_reason` without a non-blank `reason`
(asked before authority, as for `blocked`); 422 `nobody_to_accept` for
`→ awaiting_acceptance` when nobody besides the author and the caller is
responsible — return it to `draft` instead. Both moves are deliberate and
never a step of a chain. The reason lands on the history row (and, into
acceptance, as the `note` of the round's `sent` event); the responsible, the
author and the unit's chief get a `changed` inbox row with change key
`returnedToPrep` (`status`, `reason`), the people a returned task waits for
also the usual acceptance request. Open parts and open tasks that depend on
this one are left as they are; when there are any, one comment by the caller
says how many. `POST /tasks/bulk-move` never returns a task (counted under
`skipped`).

**Open parts.** Finishing a job that is split between people — `→ closed` or
`→ awaiting_review` — while any of its parts is unfinished returns 422
`parts_open` with `details.open` counting them; `withOpenParts: true` repeats
the move and goes through, leaving that person's work behind knowingly. Asked
after the authority check, so a caller who may not finish the task learns
nothing about what hangs under it. The count is the server's for the same
reason the parts summary is: the one person entitled to close a job is often
not the one who can see every part of it. Asked of the status that was
requested, which for a chain is enough: a finishing status is always its last
step, since the only moves out of one are the deliberate ones that never are.
`POST /tasks/bulk-move` applies the
gate with no opt-out and counts such ids under `skipped` — a job with open
parts is finished one at a time, where the person is told what they are
leaving.

**Finishing resolves escalations.** Moving into `closed` or `archived` (single move, bulk-move, and the soft `DELETE`) stamps `resolvedAt` on every escalation still open, with resolution "Task closed" / "Task archived" (stored in Ukrainian). Reopening leaves escalations as they are. Best-effort after the status write; a boot-time pass (`Repo.ResolveEscalationsOfFinished`) catches anything it missed and the tasks finished before this rule existed.

### `POST /tasks/:id/unpack` — `auth.CanUnpackTask`
System admin, the author, or the chief over **this task's** unit. Scoped to the
unit rather than granted to every chief in the company. The task is fetched
before the gate is evaluated, so an unknown id is 404 and a forbidden one 403.
Body: `{ why?, successCriteria?, howTo, resources, reportTo, checkpoints?: [{id?, date, what, doneAt?}] }`. `howTo`/`resources`/`reportTo` always required. `why` + `successCriteria` are required to be **present on the task by the end of this call** — either supply them in the body OR have set them earlier via `POST /tasks` / `PATCH /tasks/:id`; the unpack handler merges the body with whatever's already on the task, then rejects with 422 `missing_purpose` if either is still empty. This is where the quick-create-overlay shortcut at task creation is paid back: the discipline is deferred to unpack, not eliminated.
- `checkpoints` round-trip IDs: existing entries keep their `done_at`; entries with no `id` get one stamped server-side.
- TZ §3.1.3 long-task gate: when `deadline - createdAt > 7d` AND `len(responsible) > 0`, `len(checkpoints) >= 1` is required (422 `missing_checkpoints`).

### `POST /tasks/:id/unpack/suggest` — `auth.CanUnpackTask`
AI draft of the unpack fields, generated from the task's own content (title,
description, process, dates, people, already-filled fields, steps, last five
comments). **Read-only**: nothing is saved — the client fills its form and the
person saves through `POST /tasks/:id/unpack`. Same gate as unpack, so only
someone who could save the draft can ask for one.
A closed task (`restricted`, or in a closed project) is never sent to the model: 403 `ai_restricted`, and the UI hides the button.
Body: `{ model? }` — one of the ids from `GET /ai/status`; empty uses the admin's default.
Response 200: `{ suggestion: { why, successCriteria, howTo, resources, reportTo, checkpoints: [{date: "YYYY-MM-DD", what}] }, model, inputTokens, outputTokens, costUsd }`.
Checkpoints are filtered server-side to valid dates after today and on/before the deadline, de-duplicated, sorted, at most 6.
Errors (shared by every AI endpoint): 503 `ai_disabled` (switched off or no key), 422 `unknown_model`, 429 `ai_rate_limited` (30 calls per person per rolling hour), 502 `ai_bad_key` / `ai_upstream` / `ai_truncated` / `ai_bad_output`, 422 `ai_refused`.

### `POST /tasks/:id/checkpoints/:cpId` — `auth.CanProgressTask`
`{ done: boolean }`. Ticks (`done_at` = now, `done_by` / `done_by_name` = the
caller; `doneBy` / `doneByName` in JSON) or unticks (all three cleared) one
checkpoint. A tick resolves the task's open auto-escalations (see «Activity
answers an auto-escalation»). Checkpoints are laid out at unpack by whoever manages the task, but
reaching one is progress, so the gate is the same as a check-in. It updates
only that checkpoint, positionally, so a concurrent unpack edit of the others
is not overwritten. Returns the task (200) and broadcasts `task.updated`.
422 `missing_fields` when `done` is absent, 403 `forbidden`, 404 `not_found`
for an unknown task or checkpoint id.

### `POST /tasks/:id/checkins` — `auth.CanProgressTask`
`{ progress, nextStep, metric?, blockers? }`. Progress and nextStep required.
A check-in is a progress report, so it belongs to the people doing the work
plus anyone who can manage the task. 403 `forbidden` otherwise.

### `POST /tasks/:id/snooze` — `auth.CanProgressTask`
Defer the task until a date. `{ until, reason? }` — `until` is ISO-8601 and
must be in the future. Deciding to come back to this on Thursday is a statement
about work in flight, so the gate matches a check-in. Re-snoozing a deferred
task is an ordinary call: moving the date is how "one more day" works, and it
clears `snooze_woke_at` so the new date gets its own reminder.

Nothing else about the task changes. It keeps its status, its deadline and its
place in every list; what the snooze buys is being left out of Today's nudge
buckets until the date comes. **A deferral moves no deadline and stops no
escalation** — a late task is still late while it sleeps.

Writes `snoozed_until`, `snooze_reason`, `snoozed_by` and a `set` row on
`snooze_log[]` (its own log, not `history[]`, which records status moves).
Returns the task (200) and broadcasts `task.updated`.
Errors: 422 `missing_until`, 422 `snooze_in_past`, 422 `task_finished`
(closed / archived), 403 `forbidden`, 404 `not_found` (also for a task the
caller cannot see, so the snooze routes can't be used to probe for ids).

### `DELETE /tasks/:id/snooze` — `auth.CanProgressTask`
Stop deferring: picked up now, or the reminder acknowledged. Clears every
snooze field and appends a `cancel` row. A task that was never deferred answers
**200** with the task unchanged and writes no log row — the caller asked for it
to be awake and it is. Returns the task and broadcasts `task.updated`.

**Coming back.** `tasks.SnoozeSweeper` runs every 5 minutes: for each task whose
`snoozed_until` has passed and whose `snooze_woke_at` is unset, it writes a
`snooze_due` inbox row to the responsible plus `snoozed_by`, stamps
`snooze_woke_at`, appends a `due` row and broadcasts. The inbox row is written
*before* the stamp, so a crash in between repeats the reminder rather than
dropping it. A task finished while asleep has its snooze dropped outright, with
nobody notified.

The stamp is both the dedupe and the "waiting to be picked up" mark: the task
stays in Today's `snoozeDue` bucket until a person answers it with one of the
two calls above. Readers decide asleep-vs-returned from `snoozed_until` against
the clock, never from the stamp (`Task.Snoozed` / `Task.SnoozeDue`, mirrored by
`shared/task-snooze.ts`), so a task promised back at noon reads as back at noon
rather than at the next sweep.

### `POST /tasks/:id/escalations` — `auth.CanViewTask`
`{ level: 1..3, reason }`. Gated on readability rather than on doing the work:
flagging a problem stays available to watchers and to colleagues in the same
department, who are often the first to notice. What it stops is a stranger
raising an L3 on a task they cannot see — an L3 DMs every admin and every chief
over the unit. 403 `forbidden` otherwise.

### `POST /tasks/:id/escalations/:escId/resolve` — `auth.CanManageTask`
Closes an open escalation entry.
- `{ resolution }` is always required.
- For L1 / L2 entries the body must also include `newDeadline` (ISO-8601, in the future). The server writes that as the task's new `deadline` and clears `last_missed_at` so the auto-escalation sweeper sees the next miss against the fresh deadline rather than re-firing immediately.
- L3 entries take resolution text only — they are procedural and do not move the deadline.
- Who resolved it is stamped on the entry: `resolvedBy` (email) and `resolvedByName`. The other resolve paths stamp it too: an auto-escalation cleared by activity names the activity's author, one resolved when the task finished names whoever moved it, the boot passes name `system` / `Auto-escalation` when the record has nobody. Entries resolved before this carry neither.
- The deadline move goes to `deadlineChanges` with `via: "escalation"` and the same `at` as the entry's `resolvedAt`; the web's activity feed shows the two as one row by that match (old pairs a few ms apart are matched within 5 s).

Errors: 422 `missing_resolution`, 422 `missing_deadline`, 422 `stale_deadline`, 404 `esc_not_found`, 409 `already_resolved`, 403 `forbidden`.

### `POST /tasks/:id/kudos`
Append a public-praise entry. Any authenticated user can give kudos. Body: `{ "text": string }`. 422 `missing_text` on empty (whitespace-only counts as empty). The entry is appended to `task.kudos[]` (append-only — there's no edit/delete by design) and the bot DMs the praise to creator + responsible[] (deduped per linked chat). Returns 201 with the updated task.

### Time tracking — `auth.CanProgressTask`

Recording time is a progress report on work in flight, so the write gates match
`POST /tasks/:id/checkins`: whoever may move the work along may log against it.
Removal is narrower (see below). Everything is stored inline on the task:
`time_entries[]` is the log, `time_timers[]` holds the stopwatches running right
now (at most one per person), and `time_spent_minutes` is the server-maintained
total, advanced with `$inc` on every write so a list read never sums the array.
The four write endpoints return the full updated task and broadcast
`task.updated`; the read below returns a three-field snapshot instead.

Minutes are the unit on the wire and in storage. A timer span is rounded to the
nearest minute with a floor of 1, so a two-minute fix never records as zero.

#### `GET /tasks/time/running`
The caller's own running stopwatch, for the shell's floating indicator:
`{ taskId, title, startedAt }`, or **204** when no clock is running. No view
gate — it only ever reports the caller's own timer, on a task they were allowed
to record progress on.

A dedicated read rather than a scan over `GET /tasks`, because the indicator has
to be right on screens that never load the task list and immediately after a
hard reload, which is exactly when a forgotten timer is most likely. Backed by
the partial `time_timers_author` index, so it is a single-document read.

#### `POST /tasks/:id/time/start`
Starts the caller's stopwatch. No body. **409 `timer_running`** when the caller
already has one open *anywhere* — one clock per person, because two running
timers bill the same hour twice. The error's `details` carries
`{ taskId, title }` of the task already holding the clock so the UI can name it.
Returns 201.

#### `POST /tasks/:id/time/stop`
`{ comment?: string, discard?: boolean }`. Ends the caller's stopwatch and
appends a `source: "timer"` entry with the elapsed minutes and both wall-clock
bounds. `discard: true` throws the span away instead of recording it — the
escape hatch for a timer left running overnight. 409 `no_timer` when there is
nothing to stop. Returns 201 (200 on discard).

**Cap.** No timer entry is longer than `time_report.timer_cap_hours` (10 by
default): a longer span is recorded as the cap, its `endedAt` at start + cap,
with `truncated: true` and `measuredMinutes` — what the clock measured. The
returned task carries the entry, and that is what the client warns from.

**End of the working day.** At `time_report.work_end` (the scheduler job
`daily.timers_day_end`, also run once at start so a restart over the end of the
day loses nothing) the server stops every clock started on a working day
before the day ended: the entry ends at `work_end`, carries
`autoStopped: "end_of_day"` (and the cap), and its owner gets an inbox row
(`changed`, key `timerAutoStopped`, `args.time` "HH:MM", `args.minutes`) and a
Telegram message. A clock started after hours or on a day off is overtime and
keeps running until it is stopped, when the cap bounds it.

#### `POST /tasks/:id/time`
`{ minutes: int, comment?: string, startedAt?: ISO-8601 }`. Records an amount
typed in after the fact (`source: "manual"`). `startedAt` back-dates the entry;
`endedAt` stays unset, because a hand-entered amount has a duration, not an end.
422 `invalid_minutes` when `minutes <= 0` or above the 24h cap (`details.max` =
1440 — a longer single entry is a typo far more often than a real day's work,
and a second entry is always available). 422 `invalid_started_at` for a future
date. Returns 201.

#### `PATCH /tasks/:id/time/:entryId`
`{ comment: string }`. Rewrites one entry's note. An empty string clears it — a
note that says the wrong thing is worse than no note.

The note is the **only** editable part of a logged entry. `minutes` is not
patchable: the task's `timeSpentMinutes` is denormalised from the rows, and a
log whose amounts can be revised after the fact stops being evidence of
anything. A wrong amount is corrected by deleting the row and logging it again,
which leaves the correction visible.

Same gate and same error shape as the delete below (`canAmendTimeEntry` serves
both). Returns 200 with the updated task.

#### `DELETE /tasks/:id/time/:entryId`
Removes one row and subtracts its minutes from the total. Author **or**
`auth.CanManageTask` — you may take back what you logged, and whoever owns the
commitment may correct the record, but being merely responsible is not enough to
edit a colleague's hours. 404 `not_found` for an unknown entry (and for a task
the caller cannot view — the same non-enumeration rule as `GET /tasks/:id`),
403 `forbidden` otherwise. Returns 200.

### `POST /tasks/:id/steps` — `auth.CanManageTask`
Append a new unchecked checklist item. Body `{ "title": string }`. 422 `missing_title` on whitespace-only title; 422 `too_many_steps` past the 200-item cap (split the work into subtasks rather than growing a single task's list further). Returns 201 with the updated task.

### `PATCH /tasks/:id/steps/:stepId` — `auth.CanManageTask`
Update a step's title and / or done state. Body `{ title?: string, done?: boolean }` — pointer-semantics, so a pure done-toggle (title omitted) or a pure rename (done omitted) doesn't clobber the other field. When `done` transitions to `true`, the server stamps `doneBy` (caller email) + `doneAt`; when it transitions to `false`, both are cleared. 400 `empty_patch` when neither field is set; 404 `step_not_found` when the id isn't on the task. Returns 200 with the updated task.

### `DELETE /tasks/:id/steps/:stepId` — `auth.CanManageTask`
Remove a step from the checklist. Idempotent — deleting an already-missing id is a no-op that still bumps `updated_at`. Returns 200 with the updated task (not 204, so the client can replace the local copy without a follow-up GET).

### `POST /tasks/:id/steps/reorder` — `auth.CanManageTask`
Write a new ordering of `steps[]`. Body `{ "stepIds": [string, ...] }`. Step IDs in the request that don't match existing steps are skipped silently; step IDs that exist but are omitted from the request are appended to the end in their original order — defensive against a malformed reorder so data isn't lost on a buggy drag-drop. 400 `invalid_args` when `stepIds` is empty. Returns 200 with the updated task.

### `POST /tasks/:id/comments` — `auth.CanViewTask`
`{ text }`. Discussion follows readability. Without this gate, posting a
comment was itself a way to read a task you had no access to, since the handler
returns the full document. Mentions are still filtered against the task's
audience. 403 `forbidden` otherwise.

### `PATCH /tasks/:id/comments/:commentId` · `DELETE /tasks/:id/comments/:commentId` — the comment's author only
Only the person who wrote the comment may change or remove it — no admin or chief override. A task the caller can't see answers 404 `not_found` (as `GET /tasks/:id`); a missing comment 404 `not_found`; someone else's comment 403 `forbidden`.

- `PATCH` `{ text, mentions? }` → 200 with the task. `text` is trimmed and required (422 `missing_text`). `mentions` is filtered against the task's audience like on create; omitted or `null` keeps the current list. Sets `comments[].editedAt`. People mentioned for the first time by the edit get the mention notification; those already mentioned are not pinged again.
- `DELETE` → 200 with the task (not 204 — the MCP layer decodes the task from every write). The comment is removed, and its attached files (`files` with `scope=comment`) with it.

### `DELETE /tasks/:id` — `auth.CanDeleteTask`
Work under way (`in_progress`, `blocked`, `awaiting_review`) with a reviewer: the reviewer or an admin only, 403 otherwise. Otherwise whoever manages the task.
System admin, the original creator, or the chief over the owning unit. The
chief arm is deliberate: delete is a soft archive, and a chief can already
reach `archived` through an ordinary status move, so the narrower bar only
stranded the work of people who had left. `POST /tasks/bulk-delete` stays
admin-only — the blast radius is different. **Soft delete**: the task is not physically removed — it moves to `status = archived` with `deleted_at` / `deleted_by` stamps and a `history` entry (`reason: deleted`), so it survives in the archive (COO spec). Attached files are kept; the task's inbox rows (`notifications` with `payload.task_id` = the task) are erased from everyone's inbox. Broadcasts `task.updated` (not `task.deleted`) stamped `deletedAt`, on which clients drop those inbox rows; 204 on success.

### `DELETE /tasks/:id/purge` · `POST /tasks/bulk-delete`
**System admin only** (`RequireSystemAdmin`). Hard delete — the cleanup tool for test tasks before release, not the everyday path. The task document is physically removed along with everything that references it: `notifications` rows (`payload.task_id`), `files` attached to the task or its comments (`parent_task_id`, GridFS blobs included), and `bonus_records` (`task_id`). Other tasks lose the id from `depends_on`, and subtasks of a purged parent become top-level. Nothing stays in the archive. Broadcasts `tasks.purged` `{ ids[] }` — clients re-fetch tasks and drop inbox rows about those ids.

- `DELETE /tasks/:id/purge` → 204; 404 `not_found` if no such task.
- `POST /tasks/bulk-delete` `{ ids[] }` → `{ deleted: n }`. Missing ids are skipped. `ids[]` hard-capped at 200 (400 `too_many_ids`).

### `POST /tasks/bulk-move`
`{ ids[], status, reason? }` → `{ updated: n, skipped: n }`.

Per-task gates mirror `POST /tasks/:id/move`: each id is fetched and checked against the transition graph (`CanMoveTask`) and the same authority check (`tasks.moveDenied`). Tasks that fail any gate (or that don't exist) are counted under `skipped` rather than failing the whole batch. `status=blocked` requires a non-empty `reason` at the request level — 422 `missing_reason` if absent.

`ids[]` is hard-capped at 200 (400 `too_many_ids` beyond that).

### `POST /tasks/bulk-priority`
`{ ids[], priority }` → `{ updated: n, skipped: n }`. Each id is fetched and gated by `auth.CanManageTask`; ids the caller cannot manage (or that don't exist) are counted under `skipped`. `ids[]` hard-capped at 200.

---

## Projects (manual playbook-runs)

A user-built container that groups several tasks under one umbrella without a pre-baked playbook template. Mirrors the PlaybookRun UX shape but composed ad-hoc. Tasks link in via the optional `linkedProjectId` field on `POST /tasks` / `PATCH /tasks/:id`.

**Department and rights.** `ownerUnitId` is the project's department in the 1C org structure. Set on create / patch by an admin or a chief (`tasks.CanRouteTo` → 403 `route_forbidden`); omitted on create, it is the first responsible's unit (a chief's: the unit they head), else the author's (`tasks.DefaultUnit`). The author, an admin and the chief over `ownerUnitId` edit the project (`projects.CanEdit`); delete stays author / admin. `responsible` follows the task assignment rule (`tasks.Assignable` → 403 `assign_forbidden`; people already on the project are not re-checked). The legacy free-text `department` was mapped to units by name at boot (`Repo.MigrateDepartmentUnits`; a name two departments share, or none, stays text and is logged).

**Closed projects.** `restricted: true` on create, or on `PATCH` by the author or an admin (403 otherwise), closes the project to its circle — author, `responsible`, `participants` — and system admins (`auth.CanViewProject`). Everyone else, the chief over `ownerUnitId` included, gets 404 on every project route, doesn't see it in `GET /projects`, in project events or in MCP, and can't read its files. It is edited by its author and admins only. The one trace is `slug_taken`, since slugs are unique across all projects. Closing drops `visibility`, and is refused — as is taking someone out of a closed project's circle — with 422 `people_outside_project` while a task that isn't closed or archived names someone outside it (`details.people`). A product's open initiatives close with it, each keeping its own circle; reopening a product reopens none. An initiative created under a closed product is born closed, and one can't be opened or attached there → 422 `parent_restricted`. A closed product the caller can't see answers `invalid_parent`. What this means for the tasks: *A task is never wider than its project*, under `POST /tasks`.

**Tasks in a project.** Filing a task under a project (`linkedProjectId` on `POST /tasks`, or setting it on `PATCH /tasks/:id`) takes an admin, anyone in the project's circle (its author, `responsible` or `participants`), or a chief — for a closed project only a chief in its circle (`tasks.CanAddToProject` → 403 `project_forbidden`; unknown project, or a closed one the caller is outside of → 422 `invalid_project`). The circle is there because a project is a department for the people in it: they hand work to each other across the org tree (`tasks.AssignableInProject`), and the task that comes out follows the ordinary rules — the project's leads standing where a chief does, the reviewer whatever `tasks.DefaultReviewer` picks, which between two members who oversee neither is none. On create the task inherits the project's `responsible` when none are sent (the project's people pass the assignment gate) and its `ownerUnitId` when no `unitId` is sent; a chief reassigns it afterwards like any task.

`Project` shape: `{ id, slug?, name, kind: "product"|"initiative", parentId?, links?: { label, url }[], description?, why?, successCriteria?, responsible?: Person[], participants?: Person[], tags?: string[], kpiBonus?, targetMetrics?: { name, value, unit }[], priority?: "low"|"medium"|"high"|"critical", color?, processMacro?, processName?, startDate?, endDate?, department?, direction?, mode?: "focus"|"paused"|"retiring", retireOn?, milestones?: Milestone[], status: "active"|"completed"|"archived", createdBy, createdAt, updatedAt }`. `processMacro` / `processName` are descriptive process-map placement only — they do **not** drive zone-permission checks (project authority follows `ownerUnitId`, see below), unlike the same-named fields on tasks. `ownerUnitId?` — the department.

**Kinds.** A **product** is a standing system (a service, an app) that never completes: no `startDate`, `endDate`, `successCriteria`, `kpiBonus`, `targetMetrics`, `parentId`; status `active|archived` only. An **initiative** is work with a goal and an end — everything above, plus an optional `parentId` naming the product it belongs to. Sending an initiative-only field for a product → 422 `not_for_product` (the message names the field). `links` (both kinds): absolute http(s) URLs, at most 20, an empty label becomes the host → 422 `invalid_link`. Projects written before kinds existed are initiatives (`Repo.MigrateKind` at boot). Tasks link to either kind.

**Slug.** The project's stable handle — the repository name for a product, a short handle for an initiative: letters, digits, `. _ -`, starting with a letter or digit, ≤ 100. Required on create (422 `missing_slug` / `invalid_slug`), unique regardless of case (409 `slug_taken`; partial unique index on the lower-cased `slug_key`), and never changed — `PATCH` with a different `slug` → 422 `slug_immutable`. `name` is free text and may change. Projects created before slugs existed have none.

**Direction and mode.** `direction` — a free label of where the project is headed, ≤ 60 characters (422 `direction_too_long`); an initiative without one shows its product's, resolved by the client and never copied. It is not a knowledge-graph direction. `mode` — how the project is being run, beside its status: empty (ordinary), `focus`, `paused`, `retiring` (400 `invalid_mode`). `retireOn` — a date, only with `mode: "retiring"` (422 `retire_date_without_mode`, 422 `invalid_retire_date`); any other mode clears it. All three are taken by `POST` and `PATCH`; `""` clears. `milestones` change only through their own routes (see *Project map*).

### Who has access

`GET /tasks/{id}/audience`, `GET /projects/{id}/audience` — the groups and people with access, for the "who sees this" helper. 404 for whoever can't read the object. `?access=` (`"" | chiefs | all | restricted`) previews an unsaved choice; another value → 400 `invalid_access`. Response: `{ entries, projectPeopleLeftOut? }`; on a task, `projectPeopleLeftOut: true` means it is closed on its own and someone in its project's circle can't see it.

`POST /tasks/audience` `{ access, responsible?: {email}[], participants?: {email}[], reviewer?: {email}, unitId?, linkedProjectId? }`, `POST /projects/audience` `{ access, responsible?, participants?, ownerUnitId? }` — the same for something not created yet, with the caller as its author. Write nothing. A project the caller can't see → 422 `invalid_project`.

Response: `{ entries: { kind, right, scope?, email?, name?, roles?, unitId?, unitName?, chiefName? }[] }`, widest group first. `kind` ∈ `everyone | allChiefs | unit | unitChiefs | companyHeads | person | admins` (`companyHeads` — whoever heads every root unit, listed on an open task filed under no unit); `right` ∈ `read | comment | act | manage`, the most they may do; `scope: "tasks"` on a project row means its tasks, not the project; `roles` ⊂ `creator | owner | responsible | reviewer | participant | watcher | project`. Built by `auth.WhoSeesTask` / `WhoSeesProject`, which a test checks against the permission gates for every combination.

### `GET /projects`
Returns every project the caller may read, newest-`updated_at` first. Status filtering happens client-side — the dataset is small enough that a single round-trip beats pagination at Stage-1 volume.

### `POST /projects`
Body: `{ name (required), slug (required), kind? (default initiative), parentId?, links?, description?, why?, successCriteria?, responsible?: Person[], participants?: Person[], tags?: string[], kpiBonus?: number, targetMetrics?: { name, value, unit }[], priority?, color?, startDate?, endDate?, department?, ownerUnitId?, visibility?, direction?, mode?, retireOn? }`. `restricted?: boolean` closes it (see *Closed projects*). `visibility` ∈ `"" | chiefs | all` is the widest its tasks may read at (see *A task is never wider than its project* under `POST /tasks`); another value → 400 `invalid_visibility`. `parentId` must be an existing product → 422 `invalid_parent`; 400 `invalid_kind`. Server stamps `status = "active"`, `createdBy = caller`. `priority` defaults to `medium`; an invalid value → 400 `invalid_priority`. `color` is a colour mark from `tasks.Colors` (same set as a task's) that every task in the project wears; an invalid value → 400 `invalid_color`. `kpiBonus > 0` is managers-only → 403 `kpi_bonus_forbidden` otherwise. `targetMetrics` entries with blank `name` after trim are silently dropped (same hygiene as tasks). Errors: 422 `missing_name`, 422 `end_before_start`.

### `GET /projects/:id`
Returns the project document plus a summary of the tasks the caller may read: `{ ...project, summary: { total, done, archived, overdue, blocked, completionPct, nearestDeadline? }, initiatives?: Project[] }` — `initiatives` (a product's child initiatives) for products only. The summary is one aggregation over the indexed `linked_project_id` query under the `GET /tasks` visibility rule; the tasks themselves come from `GET /projects/:id/tasks`.

### `GET /projects/:id/tasks`
One page of the project's tasks the caller may read (the `GET /tasks` visibility rule). Query: `state` — `active` (default: everything but closed and archived, nearest deadline first, undated last) or `closed` (closed and archived, most recently closed first — the last move into the status, else the last update); `offset` (default 0); `limit` (default 25, at most 100). Response: `{ items: Task[], total }`, `total` counting that half. 404 as `GET /projects/:id`; a bad `state`, `offset` or `limit` → 400 `invalid_page`.

### `PATCH /projects/:id` — `projects.CanEdit`
Changing `responsible` or `participants` takes a lead or an admin, 403 otherwise; sending them unchanged is fine.
Creator, system admin, or the chief over `ownerUnitId`. Body: `{ name?, kind?, parentId? ("" detaches), links? (full replacement), description?, why?, successCriteria?, responsible?, participants?, tags?, kpiBonus?, targetMetrics?: { name, value, unit }[], priority?, color?, processMacro?, processName?, startDate?, endDate?, department?, ownerUnitId?, visibility?, direction?, mode?, retireOn?, status? }`. Changing `visibility` is the creator's or an admin's (403 otherwise); it is copied onto every linked task and broadcasts `tasks.reload`. `status` must be `active|completed|archived` (a product: `active|archived`); other values → 400 `invalid_status`. Switching to `product` clears the initiative-only fields (and `completed` becomes `active`); a product that has initiatives can't become an initiative → 422 `product_has_initiatives`. `priority` must be `low|medium|high|critical` → 400 `invalid_priority` otherwise. `color` must be one of `tasks.Colors` → 400 `invalid_color`; `""` clears the mark. A colour change needs no fan-out — the client resolves a task's mark from its project. Raising `kpiBonus > 0` is managers-only → 403 `kpi_bonus_forbidden`. Empty `name` after trim → 422 `missing_name`. `targetMetrics: []` clears every target; `targetMetrics: [{...}]` replaces the list (server drops blank-name entries). Cross-field check rejects an end-before-start range using whichever values are effective after the patch.

### `DELETE /projects/:id` — `auth.CanDeleteOwnedArtifact`
Removes the project document. Linked tasks are NOT deleted — their `linked_project_id` and copied access are cleared, and a closed project's tasks become `restricted`, so they keep their place on the kanban / table / calendar (matches the "container, not parent" mental model: deleting a folder shouldn't delete the files inside). Deleting a product detaches its initiatives (they stay, standalone). The project's relations go with it, and it comes off its decisions (see *Project map*). Server broadcasts `project.deleted` and a `tasks.reload` event so any open views drop the now-cleared project chips. 204 on success.

Realtime events: `project.created`, `project.updated`, `project.deleted`, `project.map`. The project in an event carries its milestones without `taskIds` and `hiddenTasks`: one payload goes to every reader. `project.map` has no payload — relations or decisions changed, read the map again.

### Project map

Milestones, relations between projects and the decision log. Every right is worked out on read: closing a project takes its milestones, relations and decisions away from everyone outside its circle at once. A project closed to the caller answers exactly like a missing one — 404 in the path, 422 `invalid_project` in a body — and so does a task they can't read (422 `invalid_task`). Dates are `YYYY-MM-DD` or RFC3339.

**Tasks on milestones and decisions.** `taskIds` takes full task ids, at most 50 (422 `too_many_tasks`, the hidden ones counted). An answer lists only the tasks the caller can read; `hiddenTasks` counts the others that still exist, and is absent at zero. `PATCH` replaces the visible ones and keeps the hidden. A purged task drops out of both.

#### `GET /projects/map`
`{ projects, relations, decisions }`. `projects` — the active ones the caller may read, by name, each a `Project` with its `milestones` (nearest first) and the `summary` of `GET /projects/:id`, all summed in one aggregation. `relations` (oldest first) and `decisions` (latest first) — every one the caller may read, those of completed and archived projects included.

#### `GET /projects/conflicts`

Returns `{ items, generatedAt }` (UTC RFC3339). Each item has `{ kind, severity, projectIds, relationId?, milestoneIds?, decisionId?, taskIds?, person?, weekStart?, count?, missing? }`. The report uses only projects, relations, decisions and tasks the caller can read. It writes nothing and sends no notifications.

| Kind | Severity | Trigger |
|---|---|---|
| `milestone_order` | high | Both milestones of a `depends_on` relation are unfinished and the first is earlier. Project and milestone IDs follow the relation from source to target. |
| `milestone_late_task` | high | One item per open task due after the milestone day. An unfinished milestone before today also gets an item without a task. |
| `retiring_work` | medium | An open task on a retiring project falls due after `retireOn`. |
| `decision_not_reviewed` | medium | An active decision dated more than three days ago has visible tasks and no `reviewedAt`. |
| `overload` | medium | More than 15 open tasks due for one person in a Monday-based week, from this week through the next seven. Uses the workload endpoint's audience and assignees. Restricted tasks and tasks in restricted projects never count. `person` is an email, `weekStart` is YYYY-MM-DD. Tasks without a project also count. |
| `plan_gap` | low | One item per active, unpaused initiative. `missing` lists absent `successCriteria`, `responsible` or `milestone` (an unfinished milestone dated after today). |

Dates use calendar days in the OpsCore time zone. Open excludes closed and archived tasks. Items sort by severity (high first), then earliest date (source milestone, retirement, decision or week start), then ID. Undated plan gaps sort by project ID.

#### Milestones — `projects.CanEdit`
`{ id, title, date, doneAt?, taskIds?, hiddenTasks? }`.

- `POST /projects/:id/milestones` `{ title, date, doneAt?, taskIds? }` → 201 with the milestone. At most 30 (422 `too_many_milestones`), held by the write itself.
- `PATCH /projects/:id/milestones/:mid` — any of the same fields; `doneAt: ""` reopens it. One array element is written, so parallel edits of different milestones don't overwrite each other.
- `DELETE /projects/:id/milestones/:mid` → 204. The milestone comes off the relations that name it; the relations stay.

Errors: 404 `not_found`, 403 `forbidden`, 422 `missing_title` / `title_too_long` (200) / `invalid_date` / `invalid_done_date`, 400 `empty_patch`. Each write broadcasts `project.updated`.

#### Relations
`{ id, from, to, type, note, fromMilestoneId?, toMilestoneId?, createdBy, createdAt, updatedAt }`. `type`: `depends_on` — `from` can't finish before `to`; `affects` — decisions in `from` change the tasks of `to`; `replaces` — `from` replaces `to`. Written by whoever edits `from` and reads `to`; read by whoever reads both.

- `POST /projects/relations` `{ from, to, type, note, fromMilestoneId?, toMilestoneId? }` → 201.
- `PATCH /projects/relations/:rid` `{ type?, note?, fromMilestoneId?, toMilestoneId? }` — `""` takes a milestone off; the pair can't change.
- `DELETE /projects/relations/:rid` → 204.

Errors: 400 `invalid_relation_type`, 422 `missing_note` / `note_too_long` (500), 422 `relation_self`, 409 `relation_exists` (one per `from` + `to` + `type`), 422 `relation_cycle` (over `depends_on`; the message names no project, since the loop may pass through a closed one), 422 `invalid_milestone` (each belongs to its own side's project), 404, 403.

#### Decisions
`{ id, date, title, text?, projectIds, taskIds?, hiddenTasks?, status: "active"|"superseded", supersededBy?, reviewedAt?, reviewedBy?, createdBy, createdAt, updatedAt }`. Read only by whoever reads **all** of its projects.

- `POST /projects/decisions` `{ date, title, text?, projectIds, taskIds? }` → 201. Takes reading all of `projectIds` (1–20) and editing at least one.
- `PATCH /projects/decisions/:did` — the same fields, plus `reviewed` and `supersededBy`. By its author, an admin or whoever edits one of its projects. `reviewed: true` stamps `reviewedAt` / `reviewedBy` (its tasks were gone over), `false` takes the stamp off; changing the title, the text, the projects or the tasks takes it off too, unless the same request sets it. `supersededBy` names a decision the caller reads and makes this one `superseded`; `""` puts it back in force. A successor the reader can't see is left out of the answer, the status stays.
- `DELETE /projects/decisions/:did` → 204. The decisions it superseded are active again.

Errors: 422 `missing_title` / `title_too_long` / `text_too_long` (5000) / `invalid_date`, 422 `missing_projects` / `too_many_projects`, 422 `invalid_decision` / `decision_self` / `decision_cycle`, 400 `empty_patch`, 404, 403.

Deleting a project takes it off its decisions; one left with no project is deleted, the others keep their review stamp. When the deleted project was closed, its other decisions stay readable only to its circle (and admins), on top of the usual rule — otherwise the deletion would open them. Relations and decisions broadcast `project.map`.

---

## Calendar

### `GET /calendar/events?from=&to=&scope=`

Month-grid events include task deadlines (`deadline`, ranges when the task has a `startDate`), vacations, sick days, birthdays and run starts. `from` and `to` are inclusive UTC dates in `YYYY-MM-DD` format and default to the current month. The following values are available for `scope`.

- `me` (default) — the caller's own tasks and events.
- `doing` — as `me`, but only the deadlines of the tasks the caller does (responsible or owner, `tasks.Task.IsDoneBy`).
- `team` — the caller's own units (`auth.InMyUnit`: the unit their post sits in, plus any they head or lead): tasks filed under one of them or done by someone in one. Open to everyone — an employee's subunit is their team — and no longer 403s.
- `all` — the deadline of every task the caller may read (`GET /tasks` visibility), their whole department included.

People events (vacation, sick leave, run starts) stay on the older, wider rule and the management tier: on `team` and `all` a unit head, team lead or admin sees everyone under a unit they head and anyone in their department; everyone else sees only their own, on every scope.

Anything else is 400 `invalid_scope`. Birthdays are shown to everyone regardless of scope.

## File attachments

Hybrid binary storage in Mongo. Blobs ≤ 10 MiB live inline on the `files` row (the original design — one collection, backup-for-free); larger blobs stream into the database's GridFS bucket and the row carries only metadata plus an `in_gridfs` marker. Either way one blob → one row in `files` with `scope` / `scopeRef` linkage so cleanup can cascade when the parent goes away (GridFS chunks are deleted with the row). Upload and download are identical for both paths — clients never see the split.

- **Scopes**: `task` (file attached directly to a task — `scopeRef` is the task id), `comment` (file attached to a comment thread — `scopeRef` is the comment id), `project` (file attached to a project — `scopeRef` is the project id), and `document` (section media — image or video — of a company document; `scopeRef` is the document id; images are written by the document commit path, videos are uploaded manually and referenced from sections, readable by every authenticated user, attach/upload gated admin-or-chief). Comment-scoped files denormalise `parent_task_id` on insert so the kanban can batch-fetch every attachment on a task in one indexed query; project-scoped files leave `parent_task_id` empty and are listed via `?scope=project&scopeRef=`.
- **Size cap**: 200 MiB per file (rejected with 413 `too_large` past that) — raised from 10 MiB so video walkthroughs can be attached. The Apache vhost's `LimitRequestBody` (210 MB) must stay above this cap. The `/api/v1/files` routes are exempt from the router's 30s request timeout, and the handlers extend the connection deadlines, so large transfers on slow links don't get cut.
- **MIME allow-list**: JPEG, PNG, GIF, WebP, HEIC, MP4, WebM, QuickTime, PDF and `text/plain` (`files.AllowedMimeTypes`), checked against the sniffed content, so Markdown, CSV and JSON pass as `text/plain` and HTML doesn't pass (a file named `.md` / `.markdown` that opens with a tag is stored as `text/plain`). Excel workbooks (`.xlsx`, `.xlsm`) pass only when the zip's directory holds `[Content_Types].xml` and `xl/workbook.xml`, whatever the client's `Content-Type` says, and are stored as `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet` / `application/vnd.ms-excel.sheet.macroEnabled.12`. Word documents (`.docx`) pass the same way on `[Content_Types].xml` + `word/document.xml` and are stored as `application/vnd.openxmlformats-officedocument.wordprocessingml.document` — but not with `word/vbaProject.bin` (`.docm`, macros) and not a zip that claims to be both. Any other zip (an archive, `.xlsb`) and the binary `.doc` are refused. Anything else is 415 `unsupported_mime` at upload time.
- **Cascade**: deleting a task deletes its attachments (task-scoped + every comment-scoped file with matching `parent_task_id`). Cascade is best-effort — failure to clean files doesn't fail the task delete (logged, leaves files orphaned, runs `files_cleanup` reconciler later if needed).

### `POST /files` — multipart
Body: `multipart/form-data` with `file` (the blob), `scope` ∈ `task | comment | project`, `scopeRef` (the task / comment / project id). Permission gate delegates to the parent: task scope → `auth.CanProgressTask` on the task; comment scope → `auth.CanProgressTask` on the comment's owning task, or a chief who may comment there (`auth.CanCommentTask`) on their own comment; project scope → system admin OR project creator OR a listed `responsible` (projects stay narrower than the task zone model — manager-at-large doesn't attach unless creator/responsible); reading a project's files takes `auth.CanViewProject`. Returns 201 `{ id, name, mimeType, sizeBytes, scope, scopeRef, parentTaskId, uploadedBy, uploadedAt }`. Errors: 400 `invalid_scope` / `bad_form`, 404 `parent_not_found`, 403 `forbidden`, 413 `too_large`, 415 `unsupported_mime`; 415 `bad_type` for `scope=payment_request_draft` and a type a payment request does not take (PDF, JPEG, PNG or a `.p7s` of one — see *Payment request form*).

### `GET /files?scope=&scopeRef=` — list metadata
Returns `[{ id, name, mimeType, sizeBytes, scope, scopeRef, parentTaskId, uploadedBy, uploadedAt }, ...]` for the given parent. With `?inTask=<taskId>` instead of `scope`+`scopeRef`, returns every file (task-scoped + every comment-scoped) whose `parent_task_id` matches — used by the kanban task panel to render all attachments in a single round-trip. Reads inherit the parent's view permission (anyone who can see the task can list its files).

### `GET /files/:id` — download
Streams the file content with `Content-Type`, `X-Content-Type-Options: nosniff` and `Content-Disposition: inline` headers. Add `?download=1` for `Content-Disposition: attachment` (forces save-as in browsers). Read permission mirrors `GET /files` list.

### `GET /files/archive?scope=&scopeRef=` — download all
Every file on one parent as a single zip (`Content-Type: application/zip`, `Content-Disposition: attachment`), entries stored uncompressed in upload order. Names are made unique inside the archive (`photo.png`, `photo (2).png`) and never carry a path. Only the parent's own scope is included — a task's archive leaves out files on its comments. Read permission mirrors `GET /files`. Errors: 400 `invalid_scope` / `missing_scope_ref`, 403 `forbidden`, 404 `no_files`.

### `GET /files/:id/sheets` — a workbook's cells
For the file viewer: the visible sheets of an Excel workbook as JSON, so a browser needs no spreadsheet library. Read permission mirrors `GET /files/:id`. Returns 200 `{ sheets: [{ name, rows: string[][], truncated }], truncated }`. Cells are the text Excel displays, number formats applied (a locale-dependent short date as `dd.mm.yyyy`) and formulas as their last saved result; rows may differ in length, a blank row is `[]`. A sheet stops at 2000 rows and 100 columns, the answer at 50 sheets and 8 MiB of cell text; `truncated` on a sheet or the workbook says something was left out. A chart sheet comes back with no rows. Errors: 403 `forbidden`, 404, 413 `too_large_to_preview` (over 25 MiB), 415 `not_a_workbook`, 422 `unreadable_workbook`.

### `GET /files/:id/document` — a Word document's content
For the file viewer: a `.docx` read into the same typed sections a wiki document has (`h1` / `h2` / `h3` / `p` / `quote` / `list` / `table` / `image`), by the reader the wiki import uses. Read permission, the 25 MiB limit and the preview slots as `/sheets`. Returns 200 `{ sections, warnings: string[], truncated }`. Images come inline as `data:` URIs (PNG, JPEG, GIF, WebP; other formats are a warning). The answer stops at 500 sections and 8 MiB of text and images: an image past that is left out with a warning, text past it sets `truncated`. Formatting, headers/footers, footnotes and comments are not read. Errors: 403 `forbidden`, 404, 413 `too_large_to_preview`, 415 `not_a_document`, 422 `unreadable_document`.

### `DELETE /files/:id` — `auth.CanManageTask` on parent
Removes the file. 204 on success.

---

## In-app notifications inbox

Persistent counterpart to the realtime hub: every row is a per-recipient delivery (a single source event spawns N rows when N users need to know). Visibility is always scoped to the caller's email taken from the JWT — there is no cross-user lookup.

Five `Kind` values are written today (Stage-1 spec 2.5):

| Kind | Trigger | Audience |
|---|---|---|
| `mention` | `@email` in a comment, audience-validated | the mentioned user (also pushed to Telegram when the bot is enabled + `OPSCORE_TG_MENTION_PUSH=true` (default) and the user has a linked, unpaused chat — best-effort, async) |
| `assigned` | added to `responsible[]` on Create | the newly-added responsible; `payload.changeKey = "role"` with `changeArgs.role = "responsible"`. Participants deliberately get no assigned ping (COO policy: they hear only via @mentions) |
| `changed` | status / startDate / parentId / participants shifts on Patch or Move | task's `responsible[]` **plus the creator**, de-duped, minus the actor (COO policy: author + responsible by default; participants only via @mentions) |
| `deadline_soon` | cron, every 15 min — deadline within next 24h, task still open | `responsible[]`; fires once per task per deadline (re-armed on `ResolveEscalation` when `newDeadline` lands) |
| `deadline_passed` | same cron tick — deadline passed, task still not done | `responsible[]`; same once-per-task-per-deadline semantics as `deadline_soon` |

Each row carries `{ id, recipientEmail, kind, payload: { title, taskId, actorEmail?, actorName?, excerpt?, changeKey?, changeArgs? }, sourceId, sourceType: "task", createdAt, readAt? }`. The realtime hub emits `notification.created` to the recipient on write so the bell + dropdown update without a refresh.

`excerpt` is real user text — a comment body, a mention excerpt — and is rendered as-is.

`changeKey` + `changeArgs` describe what changed, for the client to phrase. The server does not write a sentence: it doesn't know which language the reader will open the inbox in, and a value like `in_progress` is a code rather than a label. Each key maps to an entry under `notifications.change.*` in both i18n dictionaries.

| `changeKey` | `changeArgs` |
|---|---|
| `status` | `status` — a task status code (`in_progress`, `awaiting_review`, …) |
| `fields` | `fields` — comma-separated field codes (`title`, `deadline`, `priority`, `startDate`, `parentTask`, `participants`, `responsible`, `unit`, `project`, `color`, `dependencies`) |
| `role` | `role` — `responsible` or `participant` |
| `deadlineRequested` | `date` — RFC-3339, formatted client-side; `reason` — free user text |
| `deadlineApproved` | — |
| `deadlineRejected` | — |

Rows written before this pair existed carry the old pre-rendered English line in `excerpt`; clients fall back to it when `changeKey` is absent.

### `GET /notifications`
Query params: `unreadOnly=1` (optional, returns only rows with `readAt == null`), `limit` (optional, default 50). Returns `{ rows: Notification[], unread: number }` — `unread` is always the unfiltered count so the bell badge stays accurate even when the list is filtered.

### `POST /notifications/:id/read`
Marks one row read. Idempotent. The `(id, caller)` pair is enforced server-side — marking another user's row is a silent no-op (no 403, no row update). 204 on success.

### `POST /notifications/read-all`
Bulk-marks the caller's unread rows as read. No body — every row; `{ "ids": string[] }` — only those (another person's id is ignored, an empty list marks nothing). Returns `{ updated: n }`.

---

## Telegram connection (self)

The caller's own link to the Telegram bot. Keyed on the JWT — no user id in
the path, so nobody reads another person's pending code. Admin-side
pause/unlink for any user stays on `/users/:id/telegram*`.

Response shape (all three endpoints):

```json
{
  "enabled": true,
  "username": "OpsCoreBot",
  "link": "https://t.me/OpsCoreBot?start=link",
  "linked": false,
  "paused": false,
  "pending": [{ "code": "123456", "requester": "@someone", "expiresAt": "2026-09-30T12:10:00Z" }]
}
```

`username` comes from the bot's `getMe` at API startup — there is no config
key for it. `enabled: false` (no bot token) omits `username`/`link` and the UI
hides every Telegram affordance. `pending` lists codes the bot issued with
delivery **"In OpsCore"** — the user reads the code here and sends it to the
bot; `requester` names the Telegram account that asked, so a code nobody
asked for can be recognised and ignored.

### `GET /telegram`
### `POST /telegram/pause` — body `{ "paused": bool }`
`409 not_linked` when the caller has no chat linked.
### `DELETE /telegram`
Unlinks the caller's chat. Returns 200 with the updated state.

A linked chat of an account that can't sign in (`accountState` `inactive` or
`no_login`) receives nothing, and the bot won't start linking such an address.

A chat that blocked the bot (any 403 from Telegram on a send) is paused by the
bot and stamped `telegramBlockedAt` on the user record (`GET /users`); the
person's next message to the bot resumes it, and a manual pause/resume, unlink
or new link clears the stamp.

Realtime (per-user, `BroadcastTo`): `telegram.link_pending` when a portal code
is issued, `telegram.linked` when the chat confirms. Payloads are empty — the
client refetches `GET /telegram`; the code never rides the socket.

Bot flow: `/start` (or the `?start=link` deep link) → the user sends their
email → inline buttons **By email / In OpsCore** pick where the 6-digit code
goes → the user sends the code back. Unknown emails get the same buttons and
the same wording. Without a mailer the question is skipped and the code goes
to the portal.

---

## Health & operator endpoints

### `GET /health`
Liveness ping. Public.

### `GET /metrics`
Prometheus exposition. **Loopback only.** 403 from non-loopback callers.

### `GET /health/jobs`
**Loopback only.** Returns the registered cron jobs from the Telegram scheduler, sorted by next-fire time:
```json
{
  "jobs": [
    { "name": "daily.today_digest", "spec": "daily 08:30", "lastRunAt": "...", "nextRunAt": "..." },
    { "name": "daily.no_checkin_alert", "spec": "daily 09:30", "nextRunAt": "..." },
    ...
  ]
}
```
`lastRunAt` is omitted if the job has not fired since the API started.

### `GET /health/mailer`
**Loopback only.** Reports mailer state without leaking the API key.
- Disabled: `{ "enabled": false }`.
- Enabled: `{ "enabled": true, "provider": "brevo", "sender": "ops@example.com", "templates": ["password-reset", "ping", "tg-verify"] }`.

### `POST /health/mailer/test`
**Loopback only.** Renders the `ping` template and ships it to the given address so an operator can verify DKIM/SPF + inbox placement without writing throwaway code.
Request: `{ "to": "you@example.com", "name": "Optional display name" }`.
Response: `{ "ok": true, "to": "you@example.com" }` (the Brevo `messageId` is also logged at INFO level).
Errors: 400 `bad_json`, 422 `missing_to`, 503 `mailer_disabled`, 502 `send_failed` (provider rejected the request — message is surfaced from Brevo).

---

## Auto-escalation ladder

A background sweeper (5 min interval, plus a one-shot pass at startup so restarts pick up missed deadlines from while the API was down) scans the `tasks` collection and creates ladder-driven escalations on every fresh deadline miss.

A "fresh miss" is a task where:
- `deadline` is set and has passed while the work is the doers' — `status` is not `closed`, `archived` or `awaiting_review` (`tasks.Task.OverdueForDoer` / `tasks.DoerOverdueFilter`, the one rule every "overdue" in the API, the bot, MCP and the web follows; work handed in for review is not late for its doer),
- `last_missed_at` is unset, or earlier than the current `deadline`.

When a fresh miss is detected, the sweeper:
1. Increments `missed_deadline_count` and stamps `last_missed_at = now`.
2. Creates an `Escalation` entry. Level = `min(missed_deadline_count, 3)`. `initiator = "system"`, `initiator_name = "Auto-escalation"`, `reason` describes the miss in Ukrainian.
3. Broadcasts a `task.escalated` realtime event (also `task.updated` so generic listeners refresh).
4. DMs the recipient set via Telegram (no-op if the bot is disabled): L1 → responsible[] + the doer's team lead; L2 / L3 → responsible[] + owner + reviewer + the doer's team lead + the chief of the doer's unit (`tasks.EscalationManagers`: the first doer who has one that isn't doing it too; none on a task restricted on its own or on an ops task, only the circle on a closed project's). Each linked Telegram chat gets the message at most once per event. Replaces the legacy "every admin" fan-out — a CTO no longer gets every L3 across every function.

Resolving an L1 / L2 entry via `POST /tasks/:id/escalations/:escId/resolve` requires a future `newDeadline`; the server writes it as the task's new `deadline` and clears `last_missed_at` (so the next miss is measured against the fresh date) together with the two in-app inbox stamps `inbox_deadline_soon_at` / `inbox_deadline_passed_at` (so the responsible list earns a fresh pair of soon / passed pings on the new schedule).

**Activity answers an auto-escalation.** An open auto-escalation (`initiator = "system"`) is resolved by the first thing done on the task after it was raised: a comment, a check-in, a status move, a deadline move (edit, approved request, an escalation resolved with a new date), a ticked checklist step or a ticked checkpoint. `resolvedAt` is the activity's time, `resolution` is "Resolved automatically: activity on the task (<comment|check-in|status change|deadline move|step ticked|checkpoint ticked>, <name>, <DD.MM.YYYY>)" (stored in Ukrainian) — without the name for a checkpoint ticked before `doneBy` was recorded in the business time zone, and the task goes out as `task.updated` with it. A move into `closed` / `archived` uses the finishing resolution instead. Manual escalations are left to their resolver; `missed_deadline_count` and `last_missed_at` are not touched, so a missed new deadline escalates again one level up. Best-effort after the activity's write; a boot-time pass (`Repo.ResolveAutoEscalationsWithActivity`) resolves the open auto-escalations of unfinished tasks that already have activity after them.

**A review that waits too long is the reviewer's.** A task in `awaiting_review` is late for review once now > max(`deadline`, `review_requested_at` + one working day) (`tasks.Task.ReviewDueAt`; working days are `time_report.work_days` in `time_zone`; a task handed in before `review_requested_at` was recorded counts from its deadline). The same sweeper then stamps `review_missed_at` and raises one auto-escalation, level 1, `reason` "Review is overdue (automatic L1): …" (in Ukrainian) with the reviewer, the hand-in time and the review's due time — once per hand-in: it fires again only after a later hand-in (`review_missed_at` < `review_requested_at`). `missed_deadline_count` / `last_missed_at` are not touched. Telegram goes to the reviewer and the team lead over them, else their chief (`tasks.ReviewEscalationManager`, the same limits as `EscalationManagers`), not to the doers; a task in review with no reviewer waits on its responsible. The escalation carries `kind: "review"` and is answered only by a status move — the sign-off or the return — never by a comment, check-in or other activity of the doers. Reviews already late when this shipped were marked (`review_missed_at`) at boot without an escalation (`mongox.MigrateReviewRequestedAt`). Rows of `list_work_tasks` / `get_work_task` carry `reviewOverdue: true`, Today marks the reviewer's row and the bot's "Awaiting your review" marks the task.

The `MissedDeadlineCount` is a lifetime counter — it intentionally is *not* reset by L1 / L2 resolution. It captures how many times this task has slipped overall and drives the next ladder level if the new deadline is also missed.

---

## Business processes

### `GET /bp`
List all BPs newest-`updated_at` first.

### `POST /bp`
Create a draft BP. Required: `title`. The 7-point checklist fields are optional on create — score is computed server-side as the count of non-empty checklist fields.

The "who owns this" point is satisfied by `ownerUnitIds[]`, a list of org unit
ids. A list because real processes cross departments — pricing is owned jointly
by product and finance — and recording one owner where there are two makes the
map lie about who to ask. Every listed unit's chief has full review authority
(`auth.CanReviewBP` → `InAnyScope`); there is no primary for permission
purposes. Ownerless processes fail closed: only admin and creator can review. `artifactUrl`, when set, must parse as an absolute `http(s)` URL (422 `invalid_artifact_url` otherwise); an empty value is fine and simply leaves the 7th checklist row unticked.

### `GET /bp/:id`
### `PATCH /bp/:id` — `auth.CanReviewBP`
Whole-document patch. Empty strings are meaningful (intentional clearing). Score is recomputed. `artifactUrl` validation matches `POST /bp`. Allowed: system admin / creator / manager-in-zone (same gate as Move and Review).

### `GET /bp-candidates/:id` — admin or manager
Single un-dismissed BP candidate (Phase L4). Used by the "Create BP from candidate" prefill flow on the dashboard. 404 if missing or already dismissed.

### `POST /bp-candidates/:id/dismiss` — admin or manager
Marks a candidate as dismissed by the caller. 204 on success, 404 if missing or already dismissed. Dismissed candidates are filtered out of the dashboard payload.

### `POST /bp/:id/move` — `auth.CanReviewBP`
`{ status }`. Validated against `BP_TRANSITIONS`. Allowed: system admin / creator / chief over any owning unit. `done` requires `score == 7` (422 `incomplete` otherwise) AND a valid `artifactUrl` (422 `invalid_artifact_url` if a legacy BP has bad data — defence-in-depth; new writes are caught at create/patch).
Side effects: entering `done` schedules `next_review_at = now + 30d`; leaving `done` clears it. Both transitions clear `notified_review_at` so the cron job's per-day dedupe resets.

### `POST /bp/:id/review` — `auth.CanReviewBP`
System admin OR the BP creator OR a manager whose `process_roles` cover the BP's `OwnerRole`.
Records a 30-day liveness review (TZ §3.2.2). Only allowed when the BP is currently in `done`.
Request: `{ "isAlive": true|false, "notes": "..." }`.
- `isAlive=true` → keeps the BP in `done`; sets `last_review_at = now`, reschedules `next_review_at = now + 30d`, clears `notified_review_at`. Broadcasts `bp.updated`.
- `isAlive=false` → reverts the BP to `in_progress`, sets `last_review_at = now`, clears `next_review_at` and `notified_review_at`. Broadcasts both `bp.reverted` and `bp.updated`.
Either way an immutable audit row is appended to `bp_reviews` (`{id, bp_id, is_alive, notes, reviewed_by, reviewed_at}`).
Errors: 422 `not_done`, 403 `forbidden`, 404 `not_found`.

### `DELETE /bp/:id` — `auth.CanDeleteOwnedArtifact`
System admin OR the original creator. Manager-in-zone deliberately cannot delete a BP they didn't create — destructive ops keep the legacy authority bar. 204 on success; 403 `forbidden` otherwise.

## BP-linked tasks

### `GET /bp/:id/tasks`
Reverse listing for tasks whose `linkedBpId == :id`. Same data is reachable via `GET /tasks?linked_bp_id=:id`; the BP-scoped URL exists for client-code discoverability.

---

## Templates

### `GET /templates`
List all task templates, newest first.

### `POST /templates`
Create a template. Required: `name`. Optional: `processName`, `processMacro`, `ownerRole`, `priority` (default `medium`), `description`, `steps[]`.
Response: 201 with the created template.

### `DELETE /templates/:id` — creator or system admin
`auth.CanDeleteOwnedArtifact`. 403 if neither. 204 on success.

---

## Recurring tasks

### `PATCH /recurring/:id/active` — creator or system admin
Send `{"active": false}` to pause or `{"active": true}` to resume. Only `active` is written. Returns the updated routine, or 422 `missing_active` for an absent or null flag.

---

## Playbooks

Playbooks are reusable multi-step project templates where each step carries a relative offset and duration (in days) from a run's start date. Instantiating a playbook creates one task per step with a pre-computed deadline.

**Read endpoints** (`GET /playbooks`, `GET /playbooks/:id`, `GET /runs`, `GET /runs/:id`) are open to any authenticated user. **Mutating endpoints** (Create / Patch / Archive / Delete / Instantiate / Reschedule / CancelRun) require `systemRole=admin` OR `orgRole=manager`. Edit / archive / delete / reschedule / cancel additionally require the caller to be the creator (or a system admin) of the specific playbook or run.

### `GET /playbooks`
List playbooks. `?archived=true` includes archived ones (default: active only).

### `POST /playbooks` — admin / manager
Create a playbook. Required: `name`. Optional: `description`, `steps[]`.

Step shape:
```json
{
  "title": "Design the layouts",
  "description": "...",
  "offsetDays": 4,
  "durationDays": 11,
  "ownerUnitId": "<1C position id>",
  "priority": "high",
  "dependsOn": ["<step-id>"]
}
```
`ownerUnitId` is the 1C position (an `org_units` id of kind `position`, as listed by `GET /org/units`) that owns the step. It is not validated against the tree — an id 1C hasn't pushed yet is stored as sent. At instantiate the step's task is filed under that position's department (the position itself if it has no parent; the id verbatim if the tree doesn't know it). `ownerRole` is the legacy free-text process-role code; older steps still carry it and it is round-tripped, but new clients set `ownerUnitId` instead. Both are trimmed.

`offsetDays` and `durationDays` default to 0 (milestone). `priority` defaults to `medium` and must be one of `low | medium | high | critical`. Steps without an `id` get one auto-assigned. `order` is set from the array index.

Step validation (422 on failure):
- `missing_step_title` — the title is empty or whitespace.
- `invalid_step_days` — a start offset or duration is negative. The wire format accepts integers only.
- `duplicate_step_id` — two steps share the same `id`.
- `invalid_priority` — `priority` is not in the allowed enum.
- `dangling_dependency` — `dependsOn` references an `id` not present in the step list.
- `self_dependency` — a step lists itself in `dependsOn`.
- `dependency_cycle` — the `dependsOn` graph contains a cycle.

Response: 201 with the created playbook (steps include server-assigned IDs).

### `GET /playbooks/:id`
Single playbook with all steps.

### `PATCH /playbooks/:id` — admin / manager AND (creator OR system admin)
Whole-document patch for `name`, `description`, and `steps[]`. Passing `steps` replaces the full step list; omit it to leave steps unchanged. Same step validation as `POST /playbooks` applies.

### `POST /playbooks/:id/archive` — admin / manager AND (creator OR system admin)
Marks a playbook as archived. Archived playbooks cannot be instantiated. 204 on success.

### `DELETE /playbooks/:id` — admin / manager AND (creator OR system admin)
Hard delete. 204 on success.

### `POST /playbooks/:id/instantiate` — admin / manager
Create a `PlaybookRun` and spawn one task per step.

Request:
```json
{
  "name": "New product launch Q1 2026",
  "startDate": "2026-01-15T00:00:00Z",
  "defaultResponsible": { "email": "alex@example.com", "name": "Alex" },
  "assignments": {
    "CMO":    { "email": "alex@example.com",   "name": "Alex" },
    "SMM":    { "email": "sam@example.com",  "name": "Sam" }
  }
}
```
- `name` — human label for this execution. Required.
- `startDate` — UTC date from which step offsets are computed. Required. Truncated to day precision (time component ignored).
- `defaultResponsible` — optional `{email, name}` applied to every step that has no role-specific override. Useful for playbooks where steps have no owner position populated.
- `assignments` — optional `roleKey → {email, name}` map. A step's role key is its `ownerUnitId` when set, else its legacy `ownerRole` code. If the key appears in `assignments`, the corresponding person becomes that step's sole `responsible[0]`.

Resolution order per step: per-role assignment → step `defaultResponsible` → run-wide `defaultResponsible` → empty (task created without a responsible — the launcher edits it post-hoc on the kanban). Each task's deadline = `startDate + step.offsetDays + step.durationDays` days. Tasks start in `draft` status with `linkedRunId` and `stepId`. Each step dependency becomes a Finish-to-Start dependency on the corresponding new task ID, including references to later rows. Runs capture the ordered step definitions when launched. Editing or deleting the template leaves that snapshot intact.

**Atomicity**: best-effort rollback. If any per-step task insert fails, every previously inserted task and the run document are deleted before the 500 is returned. (Upgrade path: swap the rollback for a `session.WithTransaction` once a Mongo replica set is mandated.)

**Realtime**: a single `run.created` event is broadcast on success. Per-task `task.created` events are intentionally suppressed — the client refetches tasks on `run.created`.

Errors: 422 `empty_playbook` (add at least one step), 422 `archived` (cannot instantiate an archived playbook), 422 `missing_name`, 422 `missing_start_date`, 422 `invalid_assignment` (any supplied person has empty `email`), 403 `forbidden`.
Response: 201 with the created `PlaybookRun`.

---

## Playbook runs

### `GET /runs`
List runs. Query params:
- `?playbookId=<id>` — filter to runs of one playbook.
- `?status=active|completed|cancelled` — filter by status. Invalid values return 400 `invalid_status`.
- `?limit=<n>` — page size, default 100, hard cap 500.
- `?offset=<n>` — page offset.

Sort: `created_at` desc.

Run shape:
```json
{
  "id": "run...",
  "playbookId": "pb...",
  "playbookName": "New product start",
  "name": "New product launch Q1 2026",
  "startDate": "2026-01-15T00:00:00Z",
  "status": "active",
  "taskCount": 42,
  "createdBy": "user@example.com",
  "createdAt": "...",
  "updatedAt": "..."
}
```
Status values: `active | completed | cancelled`. `taskCount` is a snapshot at instantiate time (number of steps in the playbook at that moment); it is not recomputed from the live tasks collection.

### `GET /runs/:id`
Returns a `RunDetail` payload — the run plus a playbook reference, an aggregated summary, and one entry per playbook step with the linked task and its dependencies.

```json
{
  "run": { "...": "..." },
  "playbook": { "id": "pb...", "name": "New product start" },
  "summary": {
    "total": 23,
    "byStatus": { "draft": 5, "in_progress": 12, "blocked": 1, "closed": 5 },
    "overdueCount": 1,
    "blockedCount": 1,
    "completionPct": 21.7,
    "nearestDeadline": "2026-01-20T00:00:00Z"
  },
  "steps": [
    {
      "stepId": "ps...",
      "stepTitle": "Prepare the tags",
      "offsetDays": 0,
      "durationDays": 2,
      "ownerUnitId": "<1C position id>",
      "task": {
        "id": "T...",
        "status": "closed",
        "mine": true,
        "responsible": [{ "email": "alex@example.com", "name": "Alex" }],
        "responsibleEmail": "alex@example.com",
        "deadline": "2026-01-17T00:00:00Z"
      },
      "dependsOn": [{ "stepId": "ps...", "taskStatus": "closed" }]
    }
  ]
}
```

The run retains its original playbook name, step order, titles, roles, offsets, durations and dependency graph. A step without a readable task has no `task` field. The response omits unavailable dependency statuses. Runs predating snapshots return `legacy: true` and show only accessible linked tasks with their actual in-run dependencies. The original template cannot be recovered reliably. Existing tasks receive no new dependencies retroactively.

`task.mine` follows the shared `Task.IsMine` rule for the caller, including reviewers and all assignees. `responsible` lists assignees. `responsibleEmail` retains the first address for compatibility.

Only visible, non-deleted tasks contribute to the summary. `completionPct` is the percentage in `closed` status, or zero for an empty set. Archived tasks count separately in `byStatus.archived`. Cancelled runs show counts without a progress bar. Overdue and nearest deadline follow the doer deadline rule, excluding closed, archived and awaiting-review tasks. The UI displays midnight UTC deadlines as calendar dates and other timestamps in local time.

### `PATCH /runs/:id/reschedule` — admin / manager AND (creator OR system admin)
Shift all non-`closed`, non-`archived` run-task deadlines by the whole-day difference between old and new start dates, then update the run's `startDate`. Only allowed for `active` runs. A no-op (newStart equals current start) returns 200 with the unchanged run.

Done and archived tasks are intentionally not touched.

Request: `{ "startDate": "2026-02-01T00:00:00Z" }` (truncated to day precision).

Errors: 422 `not_active`, 422 `missing_start_date`, 403 `forbidden`.
Response: 200 with the updated run. Broadcasts `run.rescheduled`.

### `POST /runs/:id/cancel` — admin / manager AND (creator OR system admin)
Cancel an active run. All tasks not already in `closed` or `archived` are moved to `archived` and receive a history entry (`from: <prior status>, to: archived, by: <caller email>, reason: run_cancelled`). Only allowed for `active` runs.

Broadcasts `run.cancelled` plus `tasks.reload` so any open task views refresh.

Errors: 422 `not_active`, 403 `forbidden`. 204 on success.

### `DELETE /runs/:id` — system admin only
Permanently delete a run and every task it spawned, in any status (active runs included). Tasks are removed through the same cascade as `DELETE /tasks/:id/purge` — inbox rows, file attachments and bonus records go too. Tasks are deleted before the run document, so a retry after a partial failure finishes the job. This is a cleanup tool; the everyday path is `POST /runs/:id/cancel`.

Broadcasts `tasks.purged` (`{ ids }`) and `run.deleted` (`{ id }`).

Errors: 404 `not_found`, 403 `forbidden`. 204 on success.

---

## Analytics

### `GET /dashboard`

The Overview bundle. `scope` narrows the tasks the caller may see: `doing` (responsible or owner only), `mine` (owner, responsible, participant, watcher, reviewer), `team` (the caller's own units — filed under one of them, or owned by / assigned to someone whose post sits in one; `auth.InMyUnit`), `all` (their whole department included). Missing or unknown reads as `all`. Visibility always applies first, so no scope widens it. BP widgets are not tasks and don't follow `scope`.

### `GET /time-report` — any authenticated user

Time logged on tasks over a period, summed only from `time_entries` (both sources, timer and manual). `person` (an address; default the caller), `from` / `to` (`YYYY-MM-DD`, both inclusive; `to` defaults to today, `from` to the 1st of `to`'s month — so no parameters is the current month; at most 366 days), `project` (a project id, or `-` for work outside any project — narrows `tasks` and `records`, not the totals or `projects`). An entry belongs to the day of its `startedAt` when it has one, else of `at`, in the OpsCore time zone (`time_zone`). Every task status counts, closed and archived included.

Who may read whose: the person themself, whoever they answer to by the same line as `GET /team/my` (a chief over their unit, a team lead over the subunit they lead) and system admins. Anyone else gets **403** `forbidden`, whether or not the address has an account; an admin asking about an unknown address gets 404.

A task the caller may not read (`tasks.CanView`, e.g. restricted) still counts, but its id, title, project and the entry comments are left out: every such task folds into one `hidden: true` line.

```json
{ "period": { "from": "2026-11-01", "to": "2026-11-24" },
  "person": { "email": "dev@x", "name": "Dev" },
  "totalMinutes": 150, "entries": 2,
  "projects": [{ "projectId": "P1", "name": "Alpha", "minutes": 150, "entries": 2 }],
  "tasks":    [{ "taskId": "T1…", "title": "…", "status": "closed", "projectId": "P1", "projectName": "Alpha", "minutes": 150, "entries": 2 }],
  "records":  [{ "id": "tm…", "date": "2026-11-03", "taskId": "T1…", "taskTitle": "…", "projectId": "P1", "projectName": "Alpha",
                 "author": "dev@x", "name": "Dev", "minutes": 30, "comment": "…", "source": "timer", "startedAt": "…", "at": "…" }] }
```

Lines are ordered by the larger of `minutes` and `autoMinutes`, most first; records newest day first. Errors: 400 `bad_period`, 403 `forbidden`, 404 `not_found`.

**Flagged entries** (`timereport.entryFlag`): a record carries `flag` when it is worth a second look — `truncated` (cut to the cap on one timer entry; `measuredMinutes` is what the clock measured), `autoStopped` (stopped at the end of the working day) or `long` (a timer entry over 10 hours, written before the cap). The report, every task line and every person of the team report carry `flagged`, how many such entries they hold (absent when none). MCP `time_report` lists them as rows of `kind: "entry"` and counts them in `numbers.flaggedEntries`.

**`autoMinutes`** (on the report, every project and task line, and every person of the team report) is the automatic count, read from the task's status history rather than typed in: the time the task spent in `in_progress` — `blocked` and `awaiting_review` don't count, a return from review starts a new stretch — within working hours (`time_report.work_start` / `work_end` / `work_days` in config, default Monday–Friday 9:00–18:00 in `time_zone`), less the time it was deferred ("Defer until…", from each `set` in `snooze_log` to its `until`, cut short by a `cancel` or the next `set`). Each working minute of a person is shared equally between their tasks in progress and not deferred at that minute, so a person's `autoMinutes` never exceed the working minutes of the period; per-task minutes are apportioned so they add up to the person's rounded total. It goes to the task's **current** responsible — the history doesn't say who was on the task at the time of a move. A task with only automatic time appears in `tasks` with `entries: 0` and nothing in `records`.

### `GET /time-report/team` — chief, team lead or system admin

The same period over the people the caller answers for (`GET /team/my`'s rows), a line each — nobody left out for logging nothing: `{ period, totalMinutes, entries, autoMinutes, people: [{ email, name, minutes, entries, autoMinutes, tasks }] }` (`tasks` counts tasks with either kind of time). The drill-down into one person is `GET /time-report?person=`. Anyone who leads nobody and isn't an admin: 403 `forbidden`; an admin who leads nobody gets an empty team. People whose account is inactive (left the company) are not in the team, as on `GET /team/my` — their time stays readable for an admin through `GET /time-report?person=`.

### `GET /time-report/export`

One list as an `.xlsx` (`Content-Disposition: attachment; filename="time_<who>_<from>_<to>_<list>.xlsx"`, `<who>` the address before `@` or `team`). `scope=person|team` (default person), `list=summary|tasks|entries`, plus the filters of the two reads above (`person`, `from`, `to`, `project`) and `lang=uk|en` for the headers. Same access as the read it mirrors. The sheet opens with a title line naming whose report and the period, then the header (row 3, frozen, with an autofilter), the rows and a total line. Minutes are integers, hours numbers to the hundredth (`0.00`), dates date cells (`dd.mm.yyyy`). The totals and tasks lists carry two more columns, the automatic count in minutes and hours. Errors: 400 `bad_list` / `bad_scope` / `bad_period`, 403, 404.

### `GET /analytics/exec-dashboard`
The whole company for whoever sees everything, a chief's own units otherwise.
Admin / manager only. Aggregates the tasks + BP collections in-process (no Mongo aggregation pipeline yet) and returns a CEO-oriented snapshot.

```json
{
  "taskCompletionRate30d": 0.78,
  "avgTimeToCloseDays": 4.6,
  "activeEscalations": { "l1": 3, "l2": 1, "l3": 0 },
  "bpScoreDistribution": { "0_3": 2, "4_6": 5, "7": 11 },
  "topBlockers": [
    { "taskId": "...", "title": "...", "unitId": "88dff5aa-…", "blockedSeconds": 432000 }
  ],
  "overdueByUnit": [
    { "unitId": "88dff5aa-…", "overdue": 4 },
    { "unitId": "", "overdue": 2 }
  ],
  "deadlineSlips": {
    "moves": 14, "tasksMoved": 9,
    "byVia": { "edit": 10, "request": 3, "escalation": 1 },
    "avgShiftDays": 3.2,
    "onTimeOriginal": 0.55, "onTimeCurrent": 0.82, "closedWithOriginal": 22,
    "byUnit": [{ "unitId": "88dff5aa-…", "moves": 6, "tasks": 4 }],
    "byPerson": [{ "email": "b@x", "name": "B", "moves": 4, "tasks": 2 }],
    "topTasks": [{ "taskId": "...", "title": "...", "unitId": "…", "moves": 3,
                   "originalDeadline": "…", "deadline": "…", "slipDays": 9 }]
  },
  "windowDays": 30
}
```

Notes on the math:
- `taskCompletionRate30d` is `done-on-time / done-in-window` where the window is the last 30 days, "in window" is the most recent move-to-done history entry, and "on time" is `doneAt <= deadline` (or no deadline set).
- `avgTimeToCloseDays` averages `doneAt - createdAt` in days over the same window.
- `activeEscalations` counts unresolved entries (`resolvedAt == null`) at L1 / L2 / L3 across all tasks regardless of age.
- `bpScoreDistribution` excludes `archived` BPs so the buckets reflect live work.
- `topBlockers` is the top 5 tasks by cumulative seconds spent in `blocked` status (history walk; open intervals count up to now).
- `deadlineSlips` reads every task's `deadlineChanges[]`, over the tasks the caller can read (`tasks.CanView`; everything for an admin or a root head). `moves` / `byVia` / `byUnit` / `byPerson` count moves in the window; `byPerson` is per responsible person on the moved task. A move put straight back by the same person within 15 minutes (the toast's Undo) counts as neither. `avgShiftDays` is the mean `to - from`. `onTimeOriginal` is the share of tasks closed in the window by their `originalDeadline`, `onTimeCurrent` the same tasks by the deadline in force — the gap is what postponing hides. `topTasks`: the 10 open tasks with the most moves, all-time; `slipDays` = `deadline - originalDeadline`.
- `overdueByUnit` is keyed on `unit_id` — the department that owns the work — and filtered to tasks whose deadline is in the past and whose status isn't `done` / `archived`. It used to bucket on `owner_role`, which the Phase O4 migration `$unset`s, so every row would have collapsed into one bucket.
- Unit **ids**, not names, in both `overdueByUnit` and `topBlockers`. The client already loads the unit list from `GET /org/units` to label ids it receives elsewhere, and resolving display names here would make the analytics service depend on the org tree for a string it doesn't otherwise need.
- An empty `unitId` is a real bucket, not a missing one: it counts work with no owning department (rows the migration couldn't route). Surfaced rather than dropped — it's the number that tells you the remap is incomplete.
- Ties in both lists sort on the unit id, so the same data always renders in the same order; a chart that reshuffles between refreshes reads as movement that didn't happen.

### `GET /analytics/person/{email}`
One person's drill-down: identity, workload, performance over `?window=` days (default 30, max 365), recent closures, open escalations, acceptance. 404 for an unknown person and for one the caller may not look at (`auth.CanViewPerson`) alike; 400 `invalid_window`. The person's task list is paged by the route below.

### `GET /analytics/person/{email}/tasks`
One page of the work the person does (owner or responsible) that the caller may open (the `GET /tasks` visibility rule), restricted tasks never. Query: `state`, `offset`, `limit` as `GET /projects/:id/tasks`; `dueFrom` / `dueBefore` (RFC 3339) keep the deadlines in `[dueFrom, dueBefore)`. Response: `{ items: { id, title, status, priority?, deadline?, doneAt? }[], total }` — `doneAt` on the closed half. 404 as above; 400 `invalid_page`, `invalid_date`.

### `GET /analytics/task-changes` — admin or chief

`?from=YYYY-MM-DD&to=YYYY-MM-DD&unit=&project=&person=` — both days included,
default the last 30 days, at most 366 (400 `invalid_period`). Over the tasks the
caller can read (as the exec dashboard) alive in the period, narrowed to a unit
and everything under it, a project, or a person among the responsible: every
logged change (`fieldChanges[]`, `deadlineChanges[]`, `peopleChanges[]`) made
in it. Computed per request from the logs, nothing stored.

```json
{ "from": "…", "to": "…", "tasks": 120, "changedTasks": 34, "changedShare": 0.28, "changes": 81,
  "byField":  [{ "key": "deadline", "changes": 20, "tasks": 14 }],
  "byStatus": [{ "key": "in_progress", "changes": 40, "tasks": 22 }],
  "byRole":   [{ "key": "chief", "changes": 12, "tasks": 9 }],
  "byPerson": [{ "email": "b@x", "name": "B", "changes": 9, "tasks": 6, "roles": { "author": 9 } }],
  "deadline": { "moves": 20, "tasksMoved": 14, "movedShare": 0.12, "movedTwice": 4,
                "avgShiftDays": 3.5, "shiftMeasured": 14 },
  "weeks": [{ "week": "2026-11-02T00:00:00Z", "changes": 12, "tasks": 8, "deadlineMoves": 3 }],
  "list": [{ "taskId": "T…", "title": "…", "status": "in_progress", "unitId": "…", "projectId": "…",
             "changes": 5, "deadlineMoves": 2, "fields": ["deadline", "title"], "statuses": ["in_progress"],
             "roles": ["chief"], "editors": ["b@x"], "originalDeadline": "…", "deadline": "…", "lastAt": "…" }] }
```

`byField` keys: the field-log fields, `deadline`, `responsible`, `reviewer`,
`participants`. A `key` of `""` in `byStatus` / `byRole` is a change logged
before status / role were. Deadline moves exclude a move undone by the same
person within 15 minutes; `avgShiftDays` is `deadline - originalDeadline` over
the moved tasks. Weeks start on Monday (UTC). `list` is the changed tasks, most
changes first, at most 300.

### `GET /analytics/management-health`
System admin only. Per-row snapshot of every user in the management tier — `systemRole=admin OR orgRole=manager` — covering how the work they own is being managed.

```json
{
  "windowDays": 30,
  "bpCreatedWindowDays": 90,
  "managers": [
    {
      "email": "...",
      "name": "...",
      "systemRole": "user",
      "orgRole": "manager",
      "unpackRate": 0.83,
      "createdTaskCount": 12,
      "avgCheckinsPerWeek": 2.1,
      "overdueWithoutAction": 0.25,
      "overdueResponsible": 4,
      "selfCreated": 8,
      "received": 3,
      "bpsCreated90d": 1
    }
  ]
}
```

Per-row math:
- `unpackRate = sum(is_unpacked) / count(tasks created by manager, non-archived)`. `0` when `createdTaskCount == 0`.
- `avgCheckinsPerWeek` — check-ins authored by the manager (matched by `Checkin.Author == email`, case-insensitive) on tasks where they're in `responsible[]`, over the last 30 days, divided by `30 / 7` weeks.
- `overdueWithoutAction = (overdue tasks with no checkin AND no escalation since deadline) / overdueResponsible`. "Action" is any check-in OR any escalation (resolved or not) timestamped after the task's deadline.
- `selfCreated` / `received` partitions the manager's responsible tasks by whether they're also `createdBy`.
- `bpsCreated90d` — BPs whose `createdBy` matches and `createdAt` is within the last 90 days.

Sort: most `overdueResponsible` first, ties resolve by name then email — so the manager who needs the most attention sits at the top.

---

## Reports

### `POST /reports/meeting-protocol` — admin / manager
The whole company for whoever sees everything, a chief's own units otherwise.
Request: `{ "from": "YYYY-MM-DD", "to": "YYYY-MM-DD" }` (RFC3339 timestamps also accepted).
Response: `application/pdf` blob (`Content-Disposition: attachment; filename="opscore-meeting-<from>_<to>.pdf"`).

Bare dates are interpreted in the server's `OPSCORE_TZ`. The `to` date is treated as the end of that calendar day (the inclusive "from / to" the user typed).

Aggregates everything the weekly meeting needs over `[from, to)`:
- **Done** — tasks whose latest move-to-done lands in the window.
- **In-progress** — tasks currently in `in_progress` or `review`, created on or before `to`.
- **Not done** — tasks currently in `backlog`, `ready` or `blocked`, created on or before `to`. Blocked rows surface their reason.
- **New tasks** — tasks created in the window.
- **Top blockers** — top 3 tasks by wall-clock seconds spent in `blocked` status, intersected with the window so a long-blocked task doesn't dominate forever.
- **Open escalations** — every unresolved escalation, highest level first.
- **BPs needing review** — BPs in `done` whose `next_review_at <= to`.

Errors: 400 `invalid_json` / `missing_fields` / `invalid_from` / `invalid_to`, 422 `invalid_range` (covers `from >= to` and a window > 90 days), 500 `render_error`. The PDF is rendered to a buffer first so error paths return JSON cleanly instead of a half-streamed file.

Body copy is Ukrainian; the embedded font (Fira Sans, OFL) is shipped in-binary so deployment has no font-cache dependency.

---

## Responsibility map

Legacy-shaped read view. Since the process-catalog rework it is **computed
from the live `process_catalog` collection** (owner labels resolve to the
linked 1C position's current name, the glossary to the position's current
holder); while the catalog is empty it falls back to the frozen `process_map`
document, so the URLs and response shape below are unchanged. The legacy
`GET /seed/process-map` alias was removed with the rework (no consumers).

### `GET /responsibility-map`
Full map. Top-level shape:
```json
{
  "macros": { "<name>": { "owner": "CPO", "processes": [{ "name": "...", "owner": "CPO", "ownerRaw": "CPO + CFO", "secondary": "CFO", "flags": ["multi_owner"] }] } },
  "roles": ["CEO", "COO", "CPO", ...],
  "glossary": [...],
  "situations": [{ "scenario": "...", "owner": "CPO", "process": "..." }],
  "greyZones": [{ "title": "...", "description": "..." }],
  "notionRoot": "...",
  "driveRoot": "..."
}
```
404 `not_found` when the seed hasn't run.

### `GET /responsibility-map/macros/{macro}`
One macro plus the situations and grey-zones that mention any of its processes (so the consumer doesn't have to download and filter the whole map).
```json
{
  "name": "Product management",
  "owner": "CPO",
  "processes": [...],
  "situations": [...],
  "greyZones": [...]
}
```
The `{macro}` segment is the literal macro name, URL-encoded. 404 `not_found` when the seed is missing or the macro name isn't in the map.

---

## Process catalog

The live macro → process → subprocess hierarchy, one document per node in
`process_catalog`. Sourced from the company's process-catalog sheet (via the
import wizard) or maintained by hand. Owners are 1C position references:
`{ "raw": "<what the sheet said>", "unitId": "<org_units id or empty>" }` —
an empty `unitId` means the owner is "unlinked" (renders red in the UI,
fixable later). Reads are open to any authenticated user; writes require
system admin or chief.

**Shared processes and subprocesses.** Process and subprocess identity is
the normalized name alone — the same process may belong to several macros
and the same subprocess to several processes. The primary parent sits in
`parentId`, the rest in `extraParentIds[]`; only macros have no parent.

**Who writes.** Every catalog and matrix write below and all four import
endpoints are behind `httpx.RequireMatrixEditor`: a system admin, or a holder
of the **matrix_editor** grant (`users.matrix_editor`, JWT claim `me`;
behind `httpx.CurrentGrants` the stored grant overrides the claim, so a switch
applies to the person's next request). Anyone else gets 403 `forbidden`
("matrix editor grant required"). `PATCH /users/{id}` accepts
`matrixEditor: bool` (admin). The grant hands out `replace` mode too — rows
the sheet no longer has are deleted — so it is given by name. The document
portal's admin routes (`/documents/import`, `fetch-preview`, `parse-preview`,
`link-inventory`) stay admin-only.

### `GET /responsibility/catalog` — any authenticated user
`{ "nodes": [{ id, kind, parentId, extraParentIds?, name, owner: {raw, unitId}, order, source, createdAt, updatedAt, updatedBy }] }` in sheet order. `kind` ∈ `macro | process | subprocess`; `parentId` is empty for macros.

### `POST /responsibility/catalog` — matrix editor
Request: `{ kind, parentId?, name, owner: {raw, unitId}, order? }`.
`parentId` is optional for every kind — the processes-page table tab creates nodes unattached; hierarchy is assigned on the tree tab via `PATCH parentIds`. A duplicate name within the kind is always **409 `duplicate_name`** (identity is the normalized name — one node per name, shared across parents).
Errors: 422 `name_required` / `invalid_kind` / `invalid_parent` (a non-empty parent must exist and respect the macro → process → subprocess chain), 409 `duplicate_name`.

### `PATCH /responsibility/catalog/{id}` — matrix editor
Any of `{ name, owner, order, parentIds }`. A rename propagates into the denormalized names on matrix rows. `parentIds` (processes and subprocesses) replaces the parent set — first id becomes the primary; every id must be an existing node one level up. An **empty list detaches the node entirely** (it stays in the catalog, listed under "unattached" in the tree). Errors: 404 `not_found`, 422 `name_required` / `kind_immutable` / `invalid_parent`, 409 `duplicate_name`.

### `DELETE /responsibility/catalog/{id}` — matrix editor
204 on success. 409 `has_children` (delete bottom-up; `details.children` carries the count — shared nodes count for every parent they belong to). Matrix rows referencing the node are **unlinked, not deleted** — their ids clear, their display names stay.

## Responsibility matrix

Task-level rows of the responsibility-matrix sheet in `responsibility_rows`:
which **roles** (1C positions) do each task inside a process/subprocess, plus
tool/regulation/flowchart links. **Each row carries exactly one
process/subprocess pair** — a task performed in several processes is several
rows sharing the subprocess and task (see the batch create below) — and
**one task is one row whatever the number of roles**: `position` is the main
role `{raw, unitId}`, `extraPositions[]` the others. The matrix holds roles
only: who does a task is `autoEmployees[]`, derived from 1C on every read, so
hiring and leaving change nothing here. Process and subprocess references are
catalog node ids with denormalized names that survive unlinking. A row with a
raw process, subprocess or position whose id is empty is "unlinked" —
imported text that didn't match, still awaiting a fix. A row without any
position is a plain-text task with nobody responsible, not unlinked. The old
`employee` / `extraEmployees[]` (the sheet's named worker) are no longer
written or read as responsibility; the API unsets them on boot
(`mongox.MigrateMatrixWorkers`; `cmd/migrate -migrate-matrix-roles -dry-run`
counts what is left).

`tools[]` / `regulations[]` entries are free strings in one of three shapes:
a markdown-style pair `[Title](https://…)` (XLSX import of a titled cell
whose URL rides on the cell-level hyperlink), a bare URL, or plain text
("1C, Notion"). The UI splits the markdown shape back into label + link.
`flowchartUrl` is a URL — the XLSX import prefers the cell's hyperlink
target over its display text.

### `GET /responsibility/matrix?processId=&unlinked=1&vacant=1` — any authenticated user
`{ "rows": [{ id, processId, processName, subprocessId, subprocessName, task, position, extraPositions[], autoEmployees[], tools[], regulations[], flowchartUrl, order, source, createdAt, updatedAt, updatedBy }] }`. `unlinked=1` returns only rows with at least one unresolved reference; `vacant=1` ("No holder") only rows with a matched position that nobody holds.

`autoEmployees[]` (`[{name, email}]`) is **derived at read time, never
stored**: the active users holding one of the row's linked positions (main
or extra, `Совместитель` included), each person once, in position order. It is
who is responsible for the task. Empty on a row with a matched position =
a vacancy; Create/Patch responses carry it too.

### `POST /responsibility/matrix` — matrix editor
Request: `{ processId?, processName?, subprocessId?, subprocessName?, task, position?, extraPositions?, tools?, regulations?, flowchartUrl?, order? }`. `extraPositions` drops empty entries and repeats of the main position or of each other. When `processId`/`subprocessId` are given they must name real catalog nodes (names are then taken from the nodes); bare names create an unlinked row. Errors: 422 `task_required` / `unknown_node`.

### `POST /responsibility/matrix/batch` — matrix editor
One subprocess performed in several processes → one row per process, sharing the task and every other field. Request:
```json
{ "subprocessId": "PC…",
  "processes": [ { "processId": "PC…", "position": { "unitId": "…" } }, { "processId": "PC…" } ],
  "task": "…", "position": {}, "extraPositions": [], "tools": [], "regulations": [], "flowchartUrl": "", "order": 0 }
```
→ 201 `{ "rows": [<row>, …] }` (with `autoEmployees` enriched). A per-entry `position` overrides the request-level shared one for that record; duplicate `processId`s collapse to one row. This is a manual dropdown path: the subprocess must exist and **every process must already carry the subprocess in the tree** (attach it on the processes page first). Errors: 422 `task_required` / `process_required` / `unknown_node`.

### `PATCH /responsibility/matrix/{id}` — matrix editor
Partial update, same fields as create; also the "fix unlinked later" path (set `processId` or a `position.unitId` — main or extra — on a red row to link it). `extraPositions` replaces its whole list when present. Changing `processId` clears a linked subprocess unless `subprocessId` is set in the same request. Errors: 404 `not_found`, 422 `task_required` / `unknown_node`.

### `POST /responsibility/matrix/relink` — matrix editor
The fan-out half of the editor's "apply to similar rows?" prompt: after one
row's position was corrected via the dropdown, apply the same pick to every
other row still carrying the previous value, as its main or an extra
position.
Request:
```json
{ "field": "position", "matchId": "", "matchRaw": "Marketer", "newId": "<unit id>", "excludeId": "RR…" }
```
`field` is `position` (the matrix holds roles only). Matching: with `matchId`
set, positions whose current id equals it (the "role moved to another unit" case); with
`matchId` empty, unlinked rows whose `raw` normalizes (import matcher's
`normName`) to `matchRaw` (the "30 red rows with the same sheet text" case).
Every `extraPositions[]` entry is matched and fixed too.
`excludeId` skips the row the per-row patch already fixed. Only the resolved
id is written — raw sheet text stays, same as PATCH. → 200
`{ "updated": <n> }`. Errors: 422 `invalid_field` / `new_id_required` /
`match_required` (both match keys empty would sweep every unlinked row).

### `DELETE /responsibility/matrix/{id}` — matrix editor
204 on success, 404 `not_found`.

All catalog/matrix mutations broadcast the realtime event
`responsibility.changed` with `{ "entity": "catalog" | "matrix" }`.

## Responsibility import (CSV / XLSX)

Stateless preview → commit. Preview parses
and matches, writes nothing; commit receives exactly the rows the user
selected in the wizard, corrections applied. Both entities accept Google
Sheets CSV exports (comma or semicolon, BOM tolerated) and XLSX (first
sheet); format is detected from content, not the filename. Header rows are
found by scanning the top 10 rows; columns are resolved by normalized
substring, so trailing junk columns and reordering don't break parsing.
Merged-region blanks carry the value down. All four endpoints: matrix editor.

Match verdicts per cell: `{ raw, id, label, confidence: exact|fuzzy|ambiguous|none, reason?: no_match|ambiguous|inactive_unit }`.
Positions match against 1C `org_units` (kind=position), process/subprocess
names against the catalog. The matrix sheet's `Працівник` (employee) column is located
but not imported: responsibility is the positions' holders in 1C.

### `POST /responsibility/catalog/import/preview` — multipart `file` (≤ 10 MiB)
`{ "nodes": [{ key, kind, parentKey, name, owner: <match>, existingNodeId? }], "stats": { total, matched, fuzzy, unmatched, existing } }`
Nodes come flattened in hierarchy order; `parentKey` references another preview node (`-1` for macros); `existingNodeId` marks a merge-key hit ("will update").

### `POST /responsibility/catalog/import/commit`
`{ "mode": "replace"|"merge"|"wipe", "nodes": [{ key, kind, parentKey, name, nodeId?, owner: {raw, unitId} }] }` →
`{ inserted, updated, deleted, relinked }`.
Merge key is the normalized name alone for both processes and subprocesses (identity is global — one node shared across parents) and `kind + name` for macros — existing nodes keep their ids, so matrix rows never dangle after a re-import. `nodeId` is the wizard's explicit "merge with existing" pick for a renamed sheet entry: the referenced node keeps its id and takes the sheet's name; processes/subprocesses only — unknown or wrong-kind ids fall back to the merge key, never block. Renames — merge picks included — propagate into the matrix rows' denormalized name columns. A process met under a second macro (or a subprocess under a second process) attaches that parent to `extraParentIds` instead of creating a duplicate node; import only ever *adds* parent memberships (prune them via `PATCH parentIds`). `replace` deletes unselected nodes and unlinks their matrix rows. `wipe` deletes the **entire** catalog first and imports fresh — every node mints a new id, no merge with existing data; all matrix links are cleared in one sweep and healed by the relink pass. Every commit ends with that re-link pass: unlinked matrix rows that now match a catalog name by normalized equality get their ids filled (`relinked` counts them).

### `POST /responsibility/matrix/import/preview` — multipart `file` (≤ 10 MiB)
`{ "rows": [{ key, processes: [<match>], subprocess: <match>, processOwner: <match>, subprocessOwner: <match>, task, position: <match>, extraPositions: [<match>], tools[], regulations[], flowchartUrl, existingRowIds: ["RR…"|""] }], "stats": {…} }`
A sheet row holds **one subprocess** (the cell is never split — commas are part of the name) and any number of processes; the process, owner and `Посада` (position) cells expand as **unique lists** (the first position is `position`, the rest `extraPositions`): a comma splits only when followed by a capitalized (or digit/quoted) item — double quotes, parentheses and brackets protect embedded commas, a lowercase continuation keeps the comma as part of the name, and repeats dedupe. XLSX cell-level hyperlinks are honored: a titled tools/regulations cell with an attached URL becomes one `[Title](https://…)` entry, and `flowchartUrl` takes the hyperlink target over the display text (internal workbook links are ignored). The subprocess matches **globally by name** (identity is the name — commit attaches new processes as extra parents). Owner cells are row-scoped — the first owner applies to every process. `existingRowIds` is index-aligned with `processes` (`""` = new record; a row without a process cell carries one entry for its subprocess-only record); `stats.existing` counts sheet rows with at least one match.

### `POST /responsibility/matrix/import/commit`
```json
{ "mode": "replace"|"merge"|"wipe",
  "createNodes": [{ "key": "n1", "kind": "process", "parentId": "PC…", "parentKey": "", "name": "…", "owner": {"raw":"…","unitId":"…"} }],
  "rows": [{ "processId": "PC…", "processKey": "", "processName": "…",
             "subprocessId": "", "subprocessKey": "", "subprocessName": "…",
             "processOwner": {"raw":"…","unitId":""}, "subprocessOwner": {},
             "task": "…", "position": {"raw":"…","unitId":""},
             "extraPositions": [{"raw":"…","unitId":""}],
             "tools": ["…"], "regulations": ["…"], "flowchartUrl": "…" }] }
```
→ `{ inserted, updated, deleted, nodesCreated, unlinked, folded? }`.
Each commit row is **one record** — the wizard expands a preview row into one commit row per process, all sharing the subprocess, task and the rest. `createNodes` is the auto-create toggle's output — catalog nodes minted for unmatched processes/subprocesses, editable in the preview; rows reference them via `processKey`/`subprocessKey`. A createNode whose name already exists in the catalog reuses the existing node instead of duplicating it (attaching the new parent as an extra). Unknown ids never fail the commit — the row imports unlinked with its names kept (`unlinked` counts such rows). A resolved subprocess paired with a process that doesn't yet carry it keeps the row's pair and **attaches that process as an extra parent** of the subprocess (subprocess identity is global); a row with no process cell inherits the subprocess's primary parent. Row identity across imports is the natural key `norm(process)+norm(subprocess)+norm(task)` (the catalog's placeholder subprocess `[підпроцес не вказано]`, "subprocess not specified", counts as no subprocess), **and one key is one row**: payload records sharing it fold into the first — their positions join its `extraPositions`, links are merged — and `folded` counts the records folded in; in `replace` the old copies of a task then go with every other row not in the payload. Merge updates matches and inserts the rest; replace also deletes rows not in the payload; **wipe** deletes every existing row first and imports fresh (new ids, no merge). Owner columns of the sheet **enrich** catalog nodes whose owner is empty; they never overwrite an owner the catalog already has.

**Chunked commits.** Both commit endpoints accept an optional envelope
`{ "sessionId": "…", "chunk": n, "chunks": total }` (2 ≤ total ≤ 200, chunks
sent sequentially from 1). The server accumulates the batches per
caller+entity+sessionId and applies the combined payload atomically when the
last chunk arrives — `replace` semantics and merge identity see the whole
import at once. Intermediate chunks return `202 { "pending": true,
"received": n }`; the final chunk returns the normal summary. Out-of-order,
mode-flipped or oversized sessions are rejected with 422 `invalid_chunk` /
`too_many_rows` and dropped (restart with a fresh sessionId); unfinished
sessions expire after 15 minutes. `createNodes` may ride on any chunk. The
row cap (20 000 data rows) applies to the accumulated total, and empty sheet
rows don't count against it.

Errors (both preview endpoints): 400 `invalid_form` / `missing_file`, 413 `too_large`, 422 `unsupported_format` / `header_not_found` / `empty_file` / `too_many_rows`. Commit adds 422 `invalid_mode` / `invalid_chunk`; body cap 8 MiB per request. All: 500 `db_error`.

---

## Company documents

The document portal behind `/wiki`: external documents (Notion, Google
Docs/Drive, Miro boards) imported into OpsCore as structured typed-section
content, plus manually pasted/uploaded ones. Every authenticated user reads;
imports and every mutation are admin-or-chief (same bar as the responsibility
import the documents are seeded from). Raw files are never stored — uploads
are parsed into sections; section images land in the `files` collection under
scope `document`.

A document: `{ id ("DC…"), title, icon?, summary?, kind (document|diagram),
lang (uk|en — content-language hint), status (imported|manual|link_only),
source? { url, provider (notion|gdoc|gdrive|gsheet|gslide|miro|other),
normKey, fetchedAt? }, sections[], history[], createdBy, createdAt,
updatedAt, updatedBy? }`. `icon` is a Material Symbols name or an emoji
glyph (e.g. the Notion page icon) — the client renders emoji as text,
everything else through the icon font.

`source.fetchedAt` is **absent** on a document that was never fetched —
`manual` and `link_only` — and its presence is the signal the portal reads to
decide whether a document was imported. It is not a nullable field: it is
either a real timestamp or not there. (It used to be emitted as
`"0001-01-01T00:00:00Z"`, which read as a real date on the client; the tag is
`omitzero` now, and `documents/model_json_test.go` holds the line.)

Section types extend the static wiki union (`h1 h2 p list note callout
example quote`) with `h3` (sub-heading inside an h2 group — markdown `###`
and deeper; the reader folds content by `h2` only) and:

- `image` — `{ fileId, alt? }` (stored form; preview/commit payloads carry a
  transient `src` — remote URL or data-URI — which the commit materialises
  into `fileId`).
- `video` — `{ fileId, alt? }`, rendered as an in-page `<video controls>`.
  Videos are **manual-upload only** (remote fetch of large media at commit
  time is deliberately unsupported): upload the file first (`POST /files`, `scope=document`,
  `scopeRef=<DC id>` — admin/chief, `video/mp4|webm|quicktime`), then
  reference it from the pushed markdown as `![caption](/api/v1/files/{id})`
  (absolute URL also accepted). The materialiser resolves such own-file
  references for images and videos alike, adopting the section type from
  the stored MIME; a remote video URL (`.mp4/.webm/.mov` path) downgrades
  to a `link` section with a warning. Content-replacing writes (import
  re-push, refresh, PATCH sections) sweep only files **no section
  references anymore**, so a referenced manual upload survives re-imports;
  ≤10 videos per document.
- `table` — `{ rows: [[string]], header?: bool }`, rectangular, ≤100×20.
- `link` — `{ url, label? }` external-link row.
- `diagram` — `{ format (miro|mermaid), url?, source?, fileId? }`. Miro
  diagrams carry the external board URL + a fetched preview picture;
  `mermaid` + `source` renders as an actual chart in the reader (the
  markdown parser produces these from ` ```mermaid ` fences).
- `list` additionally carries `checked?: [bool]` (parallel to `items`) —
  a GFM task list where every item is a checkbox parses into a checklist
  and renders with checkbox icons — and `ordered?: bool` — a numbered list
  (markdown `1.`, HTML `<ol>`, Notion `numbered_list_item`) renders with
  `1./2./3.` markers; `checked` takes precedence in the renderer. An
  ordered list also carries `start?: int` when its first number isn't 1
  (markdown `3.` opening a list) — a step list resuming after an
  interleaved screenshot keeps its numbering (rendered via `<ol start>`).
- `code` — `{ lang, text }`: a listing in a named language (`bsl`, `go`,
  `sql`, …; lower case, 1–32 characters, no spaces), rendered with
  highlighting. The markdown parser makes it from a fence that names its
  language (` ```bsl `); a bare fence stays `example`, as documents imported
  before `code` existed already have it, and ` ```mermaid ` stays a diagram.
- `p` carries `strong?: bool` — a fully bold paragraph (markdown `**…**`,
  HTML `<b>/<strong>`, Notion bold annotations on every fragment) keeps
  its lead-in weight after inline flattening (FAQ questions, checklist
  group labels). Partially bold paragraphs stay plain — except a Markdown
  paragraph that opens with a bold run followed by a line break
  (`**2.1. Title**⏎body`): it becomes two paragraphs, the bold title (`strong`)
  and the body, so a review finding's title is not glued onto its text.

The markdown parser also maps GitHub-style admonitions (`> [!NOTE]`,
`> [!TIP]` → info; `> [!IMPORTANT]`, `> [!WARNING]` → warning;
`> [!CAUTION]` → danger) onto toned `callout` sections. Backslash escapes
(`\*`, `\[`, `\#`) are markup and do not reach the text.

**Markdown in and out.** `POST`/`PATCH /documents` take the content as one
Markdown text in `markdown` instead of `sections` (both together → 422
`sections_and_markdown`); `GET /documents/:id?format=markdown` returns it back
as `text/markdown`. Section text is plain, so the output escapes every
character Markdown would read as markup, and Markdown → sections → Markdown →
sections gives the same sections for everything the parser produces
(`documents/markdown_test.go` runs that over `docs/`). What Markdown cannot
hold is written as close as it gets and reads back differently: a `note` card
becomes a blockquote with the title in bold, a table without a header row gets
its first row as the header, a Miro diagram becomes a link to the board, and a
stored image or video is written as `![alt](/api/v1/files/{id})`, which a
later write adopts again without a copy.

`source.normKey` is the canonical match key (`notion:<32hex>`, `gdoc:<id>`,
`miro:<boardId>`, …). Attachment to responsibility-matrix rows is **derived**
by matching normKeys against the URLs stored in `responsibility_rows` —
nothing is persisted.

### `GET /documents`
Metadata list (no `sections`/`history`) of the documents the caller reads (see
«Who reads a document»), title-sorted. Includes `source` so the client can map
matrix URLs onto documents, `projectIds` / `category` of project materials,
`ownerUnitId` / `access`, `rubricId` — the wiki section it is filed under (see
«Wiki sections»; empty: the wiki files the document by its training-register
section, `graph.catalog`, or its type) — and `createdBy`, its author. A
`rubric` string may still come back on a document the rubric migration has not
reached yet (read only; `cmd/migrate -migrate-wiki-rubrics`). Query filters (all optional): `projectId` — documents
bound to that project, `category` — one of `brief | spec | instruction | plan |
notes | review | other` (422 `invalid_category` otherwise), `search` —
case-insensitive substring of the title. `versionIds` on a row — the other
language versions of the same material (see «Language versions»).

**Restricted documents.** `section` (a key of the restricted sections, e.g.
`review`) closes a document to everyone the section is not open to: it is left
out of `GET /documents`, `GET/PATCH/DELETE /documents/:id` and the bind routes
answer 404, its images cannot be read, its realtime events reach the section
only. In the knowledge graph it is a card the graph editors and system admins
see (see «Two layers»); MCP and the bot-guide do not show it to anyone else. Setting `section` (create
or patch) needs the section to be open to the caller (403 `section_forbidden`,
422 `invalid_section` for an unknown key); `""` takes it out. A document of
category `review` goes to the `review` section unless the request says
otherwise. A system admin is not let in by the role — see «Restricted sections».

**Project materials.** A document may be bound to any number of projects
(`projectIds`, indexed) and carry a `category`. A document with no
`projectIds` is an ordinary portal document. Writing: admins do everything; a
project **editor** (`projects.CanEdit`: its responsible, the chief over its
department) writes documents bound to a project they edit — see the endpoints
below.

**Who reads a document.** Outside the sections, `access` decides:

| `access` | Readers (system admins always) |
|---|---|
| absent / `company` | every authenticated user |
| `chiefs` | every chief of any unit (`auth.IsChief`; team leads are not chiefs) |
| `department` | the department of `ownerUnitId` (`auth.InDepartment`) and whoever heads or leads that unit (`auth.ManagesUnit`) |
| `people` | the people in `readers` (lower-case emails, up to 200, each an account that signs in: 422 `unknown_reader` / `too_many_readers`) |
| `project` | the people of its projects: an open project's circle (author, responsible, participants) and the department of its unit; a **closed** project's circle alone — and one closed project decides for the document whatever open project it also serves |

Outside projects the **author** reads the document whatever `access` says
(a section still decides alone). `readers` is kept only under `people`: any
other access clears it. `company` is stored as absent. A project binding alone narrows nothing: a
company document a project cites stays the company's. `ownerUnitId` is the
unit that keeps the document — whoever manages it (its chief, a team lead over
it) edits a project's material it keeps; a document outside projects only its
author and admins edit — and on its own closes nothing. Its images cannot be
read by anyone else, its realtime events reach its readers only (a write that
takes readers away sends them `document.deleted`), and its link sections never
enter the link inventory or the graph. Errors on create/patch/bind: 422
`invalid_access`, 422 `owner_required` (`department` without an owner), 422
`project_required` (`project` without a project, or unbinding its last one),
403 `owner_forbidden` (handing a document to or from a unit the caller does
not manage). A knowledge-graph document closes like any other: `graph_backed`
is gone.

**Language versions.** One material in several languages is several documents,
each with its own text, title, access and history, linked by a key that never
leaves the server (`documents.lang_group`). `lang` is one of `uk | en | pl | cs
| de | ru` (422 `invalid_lang` on create, patch and import); a material has one
document per language. `GET /documents` names on each row the other versions
**the caller reads** and the same answer holds, as `versionIds`: a version
closed to them is not mentioned, and its card, if it shows, names none. When
the text of the Ukrainian version changes, the others are marked as possibly out
of date: their rows carry `translationStaleSince`, the time of the first change
they have not caught up with, and only for a caller who reads the Ukrainian
version too. A title, summary, access or an import of the same text marks
nothing. The mark goes with a change of the translation's own text or with
`POST /documents/:id/translation-confirmed`. No other REST answer carries
versions or marks, and `document.created` / `document.updated`
don't either. The link is not part of the graph card: the knowledge graph, its
export and the training register see separate documents, as before.

**Two layers: the card and the content** (G107). Every document is in the
knowledge graph as its **card** — id, title, icon, kind, status, owner unit,
access level, the graph card, its links to tasks, positions, processes and
other documents. The **content** — sections, `summary`, `source.url`,
`readers`, history, images — goes only to whoever the read rule above admits.
A document with `access` `chiefs`, `department` or `people`, outside the
sections, shows its card to everyone: `GET /documents` lists it, and
`GET /documents/:id` answers 200 with the card and `contentRestricted: true`
(no `sections`, `summary`, `history`, `readers`; `source` keeps `provider` and
`normKey`, never `url`); `?format=markdown` answers 403 `content_restricted`.
A section's document and a project's material keep the card hidden too —
404 to everyone else, as before. Every content read of a document that is not
open to the whole company — the portal, `get_material`, `get_document_content`
(MCP and the bot-guide) — is journaled in `document_reads` (who, what, when,
through which channel; kept a year): `GET /documents/:id/reads` for whoever
edits it, `GET /admin/document-reads` for system admins.

### `GET /documents/:id/reads`
Who read a closed document's content, newest first (up to 200):
`[{ "id": "RD…", "docId", "title", "access", "section", "by": "email", "via": "web | mcp | guide", "at" }]`.
For whoever edits the document (403 `forbidden` otherwise; 404 when the
caller does not read it). A document open to the whole company is not
journaled.

### `GET /admin/document-reads`
The whole read journal, system admins only, newest first. `?doc=` (document
id) and `?by=` (email) narrow it, `?limit=` caps it (default 200, at most 1000).
Same rows as above.

### `GET /documents/search`
Full-text search over the documents' **content** — the text of their sections
(headings, paragraphs, list items, note and callout text, table rows, code,
link labels; not pictures, video or a diagram's source). `?q=` is matched
after normalising both sides the way the wiki's own search does: lower case,
no apostrophes (`’ ʼ ' \``), Cyrillic yo as ye, no emoji, single spaces. A document
is a hit when its content holds **every word** of `q` as a substring, so a
stem finds its forms (`regulation` → `regulations`); there is no stemming beyond
that. Best first: the whole phrase ahead of scattered words, the phrase in a
heading ahead of the body, more occurrences ahead of fewer, then title.

```json
[{ "id": "DC…", "snippet": "…Term for invoice approval — three working days…", "marks": [[10, 26]] }]
```

`snippet` is a passage of one block of the document (a paragraph, an item, a
table row with cells joined by ` · `): the block that holds the whole phrase,
else the one holding most of its words, starting at most about 40 characters
before the match and running about 180, cut on word boundaries with `…` where
it was cut, emoji removed. `marks` are
the `[start, end)` ranges of every matched word and phrase in `snippet`, in
**UTF-16 code units** (what a browser string slices by), sorted and merged.
At most 50 hits. Documents without content (link-only entries) never match;
the metadata — title, aliases, summary — is the client's own search over
`GET /documents`.

**Only documents the caller reads come back.** The index is in memory and
holds every document with content, closed ones included; each hit is checked
against the caller's read rule (see «Who reads a document») on the document's
access **as stored now**, not as it was when the index was built — a document
closed a moment ago is already gone, and a snippet only ever comes from a
document the caller may open. The index is built on start, rebuilt about two
seconds after any document write and every five minutes as a safety net.
Errors: 422 `invalid_query` (`q` under 3 or over 200 characters once
normalised), 503 `search_unavailable` (the index has not been built yet).

### `GET /documents/:id`
Full document. `?format=markdown` — the content as Markdown
(`text/markdown; charset=utf-8`, sections only: title and metadata stay in
the JSON); `?format=` anything but `json`/`markdown` → 400 `invalid_format`.

### `GET /documents/link-inventory` — admin
Scans `responsibility_rows` (`tools[]`, `regulations[]`, `flowchart_url`) AND
the link sections inside stored documents (the "related pages" lists) for
unique URLs. Returns `{ links: [{ url, title, provider, normKey, fetchable,
references: [{ rowId?, task?, processName?, field, docId?, docTitle? }],
document?: { id, title, status, fetchedAt } }] }`, sorted by reference count.
`field` is `tools | regulations | flowchart` for matrix refs (with
`rowId`/`task`/`processName`) or `document` for refs coming from another
document's link sections (with `docId`/`docTitle`; one ref per referencing
document, self-links skipped). `document` is joined by `source.normKey`.

### `POST /documents/fetch-preview` — admin
Body `{ url }`. Stateless dry run: fetches and parses the source, stores
nothing, image `src`s stay remote. Returns `{ provider, normKey, title,
kind, sections, warnings, raw }` — `raw` is the pre-conversion source
(Notion block JSON, exported HTML, Miro board JSON, extracted text; capped
at 200 KB) that the wizard shows next to the parsed sections so conversion
losses are visible and reportable. Providers: Notion (blocks API via the
`notion_import.token` integration), Google Docs (public HTML export), Drive
files (public download, routed by format), Miro (board metadata + preview
picture via `miro.token`; boards without a picture add a `no_preview`
warning — the wizard offers a screenshot upload instead). Errors: 422
`invalid_url` / `unsupported_provider` / `not_public`, 503
`notion_not_configured` / `miro_not_configured`, 415 `unsupported_format`,
502 `fetch_failed`.

### `POST /documents/parse-preview` — admin, multipart
`file` field, ≤20 MiB. Parses DOCX / PDF (best-effort, always a
`pdf_best_effort` warning) / Markdown / TXT / HTML into sections. The
wizard's paste path posts pasted text as a `.md` part. Returns the same
shape as fetch-preview (`raw` = the text verbatim, DOCX's `document.xml`,
or the PDF's extracted text). Errors: 400 `invalid_form` / `missing_file` /
`empty_file`, 413 `too_large`, 415 `unsupported_format`, 422 `parse_failed`.

### `POST /documents/markdown-preview` — any authenticated user
Body `{ markdown }`. The sections a Markdown text would be saved as — the
material editor's preview, for the project editors `parse-preview` is closed
to. Stores and reads nothing; image `src`s stay as written. Returns the
preview shape (`{ title: "", kind: "document", sections, warnings }`, both
arrays never null). Errors: 400 `invalid_body` (unknown fields included), 422
`parse_failed`.

### `POST /documents` — admin, project editor, unit manager or wiki editor
Commit: `{ title, icon?, summary?, kind?, lang?, status?, sourceUrl?,
sections | markdown, projectIds?, category?, ownerUnitId?, access?, readers?, rubricId? }` —
a document filed into a wiki section with no `access` of its own takes the
section's default (`access`, `ownerUnitId`, `readers`); then
`markdown` is parsed into sections (its warnings join the response's).
`access` defaults to `project` with `projectIds`, else to `department` with
`ownerUnitId`, else the company. A non-admin must send `projectIds` (every one
a project they can edit), an `ownerUnitId` they manage or a `rubricId` of a
wiki section of their own (holding the `wiki_editor` grant), `status`
`manual`, kind `document` and no `sourceUrl`; outside projects they also cannot
set a `section` (403 `section_forbidden`). Unknown project → 422
`unknown_project`, not editable → 403 `forbidden`; unknown section → 422
`unknown_rubric`, someone else's (or no grant) → 403 `rubric_forbidden`. Defaults: `kind=document`, `lang=uk`, `status=manual`.
`imported`/`link_only` require `sourceUrl`. Transient image `src`s are
downloaded/decoded and stored (per-image failures downgrade with a warning,
never fail the commit). A `sourceUrl` whose normKey already has a document
returns 409 `duplicate_source` with `{ id, title }` in details (uniqueness is
enforced under a per-key mutex). Returns 201 `{ document, warnings }`.
Broadcasts `document.created`. Body cap 20 MiB. Errors: 400 `invalid_body` /
`missing_title`, 422 `invalid_status` / `invalid_sections` / `invalid_url` /
`sections_and_markdown`, 409 `duplicate_source`, and the access errors above.

### `POST /documents/import` — admin
Agent push path: an external agent that has its own access to the source
(e.g. Claude with a Notion connector) fetches the page content itself and
pushes it here as raw text; the server parses it with the same pipeline as
the wizard, so pushed documents are indistinguishable from fetched ones.
Body: `{ sourceUrl, content, format? (markdown|html, default markdown),
title?, icon?, summary?, kind?, lang?, dryRun? }`. No `status` field —
pushed documents are always `imported`. `title` falls back to the content's
first `h1`. Body cap 20 MiB.

Upserts by `sourceUrl`'s normKey (under the same per-key mutex as the
wizard commit): no existing document → creates one (201 `{ created: true,
document, warnings }`, broadcasts `document.created`); normKey already
registered → replaces the existing document's content in place, keeping its
id, matrix attachment, `createdBy/At` and history (append-only `imported`
entry), re-storing images and bumping `source.fetchedAt` (200 `{ created:
false, document, warnings }`, broadcasts `document.updated`). On update,
`icon`/`summary`/`kind`/`lang` are overwritten only when supplied, so
hand-curated metadata survives a re-push.

Markdown paragraphs or list items that are **exactly one link** parse into
`link` sections (URLs survive; everything else flattens links to text). The
reader resolves `link` sections whose URL matches another imported document
onto the in-app copy — so cross-references between pushed pages become
in-portal navigation once both sides are imported.

`dryRun: true` parses and validates without saving (image `src`s stay
remote): 200 `{ dryRun: true, provider, normKey, action (create|update),
existingId?, title, kind, sections, warnings }`. The agent workflow is
dry-run → inspect `warnings` for parser losses → re-post with `dryRun:
false`. Push promptly after fetching — Notion's signed image URLs expire
(~1h); expired ones degrade to a `link` section with an `image … dropped`
warning, never failing the import.

Errors: 400 `invalid_body` / `missing_content` / `missing_title`, 422
`invalid_url` / `invalid_format` / `invalid_status` (bad kind) /
`parse_failed` / `invalid_sections`.

### `PATCH /documents/:id` — admin; a project's material: editor of one of its projects or manager of its owner unit; any other document: its author
Partial: any of the create fields. Outside projects nobody edits what they did
not write, whatever unit keeps it (403 `forbidden`). `rubricId` moves it to
another wiki section — a non-admin only into a section of their own (403
`rubric_forbidden`), and never leaves a document outside projects with no unit
and no section (403 `forbidden`); outside projects a non-admin cannot set a
`section` (403 `section_forbidden`). `ownerUnitId` (`""` for none) and `access`
change who keeps and who reads it. `projectIds` replaces the binding; a
non-admin adds and removes only projects they can edit (the others stay bound
even if left out of the list) and cannot change `kind`, `status` or `sourceUrl` (403). `markdown` replaces the
content like `sections` does (never both). Replacing `sections` re-materialises
transient images and sweeps stored images no section references anymore.
Status changes append `status_changed` history, other edits `edited`.
`lang` of a document that has language versions changes only through
`PUT /documents/:id/versions` (409 `lang_linked`).
`{ status: "link_only" }` is the "revert to a plain link" path the reader's
admin action uses — content stays stored and comes back when the status is
switched again. Returns `{ document, warnings }`; broadcasts
`document.updated`.

### `PUT /documents/:id/versions` — whoever edits every version
`{ versions: [{ id, lang }] }` — the complete set of the material's language
versions, the document itself included; fewer than two dissolve it. Texts,
titles, access and `updatedAt` don't change; each document that changed gets a
`versions_changed` history row. Returns `{ versions: [{ id, title, lang }] }`,
the main version first. Needs the right to edit every document of the set and
every current version, those leaving included (403 `versions_forbidden`,
without saying which). 422 `invalid_lang`, `lang_taken` (two documents of one
language, or one named twice), `self_missing`, `unknown_version` (`{ id }`:
gone, or not the caller's to read), 409 `already_linked` (`{ id }`: a version
of another material). Broadcasts `document.versions` with no payload — load the
list again; the same goes out when a version's readers or the marks of
possibly outdated translations change. A document that joins, leaves or changes
its language starts without a mark.

### `POST /documents/:id/translation-confirmed` — whoever edits the translation
The editor's word that the translation matches the Ukrainian text: removes the
mark and adds a `translation_confirmed` history row. 204; 403 `forbidden`; 404
for whoever does not read the document; 409 `not_stale` when the caller is shown
no mark. Broadcasts `document.versions`.

### `POST /documents/:id/projects` — project editor
`{ projectId }` binds the document to a project the caller can edit (admins:
any existing one); binding twice is a no-op. A non-admin also needs a claim on
the document: its author, or whoever edits it already (else 403) — binding is how a document becomes a project's to edit. Appends `linked` history,
broadcasts `document.updated`, returns `{ document }`. 404 / 403 `forbidden` /
422 `unknown_project`.

### `DELETE /documents/:id/projects/:projectId` — project editor
Unbinds the document from a project the caller can edit; a project that no
longer exists can always be dropped. Appends `unlinked`. A `project` document
keeps at least one project that exists (422 `project_required`). Deleting a project
unbinds its documents (the documents stay, a `project` document left with none
is then read by admins alone), like tasks.

### `DELETE /documents/:id` — admin or its author
An author who is not an admin may delete a project's material only while every
project it is bound to is one they can edit; any other document, while it has
no knowledge-graph card; otherwise 403. A unit's manager no longer deletes
what they did not write.
Deletes the document and cascades its scope=document files. 204.
Broadcasts `document.deleted`.

Realtime events carry the document **meta** (no sections): `document.created`,
`document.updated`, `document.deleted` (`{ id }`); `document.versions` is a bare
hint without a payload.

## Wiki sections

The wiki's shelves are sections of their own (`wiki_rubrics`), two levels deep:
a section, and subsections under it. A document points at one by `rubricId`.
Not to be confused with the restricted sections of OpsCore — a wiki section
closes nothing. `Rubric`: `{ id ("WR…"), title, parentId?, order, createdBy,
createdAt, updatedAt, updatedBy? }`; siblings sort by `order`, then title.

Who writes: a system admin anything; a holder of the **`wiki_editor`** grant
(`users.wiki_editor`, set by an admin, read from the record on every request —
a post never gives it) a top-level section, and subsections, renames, sorting,
moves and deletes only of sections they created; they file documents only into
their own sections. Everyone else reads.

### `GET /wiki/rubrics` — any authenticated user
The whole tree, flat.

### `POST /wiki/rubrics` — admin or wiki editor
`{ title, parentId? }`. 201 with the rubric. Errors: 400 `missing_title`, 422
`invalid_rubric` (over 120 characters), 422 `unknown_rubric` (parent), 422
`rubric_too_deep` (under a subsection), 409 `duplicate_rubric` (a sibling of the
same name — case, spacing, apostrophes aside), 403 `forbidden`.

### `PATCH /wiki/rubrics/:id` — admin or its author with the grant
`{ title?, order?, parentId? }` — rename, sort (any finite number; the client
sends one between the two neighbours), move (`""` to the top; a section with
subsections stays on top, 422 `rubric_too_deep`; an editor only under a section
of their own). Errors as on create, plus 404, 422 `invalid_order`.

### `DELETE /wiki/rubrics/:id` — admin or its author with the grant
Only an empty section: no subsections, no documents — closed ones counted too.
409 `rubric_not_empty` with `{ subsections, documents }`. 204.

Realtime: `wiki_rubric.created` / `wiki_rubric.updated` (the rubric),
`wiki_rubric.deleted` (`{ id }`), to everyone.

A section's **default access** — `PATCH /wiki/rubrics/:id { access?,
ownerUnitId?, readers? }`, any level but `project` (422 `invalid_access`), a
department one with a unit the caller manages (403 `owner_forbidden`, 422
`owner_required`) — is what a new document filed there starts with. It closes
nothing itself, and changing it touches no document already in the section.

### `GET /documents/:id/audience` — whoever edits the document
Who reads it and who edits it, as the tasks' "who sees" list: `{ entries: [{
kind: everyone | allChiefs | unit | unitChiefs | companyHeads | person | admins | section,
right: read | manage, email?, name?, roles? (creator, reader, project,
projectLead), unitId?, unitName?, chiefName?, section? }] }`. 404 to whoever
does not read it, 403 to a reader who does not edit it. The list and the read
rule are held equal by `documents/audience_test.go`.

### `POST /documents/audience` — any authenticated user
The same list for a choice not saved: `{ id?, access, ownerUnitId?, readers?,
projectIds?, section? }`. Without `id` the caller is the author; with `id`
(a document the caller edits, else 403) its author and — when `projectIds` is
absent — its projects. A project's people are listed only for projects the
caller edits.

### `GET` / `PUT /users/:id/wiki-editor` — system admin
`{ granted, grantedBy?, grantedAt? }`; `PUT { granted }` switches the grant and
records who and when. 400 `granted_required`, 404.

**Migration.** `go run ./cmd/migrate -migrate-wiki-rubrics -owner <admin email>
[-dry-run]` turns the free-text `documents.rubric` shelves into top-level
sections owned by that admin (one per name, the way the catalog folded
spellings; an existing top-level section of the name is reused), files the
documents and unsets `rubric`. Idempotent.

---

## Review screen

Review reports from the 1C configuration repository (`bsl-review`) are portal documents of category
`review` — which puts them in the `review` section unless the request says
otherwise. Both routes sit behind `sections.Require(review)` (403
`section_forbidden` outside it) and read only reports the caller may read.

### `GET /reviews`
`ReviewSummary[]`, most recently updated first: the document meta plus
`counts: { bug, risk, quality, other }` — the report's findings by severity.
Filters: `projectId`, `search` (title substring).

### `GET /reviews/:id`
`{ document, outline }` — the document (no `history`) and its table of
contents: `outline.items[]` of `{ index, anchor, kind: heading|finding, level?,
text, mark? }` and `outline.counts`. Anything that is not a review report the
caller may read → 404.

The outline is derived on every read (`documents.BuildReviewOutline`), nothing
is stored:

- **Headings** h1–h3 → anchor `s-<slug>` (lower case, letters and digits kept —
  Cyrillic included — anything else a hyphen, at most 48 characters). `text`
  is the heading without the glyph it opens with.
- **Findings** — a paragraph opening with a number, `2.1. …` / `12. …` →
  anchor `f-2-1` / `f-12`; `text` is the paragraph, clipped to 160 characters.
  A report should number its findings through the whole report: the anchor is
  what keeps a task's link on its finding when the report is uploaded again.
- A repeated anchor gets the next free `-2`, `-3`, … in order of appearance
  (never one another section already holds). A finding number has at most five
  parts; a deeper one is not a finding.
- **Marks** — the emoji a heading opens with, as in the skill's report format:
  🔴 `bug`, 🟠 `risk`, 🟡 `quality` grade the findings beneath them (up to the
  next heading of the same or a higher level); 📐 `metadata`, ✅ `clean`, ❓
  `check` name reference parts and grade nothing. A finding under no grading
  heading counts as `other`.

A task points at a finding through `wikiLinks: ["doc:<id>#f-2-1"]`, and
`GET /tasks?wiki_doc=<id>` lists the tasks of a report as far as the caller may
see them.

---

## Workstations: cleanup runs (`security`)

The workspace cleanup script on the office PCs (the server configuration repository,
`projects/security/workspace-cleanup`) reports every run; OpsCore keeps the
PCs and their runs and checks daily for the runs that did not happen.

Storage: `workstations` — one record per PC, `_id` = the computer name in
upper case, created by its first report: `active` (false = retired: no
flags, no notice, reports still accepted), `expected_mode` (`Clean` by
default), `note`. `workstation_events` — a PC's event log, every event
`{ type, workstation (→ workstations._id), at, received_at }`; a run is
`type: "cleanup_run"`, `_id` = `cleanup_run|<PC>|<runId>`, `at` = its start.

### `POST /integrations/workstations/cleanup-runs` — the script, `X-API-Key`

Outside JWT; the key is the workstation key (see
`POST /admin/settings/workstation-key`), optional source allowlist
`workstations.allow_cidrs`. Rate limit 50 rps / burst 500 per address — a PC
back from being offline flushes up to 50 reports in a row, and the office is
one address. One report per request, ≤ 16 KiB:

```json
{"runId":"b526907f","computer":"WIN-PC00000001","user":"SYSTEM","scope":"AllProfiles",
 "mode":"DryRun","trigger":"Manual","startedAt":"2026-12-04T12:25:55.2215392Z",
 "finishedAt":"2026-12-04T12:25:56.9987099Z","bootTime":"2026-11-17T06:02:48.5000000Z",
 "profiles":12,"deleted":0,"wouldDelete":2875,"errors":0,"skipped":0,
 "bytes":24218645710,"scriptVersion":"2026-12-04","osVersion":"10.0.17763.0"}
```

`runId` 1–64 of `[A-Za-z0-9_-]`, unique per PC; `computer` ≤ 64 (stored
upper case); `mode` `DryRun|Clean`; `trigger` `Scheduled|Startup|Logoff|Manual`;
`scope` `AllProfiles|CurrentUser` or absent; `user` `SYSTEM` or
`DOMAIN\name`; times RFC 3339, `finishedAt` not before `startedAt`,
`bootTime` may be `null`; counters ≥ 0, absent = 0. Unknown fields are
ignored. Answers:

| Status | Body | The script |
|---|---|---|
| 201 | `{ "status": "created", "runId" }` | drops it from the outbox |
| 200 | `{ "status": "duplicate", "runId" }` — this PC already reported this `runId`; nothing changes | drops it |
| 400 `invalid_json` · 413 `too_large` · 422 `validation` (`details.field`) | | drops it — a retry won't fix it |
| 401 `invalid_api_key` · 503 `onec_disabled` (no key set) · 429 · 5xx | | keeps it, retries next run |

### `GET /security/workstations` — the `security` section

`{ workstations: Status[], check: { silentWorkdays, lastRunAt?, findings? }, canEdit }`.
`Status` = the record plus `lastRun`, `lastByTrigger` (trigger → its latest
run), `lastReportAt`, `runs30d`, `errors30d` and `flags` — computed on every
read, never stored:

| `code` | When (active PCs only) |
|---|---|
| `silent` (`workdays`) | no run started since the start of the N-th working day back (`workstations.silent_workdays`, 2; working days `time_report.work_days`) |
| `missed_scheduled` (`days`, `YYYY-MM-DD`) | over the last 14 days, a day the PC started (a `Startup` run or a run's `bootTime` in it) with no `Scheduled` run from that day's start to 3 h after the next start (the task catches up a missed run at start); each `Scheduled` run answers for one day; a day with no start after it yet is not decided |
| `dry_run` | the last run is `DryRun`, the PC expects `Clean` |
| `errors` (`errors`) | the last run had errors |

Days are in `time_zone`.

### `GET /security/workstations/{computer}?limit=` · `PATCH /security/workstations/{computer}`

`GET` → `{ workstation: Status, runs: Run[], canEdit }`, runs newest first
(limit default 200, ≤ 1000); 404 `not_found`. `PATCH` — system admins only
(403 `forbidden` for the section's other readers): `{ active?, expectedMode?
("Clean"|"DryRun"), note? (≤ 500) }` → `{ workstation }`; 422 `validation`.

### The daily check

On a working day from `workstations.check_at` (09:00, `time_zone`), once a
day (`workstation_check`, survives a restart), one notice of type
`workstation_cleanup` through `notices` — inbox + Telegram for the people set
on `/admin/integrations/notices`, nobody by default; dedup key
`workstation_cleanup:<day>`. A line per active PC with something: silence and
`DryRun` instead of `Clean` while they last, days without the daily run and
runs with errors that came to light since the previous check. Nothing to say
→ no notice.

---

## 1C audit (`onec_audit`)

The 1C audit agent's working record: the configuration objects it audits, a
report per stage, the checks it proposes and the verdicts it reaches, its
runs. The agent is an OpsCore account (role `agent`) that writes through the
MCP `audit_*` tools; the owner reads and decides on the `/onec-audit` screen.
Every route sits behind `sections.Require(onec_audit)` (403
`section_forbidden`) — the agent's account too gets in only by the rule.

**No names.** Records hold 1C references only as `Type.Name:UUID` (types
`Catalog`, `Document`, `ChartOfAccounts`, `ChartOfCharacteristicTypes`,
`ChartOfCalculationTypes`, `ExchangePlan`, `BusinessProcess`, `Task`) and
people as `User:UUID`. The web asks `POST /onec-audit/resolve` for names;
nothing the agent reads goes through it, and MCP answers carry neither names
nor emails (authors are a role, `agent` / `owner`). The owner's comments are
read by the agent as written.

**Life of an object.** `queued` → `studying` (first report) → `plan_review`
(checks proposed) → `checking` (no proposed check left undecided) →
`conclusions_review` (stage 6 written, every approved check has a verdict) →
`accepted`; a return sends it back to `checking`. The owner may take an
object off the queue from any status but `accepted` → `dropped` (with
`drop: { reason, by, at, from }`) and put it back, to `from`. A dropped object
keeps its reports, checks and runs; the agent is not sent to it, MCP
`audit_queue` does not list it, and it takes no report. Stages that take a report:
0 make-up, 1 intent, 2 fact, 3 failures, 4 plan, 6 conclusions (5 is the
checks). Reports are versioned per stage, never overwritten.

**Owner-only** (403 `owner_only` for an agent's account): `PATCH` an object,
drop and restore, check decisions and comments, acceptance. **Agent-only** (403 `agent_only`
for a person): reports, proposing checks, verdicts, runs — whoever accepts
the conclusions is never who wrote them. Enqueueing is open to both.

**An agent's account never gets people back**, however it calls (MCP or a
plain token): every `by` / `…By` field is dropped from its answers, and
`/resolve` refuses it (403 `agent_forbidden`). Roles (`byRole`) stay.

Errors: 400 `invalid_args`, 404 `not_found`, 403 `owner_only` / `agent_only`, 409
`checks_pending` (stage 6 while an approved check has no verdict),
`bad_status` (the move doesn't apply in the object's state),
`state_changed` (a concurrent write won — read again), 500 `db_error`.
Every change broadcasts `onec_audit.changed {id}` (an id only); a plan
proposed and conclusions written notify the people the section's rule names
one by one (inbox `onec_audit_plan` / `onec_audit_conclusions` + Telegram).

### `GET /onec-audit/objects`
`{ objects: QueueRow[], next }`. Objects waiting for the owner first, then by
`priority` (1–99, lower first, default 50), creation time, key. A row is the
object plus `checks: { proposed?, approved?, rejected?, done? }`. `next` is the
step the agent takes next, dropped objects passed over (they are listed last):
`{ kind: check | stage6 | stage0…stage4 | idle,
objectId?, object?, checkId? }` — an approved check first (owner priority,
then the agent's, then number), then conclusions of an object in `checking`,
then the next missing stage of one being studied, then a queued object.

### `POST /onec-audit/objects`
`{ type, name, reason?, fromObject?, priority? }` → 201 `{ object, created:
true, dropped: false }`, or 200 with `created: false` and the object already
stored under that key (`Type.Name`). A dropped one is answered as it is with
`dropped: true` and stays dropped — enqueueing never brings it back, for the
agent or the owner. A new object's `type` is one of the kinds that hold data:
`Document`, `Catalog`, `InformationRegister`, `AccumulationRegister`,
`ChartOfCharacteristicTypes`, `BusinessProcess`, `Task`, `DataProcessor`
(rule 6 of the `/audit` skill); anything else (`DocumentJournal`,
`CommonModule`, `Report`, …) is 400 `invalid_args`. Origin is `found` when
the agent adds it or `fromObject` is given, else `owner`.

### `POST /onec-audit/objects/{id}/drop` · `POST /onec-audit/objects/{id}/restore` — owner
Drop: `{ reason }` (required, at most 5000 bytes) → `{ object }` with status
`dropped`; 409 `bad_status` on an object already dropped or accepted.
Restore: no body → `{ object }` back in the status it was dropped from;
409 `bad_status` on one that is not dropped.

### `GET /onec-audit/objects/{id}` · `PATCH /onec-audit/objects/{id}`
`{id}` is `AO…` or the key `Type.Name`. GET → `{ object, reports, versions,
checks, runs }`: the latest report of each stage with its text, every version
without text, all checks with comments, the last 50 runs. PATCH (owner) `{
priority?, taskIds? }` → `{ object }`.

### `GET /onec-audit/objects/{id}/reports/{stage}`
`{ reports }` — every version of a stage's report, newest first.

### `POST /onec-audit/objects/{id}/reports` — agent
`{ stage, markdown, runId? }` → 201 `{ report, object }`. The next version of
the stage. Not on an accepted object (`bad_status`); stage 6 only in
`checking` / `conclusions_review`. A plan or conclusions notify the owners
only when they put the object before them — a rewrite while it already waits
does not.

### `POST /onec-audit/objects/{id}/checks` — agent
`{ checks: [{ hypothesis, rationale?, priority? (1–3) }], runId? }` (1–30) →
201 `{ checks, object }`, numbered after the object's last; the object goes to
`plan_review`.

### `POST /onec-audit/checks/{id}/decision` — owner
`{ status?: approved | rejected, priority?: 1–3 }` → `{ check, object }`. A
checked one (`done`) is final. With no proposed check left the object moves on
to `checking`.

### `POST /onec-audit/checks/{id}/comments` — owner
`{ text }` → 201 `{ check }`. The agent reads it.

### `POST /onec-audit/checks/{id}/verdict` — agent
`{ verdict: logic_error | user_error | design_conflict | dead_code |
undetermined, conclusion, taskId?, runId? }` → `{ check }`. Only an approved
or checked check (else 409 `bad_status`); it becomes `done`.

### `POST /onec-audit/objects/{id}/acceptance` — owner
`{ accept, comment, version }` → `{ object }`. Only in `conclusions_review`.
Both decisions require the displayed stage 6 version (positive integer).
A stale version returns 409 `state_changed`. Reload and review the current report
before resubmitting. The decision records `acceptance.version`. A return
needs a comment and puts the object back in `checking`. Comments are limited to 5000 UTF-8 bytes.

### `GET /onec-audit/runs?object=&limit=` · `POST /onec-audit/runs`
Runs newest first (default 100, at most 500). POST (agent) `{ object?, check?, step,
model?, tokensIn?, tokensOut?, costUsd?, durationMs?, outcome: ok | limit |
error, note?, created? }` → 201 `{ run }`.

### `POST /integrations/onec-audit/runs` — the run wrapper, `X-API-Key`

The agent's headless run is logged by its wrapper on the agent's host (bash +
curl), which knows the tokens, cost and duration the agent doesn't and holds
no JWT. Outside JWT and outside the `onec_audit` section: the key is the run
wrapper's own (`POST /admin/settings/onec-audit-runner-key`, admin console →
Integrations → 1C audit), optional source allowlist
`onec_audit.runner_allow_cidrs` (`OPSCORE_ONEC_AUDIT_RUNNER_ALLOW_CIDRS`,
empty = the key alone). Rate limit 5 rps / burst 50 per address.

The record is written through the same rules as `POST /onec-audit/runs`, as
the account set in `onecAuditRunnerEmail` (`PATCH /admin/settings`): `by` in
`onec_audit_runs` is that e-mail, so the journal reads as before. Body and
answer are those of `POST /onec-audit/runs`; like every answer to the agent,
the run comes back without `by`.

```bash
curl -sS -X POST https://ops.example.com/api/v1/integrations/onec-audit/runs \
  -H "X-API-Key: $OPSCORE_AUDIT_RUNNER_KEY" -H 'Content-Type: application/json' \
  -d '{"step":"study","object":"Document.ПриходнаяНакладная","model":"claude-opus-5-5",
       "tokensIn":182340,"tokensOut":9120,"costUsd":1.87,"durationMs":412000,
       "outcome":"ok","note":"stage 1 written","created":["AR…"]}'
# 201 {"run":{"id":"RN…","at":"…","objectId":"AO…","step":"study",…}}
```

Errors: 401 `invalid_api_key` (no key or a wrong one), 403 `forbidden_source`
(outside the allowlist), 503 `onec_disabled` (no key generated yet), 503
`runner_not_configured` (the account is unset, unknown, inactive or not an
agent's — the run is not written as anyone else), 400 `invalid_args` (bad
`outcome`, missing `step`, negative figures, an `object` or `check` that names
nothing), 400 `invalid_json`.

### `POST /onec-audit/resolve` — web only
`{ refs: string[] }` (at most 1000) → `{ names: { ref: name }, configured,
degraded }`. Names come from onec-mcp's REST resolver
(`POST onec_audit.resolver_url`, 1–500 references a call, `found` per item;
`onec_audit.resolver_url` / `resolver_key` — scope `mcp:resolve:refs`,
`OPSCORE_ONEC_AUDIT_RESOLVER_*`),
cached for an hour (a miss five minutes). An agent's account → 403
`agent_forbidden`. `configured: false` — no resolver,
the screen shows UUIDs; `degraded: true` — the resolver failed for some, asked
again later. Never mounted for MCP.

---

## Restricted sections

Sections of OpsCore closed to everyone but the people a rule names: `review`
(IT), `influence` (Marketing), `payment_requests` (still decided by its module,
`managedByModule: true`), `knowledge_graph` (the knowledge graph and the
bot-guide while they are in testing, `adminsIn: true`), `onec_audit` (the 1C
audit agent's section). A rule is org units —
each with every unit beneath it, matched against the caller's unit — plus
individual users. Rules only grant; **a system admin is not let in by the
role** and has to name themselves — except in an `adminsIn` section, which
admins enter by role. A change applies to the next request. A route behind a
section answers 403 `section_forbidden` (`details.section`).

### `GET /me/sections`
`{ sections: ["review", …] }` — the sections open to the caller (module-managed
ones are answered by their modules: payment requests → `/me/payment-request-access`).

### `GET /admin/sections` — system admin
`{ sections: [{ key, path, managedByModule?, adminsIn?, units: [{ id, name, missing? }],
users: [{ id, email?, name?, missing? }], updatedAt?, updatedBy? }] }` in menu
order. `missing` marks a unit the org tree no longer holds or a user who no
longer exists — they grant nothing.

### `PUT /admin/sections/:key` — system admin
`{ unitIds: string[], userIds: string[] }` replaces the rule (trimmed, deduped).
422 `unknown_unit` / `unknown_user`, 404 for an unknown key, 409
`managed_by_module`. An empty rule closes the section to everyone. A change is
journaled. Returns the section as in the list.

### `PUT /admin/sections/:key/people/:id` — system admin
`{ on: bool }` names one person in the rule or takes them out of it; the rest of
the rule stays as it is (the switch on the person's access panel). 400
`invalid_body` without `on`, 422 `unknown_user` when switching on an id that
isn't an account (switching off always works, so a departed id can be
removed), 404 for an unknown key, 409 `managed_by_module`. Applies to the
person's next request and is journaled like a rule edit; a switch that changes
nothing writes nothing. Returns the section as in the list.

### `GET /admin/sections/:key/log` — system admin
`{ changes: [{ at, actor, section, addedUnits?, removedUnits?, addedUsers?,
removedUsers? }] }`, newest first, last 50.

Routes of a section answer 403 `section_forbidden` (`{ section }`) to anyone the
rule does not name.

### `GET /admin/access` — system admin
Everyone's access in one read, for the console's Access screen: every person who
can sign in, with only the columns they hold and every way they hold each.

```json
{
  "columns": ["admin", "review", "influence", "payment_requests", "knowledge_graph", "graph_editor", "wiki_editor", "matrix_editor"],
  "people": [
    { "id": "6650…", "access": {
        "admin": { "via": ["role"] },
        "review": { "via": ["unit"], "unit": "a1b2-…" },
        "payment_requests": { "via": ["grant", "onec"] },
        "knowledge_graph": { "via": ["role"] } } }
  ]
}
```

`columns` is the admin role, the sections in menu order, then the two editor
grants. `via` for a section: `role` (admins in an `adminsIn` section), `person`
(named in the rule), `unit` (placed in `unit`, one of the rule's units, or
beneath it). For payment requests — decided by the module's own rule — any of
`grant`, `onec` (the 1C role), `position` (chief scope: a post or extra
departments), `approver` (named on a live request), `view_all`. The admin role
and the editor grants read `role` / `grant`. Each person is decided from their
claims as a fresh token would carry them, with the same checks the gates run, so
the answer cannot disagree with what the server lets through. Departed people
and people without a login are left out.

`auto` — what the person holds without a switch, each named at its source and
omitted when there is nothing: `{ admin?: true, heads?: [unitId], leads?:
[unitId], extraUnits?: [unitId] }` — the system role, the units 1C makes them
head of (`Руководитель`, chief) and team lead of (`Тимлид`), directly (not the
subtrees they flatten to), and the departments an admin added to their chief
scope on their card.

### `GET /admin/access/:id/history` — system admin
One person's access changes, newest first, from two journals: the
administration journal (`PATCH /users/{id}` — only `graphEditor`,
`matrixEditor`, `systemRole`, `extraUnits` become rows, HR fields don't —
`PUT /users/{id}/wiki-editor`, `PUT /users/{id}/payment-request-access`) and
the section journal (every rule change that named or dropped them, a switch
on the panel or a whole-rule edit), last 100 of each.

```json
{ "rows": [
  { "at": "2026-12-09T10:08:00Z", "actor": "admin@…", "what": "review", "on": true, "source": "section" },
  { "at": "2026-12-09T10:03:00Z", "actor": "admin@…", "what": "admin", "role": "user", "source": "audit" },
  { "at": "2026-12-09T10:02:00Z", "actor": "admin@…", "what": "extra_units", "units": ["a1b2-…"], "source": "audit" }
] }
```

`what` is a matrix column, `payment_requests` / `payment_view_all` (the
admin's two payment switches) or `extra_units`. What 1C changes (posts, the
payment role) isn't ours to journal and is absent.

---

## Marketing (influence module)

Behind the `influence` section rule. The data is 1C's — pushed in over
[the module's 1C exchange](#1c-exchange-influence-module) — so everything here
is read-only. Cost is part of the answer: everyone who may open the section
sees it.

### `GET /influence/products`
`?q=` (name, code or article, case-insensitive) `&market=UA` `&marketing=1`
(marketing items only) `&retired=1` (include what 1C retired) `&limit=` (200 by
default, 1000 max). Sorted by name.

`{ products: [{ ref, code?, article?, name, parentRef?, group?, status,
statusAt?, markets?, euCert?, noForeignShipping?, marketing, cost?, hasSample?,
retired?, changedAt, syncedAt, stock?: [{ productRef, warehouseRef, warehouse?,
free, threeWeeks, calculatedAt, syncedAt }] }] }`

`cost` is present only for a marketing item (`ТоварМаркетинга`); the regular
range has no per-product cost stored. A product with no `stock` rows is
"unknown", not zero.

Each row also carries the two answers a manager asks of a novelty (Z13),
computed per request, never stored: `readyForContent` — a sample exists, so a
shoot can be ordered before the goods arrive — and `readyForAds` — something
is free on a warehouse, so it can be sent to a blogger.

### `GET /influence/samples` / `POST /influence/samples/sync`

The `Є зразок для контенту` ("sample available for content") column of the product team's own Google Sheet,
read **read-only** through a service account the sheet is shared with. 1C has
no such field and the flag is the team's working knowledge, so OpsCore reads
their sheet and never writes back.

`{ configured, report: { at?, rows, marked, cleared, unmatched?,
unmatchedTotal, error? } }`. The sync runs on a schedule
(`influence.samples.interval`, a day by default) and on demand through the
`POST`; the report is stored, failures included, so the screen can say what
broke. A sheet row is matched to a product by article, then code, then name —
a row that matches nothing is reported rather than guessed at. The sheet is
the whole truth for that one field: a product it no longer marks loses the
flag. `POST` answers 503 `samples_not_configured` when no sheet is set, and
200 with `report.error` when the run itself failed.

### `GET /influence/stock`
`?product=<ref>` (required, 400 `missing_product`) — every warehouse's stock of
one product: `{ stock: [ … ] }`, same row shape as above.

### Bloggers

OpsCore's own directory — the module's central record, one card per Instagram
account. Everyone who may open the section may also write here. A card has an
id of its own (`BL…`): the handle is a field, so renaming a blogger keeps the
ads, shipments and sales attached to the same card.

`GET /influence/bloggers` — `?q=` (handle, name or promo code) `&country=PL`
`&status=active` `&type=blogger` `&archived=1` `&limit=` (200 / 1000 max),
by handle. `{ bloggers: [{ id, handle, name?, status?, type?, country?, city?,
niche?, contact?, followers?, followersAt?, followersPrev?, avgViews?,
claudeViews?, tiktokViews?, er?, currency?, priceReels?, priceCollab?, pricePost?,
priceStories?, priceNote?, quality?, rating?, contentManual?, longTerm?,
notes?, promoCode?, hasShipping?, shipAt?, oldHandles?, archived?, createdAt,
createdBy?, updatedAt?, updatedBy? }] }`. **Delivery details are never in a
list** — only `hasShipping` says they exist. `claudeViews: { avg, n?, used?,
cut?, from?, to?, at?, note? }` is Claude's average over the last reels, beside
the manager's `avgViews`; it is read-only here and comes with the transfer.
Either one counts as `avgViews` in `missing`; the selection criteria read the
manager's alone, as the pult does.

`POST /influence/bloggers` / `PUT /influence/bloggers/{id}` take the same body
(every field above except the ids, the stamps and the shipping block).
Normalised server-side: a handle loses its `@` or profile URL and goes
lower-case, a country and a promo code go upper-case. A changed follower count
records the previous one and the date. Renaming keeps the old handle in
`oldHandles`.

422 `handle_required`, `invalid_handle` (a-z, 0-9, dot, underscore, ≤ 30),
`invalid_status`, `invalid_type`, `invalid_country` (ISO-2),
`invalid_quality`, `invalid_currency`, `invalid_rating` (0–5),
`invalid_promo` (A-Z, 0-9, dash, underscore, 2–32). 409 `handle_taken` /
`promo_taken` — both point at one blogger, which is what makes a sale
attributable (C9). 404 `not_found`.

**Rename onto a taken handle = the pult's "Merge".** A `PUT` whose handle
another live card holds answers 409 `handle_taken` with `details: { bloggerId,
handle, ads, requests }` — the card it would fold into and how many ads and
parcels would move. The same `PUT` with `?merge=1` merges: the target keeps its
id, handle and creation; per field, what this save changed wins, else the
target's value stays when it has one, else this card's fills the gap. The
target gains this card's handles in `oldHandles` and its id in `mergedFrom`,
takes its sealed delivery details when it has none (re-sealed under the
target's id), and every ad and parcel moves to it. This card is archived with
`mergedInto`, never deleted. 200 with the target card. 409 `promo_conflict`
(`details: { promos: [this, target], bloggerId, handle }`) when the cards hold
different promo codes — a blogger keeps one, so neither is dropped silently and
nothing is written; 503 `no_personal_key` / 409 `unreadable` when this card's
delivery details can't be moved; 500 `merge_incomplete` when the cards merged
but moving the ads or parcels failed (logged with both ids).

`GET /influence/bloggers/{id}` returns the card with `card: { criteria:
[{ key: followers | views, min, ok, na? }], price?: { value, at, adId },
missing: [country | followers | avgViews | price] }`, computed on the read:
the selection check (followers from 3 000 in Ukraine, 2 000 elsewhere; views
from 5 000), the price from the blogger's latest live ad with a fee or a
barter, and what the card lacks before a new ad is planned.

`DELETE /influence/bloggers/{id}` archives the card (204). Nothing is removed:
shipments and sales still reference it.

### `GET` / `PUT /influence/bloggers/{id}/shipping`

The delivery details (`{ shipping: { country?, name?, surname?, code?, phone?,
city?, zip?, addr?, email?, note?, raw? }, shipAt? }`). They are **sealed in
the database** with `influence.personal_key` (AES-GCM, the blogger's id bound
in as associated data), as card numbers are in the payment mirror, and they
have a route of their own so that reading them is one deliberate, logged act.
With no key configured: 503 `no_personal_key` on both reading stored details
and writing new ones — never a quiet fallback to plain text. 409 `unreadable`
when the stored value does not open with the configured key. A `PUT` of an
empty block clears the details.

### Ads (plan against fact)

An ad is one publication with one blogger. Everything on the right-hand side
of the screen is **computed on every read and stored nowhere**: the
references are the country's own ads and the month's plan, and both move — a
score saved last week would be a number nobody could reproduce.

The Marketing rules are available at `GET /influence/rules`. Members can
`PATCH /influence/rules/settings` with individual fields or rates. Changes
apply on the next read. `GET /influence/ads` includes the settings used for
that response. `eur100` on the rules screen is the read-only example in UAH.

Amounts in ad reports, recommendations, blogger last-ad prices and dynamics
use the reporting currency (`base`). Each quote and barter amount uses the
agreement currency. Legacy fees, 1C payments and parcel costs are in UAH.
Conversion uses `amount × rates[from] / rates[to]`. A missing rate gives
JSON `null` for the affected sum, and a CPV requiring that cost is unavailable.
1C settlement figures, referral terms and the shipment document table retain
their UAH units. Editable amounts retain their original units.

The formulas (section 3.3 of the brief, carried over from the MVP):

- **Cost** = fee (or barter at retail) + the parcel's share, where a parcel
  that carried several ads is split equally between them (Z8, Z9). Costs are
  based on the settled UAH amount once 1C confirms payment (Z16, F2).
- **The assessment day is `evalDays` (default 14)** after publication and is fixed there (Z16):
  views keep growing, and two ads are only comparable at the same age.
- **Price per view** — planned (cost ÷ expected views) and actual (cost ÷
  assessment-day views); `cpm` is the same ×1000.
- **ER** = (likes + comments) ÷ views × 100, only when the reactions were
  counted (`fact.reactions`; a fact saved before the flag counts when it has
  any). Uncounted likes are not zero likes: such an ad has no engagement, its
  score is made of the rest, and it stays out of the country's average. Above
  50% the numbers are wrong rather than brilliant: such an ad counts for
  neither the score nor the country's average (`erBroken`). When the assessment day has
  no counted reactions, ER is read off the **ER snapshot** (`erSnap: { at,
  views, likes, comments, reactions }`, the pult's "snapshot for ER only":
  one reel's likes, comments and views read on one day) — its own views, not
  the fact's, which keep setting the price per view; `erFromSnap` marks it.
  The country's average takes the snapshot the same way (the pult's `erOf`).
- **Stages**, the pult's, in its order: `planned` (the pult's `plan`),
  `agreed`, `brief`, `shipped`, `published`, `evaluated`, `cancelled`.
  `shipped` is the manager's mark that the goods went out; it is not a status
  of the parcel — 1C owns that and the request shows it — and neither sets
  the other.
- **Score 0–10**, weights price 0.6, engagement 0.2, content 0.2. Price is
  measured against what the country planned to pay (Σ cost ÷ Σ expected views
  over the month's ads), engagement against the country's own average — there
  is no target per country (Z16) — and content against 5. A component nobody
  measured is left out and the rest re-normalised, rather than counted as
  zero: a missing content mark is not a bad one (`preliminary`). When the
  score cannot be given, `score.why` says which of `no_fact`, `no_cost`,
  `no_expected`, `no_country_plan` is in the way.
- **Verdict** against the month's goal (`budget ÷ reach` from the plan, else
  the row's `cpv`, else `defaultCpv` in UAH, initially 0.16): `effective` at or under it, `on_the_edge`
  within `warnPct` (initially 25%), `expensive` beyond, `no_goal` without one.
- **Country ER**: the ad's month and the two before it; fewer than three ads
  there, and the whole history counts instead. Weighted, like the prices.
- Every ad is graded against **its own country and month**, whatever the
  `country` filter says: with no country picked the per-ad numbers are the
  same as with the ad's country picked, and only `summary` is the page's.
- **ROMI** for a referral deal: (promo profit − cost) ÷ cost × 100.

**A period is a month or a year.** `month=YYYY` on `GET /influence/ads`,
`/ads/goals` and `/ads/dynamics` reads the whole year, the pult's sum of
months: the year's ads; a year plan that adds up the months' reach and
budgets per country, so the goal price is the year's budget over its views
(weighted; a month's own `cpv` goal does not add up and is dropped), with
each monthly budget converted before addition. The result carries the base
`currency` and a `mixedCurrency` flag when the source units differ. Engagement uses the current month for a running year and December for a past
year. Dynamics covers the twelve months of the selected year. Each ad is still graded against its own month. A year
is read only on the screen. 422 `invalid_month` for anything else.

`GET /influence/ads` — `?month=YYYY-MM&country=PL&blogger=` returns every ad
of the period (a month or a year is read whole; `limit` caps it only when
given; with no `month`, the first 500) as
`{ ads: [ … computed fields … ], summary: { goalCpv, plannedCpv, factCpv,
countryEr, plannedBudget, spentBudget, plannedViews, factViews, goalViews,
goalBudget, ads, published, withFact, table } }`. `feeBase` is the converted quote and `adCost` includes the applicable
settlement and barter before the parcel share. Each ad also carries
`bloggerName` and `bloggerPromo` (the blogger's one code, C9). `summary.table`
is the "Total" row of "Who runs the ads / report" over the live ads listed:
`{ bloggers, ads, out, fee, cost, expected, factViews, factExpected, withFact,
er?, planCpv?, factCpv?, stages: {stage: n}, waitYes, waitNo, contentAvg?,
contented, scoreAvg?, scored, shareYes, shareNa, promo, sales, paid }` — prices
and engagement weighted, marks plain means.

`GET /influence/ads/goals?month=` (a month `YYYY-MM`, a quarter `YYYY-Qn` or a
year `YYYY`; the last two add their months up) → `{ month, currency,
mixedCurrency, planCurrency, updatedAt?, order?, rows, total }` — the plan
table (spec DC57553e3a). A row per country **in the plan** (ads in an unplanned
country are only in the ads table). A row is the country's summary plus
`bloggers`, `outBloggers`, `outViews` (14th-day fact of the ads out), the plan
as typed — `count`, `planBudget`, `planCpv` in `planCurrency` — "Planned
so far" `sCount`, `sReach`, `sFmt`, `sBudget`, `sCpv`, "Fact" as typed
`fCount`, `fReach`, `fBudget`, and what the fact counts with: `factBloggers`,
`factReach`, `factSpent` (reporting currency; a typed cell wins, else the ads'),
`factCpvRow`, with `pctBloggers`, `pctViews`, `pctCpv` (fact ÷ plan, absent
without a plan). `order` is the month's country order (none for a sum).
`total` adds the countries up, prices as sums over sums, no `planCpv` or
`pctCpv`.

`GET /influence/ads/by-country?month=` (a month, a quarter or a year) →
`{ month, currency, order?, countries: [{ country, ads, pay, bloggers: [{
bloggerId, handle, name?, followers?, deal?, avgViews?, ads, pay, adId }] }] }`
— "Ads by country" under the plan table (spec DC57553e3a §4): the plan's
countries, the period's live adverts grouped by blogger (by handle). `pay` is
the fee — the paid sum once 1C says so — plus the barter, in `currency`,
without the parcel; `avgViews` the card's average, else Claude's; `adId` the
ad a click opens. 422 `invalid_month`.

`GET /influence/ads/referrals?country=` → `{ refPct, refPayDays, ads }` —
"Referral payments": the live integrations on referral terms, of any kind and
over **every** month (a deadline falls later than the ad's month), shaped as in
`GET /influence/ads`, the nearest `referral.due` first, those without one last.

`POST /influence/ads/quick` `{ handle, country, month, create? }` — "+ Add
blogger" under a country. A live card with the handle (a link or `@` is fine)
gets one ad for the month: the window the whole month, the price of the
blogger's latest ad (reporting currency) else the card's reels price in its
currency, the expected views as the recommendations count them, the latest
deal. No card → **404 `unknown_blogger`** (`details.handle`) until `create:
true`, which first makes one — the country, `talks`, the country's currency,
source "Plan / fact · January 2027" (stored in Ukrainian). → 201 `{ ad, blogger, created }`. 422
`invalid_handle`, `invalid_month` (a month only), `invalid_country`.

**What is not an advert (Tc4c81880).** An integration's `kind` is `ad`,
`ad_content`, `unboxing` — adverts — or `content`, `presspack`, `live`,
`stories`, which are not; empty is `ad`. Only adverts are in `ads` and count:
the summary and its table, `/ads/goals`, `/ads/dynamics`, `/ads/recommend`,
`/influence/romi`, a package's numbers and the price taken from the last ad.
The rest of the period comes back as `other`, the same shape, with
`score.why: "not_ad"` and `track.state: "not_ad"` until it is out. Both lists
are in `/influence/shipments`, whose `ads` counts the adverts alone, and a
parcel is divided between everything that names it. `kind` left out of a `PUT`
stays as stored; 422 `invalid_kind` for an unknown one. A package or an extra
takes adverts only: `not_an_advert` (422 on create, 409 on `/extra`).

`POST /influence/ads` / `PUT /influence/ads/{id}` take the ad's own fields;
the month follows the dates when it is not given, so an ad always lands in a
plan. `likes` and `comments` are optional: absent means nobody counted them,
and sending either (a zero included) marks the reactions counted. `erSnap:
{ at, views, likes?, comments? }` replaces the ER snapshot (an empty one
clears it); left out, the stored snapshot stays as it is. `waitContent`
(`yes` | `no` | empty) and `shareContent` (`no` | `yes` | `na` | empty = no)
are the pult's "Waiting for content" and "Share content"; left out, they stay. A
new `contentScore` moves the share as the pult does: 1–3 → `na`, 4–5 while
`na` → `no`.

The ad's card (the pult's "integration card") adds fields that, left out,
keep their stored value — the table's saves don't carry them: `planFrom`
("plan: post from"; `plannedDate` is the end), `country`, `brandPage`
(one of the two pages of `influence.brand_pages`, see `GET /app-config`; empty = the default for the country),
`price` + `currency` (the price agreed with the blogger; in UAH it is also
`fee`, whichever of the two changed carrying the other, in another currency
`feeBase` is calculated from the quote using the section rates), `promo` and
`promoResult` (for reference; sales count by the blogger's code), `refOn`,
`refMin`, `refFrom`, `refTo`, `refPaidAt` (the referral block; its sales and
gross profit are `promoSales` / `promoProfit`), `materials`, `ttn`. `bloggerId`
on `PUT` moves the ad to another blogger (422 `unknown_blogger`). A link
typed by hand needs `publishedAt` (422 `published_required`); a changed date
or link is marked `pubManual` / `urlManual` for the Instagram agent, a link
gets `https://` when pasted without it, and a link moves a live ad to
`published`. Each ad of `GET` also carries, computed: `bloggerAvgViews`,
`goalCpv`, `planFromEff` / `planToEff` (the plan window, the month filling a
missing end), `expectedPage`, `refShown`, `referral: { sales, bonus, min,
pay, due?, paid?, paidAt?, status }` (the larger of `refPct` of sales and the
minimum, due after `refPayDays` from publication or the planned date; paid when
1C paid a `referral` deal or by `refPaidAt`; `status` is `paid`, `late` — from
the day after the deadline — or `waiting`), `track: { state, tone?, day?, of?, late?, from? }` (where
the post stands, read off its dates) and `lateDays`. With a single planned date, tracking starts `startDays` before
it and turns overdue after `graceDays`. The late badge counts calendar days
from the plan end, matching the dashboard.
422 `invalid_stage`, `invalid_deal`, `invalid_date`, `invalid_month`,
`invalid_content_score`, `invalid_er_snap`, `invalid_wait_content`,
`invalid_share_content`, `invalid_country`, `invalid_brand_page`,
`invalid_currency`, `invalid_amount`, `published_required`. A fact typed by a person is marked `manual` so the
Instagram agent leaves it alone. `DELETE /influence/ads/{id}` **cancels** the
ad; it is never removed, because it was planned and the month's history
should show that it did not happen.

**Packages, extras, moves, the page flag (Tb0506767).** `POST /influence/ads`
also takes `count` (1–10), `minOne` and `packageTotal` (UAH): any of them
makes a **package** — `count` ads created in one call (one for `minOne`),
each carrying `packageId` (the first ad's id), `packagePlanned`,
`packageTotal`, `minOne` and `watchUntil` (the plan's end + 15 days); with a
`packageTotal` each ad's `fee`/`price` is its equal share, to kopiykas. The
answer is the first ad. The package keeps its agreement currency in `packageCurrency`;
legacy totals use UAH. Read-time `package.total` and the decision response
`share` use the current base. 422 `invalid_count`, `invalid_amount`.
`POST /influence/ads/{id}/extra` adds one more ad to that ad's package (an ad
outside one becomes a package of one, its fee the price): same blogger,
month, window, page and terms, `extra: true`, `extraState: pending`, no fee —
a pending extra shares no price. 409 `ad_cancelled`. `POST
/influence/ads/{id}/decide` `{ ok }` confirms (`ok`) or rejects it (`rejected`,
the ad cancelled) and divides `packageTotal` again over every live ad of the
package — other extras still pending included, as the pult's `pkgDecide`;
`package.counted` is that number. Answers `{ ad, package, share? }`. 409
`not_extra`, `already_decided`. Cancelling or bringing back an ad of a
package moves no price: a cancelled ad drops out of the sums, the others keep
theirs. Every write to a package is serialised per package.
A `PUT` without `month` moves the ad as the pult's card does: to the month it
came out in, else to the month its plan's end was moved into (an extra stays
in its package's month); `movedFrom` keeps the original month across moves,
`movedAt` when, and moving back clears both. `GET /influence/ads?month=`
then also lists the ads moved out of the period, after the others, marked
`movedOut: true` — they are not in `summary`, and are graded in the month they
moved to. Each ad also carries, computed: `package: { id, planned, ads,
extra, pending, counted, currency, total? }` and `pageIssue: { expected, tagged,
byDefault?, sig }` while the page the blogger tagged (`tagPage`, from the
pult's tracker through the transfer) is not the one expected. `POST
/influence/ads/{id}/page-ok` is "Resolved" on it, recorded against `sig`;
409 `no_page_issue`.

### `GET /influence/ads/recommend`

`?month=YYYY-MM&country=` — the pult's "Claude recommendations": a card per
country whose plan for the month has a goal of views or a budget (one, with
`country`). It is the pult's arithmetic (recommend(m, c)), not a model call.
`{ month, countries: [{ country, goalViews?, goalBudget?, goalCpv,
plannedViews, plannedBudget, gap?, left?, done?, picked, pickedViews,
pickedBudget, rows: [{ bloggerId, handle, name?, views, viewsSrc: history |
claude | claudeLow |
card, viewsN?, price, cpv, goalDiff, times, effective?, longTerm?, recent?,
content?: { value, n, manual? }, planPrice, planCurrency, deal? }],
currency, totalViews, totalBudget, totalCpv?, skipped: { stop, incomplete, bad, noData } }] }`.
`rows` are the pick (cheapest price per view first, up to the goal and the
budget, within the goal plus `warnPct` when a goal exists), or the ten cheapest when the pick is
empty; none when `done`. `planPrice` / `planCurrency` / `deal` are what "+ Add
to plan" creates the ad with. 422 `invalid_month` (a year has no
recommendations).

### `GET /influence/shipments`

`?period=YYYY-MM | YYYY-Qn | YYYY&country=` — "Parcels" as the pult lists
them: the period's live ads, one row per blogger and month (several ads of a
month are one shipment). A quarter and a year are the sum of their months.
`{ period, rows: [{ month, bloggerId, handle?, name?, country?, date?, ads,
lead, deal?, stage?, requests?, warehouse?, materials?, ttns?, adCost, goods,
delivery, total }], total: { count, adCost, goods, delivery, total } }` —
`adCost` is the ads' cost without the parcel, `goods` the goods and box,
`delivery` the delivery (each ad's share of its parcel); `requests` are the
parcels the ads name, which give `warehouse`, `materials` and `ttns`; `lead`
is the ad the row opens when there is no parcel. 422 `invalid_period`.

### `GET /influence/romi`

One blogger's return over a period picked by hand (Z10):
`?blogger=<id>&from=YYYY-MM-DD&to=YYYY-MM-DD` (the default is the last thirty
days; `to` is inclusive of its whole day). 422 `unknown_blogger`, `no_promo`
(nothing to sum sales against), `invalid_period`.

`{ bloggerId, promo, from, to, value, known, adCost, ads, documents, returns,
revenue?, cost?, profit?, financials }`.

- The sales are the promo-code documents of the period; a return is an
  ordinary row with negative numbers, so it nets out without a rule of its
  own.
- `adCost` is what the period's **published** ads cost — an ad still to come
  out has earned nothing yet, and counting it would make every month start
  deep in the red.
- `known` is false when no ad cost falls in the period: nothing to divide by
  is a different answer from a zero return.
- **Who sees what (F3)**: the return and the counts are for everyone who may
  open the section; `revenue`, `cost` and `profit` are added only for a head
  of department and above (`auth.IsChief` or a system admin), and
  `financials` says whether they were. The split is honest about what it is —
  ROMI together with the visible `adCost` does imply the profit — so it is
  about not putting the sales figures on the screen, not a boundary that
  survives arithmetic.

These rows never enter the knowledge graph or MCP: the module is simply not
among `wikigraph`'s inputs and has no tools of its own.

### Parcels (picking what goes to a blogger)

A request is one parcel for one blogger. **Every rule here is a warning the
manager may override with a reason, never a block** (Z5a): the reason, the
rule and who gave it are stored on the request and travel to the warehouse
and to 1C, which is what makes an override reviewable instead of invisible.

Rules, as the API and the screen spell them: `phasing_out`, `excluded`,
`market_not_covered` (detail: the market), `eu_cert` (detail: the state),
`no_foreign_shipping`, `low_stock` (detail: `free / three-week`),
`unknown_stock`, `not_enough` (detail: `free / asked`), `repeat` (detail: the
earlier dates, newest first, planned ones marked). A blogger's market comes
from their country: UA, EU (member states), GB on its own (its own
certification, Z5b), anything else answers as the country code so an unknown
market reads as "not covered" rather than passing quietly. Stock is read on
the **shipping warehouse**, not on the company's stock as a whole. The repeat
window is six months and counts parcels that are only planned (Z7).

- `GET /influence/warehouses` — `{ warehouses: [{ ref, name }] }`, derived
  from the stock 1C sends: the places stock is reported for are exactly the
  places a parcel can ship from.
- `GET /influence/requests` — `?blogger=` `&status=` `&limit=`, newest first.
- `POST /influence/requests` — `{ bloggerId, warehouseRef?, warehouse? }`
  opens a draft and reserves its number (`INF-000123`).
- `GET /influence/requests/{id}` — the request, its blogger, and every line
  with the rules **recomputed against the data as it is now**: stock moves
  and a product is retired, so a warning stored last week would be a lie.
- `PUT /influence/requests/{id}` — `{ warehouseRef?, warehouse?,
  assemblyNote?, items: [{ productRef, qty, box?, reason? }] }`. One reason
  covers that product's warnings (the manager answers "why this product").
  422 `reason_required` with `details.items[].rules` naming what was left
  unexplained, `too_many_boxes` (one decorative box per parcel; the transport
  box is the warehouse's and is not costed, Z8), `invalid_qty`. 409
  `not_a_draft` once 1C may have seen it.
- `POST /influence/requests/{id}/ready` — hands it to the queue 1C polls. 422
  `empty_request`, `no_warehouse`, `no_shipping` (the blogger has no delivery
  details, so the warehouse would have nowhere to send it).
- `DELETE /influence/requests/{id}` — drafts only (409 `not_a_draft`).
- `GET /influence/requests/check` — `?blogger=&product=&warehouse=&qty=&request=`
  → `{ product, warnings, recent, market }`. What the picker asks as the
  manager adds a product, so adding one is never a surprise.

### `POST /influence/transfer/preview` / `…/commit`

Moving the MVP's data in, for as long as the move lasts. `multipart/form-data`
with `entity` (`bloggers` | `countries` | `plans` | `ads`) and `file` (CSV or TSV, up
to 4 MiB; the separator is sniffed, so a paste out of Google Sheets works).
Columns are found by their header, loosely and in both languages, and the
human spellings of status, type and experience are mapped onto the stored
codes.

Two rules govern it: **an empty cell means "the sheet doesn't say", never
"clear it"**, and **an import is repeatable** — the same file applied twice
changes nothing the second time. A row is matched by handle (then by promo
code), by ISO-2 code, or by month + country; a row the import cannot trust is
skipped with a reason while the rest of the file goes through.

`plans` is the pult's "3 plans" (also the `plans` section of the one-file
bundle): `Місяць` (month), `Країна` (country), `Перегляди` (views), `Бюджет` (budget), `Валюта` (currency), and since 15.12.2026
`Блогерів` (bloggers, `count`), `Ціна перегляду (план)` (planned price per view, `cpv`), `Порядок` (order: the country's
place in the month's `order`, from 1), `Наразі: блогерів / перегляди / формат /
витрати` (planned so far: bloggers / views / format / spend) and `Факт: блогерів / перегляди / витрачено` (fact: bloggers / views / spent). The prefixed columns are
matched first, so `Наразі: перегляди` is never read as the goal's views. A
month's `order` becomes the numbered countries, then the rest of the stored
order. An unknown format or an order that is no number from 1 skips the row.
A month the file names is the month's whole table, as the pult's × leaves it:
a stored country the file doesn't name for that month (in any row, a skipped
or an empty one included) is deleted from its `rows` and `order` — a hand-typed
fact with it (`deletedFacts` counts those) — while months the file doesn't
name, ads, period budgets and the team's notes stay. A month with a row whose
country can't be read loses nothing.

`{ entity, rows: [{ line, key, action: create|update|unchanged|skip|delete,
fields?, reason? }], create, update, unchanged, skipped, delete?, deletedFacts?,
applied? }` (a `delete` row has no `line`) — the preview and
the commit run the same planner over the same file, and the commit re-plans
against the data as it stands, so nothing is applied from a stale decision.
At most 200 rows come back, skipped ones first, then deletions, when there are more; the counts
cover the file. The pult's one-file export (`{ format: "dark-opscore-transfer",
version: 1, exportedAt, sections: { <entity>: "<csv>" } }`) is taken apart by
the screen, which sends the sections here one by one. A preview of `ads` may
carry the same export's `bloggers` file, one of `countryPartners` its
`countries` file (extra form parts): the rows are then planned as if those were
already in. A commit ignores them and reads what is stored. Two bloggers of one
file with the same promo code stay two cards: the second is skipped. 422 `empty_file`,
`unreadable_file`, `missing_key_column`, `unknown_entity`; 413 `too_large`.
422 `wrong_entity` (`details: { entity, looksLike }`) when the header matches
more of another entity's export columns (whole-cell) than of the chosen one's —
a countries file sent as bloggers is refused instead of planned into zeros.

Ads are matched by the MVP's integration id (column `ID інтеграції`, integration id, stored
as `sourceId`): blogger, month and date cannot tell apart a package of reels
agreed for one day. A row with an id that matches nothing adopts an ad with no
id under the same blogger + month + date (one moved from a file without the
column), once; a file without the column still matches by blogger, month and
the date the ad came out (or was meant to). The ads file also carries
`Продажі за промокодом` / `Прибуток за промокодом` (sales / profit by promo code, `promoSales` /
`promoProfit`, UAH), the countries file `Фокус` (`focus`; a new country is in
focus unless the file says `ні` (no)). The pult's export (v225) adds `Етап
(пульт)` — the stage as the pult keeps it, read in place of `Етап` (stage), which
folds everything before publication into `planned`; without it `Етап` is read
as before — and `ER-знімок: дата / перегляди / лайки / коментарі` (ER snapshot: date / views / likes / comments, `erSnap`,
merged cell by cell like the fact), `Чекаємо контент` (waiting for content) and `Share` (codes or
`Так` yes / `Ні` no / 🚫). From v226 it also carries the pult's dates instead of the
transfer's own stamp: `Додано` (added) on both files (`createdAt`, the full time — it
orders a month's bloggers without a figure yet, and a plan is filled in one
sitting), `Підписники на дату` (followers as of, `followersAt`, read only beside a follower
count) and `Дані для відправки: дата` (delivery details: date, `shipAt`, read only beside delivery
details; a block already stored gets just its date corrected). `Гонорар` (fee),
`Товари` (goods), `Коробка` (box), `Доставка` (delivery) are `Бюджет` in parts (`fee`, `goodsCost`,
`boxCost`, `deliveryCost`; the parcel's parts are the ad's share already, so
`blockSize` goes back to one; with `Гонорар` empty the fee is what `Бюджет`
leaves after the parts given; an ad whose parcel 1C reported — `shipmentId` —
keeps 1C's). `День N: дата / перегляди / лайки / коментарі` (day N: date / views / likes / comments) for N = 1, 3, 7,
14 and the current snapshot and evaluation days are the post's readings on those days (`snaps: [{ day, at?, views?,
likes?, comments?, hasViews?, reactions?, moved: true }]`): a day the file has
replaces the stored one, a day it lacks stays, and changing settings leaves stored readings intact. Each ad of `GET /influence/ads` carries `liveViews`, the
latest day's views until a fact is available. `measuredFact` uses a saved fact
or the `evalDays` snapshot. `fact` holds the editable record. `snapDays` on the
ad lists the sorted unique scheduled days including the evaluation day. `Вид` (`kind`:
the code or the pult's label; an unknown word skips the row) brings the
integrations that are not adverts; without an id such a row matches only an
integration of its own kind. Their bloggers
must be imported first: an ad with nobody to attach it to would be a number
with no owner. `Claude: сер. перегляди` (average views), `усього рілс` (reels in total), `враховано` (counted),
`залітних` (viral), `з` (from), `по` (to), `дата` (date), `примітка` (note) of the bloggers file fill
`claudeViews`; a manager's average that only repeats Claude's, left by an older
export, is cleared when the file's `Сер. перегляди` (average views) is empty. `Країна реклами` (ad country) is the ad's own market (`country`), which may
differ from the blogger's; empty or absent, a new ad takes the blogger's and a
stored one keeps its own.

Two more entities stand beside the goals: `quarters` (period budgets, matched
by months + country; stored as records only — the months' figures, hand
corrections included, come with `plans`) and `countryNotes` (the team's
comments, matched by month + country).

### `GET /influence/countries` / `PUT /influence/countries/{code}`

`{ countries: [{ code, startAt?, partnersNotifiedAt?, partnerUrl?, notes?,
focus?, bloggers, createdAt, updatedAt?, updatedBy? }] }` — `bloggers` is how
many live cards that market holds. The `PUT` takes `{ startAt?,
partnersNotifiedAt?, partnerUrl?, notes?, focus? }` with dates as
`YYYY-MM-DD` (empty clears) and creates the country if it is new.
422 `invalid_country` (ISO-2), `invalid_date`.

### `GET /influence/countries/{code}/card`

The country's card: `{ country, worked, bloggers: [{ id, handle, status?,
followers?, avgViews?, claudeAvg?, price?: { value, currency, at?, source }, barter?, ads }] }`.
`worked` counts bloggers with any integration in the country, cancelled ones
included; `ads` counts a blogger's live adverts in every country. The price is
the latest ad's, in the reporting currency (`source: "ad"`), else the one on the
blogger's card (`"manual"`). Active bloggers come first, then by handle. A code
with no stored country answers 200 with the code alone. 422 `invalid_country`.

### `GET /influence/plans` / `GET` / `PUT /influence/plans/{month}`

One month of goals per country: `{ month, currency?, rows: { "PL": { reach?,
budget?, cpv?, count?, sCount?, sReach?, sFmt?, sBudget?, fCount?, fReach?,
fBudget? } }, order?, goals?, createdAt?, updatedAt?, updatedBy? }` — `sFmt` is
`paid` | `barter` | `mixed`, money in the plan's currency, `order` the countries'
order in the table. The month is
`YYYY-MM`; an unplanned month answers **200 with an empty plan**, not 404, so
the screen opens on it. 422 `invalid_month`, `invalid_currency`,
`invalid_country` (a row keyed by something that is not ISO-2).

### `PATCH /influence/plans/{month}/rows/{country}`

Sets cells of a country's row: any of `reach`, `budget`, `count`, `sCount`,
`sReach`, `sBudget`, `fCount`, `fReach`, `fBudget` (a non-negative number or
`null` to clear) and `sFmt` (`paid` | `barter` | `mixed`, `null` or `""` to
clear). Other cells, countries and the plan's currency stay; a month with no
plan gets one in the reporting currency. → `{ updatedAt }`. 422
`invalid_month`, `invalid_country`, `invalid_goal` (`details.field`).

### `DELETE /influence/plans/{month}/rows/{country}`

Takes the country out of the month's plan and its order (the table's ×). →
`{ updatedAt }`. 422 `invalid_month`, `invalid_country`.

### `PUT /influence/plans/{month}/order`

`{ order: ["GB", "ES", …] }` — the countries' order in the plan table (▲ ▼),
stored whole. → `{ updatedAt }`. 422 `invalid_month`, `invalid_country`
(not ISO-2 or repeated).

### `GET` / `POST /influence/quarters`

A country's budget for a period (a quarter, usually), divided into the plans.
`GET` → `{ quarters: [{ id, country, months, total, currency, cpv?, views?,
note?, updatedAt?, updatedBy?, perMonth, goalCpv?, monthViews? }] }`; the last
three are computed on read, unrounded. `POST { country, from, to, total, cpv?,
views?, note? }` (months `YYYY-MM`, the sum in UAH, 12 months at most) saves
it under its months and country — the same period again replaces it — and
writes every month's plan row: `budget` = the sum ÷ months, rounded to whole,
the remainder not spread; with a price per view (given, else sum ÷ views)
also `cpv` (3 decimals) and `reach` = the month's budget ÷ price. Other
fields, countries and the plan's currency stay. A month corrected by hand
afterwards keeps the correction until the same period is saved again. There
is no delete, as in the pult. 422 `invalid_country`, `invalid_total`,
`invalid_month`, `invalid_period`.

### `GET /influence/country-notes` / `PUT /influence/country-notes/{month}/{country}`

The team's comment on a country's month. `GET ?month=YYYY-MM` (or `YYYY` for
a year's) → `{ notes: [{ month, country, text, updatedAt?, updatedBy? }] }`;
`PUT { text }` → the note, an empty text clears it. 422 `invalid_month`,
`invalid_country`.

---

## Org structure (1C-owned)

The company org tree is owned by 1C and pushed in over the integration
endpoints below. There is no write surface for authenticated users — the only
way structure changes is a push from 1C.

Two collections back it (`org_units`, `onec_assignments`) and both store
exactly what 1C sent. Subtree closure, "which department is this person in" and
"who is their chief" are all derived in memory on read (`orgstructure.Build`),
never persisted. See `docs/INTEGRATIONS.md` for why.

### `GET /org/units` — any authenticated user

Unit labels only: `{ "units": [{ id, name, kind, depth, active, path }] }`.

Deliberately separate from `/org/tree`, and the distinction that makes it safe
for everyone is the omission: this response carries no members, no heads and no
emails. Department and position *names* are already visible to every user
through the unit label on a task, whereas `/org/tree` answers "who reports to
whom", which is staff-directory information. A business process co-owned by two
departments has to be nameable by the employee who wrote it, and nothing more.

### `GET /org/tree` — system admin OR manager

The whole structure in render order, pre-joined so a client needs one request.

```json
{
  "units": [
    {
      "id": "88dff5aa-…", "parentId": "", "name": "IT department",
      "kind": "department", "active": true, "depth": 0,
      "children": ["027d14f0-…"],
      "isChiefPosition": false, "resolvedHeadRef": "731d95ef-…",
      "members": ["dfeec4c1-…"]
    }
  ],
  "roots": ["88dff5aa-…"],
  "people": { "731d95ef-…": { "ref": "731d95ef-…", "name": "Doe Jane", "email": "…" } },
  "problems": [{ "kind": "dangling_parent", "ref": "027d14f0-…", "relatedRef": "5a1c…", "detail": "parent … not found" }],
  "builtAt": "2026-07-29T08:15:00Z"
}
```

`isChiefPosition` mirrors 1C's `Руководитель`, which is a **boolean flag on a
position row**, not a reference to a person: within a department exactly one
position carries `true`, and whoever holds that post is the department's head.
`isTeamLeadPosition` (omitted when false) mirrors `Тимлид`: the post of a team
lead of the unit it sits in. `kind` is `department` for a top-level unit and
for a subunit (a unit with units inside it), `position` otherwise — derived
from the structure, since 1C sends no kind; the same holds for `GET /org/units`.
`resolvedHeadRef` is that holder, resolved through the assignments and walking
up to the nearest chief position — it is who actually has authority over the
unit. `kind` is display-only; no permission logic branches on it.

`problems` is included deliberately: the ingest path accepts whatever 1C sends,
so a client rendering the tree is a likely place for someone to notice a
missing parent. Gated the same way as `GET /users` because it carries the same
staff-directory information.

---

## Integration settings

### `GET /admin/settings` — system admin

```json
{
  "onecWelcomeMail": false,
  "onecKeyConfigured": true,
  "onecKeyRotatedAt": "2026-07-29T08:00:00Z",
  "onecKeyRotatedBy": "admin@example.com",
  "guide": {
    "enabled": true, "aiReady": true,
    "model": "", "models": [{ "id": "claude-opus-5-6", "label": "Claude Opus 5.6", "…": "…" }],
    "maxTurns": 12, "maxIterations": 8, "timeoutSec": 90,
    "promptCustom": false, "promptSetAt": "…", "promptSetBy": "…"
  },
  "updatedAt": "…", "updatedBy": "…"
}
```

**Never returns the 1C key or the Anthropic key.** There is no read path for
either. The bot-guide has no key of its own: it runs on the AI module's key
(`/admin/ai`), and `guide.aiReady` says whether that module is switched on
with a key — the guide answers only when both `aiReady` and `enabled` hold.
`guide.model` empty means "the AI module's default model"; `guide.models` is
the AI allow-list to pick from. Unset limits read as the engine defaults
shown above.

### `PATCH /admin/settings` — system admin

Body: `{ "onecWelcomeMail": true, "guide": { "enabled": true, "model": "…",
"maxTurns": 12, "maxIterations": 8, "timeoutSec": 90 } }`. Pointer semantics —
an absent field is left alone. Returns the same shape as the GET. Guide
changes apply to the next question the bot receives: the engine reads the
cached document on every question.

Errors: 400 `empty_patch` (no recognised field present), 400 `invalid_json`,
422 `invalid_field` with `details.field` ∈ `model` (must be on the AI
allow-list, or `""` to follow the AI default), `maxTurns` (1–50),
`maxIterations` (1–20), `timeoutSec` (10–600), `quietFrom` / `quietTo` (0–23).

`"telegram": { "mentionPush": false, "quietFrom": 22, "quietTo": 7, "reset": false }`
overrides the bot's behaviour from the yaml (`telegram.mention_push`,
`quiet_from`, `quiet_to`): each field given replaces that override, `reset`
first returns all of them to the configuration. Applies from the next event —
the bot reads them on every push. What is in force, whether it was changed
and the configuration's values come back in `GET /admin/system` (`telegram.
mentionPush` / `quietFrom` / `quietTo` / `custom` / `defaults`). The token stays
in the configuration.

`"mcp": { "workTasks": true, "workTasksWrite": false, "materials": true,
"materialsWrite": false, "graphWrite": false, "reset": false }` switches the MCP
tool groups over the yaml defaults (`mcp.work_tasks`, …), the same way: each
field given replaces that override, `reset` returns to the configuration. A
write group is offered only with its read group on. Applies from the next MCP
request — every group is wired at start and the switches are read on every
listing and call. `mcp.enabled` stays in the configuration. What is in force
comes back in `GET /admin/system` (`mcp.*`, `custom`, `defaults`).

`"mail": { "enabled": true, "senderEmail": "ops@…", "senderName": "OpsCore",
"replyTo": "", "reset": false }` sets outgoing mail over the yaml (`mailer.*`):
each field given replaces that override (an empty string returns that field
to the configuration), `reset` returns everything to the
configuration, the portal key included. The blocks of one PATCH are all
checked before any is written. The live mail client is reconfigured at once —
the next message goes out the new way; a stored configuration mail can't go
out with leaves mail off at start rather than the API down. 422 `invalid_field` with
`details.field` ∈ `senderEmail` (not an address, or mail on with a key and no
sender), `replyTo`. The key is set apart:

### `PUT /admin/mail/key` — system admin

`{ "key": "xkeysib-…" }` stores the Brevo key override; `""` returns to the
configured key. Write-only — no endpoint returns it; `GET /admin/system` says
only where the key in force comes from (`mail.keySource`: `portal` | `config` |
`none`, with `keySetAt` / `keySetBy` for a portal key). 204. 422 `invalid_key`
(shorter than 16 characters or containing whitespace), 422 `invalid_field`
(`senderEmail`) when mail would be on with a key and no sender. The change
journal shows the call with the key masked.

### `POST /admin/mail/test` — system admin

Sends one short message to the caller's own address through the configuration
in force. 200 `{ sentTo }`; 409 `mail_off` when mail does not go out (switched
off or no key); 502 `mail_failed` with the provider's refusal in `message`.

### `GET` · `PUT` · `DELETE /admin/settings/guide-prompt` — system admin

The bot-guide's instruction editor. The guide uses an admin override when one is
set and the file on the server (`guide.prompt_path`, in production
`/etc/conf/brain.md`) otherwise. The instruction is not in the repository and
CI does not ship it: put the file on the server or save the text here.

`GET` → `{ source: custom|file|none, text, fileText, setAt, setBy, maxBytes,
mounted }` — `text` is the instruction in effect, `fileText` the
server file's text. `PUT { "text": "…", "note": "…", "restoredFrom": "PV…" }` stores
the override (applies to the next question; a later change of
the file does not replace it); `note` (optional, ≤ 500 bytes) and
`restoredFrom` (the history version this save brings back) are kept in the
history. `DELETE` drops the override, so the server's file applies again.
Both return the GET shape. 422 `empty_prompt` (use `DELETE` to revert),
422 `prompt_too_large` (`details.maxBytes`, 256 KiB of UTF-8), 422
`note_too_long`, 422 `unknown_version`. 500 `history_failed`
(`details.applied: true`) means the instruction changed but its history
entry did not persist.

Every `PUT` and `DELETE` appends to the history (`guide_prompt_versions`):
`GET /admin/settings/guide-prompt/versions?offset=&limit=` →
`{ versions: [{ id: "PV…", at, by, action: saved|reverted, bytes, note,
restoredFrom }], total, offset }` newest first, without texts (limit ≤ 100,
default 30); `GET /admin/settings/guide-prompt/versions/{id}` → one entry
with its `text` (404 `not_found`). A `saved` entry keeps the full text; a
`reverted` entry has none — what applied then was the server's file.
Restoring is a `PUT` of an older version's text with `restoredFrom`.

### `POST /admin/settings/onec-key` — system admin

Generates a 32-character key, stores it, and returns the plaintext **once** —
the same show-once contract as an admin-issued password.

```json
{ "apiKey": "…32 chars…", "settings": { "onecKeyConfigured": true } }
```

Rotation takes effect on the next request and invalidates the previous key
immediately: there is no overlap window, so 1C must be updated in the same
sitting. 200 rather than 201 — it replaces a value rather than creating a
resource.

### `POST /admin/settings/workstation-key` — system admin

The same for the office PCs' cleanup reports key (`X-API-Key` of
`POST /integrations/workstations/cleanup-runs`): generated, shown once,
`settings.workstationKeyConfigured` / `workstationKeyRotatedAt` /
`workstationKeyRotatedBy` in `GET /admin/settings`, the old key dead at once.
A key of its own, never the 1C key: it lies in `config.json` on every PC,
readable by the PC's user, and opens nothing but that one write.
TRANSITIONAL — one key for every PC until PCs are registered with keys of
their own.

### `POST /admin/settings/onec-audit-runner-key` — system admin

The same for the 1C audit run wrapper's key (`X-API-Key` of
`POST /integrations/onec-audit/runs`): generated, shown once,
`settings.onecAuditRunnerKeyConfigured` / `onecAuditRunnerKeyRotatedAt` /
`onecAuditRunnerKeyRotatedBy` in `GET /admin/settings`, the old key dead at
once. The account the runs are written as is
`PATCH /admin/settings {"onecAuditRunnerEmail": "…"}` (read back as
`onecAuditRunnerEmail`; `""` unsets it): it must name an existing, active
account with the system role `agent`, else 422 `invalid_field` with
`details.field: "onecAuditRunnerEmail"`. The route checks it again on every
run.

### `GET /admin/onec/health` — system admin

Same payload as the machine-facing health endpoint below.

### `GET /admin/onec/log` — system admin

The 50 most recent ingest runs, newest first: `{ "runs": [ … ] }`. Each run
carries entity, op, row count, source IP, duration, per-outcome counts, skip
reasons and any error.

---

## AI assistant

One gateway (`api/internal/ai`) for every feature that asks Claude for a draft.
The Anthropic API key lives in `app_settings` and is **write-only** — no
endpoint returns it. Every call, failed or not, is logged to `ai_usage`.

### `GET /ai/status` — any authenticated user
`{ enabled, defaultModel, models: [{id, label, inputPerMTok, outputPerMTok}] }`.
`enabled` is true only when the admin switch is on **and** a key is set; the UI
hides AI buttons otherwise. `models` are the ones offered (Haiku 5.5, Sonnet
5.6, Opus 5.6). Sonnet 5.5 and Opus 5.5 are superseded: a request naming one
still runs on it, and a stored default or guide model naming one reads, and
runs, as its 5.6 successor.

### `GET /admin/ai` — system admin
`{ enabled, keyConfigured, keyHint?, keySetAt?, keySetBy?, defaultModel, models, hourlyLimit, stats }`.
`keyHint` is `"…" + last four characters`. `stats`:
`{ since, byModel: [{model, calls, errors, inputTokens, outputTokens, costUsd}], window, allTime, recent: [UsageEntry ×10] }`
— `window`/`byModel` cover the last 30 days; cost is estimated from list prices.

### `PATCH /admin/ai` — system admin
Body: `{ enabled?, defaultModel?, hourlyLimit? }`. `hourlyLimit` is the cap on AI requests per person per rolling hour (1–1000, 422 `bad_hourly_limit`; stored as `app_settings.ai_hourly_limit`, unset = 30) — it covers every feature, the bot-guide included, and takes effect on the next request. 422 `ai_key_missing` when enabling without a key, 422 `unknown_model` for a model off the allow-list. Returns the admin view.

### `PUT /admin/ai/key` — system admin
Body: `{ apiKey }`. Stores the key (422 `invalid_key` when shorter than 20 characters or containing whitespace). An empty `apiKey` removes the key **and switches the module off**. Returns the admin view.

### `POST /admin/ai/test` — system admin
One tiny call with the stored key and the default model — works while the switch is off, so a key can be verified before enabling. 200 `{ ok, model, latencyMs, costUsd }`, or the shared AI errors (502 `ai_bad_key` for a rejected key).

## Logs (system admin)

The API keeps its most recent log records (`log_buffer`, default 5000) in an
in-memory ring, served here for the admin Logs screen. The ring resets on
restart. The full history is in the daily JSONL files
(`<log_path stem>-YYYY-MM-DD.log`, e.g. `/var/log/opscore/api-2026-09-30.log`,
dated in `time_zone`, pruned after `log_retention_days`). Those files are read
over SSH; no endpoint serves them.

### `GET /admin/logs` — system admin

Query parameters, all optional:

| Param | Meaning |
|---|---|
| `after` | Seq cursor. Only records newer than this. Used by live polling (`after=<lastSeq>`). |
| `before` | Seq cursor. Only records older than this. Used by "load older" (`before=<oldest seq>`). |
| `level` | Minimum level: `debug` \| `info` \| `warn` \| `error`. |
| `q` | Case-insensitive substring match over the message and rendered attributes. |
| `limit` | 1–1000, default 200. |
| `hideHttp` | `true` drops the access-log lines (`msg == "http"`). |

```json
{
  "entries": [
    { "seq": 812, "time": "2026-09-30T10:14:03.221+03:00", "level": "warn",
      "msg": "tg send failed", "attrs": { "chat": 42, "err": "timeout" } }
  ],
  "ringId": "79521939-9a58-44aa-a35a-fe1d8f62283c",
  "lastSeq": 812,
  "capacity": 5000,
  "stats": {
    "byLevel": { "debug": 0, "info": 790, "warn": 20, "error": 2 },
    "perMinute": [ { "t": 1790752380000, "debug": 0, "info": 14, "warn": 1, "error": 0 } ]
  },
  "file": { "enabled": true, "path": "/var/log/opscore/api-2026-09-30.log" }
}
```

`entries` are newest first. A change of `ringId` means the buffer was
recreated. Discard old cursors and reload without a cursor.
`lastSeq` is the newest record in the ring, whether or not it matches the
filters. Only advance the live cursor from the latest window or a completed
poll, never from a history page. Attributes are
flattened to dotted keys (`group.key`), and error values are rendered as their
message. `stats` covers the whole ring regardless of filters: `perMinute` has
60 buckets for the last hour, oldest first. Requests to this endpoint are
access-logged at Debug, so polling doesn't flood the log it reads.

Errors: `400 bad_param` for an unparsable `after` / `before` / `limit` or an
unknown `level`.

### `GET /admin/system` — system admin

The installation itself, for the administration console's status board: the
Telegram bot's health, outgoing mail and the MCP switches. Read-only; the
parts with settings of their own (1C, AI, the guide) are read from their own
endpoints.

```json
{
  "telegram": {
    "enabled": true, "username": "opscore_bot",
    "lastPollAt": "2026-11-20T12:00:31Z", "lastOkAt": "2026-11-20T12:00:31Z",
    "lastError": "403 Forbidden", "lastErrorAt": "2026-11-20T09:12:04Z", "lastErrorMethod": "sendMessage",
    "failures24h": 1, "since": "2026-11-19T22:04:10Z",
    "mentionPush": true, "quietFrom": 21, "quietTo": 8, "custom": false,
    "defaults": { "mentionPush": true, "quietFrom": 21, "quietTo": 8 }
  },
  "mail": {
    "enabled": true, "switch": true, "provider": "brevo",
    "sender": "ops@example.com", "senderName": "OpsCore", "replyTo": "",
    "keySource": "config", "custom": false,
    "defaults": { "enabled": true, "sender": "ops@example.com", "senderName": "OpsCore", "keySet": true }
  },
  "mcp": {
    "enabled": true, "endpoint": "https://ops.example.com/api/v1/mcp",
    "workTasks": true, "workTasksWrite": false,
    "materials": false, "materialsWrite": false, "graphWrite": false,
    "oauthClients": 3, "custom": false,
    "defaults": { "workTasks": true, "workTasksWrite": false, "materials": false, "materialsWrite": false, "graphWrite": false }
  }
}
```

`telegram` is what this API process has seen of the Bot API since `since`
(in memory — a restart starts over): `lastPollAt` is the last `getUpdates`
Telegram answered, at least every 30 s while the bot receives messages;
`failures24h` counts calls that failed or got a non-2xx answer, except 403 —
a person who blocked the bot, not a failure of it. With no token `telegram` is `{"enabled": false,
"failures24h": 0, …}` and the yaml settings. `mail.enabled` says mail actually goes out (the switch is on and a key is
in force); `switch` is the switch alone. The key is never reported, only
`keySource`. A write switch reads `true` only with its
read switch on. `oauthClients` is left out when the count could not be read.
`mcp.endpoint` is the address a connector is given (`public_url` + `/api/v1/mcp`),
set only while MCP is on.

### `GET /admin/audit` — system admin

The administration journal, newest first: `{ entries: [{ id, at, actor, method,
route, params?, body?, status }], more }`. Query: `before` (an entry `id` — page
back from the oldest entry shown; ids are time-ordered, so no entry is skipped
or repeated), `actor` (an email), `limit` (1–500, default 100).

Every successful (`< 400`) non-GET request through the admin route groups —
everything behind `RequireSystemAdmin` — is journaled by one middleware
(`internal/audit`), so a new admin endpoint needs nothing to be recorded.
`route` is chi's pattern without `/api/v1` (`/users/{id}`), `params` its path
values. `body` is the JSON that was sent: a value whose key has a part (camelCase /
snake_case) like `key`, `password`, `secret`, `token`, `pin`, `auth`,
`authorization`, `jwt`, `cookie`, `credential`, `signature` reads `***`, strings are cut at 200 characters,
arrays at 50 items; a file upload or a body over 64 KB is left out. Dry runs
(`…/preview`, `…-preview`) and `POST /admin/ai/test` are not journaled.
Entries are kept a year (TTL index on `at`).

### Access to services — system admin

The services that sign in through OpsCore and who holds which role in each
(`service_clients`, `service_grants`, `service_access_log`). Every change is
also in the administration journal.

- `GET /admin/services` → `{ services: [{ id, name, redirectUris, roles: [{ code, nameEn, nameUk }], active, createdAt, createdBy, secretRotatedAt, people }], setup: { issuer, ready } }` — `ready` is false while no signing key is configured.
- `POST /admin/services` `{ id, name, redirectUris, roles, active? }` → 201 `{ service, secret }`. The secret is in this answer only. 422 `invalid_client_id` / `invalid_name` / `invalid_redirect_uri` / `invalid_roles` (`details.field`), 409 `client_id_taken`. `id`: `^[a-z][a-z0-9-]{2,39}$`, not 32 hex chars (the shape of an MCP client's id). Redirect URIs: 1–10, `https`, `http` only on loopback, no fragment. Roles: 1–20, code `^[a-z][a-z0-9_]{0,31}$`, both names.
- `GET /admin/services/{id}` → `{ service, grants: [{ userId, clientId, role, grantedBy, grantedByName, grantedAt, updatedAt, name, email, active }], setup }`.
- `PATCH /admin/services/{id}` `{ name?, redirectUris?, roles?, active? }` → `{ service }`. 409 `role_in_use` (`details.role`) when a dropped role is held.
- `POST /admin/services/{id}/secret` → `{ secret, secretRotatedAt }`; the old secret stops at once.
- `PUT /admin/services/{id}/grants/{userId}` `{ role }` → the grant with the person. 422 `unknown_role`, 404. Journaled as `grant` or `role_change`.
- `DELETE /admin/services/{id}/grants/{userId}` → 204, 404. Journaled as `revoke`. The person's session in the service ends at its next refresh.
- `GET /admin/service-grants?user=` → `{ grants: [{ …grant, serviceName, roles }] }` — one person's services.
- `GET /admin/service-log?client=&user=&limit=` → `{ events: [{ id, at, kind: grant|role_change|revoke|login, clientId, userId, userName, actorId, actorName, role, prevRole, result: ok|no_access|inactive|bad_password }] }`, newest first, limit ≤ 500 (default 100). Kept a year.

### `GET /admin/oauth-clients` — system admin

Every dynamically registered MCP OAuth client, newest first:
`{ clients: [{ id, name?, redirectUris: string[], createdAt }] }`. Clients are
public — nothing secret is stored or returned.

---

## 1C ingest (machine-authenticated)

`/api/v1/integrations/onec/*`. **Outside the JWT group** — the caller is a
machine, not a user. Authentication is a shared secret in `X-API-Key`, stored in
`app_settings` and rotatable from the admin UI.

Layered defences, since this is internet-facing and can write the org structure:
constant-time key comparison, an optional source-IP allowlist
(`onec.allow_cidrs` in config — deliberately *not* in `app_settings`, because a
typo entered through the UI would leave no way back), and a 1 rps / burst 5 rate
limit.

Common to every endpoint:

- 401 `invalid_api_key` — wrong or missing `X-API-Key`.
- 503 `onec_disabled` — no key configured. **Unconfigured means closed, never open.**
- 403 `forbidden_source` — source address outside `allow_cidrs`.
- 429 `rate_limited`.
- `?dryRun=1` on any `POST` returns the diff that would be applied, writing nothing.

### Accepted body shapes

Every `POST` takes **one row, a list of rows, or an OData response** — all
three are equivalent, so 1C can send whichever it already has:

```json
{ "Ref_Key": "…", "Description": "IT department" }
```
```json
[ { "Ref_Key": "…", "Description": "IT department" },
  { "Ref_Key": "…", "Description": "Sales department" } ]
```
```json
{ "odata.metadata": "…", "value": [ { "Ref_Key": "…" }, { "Ref_Key": "…" } ] }
```

Unknown fields are tolerated: 1C entities carry many columns OpsCore doesn't
model (`ИНН`, `Паспорт`, `Инвалид`, `Склад_Key`, `Фирма_Key`…), and a new one
appearing upstream must not start rejecting the payload. The zero-GUID
`00000000-0000-0000-0000-000000000000` is normalised to `""` everywhere, and
1C's year-1 null date (`0001-01-01T00:00:00`) to an absent value.

### Batch limits

| Endpoint | Max rows per request | Why |
|---|---|---|
| `units`, `assignments` | 2000 | one indexed upsert per row; the cap bounds memory and response size |
| `employees` | 100 | provisioning a new account runs bcrypt at cost 12 — ~230 ms per hash on the deployment hardware. The server enforces a 30 s request timeout, so ~130 new accounts is the hard ceiling; 100 leaves margin and turns the failure into a clear error rather than a timeout with the work half done |

Over the cap returns 422 `batch_too_large` with `details: {max, got}` **before
anything is written**. Recovery is to split and re-send: upserts are keyed on
`Ref_Key`, so rows already applied are no-ops and nobody is re-mailed.

The welcome mail is dispatched asynchronously, so provider latency never
counts against the request. `mailed` in the response therefore means "handed
to the mailer", not "delivered" — which was always true, since provider-side
delivery is async regardless.

Response shape for every write:

```json
{ "created": 3, "updated": 12, "retired": 0, "skipped": 1,
  "reasons": ["row 4 [abc-…]: Ref_Key is required"],
  "provisioned": ["jane.doe@example.com"], "mailed": 1, "dryRun": false }
```

`reasons` is capped at 50 entries so a systematic mapping error can't return a
response larger than the request.

**Nothing is ever hard-deleted.** Units go `active: false`, people go
`account_state: inactive`, assignments lose `actual`. A departed employee still
authored tasks and comments; a retired department still owns closed work.
Re-upserting the same `Ref_Key` revives the row — that is the documented way to
undo a deletion.

**Writes accept whatever arrives.** No cross-entity validation, no required
ordering: a position may land before its department, an assignment before its
employee. Broken references surface in `problems` on the next read and as
`orgtree.*` warnings in the log; they are never repaired, and they clear
themselves when the missing row arrives.

### `POST /integrations/onec/units`

Upserts `ШтатноеРасписание` rows keyed on `Ref_Key`, in 1C's native field
names. A row whose `Parent_Key` is the zero-GUID is a **department**;
a row with a real parent is a **position inside it** — or, when other rows name
it as their parent, a **subunit** of the department. The department is always
the top-level row: everyone under it, in any subunit, reads its work.

Fields read (everything else is ignored):

| 1C field | Meaning |
|---|---|
| `Ref_Key` | identity — **required**, the upsert key |
| `Parent_Key` | owning department; zero-GUID or absent = a root |
| `Description` | display name |
| `Руководитель` | boolean on a position row: whoever holds this post heads the unit the post sits in and everything beneath it. One per unit; `null` = false |
| `Тимлид` | boolean on a position row: whoever holds this post is a **team lead** — manages the tasks and projects of the unit the post sits in and everything beneath it, accepts the work they hand to anyone in the department, and gets that unit's escalations. No headship: payment requests, vacation approval and the chief-only screens stay with `Руководитель`. Any number per unit, `Совместитель` holders included; `null` or absent = false |

Full request — a department with two positions under it, plus a second
department, in one call:

```json
[
  {
    "Ref_Key": "88dff5aa-7474-11f0-b813-020000018000",
    "Parent_Key": "00000000-0000-0000-0000-000000000000",
    "Description": "IT department",
    "Руководитель": null
  },
  {
    "Ref_Key": "027d14f0-78e5-11f0-b814-020000018000",
    "Parent_Key": "88dff5aa-7474-11f0-b813-020000018000",
    "Description": "Head of IT",
    "Руководитель": true,
    "Тимлид": false
  },
  {
    "Ref_Key": "3c9a1b22-78e5-11f0-b814-020000018001",
    "Parent_Key": "88dff5aa-7474-11f0-b813-020000018000",
    "Description": "System administrator",
    "Руководитель": null
  },
  {
    "Ref_Key": "5f2e77ac-7474-11f0-b813-020000018002",
    "Parent_Key": "00000000-0000-0000-0000-000000000000",
    "Description": "Sales department",
    "Руководитель": null
  }
]
```

Response:

```json
{ "created": 4, "updated": 0 }
```

Order doesn't matter — a position may be sent before its department, in a
different request or a different day. Until the parent arrives the position is
reported under `dangling_parent` on the health endpoint and treated as a root.

Errors: 422 `empty_payload`, 422 `batch_too_large`, 400 `invalid_json`,
413 `body_too_large` (8 MiB cap).

### `DELETE /integrations/onec/units/{ref}`

Soft-deletes one unit.

Errors: 404 `not_found`; 409 `unit_not_empty` when it still has active children
or members — pass `?cascade=1` to deactivate the whole subtree. Cascading has to
be asked for explicitly: accidentally deleting a parent is the one destructive
mistake per-entity pushes make easy, and this is the guard for it.

### `POST /integrations/onec/employees`

Upserts `Сотрудники` rows and provisions accounts.

Fields read (everything else is ignored):

| 1C field | Meaning |
|---|---|
| `Ref_Key` | identity — **required**, the upsert key and the permanent link to this person |
| `Фамилия`, `Имя`, `Отчество` | surname, first name, patronymic: composed into the display name, in that order |
| `Description` | fallback name when the structured fields are blank |
| `Емейл` | email, lower-cased; **empty means a `no_login` account** |
| `Телефон`, `Адрес` | phone and address, copied when non-empty |
| `ДатаРождения` | birth date; 1C's `0001-01-01T00:00:00` null is treated as absent |

Full request — three employees covering all three provisioning paths:

```json
[
  {
    "Ref_Key": "731d95ef-dedb-11e9-b6de-020000010d00",
    "Description": "Doe",
    "Фамилия": "Doe",
    "Имя": "Jane",
    "Отчество": "Marie",
    "Емейл": "jane.doe@example.com",
    "Телефон": "+380500000000",
    "Адрес": "Kyiv",
    "ДатаРождения": "1990-05-20T00:00:00"
  },
  {
    "Ref_Key": "dfeec4c1-7f61-11f1-9d9b-02000039a0b3",
    "Description": "Roe",
    "Фамилия": "Roe",
    "Имя": "",
    "Отчество": "",
    "Емейл": "",
    "Телефон": "",
    "Адрес": "",
    "ДатаРождения": "0001-01-01T00:00:00"
  },
  {
    "Ref_Key": "9b1d4e70-8a02-11f1-9d9b-02000039a0c7",
    "Фамилия": "Smith",
    "Имя": "John",
    "Емейл": "john.smith@example.com"
  }
]
```

Response — the first and third get credentials, the second becomes `no_login`:

```json
{
  "created": 3,
  "updated": 0,
  "provisioned": ["jane.doe@example.com", "john.smith@example.com"],
  "mailed": 2
}
```

The second row shows the shape that matters most in practice: only `Фамилия`
populated, everything else blank. That person appears in the org tree and
headcount but cannot sign in until 1C supplies an address.

Identity resolves by `onec_ref` first, then lowercased email, then create — so a
changed address updates the person rather than creating a second row. Name is
composed `Фамилия + Имя + Отчество`, falling back to `Description`.

Provisioning:

- **Email present** → credentials generated, `must_change_password` set,
  `account_state: active`, welcome mail sent **if `onecWelcomeMail` is on**.
- **Email absent** → `account_state: no_login`, no password hash. Appears in the
  org tree and headcount, cannot sign in, cannot be assigned work. 1C leaves
  `Емейл` blank often enough that skipping these would leave visible holes in
  the org chart.
- **Email arrives later** → the `no_login` row is promoted: credentials
  generated, mail sent, state flipped to `active`.
- **Already has credentials** → an address change never regenerates a password
  or re-sends mail. 1C owns the identity, not the secret.

Only non-empty incoming values overwrite existing data: 1C omits fields it
doesn't track, and treating absent as "clear this" would wipe what an admin
entered by hand.

What a push may not do to an account, whoever holds the key:

- An admin's or agent's address stays; it changes only in OpsCore. The row's other fields apply and `reasons` says so.
- A row found by address, whose account is linked to another `ref`, changes nothing and `reasons` says so: an admin merges.
- Any other address change ends the person's sessions and mails the old address (`email-changed`, no switch).

### `DELETE /integrations/onec/employees/{ref}`

For an admin or agent account, retires the positions only: the account stays active and `reasons` says so.
For anyone else, sets `account_state: inactive` and retires the person's positions. Login then
returns 403 `account_disabled`, and so does `POST /auth/refresh` — without that
second check a departed employee's 30-day refresh token would keep minting
access tokens for a month.

Errors: 404 `not_found`.

### `POST /integrations/onec/assignments`

Upserts `ДолжностиСотрудников` rows, keyed on the composite
`(Сотрудник_Key, Должность_Key)` since 1C sends no `Ref_Key` for this entity.

Fields read (everything else — `Фирма_Key`, `Склад_Key` — is ignored):

| 1C field | Meaning |
|---|---|
| `Сотрудник_Key` | the employee — **required** |
| `Должность_Key` | the position row in `ШтатноеРасписание` — **required** |
| `Актуальность` | current or historical; `false` rows are stored but ignored when resolving a department |
| `Совместитель` | part-time / secondary post; loses to a full-time row |
| `Period` | effective date; breaks ties between rows of equal standing |

Full request — one full-time post, one part-time second post for the same
person, and one superseded historical row:

```json
[
  {
    "Period": "2026-07-13T00:00:00",
    "Фирма_Key": "00000000-0000-0000-0000-000000000000",
    "Сотрудник_Key": "dfeec4c1-7f61-11f1-9d9b-02000039a0b3",
    "Склад_Key": "bf1eb483-e872-11ef-b803-020000018000",
    "Должность_Key": "027d14f0-78e5-11f0-b814-020000018000",
    "Актуальность": true,
    "Совместитель": false
  },
  {
    "Period": "2026-07-13T00:00:00",
    "Сотрудник_Key": "dfeec4c1-7f61-11f1-9d9b-02000039a0b3",
    "Должность_Key": "3c9a1b22-78e5-11f0-b814-020000018001",
    "Актуальность": true,
    "Совместитель": true
  },
  {
    "Period": "2024-01-15T00:00:00",
    "Сотрудник_Key": "731d95ef-dedb-11e9-b6de-020000010d00",
    "Должность_Key": "5f2e77ac-7474-11f0-b813-020000018002",
    "Актуальность": false,
    "Совместитель": false
  }
]
```

Response:

```json
{ "created": 3, "updated": 0 }
```

Because the identity is the `(Сотрудник_Key, Должность_Key)` pair, re-sending
any of these updates the existing binding rather than adding a duplicate — 1C
sends no `Ref_Key` for this entity.

A person's primary position — the one that decides their department — is
chosen from their `Актуальность: true` rows: full-time over `Совместитель`,
then most recent `Period`, then lowest position id for a stable answer. In the
example above the employee's department is the one containing
`027d14f0-…` (the full-time post), and the part-time post does not override it.

Headship is the exception: a department's head is whoever holds its chief
position (`Руководитель: true`) through any actual row, `Совместитель`
included. If the chief post is double-staffed, the full-time holder wins.

### `DELETE /integrations/onec/assignments?employee={ref}&position={ref}`

Clears `Актуальность`, which is 1C's own semantics for "no longer current".

Errors: 400 `missing_key`, 404 `not_found`.

### `GET /integrations/onec/{units,employees,assignments,products,stock}`

Read-back for reconciliation: what OpsCore currently holds, so 1C or an operator
can diff against the source. Incremental pushes can drift silently if 1C misses
a call; there's no way to prevent that server-side, so the fix is to make it
findable. The `employees` shape is deliberately narrow (ref, email, name,
account state, unit) — no phone, address or contract data. `products` and
`stock` are narrower still — keys only, under the names 1C pushed
(`Ref_Key`; `Товар_Key` + `Склад_Key` for a stock row) — and leave out what
OpsCore has retired, because the driver retires here whatever its own
selection no longer contains and a retired row coming back would be retired
again on every run.

`GET /integrations/onec/payment-requests` leaves out **provisional** rows: the
ones OpsCore writes itself the moment 1C accepts a draft from the request form
(`PUT /requests/{id}` answered with a ref and number), so the author's link to
the request works before the next exchange. Such a row is never offered to 1C
as one it already pushed; the first `POST /integrations/onec/payment-requests`
with that `Ref_Key` replaces it whole and drops the mark, and a provisional
write never touches a row 1C has pushed. `GET /payment-requests/{ref}` carries
`"provisional": true` while the row is OpsCore's own.

### `GET /integrations/onec/health`

```json
{
  "treeBuiltAt": "2026-07-29T08:15:00Z",
  "units":       { "count": 42, "lastWrite": "…", "ageHours": 3.2, "stale": false },
  "activeUnits": 40,
  "employees":   { "count": 31, "lastWrite": "…", "ageHours": 3.2, "stale": false },
  "assignments": { "count": 35, "lastWrite": "…", "ageHours": 200.1, "stale": true },
  "problems": [{ "kind": "headless_unit", "ref": "…", "refName": "Marketing", "relatedRef": "…", "relatedRefName": "…", "detail": "…" }],
  "problemsByKind": { "headless_unit": 1 },
  "unnamedEmployees": [{ "ref": "…", "email": "…", "name": "Doe" }]
}
```

`unnamedEmployees` — people 1C sent without a first name or a surname (departed
people excluded). Their display name can't be put in "First Last" order and
shows as sent; the fix is filling `Фамилия` / `Имя` in 1C and pushing them again.

`stale` means no successful write for that entity in 7 days. Because pushes are
incremental, "nothing changed" and "the job died" look identical from here —
write age is the only available signal, which is why it's surfaced rather than
buried.

`problems` kinds: `dangling_parent`, `self_parent`, `cycle`, `depth_exceeded`,
`unknown_position`, `unknown_employee`, `unassigned_employee`, `headless_unit`,
`vacant_chief_position`, `multiple_chief_positions`.
Each doubles as the `orgtree.<kind>` log key.

`ref` is the offending 1C `Ref_Key`, kept because that is what an operator
searches 1C by. `refName` is what it resolves to here — a unit name, or the
address of the employee it points at — so the screen has something to show
other than a GUID. It is absent exactly when the ref is unresolvable, which
for several kinds *is* the problem being reported. `relatedRef` /
`relatedRefName` are the second key involved, when there is one:
the missing parent for `dangling_parent`, the employee for
`unknown_position`. `detail` is English prose for the log; clients phrase the
row from `kind` instead.

## 1C notifications for the team (`notices`)

1C raises a notification about one of its objects — today, stock of an SKU on
a warehouse — and OpsCore delivers it to the people an admin set for that
notice type: a row in the OpsCore inbox (`notifications`, kind `notice`) and a
Telegram message to whoever has the bot linked (outside quiet hours). Nobody
is set by default; a type with nobody delivers nothing.

### `POST /integrations/onec/notifications`

Same perimeter as every `/integrations/onec/*` route: `X-API-Key` (the 1C key
from `app_settings`, rotated on `/admin/integrations/onec`), the optional
`onec.allow_cidrs`, the rate limit, the 401 / 403 / 429 / 503 `onec_disabled`
answers above. Body: one event, a list of them, or an OData `{"value": [...]}`
— at most **200** per request. Unknown fields are ignored.

1C sends **data, not wording**: for a stock type the event carries `stock`,
and OpsCore writes the Ukrainian title and text itself (inbox and Telegram,
one event and a group alike).

```json
[{
  "type":     "stock_low",
  "dedupKey": "BASE0930|00008|stock_low|2026-12-04",
  "url":      "https://b2b.example.com/catalog/BASE0930",
  "stock": {
    "sku":       "BASE0930",
    "name":      "Pro Base 09, 30 ml",
    "warehouse": "B2B warehouse Ukraine",
    "available": 154,
    "threshold": 159.9,
    "day":       "2026-12-04"
  }
}]
```

| Field | | |
|---|---|---|
| `type` | required | `stock_back_in_stock` — the stock reached the threshold (minimum × coefficient, the same event that goes to the portal); `stock_low` — the stock fell to the threshold. Any other value: 422 `unknown_type` |
| `dedupKey` | required, ≤ 300 | names the event: **SKU + warehouse + event** (a day may close it, as above). Don't put a time or a run id in it — that defeats deduplication |
| `url` | optional, ≤ 1000 | absolute `http(s)` link without credentials, opened from the inbox row in a new tab; anything else is 422 `invalid_url` |
| `stock` | required for `stock_*` | the crossing, below; missing → 422 `required` (`field: "stock"`) |
| `stock.sku` | optional, ≤ 100 | the article; becomes the notice's `objectKey` (monospace, searchable). Empty → the product is named by `name` alone |
| `stock.name` | required, ≤ 300 | the product's name, without the article |
| `stock.warehouse` | required, ≤ 200 | the site / warehouse name as people know it |
| `stock.available` | required, number | pieces left; a string is 400 `invalid_json` |
| `stock.threshold` | required, number ≥ 0 | minimum × coefficient; negative → 422 `invalid_number` |
| `stock.day` | required, `YYYY-MM-DD` | the day of the crossing (for `stock_back_in_stock` the portal's `restocked_at`); anything else → 422 `invalid_date` |

`subject`, `text` and `objectKey` are **not sent** for a stock type — if they
are, they are ignored. They stay in the model for future types without data
(`subject` required, ≤ 200; `text` ≤ 2000; `objectKey` ≤ 200); none exists yet.

**Wording.** Quantities are rounded to whole pieces; the product is
`name (sku)`, or `name` when `sku` is empty.

- One event — title "At minimum stock: Pro Base 09, 30 ml
  (BASE0930)" / "Back in stock: …", text "B2B warehouse Ukraine: 154 pcs
  (threshold 160)".
- A group (below) on one warehouse — heading "At minimum stock — B2B
  warehouse Ukraine: 9", a line per event "Pro Base 09, 30 ml (BASE0930) —
  154 pcs (threshold 160)".
- A group across warehouses — heading "At minimum stock: 9", the
  warehouse on each line: "… (BASE0930) — B2B warehouse Ukraine: 154 pcs
  (threshold 160)".

The trace on `GET /admin/notices/events` keeps the title and text written for
each event and its `stock` as sent.

**Deduplication.** A `dedupKey` delivered within the last **24 hours** is a
repeat: it reaches nobody, comes back as `duplicate`, and is counted on the
admin trace. The check and the mark are one conditional Mongo upsert, so two
1C jobs sending the same event at once deliver it once. 24 hours covers a
re-run of the scheduled job and a retry after a timeout, and keeps a stock
hovering at its threshold from paging people on every pass; the same crossing
a day later is delivered again. 1C still sends only on a crossing (T524e3e1d)
— OpsCore's window is the safety net, not the detector. A `no_recipients`
event leaves no mark, so once people are set the same event goes out.

**Grouping within a request.** The fresh events of one type in one request —
duplicates left out — reach each recipient as **one** inbox row and **one**
Telegram message (the recipients are set per type, so a type's events share
them). A single fresh event reads as written above. Several read as a heading
and a line per event (see *Wording*), in the order sent; `objectKey` and the
link stay only when every event of the group has the same, otherwise they are
empty. The inbox text is capped at 4000 characters: lines
past it are dropped whole and the last line says "… and N more". Telegram gets
every line; over its limit the message is split between lines into parts
headed «… (1/3)», key and link on the last. Grouping changes only what people
read: deduplication, the trace on `GET /admin/notices/events` and `results`
stay per `dedupKey`. Groups go out in the order their type first appears in
the batch.

**Validation is per batch:** one bad event refuses the whole request with 422
before anything is delivered — `details: {index, field, dedupKey}`, codes
`required`, `unknown_type`, `too_long`, `invalid_url`, `invalid_number`,
`invalid_date` (`field` is `stock.<name>` for the stock fields); also `empty_payload`,
`batch_too_large` (`{max, got}`), 400 `invalid_json`.

`?dryRun=1` validates and counts recipients, delivers and marks nothing.

`200`:

```json
{ "delivered": 1, "duplicates": 1, "noRecipients": 0,
  "results": [
    { "dedupKey": "SKU-GL-012|UA|stock_back_in_stock", "status": "delivered", "recipients": 3 },
    { "dedupKey": "SKU-GL-007|PL|stock_low", "status": "duplicate", "recipients": 0 }
  ] }
```

`status`: `delivered` | `duplicate` | `no_recipients` | `dry_run`, in the order
sent. 500 `db_error` means a store failed part way: `details.results` holds
the events of the types already done (in the order sent), every key of the
failing type's group was released — **resend the same batch**,
delivered events come back as `duplicate`. Each request is a run in
`onec_sync_log` (entity `notifications`, `created` = delivered, `skipped` =
duplicates + no recipients), shown on the 1C integration page.

What 1C does on each answer: 200 — done, whatever the statuses; 422 — fix the
event named in `details`, don't retry as is; 401 / 503 — key or integration
off, alert the operator; 429 / 5xx / timeout — retry the same batch later.

### `GET /admin/notices` — system admin

```json
{ "dedupWindowHours": 24,
  "types": [{ "type": "stock_back_in_stock",
              "recipients": [{ "id": "…", "name": "…", "email": "…", "active": true, "telegram": true }] },
            { "type": "stock_low", "recipients": [] }] }
```

Every known type, in order. Recipients are stored by account id and resolved
on every delivery: `active: false` — the account can no longer sign in (or is
an agent's) and receives nothing; a removed account is listed with its id only.

### `PUT /admin/notices/{type}/recipients` — system admin

`{"emails": ["…", "…"]}` — the whole list, replacing the stored one (empty
clears it). Answers the type as `GET` lists it. 404 `unknown_type`; 422
`unknown_user` / `user_inactive` with `details.email`. Journaled.

### `GET /admin/notices/events?limit=50` — system admin

`{ "events": [ … ] }` — the dedup keys last seen, newest first (≤ 200): the
last delivered event (`type`, `subject`, `text`, `objectKey`, `url`, the
addresses it reached), `firstAt`, `lastAt` (last delivery), `seenAt`,
`delivered` (times), `repeats`, `repeatAt`. A key not seen for 90 days is
dropped (TTL on `seen_at`).

## Payment request form: reading the document

**Formats a payment request takes** (agreed with 1C, Td81b6fb8): what the
request's page shows and the parser reads — PDF (`.pdf`), JPEG (`.jpg`,
`.jpeg`), PNG (`.png`), and a signature container (`.p7s`) with one of those
inside. Nothing else: not WebP, GIF, HEIC, TIFF, Word or Excel. `POST /files`
with `scope=payment_request_draft` checks the stored type (`files.PaymentDocument`)
and refuses anything else with 415 `bad_type`; a draft that still holds such a
file (one attached before the list) is refused at Send and by the parse below
with `bad_type`, the author removes the file. 1C refuses the same in
`PUT /requests` and `POST /disputes` (400 `VALIDATION`, `files[i].name`,
code `bad_type`). Files that come from a request's basis document, and
requests filed before, are not covered: their page offers the download.

A ZIP of such files is taken too (T2bab2d7b): up to 10 MB, one of the draft's
files like any other (`application/zip`, by its bytes — an Office document is
not one). It is laid out and read by the server, see «Payment request
archives» below; the invoice parse leaves it out.

## Payment request archives (T2bab2d7b)

A ZIP attached to a draft, or one a request made in 1C carries among its own
files, is unpacked in memory and each file in it becomes a file of the request
of its own, `origin: auto` (1C's `Файлы` table, kept apart from the ones a person
attached, `manual`). Every file is read by the model (`ai`, feature
`payment_archive`; one allowance of the person per archive, not per file), and
the server adds up what was bought.

**Unpacking.** At most 100 entries, 15 MB unpacked (counted as read, so a
lying header changes nothing), 10 MB a file. A broken archive, one over 10 MB,
over 100 entries or over 15 MB unpacked is refused whole (`zips[].state:
refused`, `error`: `corrupt_archive`, `archive_too_large`, `too_many_entries`,
`unpacked_too_large`). Folders, `__MACOSX/`, `._*`, `.DS_Store`, `Thumbs.db`,
`desktop.ini` are passed over in silence; any other entry not taken is listed
in `skipped[]` with a `reason`: `bad_type` (not PDF, JPEG, PNG, `.p7s` by its
bytes), `encrypted`, `nested_archive`, `corrupt`, `empty`, `file_too_large`,
`duplicate_file` (the same SHA-256 as a file already there — in the archive or
attached), `too_many_auto` / `too_large_auto` (the request's laid-out files
past 100 / 15 MB). Paths are dropped, names without the zip UTF-8 flag are read
as CP866, repeated names get « (2)».

**Reading.** In the background, four at a time; a failure that may pass (rate
limit, upstream, truncated) is tried again at 30 s and 2 min, then the file is
`failed` and `POST …/archive/retry` reads it again. Each file is a document or
not (`doc.isDocument`); a document carries its type (`receipt`, `invoice`,
`waybill`, `payment`, `other`), seller, fiscal number, number, date-time, currency (none
read = UAH), total, `vat` (the VAT sum as printed, absent when none is or the
file was read before the field), `discount` (the discount on the whole
document as printed, a sum `1758.75` or a percent `35%`; absent like `vat`) and
lines `{name, quantity, amount}`. The model
never adds up: the code does, in kopecks. When the prices leave VAT out — the
lines and `vat` make the total to the kopeck — the VAT is a line of its own,
«ПДВ», without a quantity and with no `check`; several documents' VAT in one
currency is one line. A discount works the same way: a percent is taken of the
lines' sum, to the nearest kopeck, and when the lines less the discount (with
`vat` added, if the prices leave it out) make the total, it is a «Знижка» line
with a negative amount and no `check`. Any other document whose lines do not make its total
gets `check: lines_mismatch` and a line "Difference from the total of <document>" (in Ukrainian)
for the difference; no total read → `no_total`, the lines' sum is taken;
neither → `no_amount`. A document with a total and no lines is one line named
"Receipt No. N of DD.MM.YYYY" (in Ukrainian) (or the file name). The same receipt twice (fiscal
number + number, else seller + date-time + total) is counted once — the later
file has `duplicateOf`. So is one purchase documented twice: the same invoice
(or waybill) by number, seller and total, and an invoice with its waybill — the
same seller, currency and total, dates within 60 days, and lines that agree
(the same sums, a common name, or none read on one of them); one invoice takes
one waybill. A payment instruction (`type: payment`, or 1C's kind `payment`)
stays out of the list. The same bytes (SHA-256) are read by the model once,
whichever request they come in.

**The files a person attached** (T7ce2e7ed) — PDF, JPEG, PNG, `.p7s` — are read
the same way into the same list, with or without a ZIP; in `files[]` they have
`origin: "manual"`, a laid-out one has no `origin`. They stay the person's:
never sent to 1C as `auto`, not counted against the 100 files / 15 MB, nor in
`sellers`. A draft's files are read as they are attached and leave the list
when deleted. A request in 1C is read when 1C pushes it with a new
`ДатаИзменения` (change date): the push only marks the mirror row (`files_due`), about 30 s
later a worker asks `GET /requests/{ref}/document` and compares the files with
the ones read. A repeated push with the same `ДатаИзменения` marks nothing; a
request last changed more than a day before the first start of this release is
never marked (`payment_request_scan`).

**The list** (`items`): one line per normalised name and currency, sums and
quantities added, `files` — every file it came from, the first one first (that
is the `file_sha256` 1C gets); `totals` — one per currency. `sellers` counts
the different sellers; with operation `supplier` more than one is a Send error
`{field: "files", code: "several_suppliers"}`. For other operations sellers are
not compared.

**The amount.** A draft's amount is the archives' total only when everything is
read and the total is in one currency, the request's
(`GET …/archive?currency=` answers it as `amount`; the form puts it in a field
the author has not typed over), and only with a document from a ZIP in it: the
amount of a draft with attached files alone is the invoice parse's. A request
made in 1C keeps its amount.

### Request form: filling the counterparty card (T709715ce, Te69c9835)

A draft filled from a document (`fromDocument`) whose payee is a counterparty
picked from 1C sends `analytics.fill: {edrpou}` in `PUT /requests/{id}` — the
payee's code read off the document, only once the author confirmed it
(`confirmed.code`) and it passes the checksum. 1C writes it only into an empty
card field. Nothing is sent for a cost article, a new supplier or a typed
draft; the name read off a document is not confirmed by the author, so
`full_name` is not sent, and `inn` is not read. 1C's answer is kept on the sent
draft as `fill: {filled[], mismatches[{field, card, sent}], errors[{field,
message}]}` and shown in the form; a refused card does not stop the request.

### Request form: pay method `link` (Te69c9835)

`payMethod` of a draft is `account | card | cash | link`. With `link` the draft
carries `paymentUrl` (an http or https address with a host and no spaces) and no
`account` / `card`; with any other method `paymentUrl` is dropped on save.
Send's local check answers `{field: "paymentUrl", code: "required"}` for an
empty link and `bad_url` for one that is not http(s); 1C's errors on
`payment_url` come back under the same field. A new supplier may be paid by
link. `GET /payment-requests/{ref}` carries `paymentUrl` when 1C sends
`СсылкаНаОплату` (payment link); lists don't.

The card also carries `bankAccess` — whether the bank gateway may pay from the
request's cash desk (`cashIban` against its payment accounts, read live, kept
10 min): `connected` | `not_connected`. Absent for a cash desk with no account,
and when the bank gateway is off or does not answer within 2 s; lists don't have it.

### `GET /payment-request-drafts[?open=1]`

Returns the caller's drafts as `{items, hasMore}`, up to 50 at a time, newest first.
With `open=1` the server excludes sent drafts before pagination. Omit it to include
sent drafts. For the next page pass the last item's `id` and `updatedAt` unchanged
as `afterId` and `afterAt` (RFC 3339). An incomplete or malformed cursor returns 400.

### `GET /payment-request-drafts/{id}/archive[?currency=]`

The draft's author. 200:

```json
{
  "zips": [{ "sha256": "…", "name": "receipts.zip", "fileId": "F…", "state": "done", "laid": 30 }],
  "files": [{ "sha256": "…", "name": "IMG_0001.jpg", "mimeType": "image/jpeg", "sizeBytes": 141022, "state": "done",
              "doc": { "isDocument": true, "type": "receipt", "sellerName": "…", "currency": "UAH", "total": "245.50" },
              "label": "Receipt No. 1832 of 03.12.2026", "total": "245.50" }],
  "skipped": [{ "zip": "receipts.zip", "name": "notes.txt", "reason": "bad_type" }],
  "items": [{ "name": "Water 1.5 l", "quantity": "6.000", "amount": "120.00", "currency": "UAH", "files": ["…", "…"] }],
  "totals": [{ "currency": "UAH", "amount": "3120.40" }],
  "sellers": 1, "busy": false,
  "progress": { "total": 30, "done": 30, "failed": 0, "pending": 0 },
  "amount": "3120.40"
}
```

`files[].state`: `pending`, `done`, `failed` (`error`: `ai_disabled`, `unreadable`,
an `ai_*` code); `payment: true` on a laid-out file 1C has as a payment
instruction. `busy`: an archive is unpacked or a file read; Send of a draft with
a ZIP then answers 409 `archive_busy`, a draft without one is sent at once. A
draft without files answers the same shape, empty.

### `POST /payment-request-drafts/{id}/archive/retry`

Reads the `failed` files again; the view as above. 409 `locked` once the draft
is no longer editable.

### `GET /payment-request-drafts/{id}/archive/files/{sha}`

A file's bytes (inline; `?download=1` → attachment). 404 for a SHA the draft
does not have.

### `GET /payment-requests/{ref}/archive`, `GET /payment-requests/{ref}/archive/files/{sha}`

The same for a request, behind the request's own access (404); `fromOneC: true`
for one made in 1C, `delivery` — how far the laid-out files went to 1C, `list` —
how far the list did (each `pending`, `done`, `refused` with `error`). 404 when
nothing of the request was read. The bytes of a manual file of a request made in
1C are not kept here (404): they are among `GET /payment-requests/{ref}/files`.

**To 1C.** `PUT /requests/{id}` carries the person's files and, for a draft with
a ZIP, the list (`items`). The auto files follow by
`POST /requests/{ref}/attachments` in parts of about 5 MB, idempotent by
SHA-256, and a last call removes the ZIP (`remove_sha256`) once every file in
it was taken and read as a document (skipped `duplicate_file` entries aside); otherwise the ZIP stays as the
person's file. The 1C limits on the person's files (10 files, 10 MB, 25 MB)
count only those. The list otherwise goes in a call of its own with `items`
alone, whole, whenever it differs from the one 1C has — an empty list clears
it; 1C takes that call in any status and does not change `ДатаИзменения`, so it
brings no new reading. The two deliveries are independent: a refusal of the
files does not stop the list. The amount is never sent. In `GET /document` 1C
lists auto files without bytes; the page takes them from OpsCore's copy by SHA-256 and drops one 1C no longer lists. A refusal
(400 `VALIDATION`, 409 `STATUS_CHANGED` for files outside `Подготовка`, preparation) ends that
delivery with the code; an unreachable 1C, or a request open in it (409
`LOCKED`), is tried again for a day.

### `POST /payment-request-drafts/{id}/parse`

The author of a draft (the payment-request right with a 1C employee behind
the account) asks for the payment details on the draft's attached document.
No field is filled — not on the draft, not in 1C: the form proposes the
values and the author confirms them. The answer is kept on the draft as
`parse` (the same shape), so a reopened draft shows what was read; deleting
any of the draft's files (`DELETE /files/{id}`) drops it, together with
`parseNote`, since it may have been read off that file. Once anything was
read, the draft is marked `fromDocument` on the server, so Send asks for the
confirmations. Body `{"fileIds": ["…"]}` names the files to read,
in order, as pages of **one** invoice; no body reads them all.

Ways, in this order, each filling only what the one before left empty:
`qr` — the NBU payment QR code (a photo, or a picture inside the PDF);
`pdf_text` — the PDF's own text, a value taken only when it is unambiguous
(the supplier's block, one candidate, checksum holds); `model` — Claude
Sonnet 5.6 over the PDF or the photos, one structured-output call, only while
the amount, IBAN, recipient code, document number or date is still missing.
The call is logged in `ai_usage` as feature `payment_parse` with the draft
id. A `.p7s` signature container is unpacked first (the upload is accepted
as `application/pkcs7-mime` when a PDF or picture is inside).

```json
{
  "method": "pdf_text",
  "methods": ["qr", "pdf_text"],
  "documentNumber": { "value": "INV-0017", "source": "pdf_text" },
  "documentDate":   { "value": "2026-11-05", "source": "pdf_text", "check": "passed" },
  "recipientName":  { "value": "Example LLC", "source": "qr" },
  "recipientCode":  { "value": "32000017", "source": "qr", "check": "passed" },
  "iban":           { "value": "UA253052990000026007000000001", "source": "qr", "check": "passed" },
  "amount":         { "value": "1234.50", "source": "qr", "check": "passed" },
  "currency":       { "value": "UAH", "source": "qr" },
  "purpose":        { "value": "Payment for goods under invoice No. 17", "source": "qr" },
  "files": 1, "pages": 1, "signed": false
}
```

A field not found is absent. `check` is the code-side check (`passed` /
`failed` / `skipped`): IBAN checksum, EDRPOU/RNOKPP (company / personal tax code) check digit, amount
format, a real date; whether the IBAN is in 1C, and whose, is
`GET /payment-request-form/iban-check` once a counterparty is chosen.
`multipleInvoices` / `notInvoice` are the model's word that the files hold
several invoices or no payment document. `modelSkipped` says why the model
was needed but not asked or not answered (`ai_disabled`, `ai_rate_limited`,
`ai_upstream`, `ai_refused`, `ai_truncated`, `ai_unreadable`, `unreadable`,
`too_large` — the files over 22 MB together);
what was read without it is still returned. `model` and `costUsd` when it
ran. The route is outside the router's 30 s ceiling (one model call over a
PDF); its own deadline is 110 s.

Errors: 403 `forbidden` / `no_employee`, 404 `not_found` (not the caller's
draft), 422 `no_files` (none of the named files is on the draft),
`unreadable_document` (no PDF or picture the parser reads — HEIC included),
`too_many` / `file_too_large` / `too_large` (the draft's files break the
limits), `bad_type` (a file of a type a payment request does not take), 503 `parse_off`, `parse_busy` (two documents are already being
read; at most two run at once).

### `GET /payment-request-form/duplicates`

Whether an earlier request carried the same document. A document is known by
the payee's code (EDRPOU/RNOKPP, else the 1C counterparty, else its name),
its number without whitespace, case or a leading `№`, and its date. Compared
with every OpsCore draft (any author, stored `doc_key`) and with the basis
document of every mirrored request (`basis.number` / `basis.date`, payee by
`recipient_code`, `recipient_ref`, `recipient`). The payee is compared by the
strongest name both sides have: two codes that differ are two payees.

Query: `number`, `date` (YYYY-MM-DD), and at least one of `code`,
`counterparty` (1C ref), `name`; `draft` is the draft being edited — it and
the request it became are left out. Missing parts answer an empty result
without a lookup.

```json
{
  "matches": [
    { "kind": "request", "id": "<1C ref>", "number": "PR-000123", "date": "2026-11-20T10:00:00Z", "status": "Утверждено" },
    { "kind": "draft", "id": "<draft id>", "status": "draft" }
  ],
  "hidden": 1
}
```

A match the caller may not open is only counted in `hidden`: a request in
the mirror they can't see (`Viewer.CanView`), or someone else's draft — a sent
one shows as the request it became when the caller may see that. A request
1C deleted is no duplicate. A warning only: Send is not blocked.

Drafts carry the document as `document: {number, date, recipientCode}`;
`recipientCode` is the code as printed, used when nothing else names the
payee (a cost article, a counterparty without a code in 1C). A pick from 1C
may carry `code` (the counterparty's EDRPOU/RNOKPP as listed).

Errors: 403 `forbidden` / `no_employee`, 500 `db_error`.

### Filling from the document, confirmation, finance's cases

The form reads the document itself after the first upload (and on "Read
again"). What the parse gives goes only into **empty** fields — number,
date, payee code, amount, purpose; a field the author already filled keeps
its value and the difference is shown next to the document. The payee goes
through `GET /payment-request-form/supplier-check` (cases 1–6): code and IBAN
of one counterparty — it is taken with that account (1); IBAN new — taken
with the IBAN as a new account (2); anything else lands in a new supplier,
where the same check shows the conflict (4), the candidates (5) or nothing
(6). A cost article is never treated as the payee; a payee the author already
chose is kept and replaced only by their own search.

Draft fields: `fromDocument` (set by the server when a parse read anything;
a save never clears it), `confirmed: {amount, iban, code}` — the critical
values as the author ticked them against the document — and `parseNote`,
the form's word on the parsed payee in 1C (`linked`, `addAccount`,
`newSupplier`, `kept`, `costArticle`, `lookupFailed`), saved with the fields
and not checked. The form saves the draft on its own after each pause in
editing (and on leaving), through the ordinary `PATCH`. While `fromDocument`
is set, Send (`POST /payment-request-drafts/{id}/send`) answers 400 `invalid`
with `confirm.amount` / `confirm.iban` / `confirm.code` → `unconfirmed` for
each value whose confirmation is missing or was for another value (the IBAN
paid to and the payee's code, where the draft has them). Changing a value
after ticking it takes the confirmation back.

**Appeals to finance** (case 4, Te69c9835). A draft whose typed supplier's code
and IBAN point at different counterparties (or several share the code, or the
one found is closed to the author) — reason `supplier_conflict` — or whose
typed IBAN belongs to another counterparty — `iban_other` — is not sent: Send
hands it to finance with `POST /disputes/{draftId}` in 1C (the recipient from
the document, amount, purpose, cash desk or firm, the draft's own files under
the PUT limits) and answers 200 with the draft in status `dispute` and
`dispute: {reason, status: "open", ref, number, openedAt}`. Such a draft can't
be edited or sent; its author may delete it (`DELETE
/payment-request-drafts/{id}`) — the appeal stays in 1C for finance to close. 1C answering PUT with 400 `DISPUTE_OPEN` parks the
draft the same way instead of failing it. Every 2 minutes, and when its author
opens it (`GET /payment-request-drafts/{id}`), OpsCore asks `GET
/disputes/{draftId}`; once finance unticks the flag (`resolved`, or 1C no
longer has the appeal) the draft is `draft` again with `dispute.status:
"resolved"`, `comment` (finance's decision) and `resolvedAt`, and its author
gets an inbox notice (kind `payment_request_status`, `paymentRequestDraftId`).
Sending again runs the same check: cards fixed in 1C → the request goes by PUT;
still pointing at someone else → 422 `finance_review` with `details.reason` and
`details.comment` (1C keeps one appeal per draft). 1C unreachable while
handing over answers 502 `onec_unavailable`; nothing is queued.

**Sending again after an edit** (Tb3835f8c). 1C keys the request by the
draft id (`PUT <onec_url>/requests/{id}`, `Идентификатор` = `opscore:<id>`)
and keeps the SHA-256 of the body it was written from
(`ЗаявкаНаОплату.ХешЗапросаOpsCore`). A repeat of the same body gets the
request back (`200`, `created: false`) with nothing applied. Another body —
the author took the draft back (`cancel`) or it gave up after an unanswered
attempt, then edited it — is applied to the request while it is posted, in
`Подготовка`, without payments and in the same firm (`200`, `created: false`,
`updated: true`); a new supplier the earlier send already created is matched
by code (or name) and its account reused. Otherwise 1C answers `409
ALREADY_CREATED` with the request's `ref`, `number`, `status`: the draft is
then `sent`, linked to that request, with `editsUnconfirmed: true` — the form
tells the author to make the edits in 1C — and no provisional mirror row.

OpsCore also fingerprints every body before it goes out, for requests 1C wrote
before it kept the hash: those still answer any repeat with `created: false`,
and when an earlier unanswered body differs from the one just sent the draft
gets `editsUnconfirmed: true` the same way. A refusal from 1C's service
itself (an `error_code` other than the gateway's) means it holds nothing under
the key, and the fingerprints are dropped. The key is never changed per edit:
an earlier body 1C did write would stay in 1C beside a new request, a second
request for the same payment.

## Payment requests: automatic check, return, bank (T22fd2e41)

When 1C's push moves a mirrored request to `ПринятоКОплате` (accepted for payment, after finance's
"Checked"), OpsCore checks it against its invoice — every request, the ones
made in 1C included. Switched on by `payment_requests.check` (needs `onec_url`).

1. **Invoice**: `GET <onec_url>/requests/{ref}/document` (`ref` = the
   document's own UUID, the mirror's `Ref_Key`) → the files of its `Файлы`
   table, base64, each with its `kind` (1C's `ВидФайла`: `invoice`, `payment` —
   a payment instruction, `other`; empty on requests filed before 1C had it;
   an unknown value counts as `other`). Only `invoice` and empty-kind files
   are read (T6ab85690): a payment instruction attached after the money left
   carries the same sum, payee and IBAN. Only `payment` / `other` left → no
   invoice (`missing`), as with no file. Read by the request form's parser (NBU QR → PDF text →
   Sonnet 5.6); for the check the model is always asked, since only it reads
   what the invoice is for (`subject`, briefly by position) — out of reach,
   the other fields still count and the subject stays unread.
2. **Compare** in code: payee name (legal form ignored, one containing the
   other), EDRPOU/RNOKPP, IBAN, bank (the bank code, MFO, inside the IBAN — the bank's name
   is not read) — no payee and code on an expense (recipient a cost article,
   `СтатьиЗатрат`), no IBAN and bank from a cash desk with no account (cash in
   hand) —, amount (exact decimal), currency (empty = UAH), invoice
   number and date (the request's basis), and the purpose by what it says
   (T33725aa6): `purpose_reference` — the invoice number and date the purpose
   names ("No. 17 of 01.12.2026", "inv. 17", in Ukrainian, Russian or English; a contract's number is skipped;
   "17" matches "INV-0017") against the invoice's, in code; `purpose_subject` —
   whether the purpose fits what the invoice is for, judged by a text-only
   Sonnet call (feature `payment_purpose`): "payment for stationery" against
   an invoice for delivery is a discrepancy; no subject read, no model or an
   unclear answer leave it **not checked**, never passed. A purpose naming no
   number or date of the invoice (a contract's, a specification's, an act's
   don't count) leaves `purpose_reference` not checked (`no_reference`). In
   `act` mode a subject left unjudged only because the model is out waits
   (`ai_unavailable`) instead of going to the bank; `observe` shows it as not
   checked.
   A **discrepancy** is only a value read off the
   invoice that differs; a value not read, or not in the request, is a note in
   the history. No file, a file that is not an invoice, several invoices, or
   none of amount / IBAN / code read → "no invoice". That is a discrepancy
   except for **manual control** (T0bb8947a): no file (`missing`) whatever the
   kind of operation, and a file that is no invoice or can't be read
   (`not_invoice`, `unreadable`) unless the kind (`operationKind`, 1C's
   `ВидОперации`) is `Розрахунки з постачальником` (settlements with a
   supplier); an empty or unknown kind counts as a supplier's. Manual control
   leaves no discrepancy and no remark, and the request is left to finance.
   Several invoices and an answer too large stay discrepancies. The model out for now
   (`ai_*`) while a field needs it → wait 30 min, never pass unchecked.
3. **Mismatch** → `POST <onec_url>/requests/{ref}/rework`
   `{comment, discrepancies:[{field, request, document}], actor:"OpsCore"}` —
   1C moves it to `Доработка` (rework) with the comment (the list is in it), the author
   is told by the usual status notice when 1C pushes it. 404 / a gateway
   answer (method not there yet) → queued and retried; 404 `NOT_FOUND`, 409
   `STATUS_CHANGED` / `PAID` → stop, recorded. A resubmission is recognised
   by `version` bookkeeping and by the push's own `from: Доработка`. The request never reaches the bank.
4. **Match** → the bank gateway, `POST /api/v1/monobank/payments` (Bearer
   `bank_key`): `request_id` = ref, `version` = submission number (+1 each
   time it comes back to `ПринятоКОплате` after a `Доработка`), `amount` in
   kopecks, `receiver {iban, edrpou, name}` (the invoice's name when read),
   `destination` = purpose. Sent only while the mirror still has the request
   live in `ПринятоКОплате` with the very fields that were checked (a change
   in 1C without a status change sends it back to the check), and — for a
   resubmission — only once the earlier submission's payment is declined
   (still live → wait; paid → "pay manually", `paid_before`). Not UAH, no valid IBAN, a purpose outside 6..420
   characters, or `currency_not_supported` → "pay manually" in the history.
   `bank_unavailable`, `timeout`, `bank_auth_failed`, `bank_not_configured`,
   `payment_already_prepared` → retried; `bank_rejected`, `payment_conflict`
   and other refusals → stop, recorded.
5. **State**: `GET /api/v1/monobank/payments/{ref}?version=N` every
   `bank_poll` (20 min) until `DONE` / `DECLINED` (no monobank webhook yet),
   at most 30 days.

Leaving `ПринятоКОплате` (or a deletion mark) stops a check, return or bank
call not yet made; a prepared payment is still polled. State per request in
`payment_request_flows`, history in `payment_request_events`.

**Mode** (T6e22eacf): `payment_requests.check_mode` — `observe` (the default;
anything but `act`) runs steps 1–2 and the cash desk check below, keeps the
result as the flow's `remarks` (outcome `observed`) and stops: nothing goes
to 1C, nothing to the bank. `act` carries on with 3–5, except for manual control: such
a request goes neither back to its author nor to the bank (outcome `manual`).

**Cash desk** (the account the money leaves from): the mirror's `cash` /
`cashIban` (1C's `Касса` (cash desk), `Касса_Key`, `КассаIBAN` in the push). Its IBAN is
compared with the bank gateway's `GET /api/v1/accounts` rows with `payments: true` —
the selected UAH accounts of enabled monobank company clients (sole proprietors' accounts are
not payment senders), kept 10 min. Not there → no remark and no
`sender_account` item: the request is fine, only its payment goes by hand; the
card says so (`bankAccess`). Checks before T8fb5e3ed left a `sender_account` /
`no_access` remark; it is cleaned off the flows on boot and hidden in the
history. A cash desk with no account is cash in
hand: no remark, its item is `ok` with `code: cash`, and the request's IBAN
and bank are not compared (checks before this left `no_iban`); 1C sent no cash desk → a `not_in_request` note (1C does not send it yet).
In `act` mode a matching invoice whose cash desk has no access, or no account,
goes to "pay manually" (`sender_account`) — never to the bank gateway's default
account — and the payment carries `sender_iban` = the cash desk's IBAN.
Accounts unreadable → `act` waits (`bank_unavailable`), `observe` notes
`not_checked`.

### Hand-over to the bank from 1C (T1bb59f66)

In `observe` mode nothing reaches the bank by itself: finance presses
"Send to the bank" in 1C, and 1C calls the two methods below. Same perimeter
as the push endpoints: `X-API-Key` (the 1C key from `app_settings`) and
`onec.allow_cidrs`. Field names follow the push (`Ref_Key`, `Сумма`, …).
`{ref}` is the request's `Ref_Key`. Mounted with `onec_url`; while the
automatic check or the bank (`bank_url`) is not configured both answer
`503 handover_off`.

#### `GET /api/v1/integrations/onec/payment-requests/{ref}/bank` — may it go?

What 1C shows next to the button, and whether the button is enabled.

```json
{
  "Ref_Key": "fd22a40b-efda-11f1-9db1-02000039a0b0",
  "МожноПередать": false,
  "Причина": { "Код": "remarks", "Текст": "The check found remarks" },
  "Замечания": [
    { "Поле": "amount", "Название": "Amount", "ВЗаявке": "1200.00", "ВСчете": "200.00" }
  ],
  "Проверено": "2026-12-07T10:41:00Z",
  "Подача": 1,
  "Платеж": null
}
```

- `МожноПередать` ("may be handed over") — the button may be pressed; `Причина` (reason) is `null` then.
- `Причина.Код` (code; stable, branch on it) and `Текст` (text; Ukrainian in the answer, translated here, for the
  accountant), checked in this order:

| `Код` | `Текст` |
|---|---|
| `deleted` | The request is marked for deletion |
| `sent` | Already handed over to the bank (this submission's payment is live) |
| `paid` | Already paid (this submission's payment is `DONE`, or 1C's own `Оплачено`, paid) |
| `declined` | The bank declined this submission's payment |
| `status` | The request is not in the status "Checked (to pay)" (not `ПринятоКОплате`) |
| `checking` | The check is running |
| `not_checked` | The request has not been checked yet |
| `changed_after_check` | The request changed after the check — OPS is checking it again |
| `remarks` | The check found remarks (any remark on the invoice) |
| `currency` | The request's currency is not the hryvnia |
| `no_cash_iban` | The request's cash desk has no account |
| `bank_unavailable` | The bank is unavailable, try again later |
| `no_access` | No access to payments from the cash desk's account (not a `payments` account of the bank gateway) |
| `recipient_iban` | The recipient's account is not an IBAN |
| `amount` | The request's amount could not be read |
| `purpose` | The payment purpose must be 6 to 420 characters long |
| `earlier_live` | The previous submission's payment is still at the bank |
| `paid_before` | The previous submission is already paid |

  The cash desk is checked on each call against the bank gateway's accounts (read
  at most every 10 min), the invoice by the last check. A request whose
  fields differ from the ones checked (`changed_after_check`), or that was
  never checked (`not_checked`, e.g. checked before this method existed), is
  queued for a new check by this call.
- `Замечания` — the last check's remarks: `Поле` (field: `amount`, `currency`,
  `iban`, `recipient_code`, `recipient_name`, `bank`, `purpose_reference`,
  `purpose_subject`, `invoice_number`, `invoice_date`, `document`,
  `sender_account`; `purpose` only on remarks left by checks before
  T33725aa6), `Название` (name;
  Ukrainian), `ВЗаявке` / `ВСчете` (in the request / in the invoice, values as compared; IBANs unmasked — they
  are 1C's own data), `Код` (`document`: `missing`, `unreadable`,
  `not_invoice`, `multiple`, `too_large` — 1C's answer with the files was past
  the limit OpsCore reads, a final result rather than a wait; `sender_account`:
  `no_iban` on checks before cash desks without an account stopped being a
  remark). An account without payment access is not among them: it is
  `Причина.Код` `no_access`, read live.
  Empty list when there are none. Manual control (no invoice, none demanded) is
  not a remark and does not stop the hand-over; if 1C then makes the request a
  supplier's, its file being no invoice, the answer is `changed_after_check`.
- `Проверено` (checked) — when the last check finished; absent before the first one.
- `Подача` (submission) — the submission number (`version` at the bank gateway): 1, +1 after each
  return from `Доработка`. 0 before the first `ПринятоКОплате`.
- `Платеж` (payment) — the latest payment, `null` when none:
  `{"Подача": 1, "Состояние": "DRAFT", "Статус": "", "Подготовлен": "…",
  "Завершен": null, "Передан": "…", "Передал": "Doe J.",
  "ПередалСотрудник_Key": "…"}` — `Состояние` / `Статус` (state / status) are monobank's
  `bank_state` / `bank_status` (`DONE` = paid, `DECLINED` = refused);
  `Передан` / `Передал*` (when / by whom handed over) only when it was handed over from 1C.

Errors: `404 not_found` (no such request in the mirror), `503 handover_off`.

#### `POST /api/v1/integrations/onec/payment-requests/{ref}/bank` — hand it over

```json
{
  "Пользователь": "Doe Jane",
  "Сотрудник_Key": "8c1e…",
  "Сумма": 1200.00,
  "Валюта": "UAH",
  "РасчетныйСчет": "UA213052990000026001000000001",
  "ПолучательКод": "0000000000",
  "НазначениеПлатежа": "Payment for invoice No. 0019 of 04.12.2026",
  "КассаIBAN": "UA053220010000026000000000002"
}
```

`Пользователь` (the infobase user's name) and `Сотрудник_Key` (their
employee) are required: the history names who handed it over. The other
fields are the request **as 1C has it at the moment of the press**, in the
same form as the push (`Валюта` as in `Валюта`, empty = UAH; `Сумма` a JSON
number or a string, `"1 200,00"` too). Fields beyond these are ignored.
OpsCore then, under the request's lock:

1. **Repeat**: this submission already has a payment → `200` with the answer
   above (`Причина.Код` `sent` / `paid` / `declined`), nothing sent again.
2. **The request's own state**: `deleted`, `paid` (1C's `Оплачено`),
   `status` → `409` with that reason.
3. **Compares** the fields sent with the mirror and the mirror with what was
   checked. Any difference → `409`, `Причина.Код` `changed_after_check`,
   `Отличия` (differences) the fields 1C sent that differ from the mirror (`["Сумма"]`).
   A mirror changed since the check is queued for a new check — press again
   once `GET` says `МожноПередать`; a mirror behind 1C (`Отличия` not empty)
   clears with 1C's next push of the request, whose `GET` then queues the
   check.
4. Runs every condition of `GET` again (an earlier submission's payment read
   from the bank). Not ready → `409` with the answer (`503` for
   `bank_unavailable`).
5. Sends the bank gateway `POST /api/v1/monobank/payments`: `request_id` = ref,
   `version` = `Подача`, `sender_iban` = the cash desk's IBAN, the rest as in
   step 4 of the automatic check. Prepared → `200`, `МожноПередать: false`,
   `Причина.Код: sent`, `Платеж` filled; its state is then polled every
   `bank_poll` as in `act`.

Bank answers: `currency_not_supported` → `409 currency`;
`payment_already_prepared` (an earlier payment still live) → `409
earlier_live`; `bank_unavailable`,
`timeout`, `bank_auth_failed`, `bank_not_configured` → `503
bank_unavailable` (safe to press again: the bank gateway keys the payment by ref and
version); any other refusal → `502`, `Причина.Код: bank_error`, `Текст`
"The bank declined the payment: …" (in Ukrainian) with the bank's message, recorded in the history.

Every answer is the `GET` shape (plus `Отличия` on a 409 of step 3). The
bank call is not cut short when 1C hangs up: a payment made is recorded. Errors
outside it: `400 bad_request` (body unreadable, `Пользователь` or
`Сотрудник_Key` missing), `404 not_found`, `503 handover_off`.

History: `bank_handed` — `actor` `1c`, `actorName` the employee (or
`Пользователь` when OpsCore does not know them), `version`, `bankState`.
The card's processing block shows who handed it over and when
(`flow.handover {version, at, by}`).

### `GET /payment-requests?remarks=1`

Adds to the list's filters: only the requests whose last check left remarks.
Every row carries `"remarks": true` when it has them, and `"manualControl": true`
when the last check had no invoice to compare and left the request to finance;
the filter does not find those.

### `GET /payment-requests?q=`

The list's search: a part of the number (`879`) or of the recipient (case
ignored), or the amount however it is written (`1 200,00`, `1200`, `1200.5`).
Combines with the other filters; `recipient=` still narrows by recipient alone.

### `GET /payment-requests?cash=&status=`

Only the requests paid from this cash desk (1C's ref) and in this status (1C's
code, as in a row's `status`). Combine with the other filters; an unknown value
finds nothing.

### `GET /payment-requests/filter-options`

What those two filters offer, taken from the live requests the caller may see.
`403 forbidden` without the section.

```json
{ "cash": [{ "ref": "…", "name": "MONOBANK UAH" }], "statuses": ["Подготовка"] }
```

`cash` is sorted by name, a desk without one last and without `name`; a renamed
desk goes by its newest request. Deletion is not a status: `deleted=1`.

### `POST /admin/payment-requests/{ref}/recheck` · `POST /admin/payment-requests/recheck`

System admin, journaled; mounted with `onec_url`. Runs the check again in
observation mode whatever `check_mode` is: the flow's `remarks` are replaced
and a `check` line with `observed: true` is added; stage, outcome and payment
are untouched. One request → 200 with its flow; 404 `not_found`; 503
`check_unavailable` `{reason}` (1C, the parser or the model out now). Bulk —
body `{"since": "YYYY-MM-DD"}` (at most 90 days back): every live request
dated from then that the check has seen or that is in `ПринятоКОплате`,
one by one in the background → 202 `{"requests": N}`; 409 `recheck_running`;
400 `bad_since`. Optional `through` is the last included calendar day in 1C
(YYYY-MM-DD, on or after `since`). An invalid end date returns 400 `bad_through`.
Without `through` there is no upper bound. An admin can poll
`GET /admin/payment-requests/recheck` for `{running: boolean}` and refresh the
list when the run stops. A stopped run does not imply every check succeeded.

### `GET /payment-requests/{ref}/files`

The invoice's files as 1C keeps them (the request's `Файлы` table and the
files of its basis document, `GET <onec_url>/requests/{ref}/document`), for
the request's page. Same access as `GET /payment-requests/{ref}`: 404 for a
request the caller may not see, before 1C is asked.

The first look copies the files into `files` (scope `payment_request`,
`scopeRef` = ref) with a manifest in `payment_request_files`; later looks read
the copy until the request changes — its `changed_at` from 1C, or the push
that brought it when 1C sent no change date. The automatic check keeps what it
reads the same way. A file's type is decided by its bytes; a signature
container (`.p7s`) is unpacked to the PDF or picture it signs (the name loses
`.p7s`); bytes nothing recognises are `application/octet-stream`, download
only.

```json
{
  "files": [
    { "n": 0, "name": "Invoice 17.pdf", "mimeType": "application/pdf", "sizeBytes": 48211, "source": "file", "kind": "invoice", "sha256": "9f2c…", "viewable": true },
    { "n": 1, "name": "photo.jpg", "mimeType": "image/jpeg", "sizeBytes": 912004, "source": "basis", "sha256": "41ab…", "viewable": true }
  ],
  "fetchedAt": "2026-12-10T14:03:40Z"
}
```

`source`: `file` (the request's own table) or `basis`. `kind`: the file's role
in 1C — `invoice`, `payment`, `other`; absent when 1C has none (older
requests). The page labels each file by it. `viewable`: PDF, JPEG,
PNG, GIF, WebP. `sha256`: hex, of the bytes `…/files/{n}` serves — the page
finds a file laid out of a ZIP (`origin: "auto"`) by it; for an unpacked `.p7s`
it is the signed document's, not the container's. A request 1C does not know
answers an empty list.

Errors: `onec_unavailable` (502, `details.reason` as in the draft sender:
`unreachable`, `timeout`, `auth`, `server`, `busy`, `unreadable`; nothing is
kept, the next look asks again), `onec_too_large` (502, 1C's answer is past
the 40 MiB OpsCore reads for a document — the agreed 25 MB of files in base64
fits; asking again gets the same answer, so the page offers no retry),
`onec_disabled` (503, no 1C address configured).

### `GET /payment-requests/{ref}/files/{n}`

One of them, by `n` from the list. Same access and errors; 404 for an `n` the
list does not have. `Content-Disposition: inline` for a viewable file,
`attachment` otherwise and with `?download=1`. `Cache-Control: private,
no-cache`, since the same address carries a new file once the request changes.

### `GET /payment-requests/{ref}/history`

Same access as `GET /payment-requests/{ref}` (404 for a request the caller may
not see). Oldest first; the first entry is the request's creation (its date,
the applicant).

Every `at` is a real moment in UTC, the creation included. 1C sends its local
time without a zone and it is stored as if it were UTC; here, and in
`changedAt` of `GET /payment-requests/{ref}`, it is answered as the moment it
stands for, by the server's `time_zone`. `date` of a request, `changedAt` in the
list and the `from` / `to` filter stay on 1C's clock as stored. The page shows
the history and the "updated from 1C" line in Kyiv time in any browser.

A status change 1C pushes is stored in the mirror row's outbox
(`payment_requests.status_outbox`) by the same write as the new status, and
delivered from there — history entry, the automatic check, the author's
notice — by an in-process worker, on the push and every minute after. A
restart between 1C's answer and the delivery loses nothing; a delivery
repeated after a crash writes the same `status` entry (it carries the
change's id and the push's time) and does not start a check twice.

```json
{
  "events": [
    { "at": "2026-12-01T07:00:00Z", "kind": "created", "actor": "1c", "actorName": "Jane Doe" },
    { "at": "…", "kind": "status", "actor": "1c", "actorName": "John Smith", "from": "Подготовка", "to": "Утверждено" },
    { "at": "…", "kind": "check", "actor": "opscore", "version": 1, "passed": false,
      "discrepancies": [{ "field": "iban", "request": "UA21***6001", "document": "UA90***6789" }],
      "notes": [{ "kind": "not_read", "field": "purpose" }], "methods": ["qr", "model"],
      "observed": false },
    { "at": "…", "kind": "returned", "actor": "opscore", "version": 1, "comment": "OpsCore automatic check: …" },
    { "at": "…", "kind": "status", "actor": "opscore", "from": "ПринятоКОплате", "to": "Доработка" },
    { "at": "…", "kind": "resubmitted", "actor": "1c", "version": 2 },
    { "at": "…", "kind": "bank_sent", "actor": "opscore", "version": 2, "bankState": "DRAFT" },
    { "at": "…", "kind": "bank_state", "actor": "opscore", "version": 2, "bankState": "IN_STATEMENT", "bankStatus": "DONE" }
  ],
  "flow": { "stage": "idle", "outcome": "paid", "version": 2, "payment": { "version": 2, "stage": "prepared", "bankState": "IN_STATEMENT", "bankStatus": "DONE" }, "updatedAt": "…" }
}
```

`kind`: `created`, `status`, `deleted`, `resubmitted`, `check` (`passed`, or
`discrepancies`, or `manual` — left to finance for want of an invoice:
`missing`, `not_invoice`, `unreadable`; `code: not_found_in_1c`), `wait` (`code`:
`document_unavailable`, `parser_busy`, `ai_unavailable`,
`rework_unavailable`, `bank_unavailable`, `changed_after_check`,
`earlier_payment_live`; recorded once per stage),
`returned`, `return_stale` (`STATUS_CHANGED` / `PAID`), `return_error`
(1C refused it, or `NOT_FOUND`), `bank_sent`, `bank_handed` (handed over
from 1C: `actor` `1c`, `actorName` who pressed it), `bank_manual`
(`code`: `currency`, `no_iban`, `amount`, `purpose`, `paid_before`),
`bank_error` (`code` = the bank gateway's), `bank_state`. 1C's and the bank's own
messages stay in the log, not in the answer. `actor` is `opscore` or `1c`; 1C does not say who
moved a status, so `Утверждено` (approved) / `Отказано` (refused) name the request's approver and a
`Доработка` within an hour of OpsCore's return is OpsCore's. IBANs in
discrepancies are masked as on the card. `flow` is absent until the request
first reached `ПринятоКОплате`; `checkedAt` when its last check finished,
`items` every field that check looked at, in the page's order —
`{field, state: ok | differ | not_checked | manual, request, document, note, code,
comment, basis}` (`note`: `not_read`, `not_in_request`, `no_reference`,
`not_checked`, `bank_by_iban`; `code` for `document` and `sender_account` —
`cash` on an `ok` item of a cash desk with no account;
`comment` the model's word on `purpose_subject`; `basis` 1C's kind of the
document the request stands on — `СчетНаОплату` (invoice), `ПриобретениеУслуг` (service act) — on
`invoice_number` / `invoice_date`, which are there only when 1C sent a
`ДокументОснование` with a number or a date; IBANs masked; absent on
flows last checked before T33725aa6, which carry only `remarks`),
`handover {version, at, by}` who handed the payment over from 1C;
`manual` as on the `check` event, for the last check (its `document` item is
`state: manual`);
`stage` ∈ `check | rework | bank | poll | idle`,
`outcome` ∈ `returned | prepared | paid | declined | manual | stale | failed |
cancelled`, `wait` the reason the stage waits for.

Errors: 404 `not_found`, 500 `db_error`.

## Bot-guide (Telegram, web)

The bot-guide answers employees' questions about processes,
responsibility and materials inside the Telegram bot, driving the MCP
toolset below in-process as the asking user. Mounted whenever `mcp.enabled`
is true. It runs on the AI module's Anthropic key (`/admin/ai` — one key for
the whole system) and only while that module is on; each question takes one
unit of the person's AI hourly allowance and writes one `ai_usage` row
(feature `guide`, all its model calls summed), so the AI screen's statistics
include the guide. The guide's own switch, its model (from the AI
allow-list), the loop limits and its instruction (an override of the
server's `guide.prompt_path` file) are runtime settings an admin edits on the
AI screen (`/admin/settings` above), read on every question; with
no instruction at all the guide refuses to answer rather than run without
its rules. Otherwise: switched off (here or on the AI screen), `/guide` says
the guide is disabled; with the allowance spent, it says so. The bot keeps working
for reminders either way. Only a chat linked to an OpsCore
account can open the dialog — identity comes from the account, never
from the text (spec No. 6 §3).

Chat commands: `/guide` opens the dialog (a plain message is then a
question), `/reset` clears the dialog's turns, `/stop` (or `/exit`)
leaves it, `/status` shows whether it is on. One question at a time per
chat; a second message while the first is being answered gets a wait
notice. Answers are HTML-rendered and split at 4 000 characters.

Before the model is called, the engine applies the spec No. 6 §2 closed-data
rule (purchase prices and cost, formulations, supplier terms, employee
and client personal data, legal disputes — refused with the template
"This data is closed. Contact …" (in Ukrainian), zero model calls) and the obvious
out-of-zone HR stems. `E-UNAVAILABLE` from a tool stops the loop with an
outage sentence — the guide never answers from memory. Every question is
written to the request registry `guide_requests` (question, answer,
kind, tools called, token counts, duration) which spec No. 6 §5 allows for
offline reporting only; the engine never reads it while answering.

### `GET /guide/requests?email=&offset=&limit=` · `GET /guide/stats?days=` — system admin

The registry, newest first (`{requests, total, offset}`, rows carry
`kind` ∈ `answered | closed | out_of_zone | unavailable | refused |
truncated | error`, `tools[{name,args,code}]`, `modelCalls`, `toolCalls`,
`inputTokens`, `outputTokens`, `durationMs`), and the counts by kind for
the last N days (default 7) with `askers` (distinct emails) and
`unresolvedShare` — the share of `truncated + error + unavailable +
refused`, the signal that the prompt or the rules need work.

### `POST /guide/ask` · `POST /guide/reset` — section `knowledge_graph`

The web dialog: the same engine as Telegram — same closed-data rule, hourly
AI allowance, `ai_usage` row (feature `guide`) and registry row. While in
testing the guide — here and in Telegram — is open to system admins and the
people the `knowledge_graph` section names; anyone else gets 403
`section_forbidden` here and a refusal sentence (kind `no_access`, nothing
logged) from Telegram `/guide`.
Returns 503 `guide_unavailable` when the guide is not mounted
(`mcp.enabled: false`).

`POST /guide/ask` `{ "sessionId"?: "…", "text": "…" }` → 200
`{ sessionId, text, kind, modelCalls, toolCalls, durationMs, at }`. An empty
`sessionId` opens a new dialog and the answer carries its id; pass it back to
continue. The session key is `web:<caller email>:<sessionId>` — a session id
never reaches another person's dialog. `text` is the answer as the guide
wrote it (light Markdown); a switched-off guide, a spent allowance or an
outage are still 200 with the matching `kind`. The request is exempt from the
30 s API timeout — one answer is bounded by the guide's own timeout setting.
Errors: 400 `text_required`, `text_too_long` (`details.max` = 4 000
characters), `bad_session` (`sessionId` not 1–64 of `[A-Za-z0-9_-]`).

`POST /guide/reset` `{ "sessionId": "…" }` → 204: clears the dialog's turns,
like `/reset` in Telegram.

### `GET /guide/test-results` · `PUT /guide/test-results/{test}` — section `knowledge_graph`

The test-suite protocol (`guide_test_results`, one row per test id — a re-run
overwrites it; every run stays in the request registry).
`GET` → `{ results: [{ testId, question, answer, kind, verdict, comment,
askedAt, by, at }] }` ordered by test id. `PUT` body `{ question, answer,
kind, verdict, comment, askedAt }` → 200 with the stored row; `verdict` ∈
`pass | fail | ""` (400 `bad_verdict`), the test id is 1–32 of
`[A-Za-z0-9._-]` (400 `bad_test`). Send the last result's `at` as optional
`baseAt` (zero time `0001-01-01T00:00:00Z` for a first write). A revision
mismatch, a changed question or a retired test returns 409 `result_changed`.

### `GET /guide/tests` · `POST /guide/tests/import` — section `knowledge_graph`

The acceptance suite the `/guide` screen runs (`guide_tests`, one row per
test id; the last import's passport in `guide_test_suite`, `_id: "current"`).
`GET` → `{ suite: { version, file, created, updated, unchanged, by, at },
tests: [{ id, criterion, form, question, expected, check, source, scenario,
origin, reconcile, retired, version, by, at }] }`, tests ordered by key (the
trailing number as a number: `T-2` before `T-10`).

`POST /guide/tests/import` — graph editors (`RequireGraphEditor`).
Multipart `file` (xlsx, csv/tsv or json, ≤ 8 MiB) plus optional `version`
(else taken from the sheet title or the file name, `v1_10` → `v1.10`). The
workbook's first sheet with an id + question header row is read; headers are
matched by prefix (`ID`, `Критерій` criterion, `Форма` form, `Запит` question, `Очікувана` expected, `На що
дивимось` check, `Звідки` source, `Сценарій` scenario, `Походження` origin, `Звірка` reconcile, or the English keys
of the screen's CSV export, including `retired=yes`). CSV and JSON accept a UTF-8 BOM.
Each test is **upserted by id** — tests absent
from the file stay, verdicts are never touched; a test whose content is
unchanged keeps its edition stamp. An origin saying the test was withdrawn
(`…знято — замінений…`, "withdrawn — replaced") marks it `retired`: kept, shown, left out of the
score. → 200 with the passport. Errors: 422 `suite_no_header`,
`suite_empty`, `suite_format`; 413 `too_large`.

## Knowledge graph

The company knowledge graph: the typed edge layer over the process catalog,
the responsibility matrix, the document portal, 1C positions and users, plus
the node kinds only the graph knows (concepts, training directions, the
defects registry). It arrives from the architect's build pipeline as
`graph.json` (Contract v1.3) through a reviewed diff; afterwards the portal
owns it. Every read answers from the in-memory `wikigraph` index (rebuilt on
change); every write goes through the handlers below, appends a
`graph_history` row and broadcasts `graph.changed`.

Keys: every endpoint accepts a portal key (`PC…` catalog node, `DC…`
document, `GC…` concept, `GD…` direction, `DF…` defect, `PS:<unitId>` /
`PSR:<norm>` position, `WK:<email>` / `WKR:<norm>` employee, a task key —
the pipeline's `T####` or a portal-minted `TN:<hash>` — only for a
subprocess + task text no numbered task has; such a row joins that task) **or** the pipeline id
the file uses (`P005`, `SN016`, `R015`, `C363`, `DIR07`, `T0016`).

Every `/graph/*` route is behind the `knowledge_graph` restricted section
(system admins by role plus the people its rule names; 403
`section_forbidden` otherwise). The MCP graph tools are not. Writes and the
import additionally need the **graph_editor** grant (`users.graph_editor`,
JWT claim `ge`, overridden per request by the stored grant through
`httpx.CurrentGrants`) or system admin — `httpx.RequireGraphEditor`,
`auth.CanEditGraph`. `PATCH /users/{id}` accepts `graphEditor: bool`.

### `GET /graph/overview` · `GET /graph/search?q=&type=` · `GET /graph/node/{key}`

Reads for the explorer. `overview` and `search` return the M-02 / M-01
envelopes (below). `node` returns `{ kind, card, neighborhood }`: `card` is the
envelope of the method matching the node's kind (process → `get_process`,
document → `get_document`, concept → `get_concept`, task/employee →
`search_tasks`, subprocess → `get_gaps`, direction → `get_direction`, defect →
`get_defects`), `neighborhood` the canvas data: `?hops=1|2`, `?types=a,b`
(node kinds to expand), `?classes=describes,concerns` (reg edges by class;
empty = all — the server never filters by class on its own). Capped at 160
nodes (`truncated: true`). 404 `not_found` for an unknown key, 503
`index_unavailable` before the first build.

### `GET /graph/map?by=process|org|direction|none&defects=1`

The whole graph for the clustered map on `/graph`: every node placed in
exactly one cluster of the chosen grouping, plus every edge. `by` defaults
to `process`.

| by | Cluster tree | Placement |
|---|---|---|
| `process` | macro → process → subprocess | task: first subprocess by name, else first process; position: the process where it holds most tasks; employee: their first placed position; document: the subprocess, else process, where it is used most; concept: its defining document |
| `org` | the 1C unit chain above each position (read live from the org tree) | position: the unit it sits in; task: its position; employee: their position; process: its owner; document: its top position |
| `direction` | direction → catalog section | document: its first direction (by name) and catalog section; concept: its defining document |
| `none` | one cluster `all` | — |

A node the rules leave unplaced takes the cluster most of its neighbours
are in (up to three passes); what is still unplaced lands in the top-level
`unassigned` cluster. Two kinds of cluster are dropped: one that holds no
node of its own and has exactly one child cluster, and a top-level wrapper
whose only sibling is `unassigned` (the single macro a `graph.json` import
creates). Its child takes its place. The process cluster contains the
process node itself, and likewise for subprocesses and directions.
Defects are left out unless `defects=1`.

```json
{ "by": "process", "version": "v…",
  "clusters": [{ "id": "p:PC…", "parent": -1, "level": 0, "kind": "process", "key": "PC…",
                 "name": "…", "size": 101, "byKind": { "task": 75, "position": 10 } }],
  "nodes":    [{ "key": "T0001", "kind": "task", "name": "…", "c": 3, "alt": 1, "tasks": 0 }],
  "edges":    [[12, 3, 0, -1]],
  "rels":     ["sub_of", "in_sub", "reg"],
  "classes":  ["describes"] }
```

`parent` and `c` are indices into `clusters`. `alt` counts the other
clusters a node could have gone to. Each edge is
`[from, to, rel, class]`: `from` and `to` are indices into `nodes`, `rel`
into `rels`, and `class` into `classes` (or -1 when the edge has none).
Cluster `kind` ∈ `all · macro · process · subprocess · unit · direction ·
section · unassigned`; `unassigned` has an empty name, which the client
localises.

The result is memoised per index version and served with an `ETag`
(`Cache-Control: private, no-cache`). `If-None-Match` answers 304 and also
accepts the `-gzip` suffix that Apache's deflate adds. Errors:
- 400 `invalid_by`;
- 503 `org_unavailable` for `by=org` without an org tree;
- 503 `index_unavailable`.

### `GET /graph/edges?key=` · `GET /graph/concepts` · `GET /graph/directions` · `GET /graph/defects?key=|node=` · `GET /graph/history?key=&offset=&limit=`

Stored edges touching a node; the concept and direction lists; the defects
registry narrowed by one of the nine keys or by a node; the mutation history
(newest first, `{history, total, offset}`).

### `POST /graph/edges` — graph_editor

`{ r, from, to, class?, origin?, why?, evidence? }`. `r` ∈ `reg`
(document → task), `reg_proc` (document → process), `req` (document →
document, "relies on", confirmed by the caller on create), `defines` /
`assumes` (document → concept), `in_dir` (document → direction). `class` is
required for `reg`/`reg_proc` and must be `describes | describes_media |
tool | concerns | wrong`; other types carry none. Errors: 422
`invalid_edge_type`, `invalid_class`, `wrong_kind` (an end of the wrong
kind), `self_edge`; 404 `unknown_node`; 409 `duplicate_edge` (one edge per
`(r, from, to)`). A task with a portal-minted `TN:` key gets its matrix rows
stamped with it, so the Sheets import keeps them. 201 with the edge.

### `PATCH /graph/edges/{id}` · `DELETE /graph/edges/{id}` · `POST /graph/edges/{id}/confirm` · `POST /graph/edges/{id}/reject` — graph_editor

Patch `{ class?, why?, origin? }` (400 `empty_patch`); delete → 204; confirm
(`req` only, `{ evidence? }`) stamps `status: підтверджено` (confirmed), `by`, `on`;
reject (`req` only) removes the edge with a history row.

### Concepts and directions — graph_editor on writes

`POST /graph/concepts { name, kind?, aliases? }` (kind ∈ form · procedure ·
criterion · role · system · document · term · classifier · metric, default
`term`; 409 `duplicate_name`), `PATCH /graph/concepts/{id}`, `DELETE
/graph/concepts/{id}` (also drops its edges). `POST /graph/directions {
name }`, `PATCH`, `DELETE` likewise.

### Defects — graph_editor on writes

`POST /graph/defects { key, object, text, effect, class?, processes? }` —
`key` is one of the nine (`оунер · класифікація · без_посади ·
без_регламенту · помилкові · порожнє_джерело · дублі · версії ·
без_посилання` — owner, classification, no position, no regulation, wrong links, empty source, duplicates, versions, no link; 422 `invalid_key`); `object`, `text` and `effect` are
required (400 `fields_required` — a defect without a consequence is not a
defect); the id is `DF` + 6 hex of `sha256(key|object)`, the pipeline's own
scheme, so 409 `duplicate_defect` names the existing row. `PATCH
/graph/defects/{id} { status: open|resolved, resolution?, text?, effect? }`.

### `PATCH /graph/node/{key}` — graph_editor

Per kind: process `{ owner: { raw, unitId } }` (catalog repo, broadcasts
`responsibility.changed` too); document `{ title?, aliases?, docType?,
docStatus?, sensitivity? (low|med|high), structRead? (read|unread|unknown) }`
written into the document's graph card with `local_edit`; concept `{ name?,
kind?, aliases? }`; direction `{ name }`. 422 `wrong_kind` for other kinds.

### `POST /graph/import/preview` — graph_editor

Three bodies: multipart `file` (graph.json, ≤ 64 MiB); JSON
`{"source":"drive"}` (pull `graph.json` from the configured Drive folder with
the service account); JSON `{"sessionId","corrections"}` (re-plan a staged
file with manual matches `{positions: {raw→unitId}, employees: {raw→email},
documents: {pipelineId→DC id}}`). The file is staged server-side for 30
minutes; nothing is written. 409 `contract_mismatch` (`details.got/want`)
when the passport names another contract edition; 422 `no_passport` /
`invalid_graph`; 404 `session_expired`; 503 `drive_not_configured`; 502
`drive_fetch_failed`.

Reply (the plan): `{ sessionId, passport, previous?, kinds: { process |
subprocess | task | position | employee | document | concept | direction |
defect | edge → { new, linked, unchanged, changed, conflicts, missing,
items[], truncated? } }, consistency[], unmatched[], remembered[],
sheetDuplicates[], emptySubprocesses[], skippedEdges? }`. Each kind includes
the first 5000 items and all subsequent conflicts. `truncated` indicates
omitted non-conflict rows. Counts cover the full plan. Item
states: `new` (not in the portal), `linked` (an existing record matched for
the first time — gets its pipeline id and import stamp), `unchanged`,
`changed` (the file differs, the portal did not edit since the last
import), `conflict` (the file differs **and** the portal edited after the
last import — `local: true`, `fields[]` shows portal vs file), `missing` (in
the portal with a pipeline id, absent from the file). `consistency` is the
Contract §6 self-check of the file itself (a counter it states vs the value
its own edges yield) — a defect of the build, reported to the architect.

Matches are remembered. A position / worker text the matcher cannot resolve
is filled, in this order, from the request's `corrections`, from the picks
the last commit saved (`graph_meta.corrections`), and from the portal's own
rows and process owners when they link that text to exactly one id. Such
cells are listed in `remembered[]` (`{kind, raw, id, source: saved|portal}`)
instead of `unmatched[]`. A request entry with an empty id (`{"CPO": ""}`)
forgets the pick: only the matcher answers.

`sheetDuplicates[]` (`{rowId, task, process, subprocess, graphId,
graphSubprocess}`): matrix rows from the Sheets import (no graph id, not
claimed by a file task) with the text and process of a graph task but
another or no subprocess — the same task counted twice.
`emptySubprocesses[]` (`{processId, processName, subprocessId,
subprocessName, inFile}`): subprocesses attached to a process the file lists
with no matrix row under that pair; `inFile` when the build itself places
it there.

### `POST /graph/import/commit` — graph_editor

`{ sessionId, mode: merge|replace, overwrite: [keys], deleteMissing?,
corrections, dropRows?: [rowId], detach?: [{process, subprocess}] }`. Re-plans against a fresh snapshot, then writes: catalog
nodes, matrix rows (`graph_task_id`, `source_row`), documents (link-only
records created for unknown addresses, graph cards set), concepts,
directions, defects, edges, the id map, `graph_meta`, one history row.
Conflicts take the portal's version unless their key is in `overwrite`.
For an imported edge or defect absent from the file and in conflict
(`presence` changes to `absent`), selecting the file deletes it even in merge mode.
`replace` (or `deleteMissing`) removes imported edges/defects the file no
longer lists and detaches rows from vanished task ids. `dropRows` deletes
the listed sheet duplicates (edges on the row's task key move to the graph
task); `detach` removes the process from the listed empty subprocesses'
parents. Both act only on what the fresh plan still lists (`inFile`
subprocesses are never detached); nothing else is ever deleted. The commit
saves the effective position / worker picks (saved ⊕ request, plus the
portal links it used) to `graph_meta.corrections`. Reply: per-kind `{ written, kept, deleted, detached, skipped }` (rows:
`deleted` = sheet duplicates dropped; nodes: `detached` = empty subprocesses
detached),
`ids`, `retargeted`, `passport`. Broadcasts `graph.changed` and
`responsibility.changed`.

### `GET /graph/import/last` · `GET /graph/export` (graph_editor)

The passport, actor, consistency report and counters of the last import
(404 before the first). `export` streams `graph.json` in Contract v1.3 shape
from the current index: pipeline ids from the id map, new ids minted (and
persisted) for portal-created nodes in the same namespaces, structural edges
reconstructed from the records, the stored layer with its classes and
confirmation fields, counters and `stats` recomputed. Importing an export
onto the same portal is a no-op.

### Sheets import interplay

`POST /responsibility/{catalog|matrix}/import/commit` carries graph-owned
fields over on re-import; in `replace` mode rows/nodes the graph addresses
are kept and counted in `keptGraphBacked`; `wipe` answers 409
`graph_backed` while any such record exists.

## 1C exchange: influence module

> **Status: agreed with the 1C side on 2026-11-13. Products and stock are
> implemented (`POST /integrations/onec/products`, `DELETE …/products/{ref}`,
> `POST …/stock`, the read-back `GET …/products` and `GET …/stock`, work
> tasks T1049f2a7 and Te83cc660); the rest is still to build.**
> Work task T00d3749a. Decisions and open questions live in the influence
> module questionnaire (artifact `5RacMxQsdTWiBiykvBqLmH`); question ids
> (C1, Z5b…) refer to it.

Same contour, key, rate limit, `dryRun`, body shapes and response shape as
[1C ingest](#1c-ingest-machine-authenticated). The exchange is always started
by 1C: OpsCore never calls 1C. Data that OpsCore prepares for 1C (shipment
requests) is **pulled** by 1C on its own schedule and acknowledged.

| Flow | Direction | Endpoint | Schedule (1C side) |
|---|---|---|---|
| Products | 1C → OpsCore | `POST /integrations/onec/products` | changes every 10 min, full upload nightly |
| Stock | 1C → OpsCore | `POST /integrations/onec/stock` | changes every 10–15 min, full upload nightly |
| Shipment requests | 1C ← OpsCore | `GET /integrations/onec/shipment-requests` + `POST …/{id}/accept` / `…/reject` | every 5 min |
| Shipment documents (statuses, edits, write-off cost) | 1C → OpsCore | `POST /integrations/onec/shipment-documents` | on every change of the document |
| Promo-code sales | 1C → OpsCore | `POST /integrations/onec/promo-sales` | changes every 30 min, the last 7 days again nightly |
| Payment basis (invoice / act with ad id) | 1C → OpsCore | extends `POST /integrations/onec/payment-requests` | with the payment request, as today |
| Composition read-back (products, stock) | 1C ← OpsCore | `GET /integrations/onec/products`, `GET …/stock` | with the nightly full upload |

Ordering rule for every 1C → OpsCore row: each row carries `ДатаИзменения` (change date)
(products) or `ДатаРасчета` (calculation date, stock). A row older than what OpsCore already
holds for the same key is skipped with a reason, so a delayed retry can't roll
data back. Re-sending the same row is a no-op — every write is idempotent.

### `POST /integrations/onec/products`

`Catalog.Товары` (products) rows the influence module needs. Keyed on `Ref_Key`.
Batch cap 2000. Incremental pushes send changed rows; the nightly full upload
sends every row that is not a group (`IsFolder = false`), split into batches.
Standard attributes use their OData names (`Code`, `Description`,
`Parent_Key`, `DeletionMark`); the 1C-side brief is
`docs/1C_INFLUENCE_SPEC.md`, whose open questions P1–P12 this
section depends on.

| Field | Type | Meaning |
|---|---|---|
| `Ref_Key` | GUID, required | `Catalog.Товары` ref; every other flow references products by it as `Товар_Key` |
| `Code`, `Артикул` | string | code and article, shown and searched in the module |
| `Description` | string, required | name |
| `Parent_Key` | GUID | product group |
| `Группа` | string | group name, so OpsCore doesn't need the group tree |
| `СтатусЖЦ` | enum, required | lifecycle, the codes 1C already exposes: `new` / `active` / `phasing_out` / `excluded`. Not the card's `Статус` (`Enum.ProductStatus`, "Main assortment"), which is a different axis (P1) |
| `ДатаСтатусаЖЦ` | date | when the lifecycle status was set |
| `Рынки` | array of strings | markets the product may be sent to, from 1C (Z5c): `UA`, `EU`, `GB` (own certification, Z5b), later `US`, `CA`. 1C has `UA` / `EU` / `OTHER` today — `OTHER` has to be split (P2). A product outside the blogger's market gets a warning, not a block (Z5a) |
| `СертификацияEU` | enum | `certified` / `in_process` / `not_required`, as 1C exposes it; anything but `certified` / `not_required` warns for an EU blogger |
| `ДоставкаЗаГраницуЗапрещена` | boolean | the card's flag; `true` warns for any blogger outside UA |
| `ТоварМаркетинга` | boolean | marketing item: its cost is known at selection time. In 1C it is `УровеньГотовности` in `Marketing` / `Tester` / `Tip` (`Enum.Readiness`), no new attribute (P3). Regular goods may go to bloggers too, without the flag — their cost arrives with the posted shipment document (C2c) |
| `Себестоимость` | number, UAH | **only when `ТоварМаркетинга = true`**: the purchase price — register `ЦеныТоваров`, the price type set in 1C's OpsCore site settings (`ЦенаЗакупки`) (C2a, P3). OpsCore drops the value on any other row and records a reason: cost of the regular range is not stored per product (decision R2) |
| `ЕстьОбразец` | boolean | optional; the sample flag currently comes from the product team's sheet (Z13) |
| `DeletionMark` | boolean | `true` retires the product |
| `ДатаИзменения` | datetime, required | the card's own `ДатаИзменения`; ordering key, see above. A lifecycle or market change that lives outside the card must bump it, or be sent with the time of that change (P1) |

`DELETE /integrations/onec/products/{ref}` retires a product, same as
`DeletionMark = true`. Nothing is hard-deleted: shipment history still
references retired products.

### `POST /integrations/onec/stock`

Stock per product and warehouse. Keyed on (`Товар_Key`, `Склад_Key`).
Batch cap 2000. Warehouses come from 1C's OpsCore site settings (`Сайты.Склады`; empty = no stock is sent): the manager picks the shipping warehouse among them in the request (`Склад_Key`) and the low-stock warning is checked against it (P4).

| Field | Type | Meaning |
|---|---|---|
| `Товар_Key` | GUID, required | product |
| `Склад_Key` | GUID, required | warehouse |
| `Склад` | string | warehouse name |
| `СвободныйОстаток` | number, required | free stock: on hand minus reserves |
| `ЗапасТриНедели` | number, required | the product's minimum stock on the warehouse — register `МинимальныеОстаткиТоваров`, resource `Количество`, latest record; none = `0` (Z6, C3, P5) |
| `ДатаРасчета` | datetime, required | ordering key |

A product that ran out is sent with `СвободныйОстаток = 0`, not omitted:
an absent row means "unknown", and the module shows it as such instead of as
zero. The warning "stock below 3 weeks" fires when
`СвободныйОстаток < ЗапасТриНедели` on the warehouse the request ships from.

A stock row for a product OpsCore doesn't know yet is stored anyway (writes
accept whatever arrives); it surfaces under `influence.unknownProducts` in
`GET /integrations/onec/health` until the product row lands. That block also
carries the counts and the age of the last push of each flow.

### `GET /integrations/onec/products`, `GET /integrations/onec/stock`

Read-back for the daily reconciliation of the catalogue's composition. The
answer is `{"products": […]}` / `{"stock": […]}` — the resource name the
driver looks for — and each row carries only its key and a name to recognise
it by: `Ref_Key`, `Code`, `Артикул`, `Description` for a product;
`Товар_Key`, `Склад_Key`, `Склад` for a stock row.

Only live rows come back. A retired product is left out, and so is its stock:
on a full upload the driver compares its own selection with this list and
sends `DELETE /integrations/onec/products/{ref}` for every key the list has
and the selection doesn't — a product marked for deletion, moved into
production or into a deleted group. A stock row whose product has not arrived
yet is kept, because `influence.unknownProducts` in `GET …/health` is where
that gap belongs.

With the influence module not configured on the server both answer 503
`module_unavailable` rather than an empty list: an empty list reads as
"nothing is live here" and would have 1C retire the whole catalogue.

### `GET /integrations/onec/shipment-requests`

Requests the influence manager marked ready to ship and 1C has not
acknowledged yet, oldest first, up to 100. 1C polls this every 5 minutes.

```json
{ "shipment-requests": [{
  "id": "INF-000123",
  "Дата": "2026-11-20T10:15:00Z",
  "Склад_Key": "…",
  "Блогер": { "id": "b_…", "Ник": "@nails.by.example", "Контрагент_Key": "" },
  "Получатель": { "ФИО": "…", "Телефон": "+48…", "Страна": "PL",
                  "Город": "…", "Индекс": "…", "Адрес": "…" },
  "СпособДоставки": "DHL Express",
  "Товары": [
    { "Товар_Key": "…", "Количество": 3 },
    { "Товар_Key": "…", "Количество": 1, "Коробка": true }
  ],
  "УказанияДляСборки": "…",
  "Рекламы": ["ad_…", "ad_…"],
  "Предупреждения": [{ "Товар_Key": "…", "Правило": "low_stock", "Причина": "…" }]
}] }
```

- `id` is the OpsCore request number. **1C books the request as a
  `ЗаявкаНаПроведениеМИ` (marketing tool request; the tool is "Bloggers", the same path 1C already
  uses for blogger shipments, its rules and limits included)
  and creates the `РасходнаяНакладная` (shipment document) of kind `Маркетинг` (marketing) from it (the document's
  existing `ЗаявкаМИ` points back), both in one transaction. The id goes into
  the document's existing `ИдентификаторЗаказа` as `"<site code>.<id>"`, the
  way 1C keeps site order ids — no new requisite. One request = one `ЗаявкаМИ` =
  one document. Before creating anything 1C looks the document up by that
  id** (P8). This is what makes the pull safe against a crash between creating
  the documents and acknowledging: the next poll returns the same request, 1C
  finds what it already made and just acknowledges. When the documents cannot
  be created (no rule, the blogger's limit, no stock) the transaction rolls
  back and 1C rejects with the reason.
- `Блогер.Контрагент_Key` is empty for a blogger who has never been shipped
  to; 1C creates the counterparty (C5) and returns its key in `accept`.
  OpsCore keeps it on the blogger for the next request.
- `Получатель` is decrypted only in this response; at rest it is encrypted
  (I4). The endpoint is not reachable with a user JWT.
- The decorative box is an ordinary line with `Коробка: true` (Z8). Which
  table of the document it lands in (`Товары` or `Материалы`) is 1C's call
  (P7); the transport box (`Тара`) is not in the request and not in the cost.
- `Предупреждения` — rules the manager overrode with a reason (Z5a), for the
  warehouse to see; 1C doesn't re-check them.
- A request whose blogger has no readable address is **left in the queue**
  rather than handed over without one: 1C would refuse it a poll later, with
  nobody watching. It is logged as `influence.shipment_request_skipped`.
- A posted document's write-off cost is carried onto the ads that name the
  parcel in `shipmentId`, split between them (Z9) — goods and the decorative
  box separately, by the box line the request itself marked. Before the
  document is posted the cost is provisional and nothing is written, so an
  ad's score does not move for a reason nobody could explain.
- `СпособДоставки` values follow the comex shipment scheme (task T45246782).

### `POST /integrations/onec/shipment-requests/{id}/accept`

```json
{ "Документ_Key": "…", "Номер": "SH-001234", "Дата": "2026-11-20T10:20:00Z",
  "Контрагент_Key": "…", "ЗаявкаМИ_Key": "…" }
```

The request becomes **read-only in OpsCore**: from here 1C owns the
document, and edits made in 1C win (C11). Repeating the same `accept` is a
no-op `200`. A different `Документ_Key` for an already accepted request is
`409 already_accepted` — two documents for one request is a bug on the 1C
side and must not be silently overwritten.

`409 request_cancelled` — the manager cancelled the request after 1C read
it and before it was accepted. 1C marks the document and the `ЗаявкаМИ` it
created for deletion.

### `POST /integrations/onec/shipment-requests/{id}/reject`

```json
{ "Причина": "No stock for 2 lines" }
```

The request goes back to the manager with the reason shown; once fixed and
marked ready again, it reappears in the next poll. `Причина` is required
(`422 reason_required`).

### `POST /integrations/onec/shipment-documents`

The `РасходнаяНакладная` of kind `Маркетинг` 1C created for an accepted request, sent on
every change: status, lines as they stand after edits in 1C, write-off cost.
Keyed on `Документ_Key`. Batch cap 500. Answers C2b, C6, C7, C11 are the basis.

```json
{ "shipment-documents": [{
  "Документ_Key": "…",
  "ИДЗаявкиOpsCore": "INF-000123",
  "Номер": "SH-001234",
  "Дата": "2026-11-20T10:20:00Z",
  "Статус_Key": "98dd448e-36dd-11f0-b80e-020000018000",
  "Статус": "Picked (ready)",
  "Проведен": true,
  "DeletionMark": false,
  "НомерТТН": "",
  "Товары": [
    { "Таблица": "Товары", "Товар_Key": "…", "Количество": 3, "Себестоимость": 412.50 },
    { "Таблица": "Материалы", "Товар_Key": "…", "Количество": 1, "Себестоимость": 38.00 }
  ],
  "СебестоимостьИтого": 450.50,
  "ДатаИзменения": "2026-11-20T14:02:11Z"
}] }
```

| Field | Type | Meaning |
|---|---|---|
| `Документ_Key` | GUID, required | must be the `Документ_Key` the request was accepted with; another key for the same request is `already_accepted`, as in `accept` |
| `ИДЗаявкиOpsCore` | string, required | the request number — the document's `ИдентификаторЗаказа` without the site-code prefix; a number OpsCore doesn't know is skipped as `unknown_request` |
| `Статус_Key`, `Статус` | GUID + string, required | the document's `Статус` — a `Catalog.СтатусыДокумента` item for `РасходнаяНакладная` (e.g. "Picked (ready)"), not an enum. OpsCore maps items onto its stages (on picking / picked / cancelled) by `Статус_Key`; an unmapped key is stored and shown by its name. Shipping and delivery are not 1C statuses: they come from comex (I1, I2, C6) |
| `Стадия` | string | the OpsCore stage for this status (`picking` / `picked` / `cancelled`): the `Код` of the row of the OpsCore site settings table `СтатусыЗаказов` whose `СтатусНакладной` is the document's status (P6). Empty when no row matches — OpsCore shows the status name |
| `Проведен` | boolean | write-off cost is final only on a posted document; on an unposted one the module shows it as preliminary |
| `НомерТТН` | string | the waybill number; the document already has this requisite; sent when filled (P9). comex stays the source of delivery status and cost |
| `DeletionMark` | boolean | `true` = the document is gone; the request shows "document deleted in 1C" and goes back to the manager |
| `Товары` | array, required | the document's lines **after edits in 1C**, from both its `Товары` and `Материалы` tables (`Таблица` says which) — they replace the request's lines in OpsCore (1C wins, C11). `Тара` is not sent. `Себестоимость` is the line's write-off cost in UAH, quantity included; empty until posted |
| `СебестоимостьИтого` | number, UAH | document total; when lines and total disagree OpsCore keeps the total and records a reason |
| `ДатаИзменения` | datetime, required | ordering key, as above |

Write-off cost covers every line, regular goods included (C2c); everyone with
access to the section sees the lines and the total. The ad's cost (Z9) takes
write-off cost from here: goods brutto + the decorative box. Delivery cost comes from comex when the shipment is created
(C7), not from 1C.

### `POST /integrations/onec/promo-sales`

Sales and returns carrying a promo code, one row per 1C document (C8): the
blogger's ROMI for a hand-picked period is summed from these rows (Z10).
Keyed on `Документ_Key`. Batch cap 2000.

| Field | Type | Meaning |
|---|---|---|
| `Документ_Key` | GUID, required | a `РасходнаяНакладная`, which carries `Промокод`. A return is the same document type with operation `Возврат`, entered from the sale; it copies the sale's `Промокод` (P10) |
| `ВидДокумента` | enum, required | `Реализация` (sale, operation `Продажа`) / `Возврат` (return, operation `Возврат`). Other operations and retail receipts are not sent (P10) |
| `Номер`, `Дата` | string, datetime, required | `Дата` is what the period filter uses |
| `Промокод` | string, required | as written in the document. Promo code → blogger is kept in OpsCore (C9); a code no blogger holds is stored and surfaces as `unknown_promo` in `health` |
| `Выручка` | number, UAH, required | revenue without VAT: the total of the document's `Товары.СуммаБезНДС` (P11) |
| `Себестоимость` | number, UAH, required | cost of the goods sold, as 1C computed it for the document's movements |
| `Канал` | string | the document's `КаналПродаж` |
| `DeletionMark` | boolean | `true` drops the row from every total |
| `ДатаИзменения` | datetime, required | ordering key |

Returns are rows with `ВидДокумента = Возврат` and negative `Выручка` and
`Себестоимость`, so a sum over a period nets them out. Amounts are in UAH as
1C states them: currency conversion is 1C's (F2). Gross profit = revenue −
cost, computed by OpsCore. Who sees what (F3): ROMI — everyone in the
section; gross profit and the cost of sales behind it — head of the department
and above. These rows never enter the knowledge graph or MCP.

Schedule: documents changed in the last 30 minutes, plus the last 7
days again every night, so an edit or a return to an old sale is picked up.

### Payment basis: extends `POST /integrations/onec/payment-requests`

No new endpoint: the `ЗаявкаНаОплату` rows 1C already pushes (`СтатусЗаявки`,
`Сумма`, `ДатаИзменения`… — see `wirePaymentRequest`) gain the basis document
the influence manager created (Z11, C10).

| New field | Type | Meaning |
|---|---|---|
| `Основание` | object | basis: the request's existing `ДокументОснование`; absent when empty |
| `Основание.Вид` | enum | `СчетНаОплату` / `ПриобретениеУслуг` (the service act, P12) |
| `Основание.Документ_Key`, `Номер`, `Дата` | GUID, string, date | the document |
| `Основание.Сумма`, `Валюта` | number, string | the request's existing `СуммаДокументаОснования`, `ВалютаДокументаОснования` |
| `IDРекламы` | array of strings | a new "Ad IDs" table on the request: one or more OpsCore ad ids (`ad_…`) the payment covers |
| `Оплачено` | boolean | paid: there is a posted `КассовыйОрдер` (cash order, outflow) entered from this request (F1, P12) |
| `ДатаОплаты` | date | date of the latest such order |
| `СуммаUAH` | number | total of those orders in UAH — the ad's cost uses it (Z16, F2). Posting, editing or deleting an order re-sends the request |

An ad is **paid** when a request with its id in `IDРекламы` arrives
with `Оплачено = true` (F1); no manual confirmation in OpsCore. From then on
the ad's cost is the paid sum rather than the planned fee (Z16) — the fee is
left as it was, so the plan stays readable beside the fact. `СуммаUAH` is
split equally between the ids **the document lists**, not between the ones
that matched: an id may name an ad nobody has created yet, and a share that
changed depending on when you looked would be irreproducible. The ad carries
`payment { requestRef, basisKind, basisNumber, basisDate, status, paid,
paidAt, paidUah, shared }`. "Paid under
the contract" is not among today's `СтатусЗаявки` values (`Подготовка` preparation,
`Доработка` rework, `Утверждено` approved, `Отказано` refused, `ПринятоКОплате` accepted for payment), so it travels as its
own field rather than a new status — P12. Statuses stay 1C's: OpsCore only shows them on the ad's card. An id
that matches no ad is stored and listed as `unknown_ad` in `health`.

### `health`

`GET /integrations/onec/health` gains, for the influence module: last
`products` and `stock` push and their row counts, `unknown_product` (stock or
lines for products OpsCore doesn't have), `unknown_request`, `unknown_promo`,
`unknown_ad`, and accepted requests with no `shipment-documents` row after
24 h.

### Decisions with the 1C side

P1–P12 in `docs/1C_INFLUENCE_SPEC.md` §10, all agreed on 2026-11-13. The 1C
side's work is task Te83cc660.

## MCP endpoint (AI agent toolset)

### `POST /mcp`

Model Context Protocol endpoint (streamable HTTP, stateless, JSON responses)
serving the knowledge graph to the external AI agent (spec No. 4 v2.2 §5).
Mounted only when `mcp.enabled` (`OPSCORE_MCP_ENABLED`) is true; sits
behind `JWTAuthScoped`, so the agent forwards a per-user OpsCore access
token or an OAuth-issued MCP token in `Authorization: Bearer`. Every call is
logged as `mcp.call` with tool name and caller email.

The endpoint serves two generations of graph tools side by side.

**First-schema tools (unchanged).** The 14 graph tools agents were set up
with before the knowledge graph — `whoami`, `find`, `graph_overview`,
`get_process`, `get_position`, `get_document`, `get_coverage`, `get_gaps`,
`get_direction`, `check_connectivity`, `get_defects`, `get_dependencies`,
`search_tasks`, `list_keys` — keep their names, arguments, descriptions and
answers exactly. They run on the original engine (`legacygraph`): tasks are
matrix rows (`RR…` keys), a task's documents are its matrix link cells,
connectivity compares the matrix with the document portal, defects are the
derived registry (`C-…` ids), directions are hub documents' connected
pages, dependencies are connected-page links. Their envelope stamps
`source.buildDate`. The MCP `instructions` keep their original wording,
followed by one line introducing the graph tools. Don't change these
tools: agents outside this repo depend on them.

**Knowledge-graph tools (`graph_*`).** The 16 access methods of spec No. 4 v2.2
§5, answered from the `wikigraph` index (catalog nodes, matrix rows grouped
into tasks, document **metadata + graph cards**, the graph edge layer,
concepts, directions, the defects registry, 1C positions, users). Task
bodies, finances and document contents never enter it. Every method
accepts a portal key or the pipeline id (`meta.graphId` carries the
latter); every document↔task row carries its link class and the server
never filters by class; lists are capped at 50 with `completeness
{shown,total}`; an empty list is a fact; `E-UNAVAILABLE` means answer
nothing from memory. Their envelope stamps `source.builtAt` and the build
`passport`. The bot-guide sees only these (plus the content reader and the
work-task tools), never the first-schema duplicates.

Both indexes rebuild on `responsibility.changed`, `document.*` and
`graph.changed` (broadcast tee) plus a 5-minute safety ticker.

**`get_document_content`** (shared, always registered): a document's text
read live — the section list plus the first page, or one section by index,
paged by offset. Served only when the document's graph card says
sensitivity `low`; any other document answers `E-CLOSED` (closed, not
missing). Link-only documents return their source URL with
`source_not_filled`.

The knowledge-graph methods:

| Tool | Spec | Answers |
|---|---|---|
| `graph_whoami` | M-13 who_asks | the caller from the token: name, email, `access` (employee / admin), `graphEditor`; rows: the employee node (`WK:`) when the matrix names them and one position row (`PS:<unitId>`, `inGraph`, `tasks`) per 1C post. No node at all → error `not_matched`: the guide says it does not know who is asking. Not offered to the bot-guide, which does not identify the asker (T-41) |
| `graph_find` | M-01 find | free text → candidates `{key, graphId, type, name, aliases, info}` across process, subprocess, position, employee, document, direction, concept, task; substring, case-insensitive, both languages, aliases; 0→`E-NOT-FOUND`, 1→direct, 2–5→choice list, >5→`E-AMBIGUOUS` with by-type counts. Documents with other language versions the caller reads carry `lang`, `versionOf` (the main version's key) and, on an outdated translation, `translationStaleSince` (DD.MM.YYYY); `meta.sameMaterial` says every candidate is one material, and the first row then has `versions` `{lang, key, name, url}` |
| `graph_stats` | M-02 graph | whole-graph numbers: tasks, processes, subprocesses, positions, employees, documents, links and `links_<class>`, tasks with/without a document, `tasksNoDocExclWrong`, `tasksNoCover`, concepts, `conceptOrphans`, `defects_<key>`×9, catalog positions; `meta`: the build passport; `matrixProcesses` — processes with tasks in the matrix (`processes` is the whole catalog); `open_<key>` — defects not resolved, beside `defects_<key>` |
| `graph_process` | M-03 process | `tasks`, `subprocesses`, `positions`, `documents`, three "no document" numbers (`tasksNoDoc` no link at all · `tasksNoDocExclWrong` · `tasksNoCover` no covering class), `zeroAnySubs` / `zeroCoverSubs`, `positionSlots` (executor slots — the sum of the position rows, said after the unique `positions`), `defectiveRows` with the sheet row numbers in `meta.defectiveRows` (G47: an owner-column error bound to a row, or a task without a position); rows `position{tasks}` desc and `document{tasks (non-wrong), byClass, url, type}`; `meta.owner` / `ownerSet:false` when the matrix names none, `ownerRaw`, the process `regulation` |
| `graph_position` | M-04 position | `tasks`, `tasksWithDoc`, `tasksNoDoc`, `tasksWithDocExclWrong`, `tasksNoDocExclWrong` (a task with only wrong links has no document), `tasksNoCover`, processes with task counts (`noDoc`, `noDocExclWrong`), documents with counts + `byClass`, `zeroCoverSub` rows; `meta.holders` from the 1C tree |
| `graph_document` | M-05 document | impact **without wrong links**: `links`, `tasks`, `positions`, `subprocesses`, `processes` (+ `tasksAll`, `positionsAll`), `class_<k>` per class, `defines` / `assumes`, `reliesOn` / `reliedOnBy`; rows: positions (whom to warn), processes with `owner`/`ownerSet`, subprocesses, aliases, sub-pages, concepts; `meta`: url, type, status, presence (matrix / catalog / both / portal), struct, sensitivity, provenance, catalog position, `level` (`base · work · deep`, not a study order) and `audience` (`виконавець · керівник · обидва` — doer, manager, both) of a training material. Other language versions the caller reads are rows of kind `version` (`lang`, `key`, `name`, `url`, `translationStaleSince`); `meta.versionLang`, `meta.mainVersion`, `meta.translationStaleSince` speak of this one. Read live, never part of the index or graph.json `meta.foundation`: `base` (relies on none, others rely on it) · `built_on_others` · `not_declared`; also in `graph_dependencies` |
| `graph_coverage` | M-06 coverage | per-subprocess rows `{tasks, noDoc, noDocExclWrong, noCover, zero}`, zero-covered first; numbers `zeroAnySubs`, `zeroCoverSubs`, `tasksNoDoc`, `tasksNoCover`. Covering classes: describes, describes_media, tool |
| `graph_gaps` | M-07 gaps | task rows of a process or subprocess with no usable document: `kind: noDoc` (no link, or wrong links only) and `kind: concernsOnly`; each row carries every document with its class; empty list = "no gaps". Paged (`offset`) |
| `graph_direction` | M-08 direction | materials of a training direction (`catalogPos`, `section`, `url`, `attached`, `level`, `audience`), section counts; by name, key or `DIR##`. Paged. The list and `completeness` count materials only; the counts by section are in `sections.sections` `{name, count}` |
| `graph_connectivity` | M-09 connectivity | `matrixDocs`, `inCatalog`, `outsideCatalog`, `catalogOnly`, `uniqueTotal`, `outside_<provenance>`; rows `outside` (impact-sorted) and `stitched`; `catalogLinked` / `catalogUnlinked` — catalog documents with and without a task by the graph's links, wrong ones aside (`catalogOnly` goes by the matrix cells); `open_<key>` beside `defects_<key>` |
| `graph_defects` | M-10 defects | rows of one of the nine keys, or every row touching a node (`id` DF…, `ref` D001/C015, key, class, object, text, effect, status, processes; `defectiveRow` = the sheet row number when the defect makes its row defective, G47); unknown key → `E-BAD-INPUT`; node without defects → empty list. Paged. Open rows first; `open`, `totalOpen_<key>` leave out the resolved ones |
| `graph_dependencies` | M-11 dependencies | the "relies on" edges of a document, both directions, with `origin` (`confirmed` or the machine path), `confirmedBy`, `on`, `evidence`; none → `source_not_filled` |
| `graph_search_tasks` | M-12 task_search | matrix tasks by description, by sheet row number ("row 16", `16`) or by a position / employee key: verbatim name, `row`, position, employee (never invented), `processes[{owner, ownerSet}]`, subprocess, `documents[{class, origin, url, type}]`, `covered`. A row found by text carries `matchedBy`: `name` (the phrase as typed, first), `spelling` (the same phrase with a typo or in the other alphabet), `words` (every word in any order and form, only when no name has the phrase), `partial` (one word of three or more is missing — `missingWord`; `meta.match` says so). Paged |
| `graph_list_keys` | M-14 key_list | one node type in 50-row pages, optional filter; also `defect` |
| `graph_concept` | M-16 concept | documents that **define** it and, apart, documents that only **assume** it; the tasks it touches with positions and processes; `orphan`, `meta.explained`, `meta.layer` (`proc` — the process documents, `prod` — the training catalog) |

**Graph writes (opt-in, `mcp.graph_write` / `OPSCORE_MCP_GRAPH_WRITE`).**
Fifteen more tools, each replayed in-process through the `/graph` handlers
above as the caller (the handlers keep the `graph_editor` gate: a caller
without it gets `E-FORBIDDEN`). After a successful write the index is
rebuilt synchronously and the reply is the updated card.

| Tool | REST |
|---|---|
| `link_document {document, task, class, origin?, why?}` · `unlink_document {document, task}` · `set_link_class {document, task, class, why?}` | `POST /graph/edges` · `DELETE /graph/edges/{id}` · `PATCH /graph/edges/{id}` |
| `set_process_owner {process, position}` | `PATCH /graph/node/{key}` |
| `add_dependency {document, reliesOn, evidence?}` · `confirm_dependency` · `reject_dependency` | `POST /graph/edges` · `POST /graph/edges/{id}/confirm` · `…/reject` |
| `upsert_concept {id?, name, kind, aliases}` · `link_concept {document, concept, relation}` · `attach_direction {document, direction}` | `POST/PATCH /graph/concepts` · `POST /graph/edges` |
| `add_defect {key, object, text, effect, processes}` · `resolve_defect {id, resolution}` | `POST /graph/defects` · `PATCH /graph/defects/{id}` |
| `rename_node {key, name}` · `add_alias {key, alias}` · `set_document_fields {document, docType, docStatus, sensitivity, structRead}` | `PATCH /graph/node/{key}` |

**Work tasks (opt-in, `mcp.work_tasks` / `OPSCORE_MCP_WORK_TASKS`).** Two
more tools, registered only when the flag is on. They read the `tasks`
collection live (source `indexVersion: "live"`), scoped exactly like
`GET /tasks` and `GET /tasks/{id}` — a task the caller may not see is
`E-NOT-FOUND`. Bad argument values → `E-BAD-INPUT`.

| Tool | Answers |
|---|---|
| `list_work_tasks` | `lens` `mine` (default — owner/responsible/participant/watcher, plus `awaiting_review` tasks the caller reviews; not authorship) or `visible`; `status` `open` (default: everything before `closed`), `all` or one status; `due` `overdue` (deadline passed, not in review, closed or archived) / `week`; `tag`; `search` (literal title substring); `project` (a project name, see `list_projects`; `none` — only tasks outside any project); `escalated` (`true` — only tasks with an open escalation); `offset`. Nearest deadline first, 50 per page, `numbers.total`. Rows: `key`, `title`, `status`, `priority`, `deadline`, `overdue` (late for the doers — work in `awaiting_review` is not), `reviewOverdue` (only when true: the review waited past its due time), `responsible`, `reviewer`, `project` (name), `tags`, `blockedReason` (blocked only), `snoozedUntil` + `snoozeDue` + `snoozeReason` (deferred only), `url` (`<public_url>/work/list?open=<id>`) |
| `get_work_task` | `meta` (incl. `dependsOn` with visible dependency IDs only, `projectId`, `project` name, `projectMaterials` (how many materials of its project the caller may read, with `mcp.materials` on) and, on a deferred task, `snoozedUntil` / `snoozeReason` / `snoozedBy` / `snoozeDue`): brief as plain text (`why`, `successCriteria`, `description`, `howTo`, …, rich text flattened), dates, people, tags, `url`; `numbers`: steps/done, checkpoints, open escalations, comments, check-ins, time, missed deadlines; `list`: steps, checkpoints, open escalations (`id`, `level`, `text`, `by`, `at`, `state: open`), then the latest 20 comments, check-ins, resolved escalations (`state: resolved`, `resolution`, `resolvedAt`, `resolvedBy` name, `resolvedByEmail`; placed at `resolvedAt`) and changes (`people`, `deadline`, `field` rows with the task's `status` and the editor's `role` at the time) newest first, each row with `kind`; comment rows also carry `id` and `byEmail`. `meta.originalDeadline` is the first commitment, `meta.deadlineMoves` how many times it moved. Beside the capped `list`, `sections` (never cut): `sections.time` — every time entry in the order written (`kind: "time"`, `id`, `by`, `byEmail`, `minutes`, `source` `timer` / `manual`, `startedAt`, `endedAt`, `at` (written), `comment`, `truncated` + `measuredMinutes`, `autoStopped`), and `sections.status` — the whole `history[]` oldest first (`kind: "status"`, `from` (absent on the creation row), `to`, `by`, `byEmail`, `at`, `reason`). `numbers.timeEntries` / `statusMoves` count them; `meta.timerRunning` + `timerStartedAt` when the caller's own timer runs on the task |
| `list_projects` | The projects the caller may read, archived left out, products first: `key`, `slug`, `name`, `kind` (`product` / `initiative`), `status`, `product` (an initiative's product), `restricted` (closed ones), `materials` (how many project materials the caller may read, with `mcp.materials` on and only when there are any). The `project` parameter of the work-task tools takes the slug, or failing that the name — case-insensitive; an unknown one fails listing the slugs, an ambiguous name fails. Task rows show the project's slug. Registered with the work-task tools |
| `get_project` | `project` (slug or name, same lookup as `list_projects`). Replays `GET /projects/{id}` as the caller. `meta` holds slug, kind, status, restricted, priority, description, why, successCriteria, startDate, endDate and the visible parent (product, parentId). `sections.summary` contains one row for visible tasks. Nonempty lists appear in `sections.responsible`, `participants`, `tags` and `links`. A product’s `list` and `numbers.initiatives` include only visible initiatives. Hidden and missing projects return `E-NOT-FOUND` |
| `project_map` | `GET /projects/map` as the caller. Active projects in `list` (any beyond 50 in `sections.moreProjects`) with summary and milestones, without descriptions or why. Sections `relations` and `decisions` use project handles (`from`, `to`, `projects`). Optional `direction` (case-insensitive, inherited from the product when blank) and `mode` (empty string selects ordinary) keep records touching a matching project. Record `id` values are for edits. Milestones and decisions show visible `taskIds` and nonzero `hiddenTasks`. |
| `list_employees` | The 1C employee register: every account with a 1C ref, sorted by surname, 50 per page, `numbers.total`. `department` (one phrase, case-insensitive, matched against the department — or its parent path — of any post held, part-time included), `query` (every word in name, email or ref), `state` `current` (default: `active` + `no_login`), `all` (adds `inactive` — deleted in 1C) or one state; `offset`. Rows: `ref` (`Справочник.Сотрудники` `Ref_Key`, the `external_id` other systems match on), `name`, `email` (absent for `no_login`), `accountState`, `position` / `department` of the main post (`departmentPath` when nested, `partTime` when that post is `Совместитель`), `posts` (every post, `main` / `partTime`) when more than one. Same narrow shape as `GET /integrations/onec/employees` — no phone, address or HR fields. **System admins only**, others get `E-FORBIDDEN`. Registered with the work-task tools |
| `project_conflicts` | Replays `GET /projects/conflicts` as the caller. `list` contains up to 50 items from optional `offset`, with `meta.generatedAt` and `completeness.total`. |
| `time_report` | Time logged on work tasks over a period, replayed through `GET /time-report` / `GET /time-report/team` as the caller — same numbers and rights (oneself, the people one answers for, system admins; anyone else `E-FORBIDDEN`). `person` (email, default the caller), `team` (true: a row per person of the caller's team), `from` / `to` (`YYYY-MM-DD`, default this month to today). Person: `numbers.totalMinutes` / `entries`, `meta` period and person, rows of `kind` `project` (`project` name or `none`, `hidden` for tasks the caller can't open) then `task` (`key`, `title`, `status`, `project`, `url`), `minutes`, `entries` and `autoMinutes` each (`numbers.autoMinutes` the total; the automatic count as in `GET /time-report`). Team: rows of `kind` `person` (`email`, `name`, `minutes`, `entries`, `autoMinutes`, `tasks`). A bad period is `E-BAD-INPUT`. Registered with the work-task tools |

**Work-task writes (opt-in, `mcp.work_tasks_write` / `OPSCORE_MCP_WORK_TASKS_WRITE`, needs `mcp.work_tasks`).** Each tool is replayed in-process through the REST handler named below as the caller, so its rules, permissions and side effects are exactly the API's. The reply is the task as it now stands, in the `get_work_task` shape. Refusals: 404 → `E-NOT-FOUND` (fixed hint), 403 → `E-FORBIDDEN` and other 4xx → `E-REJECTED`, both with `hint: "<api code>: <message>"`; bad arguments → `E-BAD-INPUT` before anything is written.

| Tool | REST | Arguments |
|---|---|---|
| `create_work_task` | `POST /tasks` | `title`; `responsible` emails (default: caller; each must be an active account); `deadline` / `startDate` as `YYYY-MM-DD` (deadline 18:00, start 09:00 wall-clock in `OPSCORE_TZ`) or RFC 3339 — deadline optional only with tag `ops`; `priority`; `tags`; `description` (plain text, one `<p>` per line); `why`; `successCriteria`; `steps`; `parentId`; `dependsOn` (visible task IDs, short forms or links, omitted or `[]` for none); `reviewer` (email, or `none` for no review; omitted → the server default); `project` (name from `list_projects` → `linkedProjectId`) |
| `update_work_task` | `PATCH /tasks/{id}` | `id` plus any of `title`, `description` (plain text, one `<p>` per line, replaces the current one), `why`, `successCriteria`, `priority`, `deadline`, `startDate`, `tags` (full replacement, `[]` clears), `responsible` (emails, full replacement; cannot be emptied), `reviewer` (email; `none` clears), `project` (name; `none` detaches). `dependsOn` accepts task IDs, short forms and links. Omit to keep, supply a list to replace visible dependencies or `[]` to clear them. Hidden dependencies stay and `numbers.hiddenDependenciesPreserved` reports how many. A hidden or unknown input returns `E-NOT-FOUND`. A concurrent list change rejects the replay with `dependencies_changed` (409), so read again before retrying. `startDate` cannot be cleared here. Allowed to everyone on the task but watchers and to the chief or team lead over its unit or a doer's unit (`auth.CanEditTask`); each change is logged |
| `move_work_task` | `POST /tasks/{id}/move` | `id`, `status`, `reason` (required for `blocked` and a return to preparation), `learningNote` |
| `respond_work_task` | `POST /tasks/{id}/acceptance` | `id`, `decision` (`accept` / `return`), `reason` and `note` (both required on return). `get_work_task` says when it applies: `meta.canAccept`, `meta.awaitingAcceptanceBy`, and on a returned draft `returnedBy` / `returnReason` / `returnNote` |
| `create_project` | `POST /projects` | `kind` (`product` / `initiative`), `slug` (required, immutable), `name` (default: the slug), `product` (initiatives: the product's slug → `parentId`), `description`, `why`, `successCriteria` / `startDate` / `endDate` (initiatives), `links` (`{label, url}`), `tags`, `responsible` / `participants` (emails or names that match one person; the first responsible sets the department via `tasks.DefaultUnit`; default: the caller), `priority`, `restricted`. Registered with the write tools |
| `update_project` | `PATCH /projects/{id}` | `project` (slug, or failing that the name), then only what changes: `name` (required to stay nonempty), `description`, `why`, `successCriteria`, `startDate` / `endDate` (YYYY-MM-DD), `product` (slug or name), `tags`, `links`, `status` (`active` / `completed` / `archived`), `priority`, `responsible` / `participants` (full replacements, same form), `restricted`, `direction`, `mode` (focus, paused, retiring), `retireOn` (YYYY-MM-DD). An empty string clears any of the three map fields. Use `none` to clear description, why, success criteria, dates or product. Only initiatives take success criteria, dates and a parent product. Tags and links replace their lists, `[]` clears them. An empty patch is `E-BAD-INPUT`. Same gate as the UI (`projects.CanEdit`). Registered with `create_project` |
| `add_milestone`, `update_milestone`, `delete_milestone` | POST, PATCH, DELETE `/projects/{id}/milestones[/{mid}]` | `project` slug or name, `id` for update/delete. Create with `title`, `date` (YYYY-MM-DD), optional `doneAt` (empty reopens), `taskIds` (full IDs, short forms or links). Patch only changed fields. An empty list clears visible tasks. All map writes return the record ID in `key`. |
| `link_projects`, `update_project_link`, `unlink_projects` | POST, PATCH, DELETE `/projects/relations[/{rid}]` | Create with `from` and `to` (slugs or names), `type` (depends_on, affects, replaces), `note` and optional `fromMilestoneId` / `toMilestoneId`. Update by `id` except endpoints, empty milestone ID detaches. Delete by `id`. |
| `add_decision`, `update_decision`, `delete_decision` | POST, PATCH, DELETE `/projects/decisions[/{did}]` | Create with `projects` (slugs or names), `title`, `date`, optional `text`, `taskIds` as for milestones. Update by `id` also takes `reviewed` (boolean) and `supersededBy` (decision ID, empty restores). Delete by `id`. |
| `comment_work_task` | `POST /tasks/{id}/comments` | `id`, `text` |
| `checkin_work_task` | `POST /tasks/{id}/checkins` | `id`, `progress`, `nextStep` (both required), `metric`, `blockers` |
| `snooze_work_task` | `POST /tasks/{id}/snooze`, or `DELETE` with no `until` | `id`; `until` as `YYYY-MM-DD` (09:00 wall-clock in `OPSCORE_TZ`) or RFC 3339, in the future — omit it to wake the task now; `reason` (what to come back and do — the text the reminder carries). A task that has come back reads `meta.snoozeDue`; answering it is this same tool, with a new `until` or without one |
| `escalate_work_task` | `POST /tasks/{id}/escalations` | `id`, `level` (1–3), `reason`. Same gate as the UI; L3 sends the Telegram alert |
| `resolve_escalation_work_task` | `POST /tasks/{id}/escalations/{escId}/resolve` | `id`, `escalationId` (from `get_work_task`; default: the latest open one — none open is `E-REJECTED` `no_open_escalation`), `resolution`, `deadline` (`YYYY-MM-DD` at 18:00 in `OPSCORE_TZ`, or RFC 3339 → `newDeadline`; required for L1/L2, ignored for L3). `missing_deadline`, `stale_deadline`, `already_resolved`, `esc_not_found` → `E-REJECTED`; `forbidden` → `E-FORBIDDEN`. The handler broadcasts the task, so the web's resolve form goes without a reload |
| `edit_comment_work_task` | `PATCH /tasks/{id}/comments/{commentId}` | `id`, `commentId` (from `get_work_task` comment rows), `text`; mentions stay as they were. Author only |
| `delete_comment_work_task` | `DELETE /tasks/{id}/comments/{commentId}` | `id`, `commentId`. Author only; attached files go too |
| `start_timer_work_task` | `POST /tasks/{id}/time/start` | `id`. Refused with `timer_running` (`E-REJECTED`) while the caller's clock runs anywhere; the hint and `meta.runningTaskId` / `runningTaskRef` / `runningTaskTitle` name that task, taken from the refusal's `details` (the replay carries `details` into `WriteError`) |
| `stop_timer_work_task` | `POST /tasks/{id}/time/stop` | `id`, `comment`, `discard` (true: record nothing). `no_timer` when the caller's clock isn't on this task |
| `log_time_work_task` | `POST /tasks/{id}/time` | `id`, `minutes` (1–1440, the route's `invalid_minutes`), `startedAt` (`YYYY-MM-DD` at 09:00 in `OPSCORE_TZ`, or RFC 3339; in the future → `invalid_started_at`), `comment` |
| `delete_time_entry_work_task` | `DELETE /tasks/{id}/time/{entryId}` | `id`, `entryId` (from `sections.time`). The entry's author or whoever manages the task; a missing entry is `E-NOT-FOUND` with its own hint |
| `get_running_timer` | `GET /tasks/time/running` | none. `meta.running` `true` with `taskId`, `ref`, `title` (empty when the task is no longer visible), `url`, `startedAt`, `numbers.elapsedMinutes`; or `false` (the route's 204) |
| `attach_file` | `POST /files` | Exactly one of `task` (id, short form or link) and `project` (slug or name); `name` (with its extension; a path is cut to its last element); exactly one of `text` and `contentBase64`, at most 2 MiB (over that → `E-BAD-INPUT`, the web UI takes the rest). Rights and allowed types are the route's. Same name twice keeps both files. The reply is the stored file, not the task: `key` = file id, `name`, `meta` (`scope`, `scopeRef`, `mimeType`, `sizeBytes`, `uploadedBy`) |
| `list_files` | `GET /files` | Exactly one of `task` and `project`. Rows: `id`, `name`, `mimeType`, `sizeBytes`, `uploadedBy`, `uploadedAt`. Files on a task's comments are not listed |

**1C audit (`audit_*`, section `onec_audit`).** Offered only to a caller the
section's rule admits — the tool list is built per request — and replayed
through the `/onec-audit` routes as the caller (`/resolve` is not among them).
Answers name no people: authors are a role, 1C data stays as `Type.Name:UUID`.
`audit_queue` (the queue and `meta.nextStep` / `nextObject` / `nextObjectId` /
`nextCheck`), `audit_get_object` (`object`), `audit_write_report` (`object`,
`stage`, `markdown`, `runId`), `audit_propose_checks` (`object`, `checks[]` of
`hypothesis`, `rationale`, `priority` 1–3), `audit_set_verdict` (`check`,
`verdict`, `conclusion`, `taskId`), `audit_enqueue` (`type`, `name`, `reason`,
`fromObject`), `audit_log_run` (`object` / `check`, `step`, `model`, tokens,
`costUsd`, `durationMs`, `outcome`, `note`, `created`). Never offered to the
bot-guide.

**Project materials (opt-in, `mcp.materials` / `OPSCORE_MCP_MATERIALS`; writes
with `mcp.materials_write` / `OPSCORE_MCP_MATERIALS_WRITE`).** Portal documents
(briefs, specs, plans, review reports) read and written live, every call
replayed in-process through the `/documents` handlers as the caller: a
restricted section (review) and the project editing rights are exactly the UI's,
a document the caller may not read is `E-NOT-FOUND`. A material is named by its
id (`DC…`) or any link holding it (`/wiki/doc/DC…`, `/review/DC…#f-2-1`).
`url` is `/review/<id>` for a review report and `/wiki/doc/<id>` otherwise.
None of these tools is offered to the bot-guide: it reads document content only
through `get_document_content` and its sensitivity card.

| Tool | REST | Arguments / answer |
|---|---|---|
| `list_materials` | `GET /documents` | `project` (slug or name; `none` — bound to no project), `category`, `search` (title substring), `offset`. Title-sorted, 50 per page, `numbers.total`. Rows: `key`, `title`, `category`, `projects` (the ones the caller can see), `summary`, `updatedAt`, `url` |
| `get_material` | `GET /documents/{id}` | `id`, `offset`. `meta`: `category`, `projects`, `summary`, `status`, `sourceUrl`, `updatedAt`, `url`; `content`: the document as Markdown (`ToMarkdown`), 12 000 characters per page — `meta.nextOffset` while there is more; `numbers` `contentChars` / `contentShown` / `contentOffset`. A link-only document is `E-SOURCE-NOT-FILLED` |
| `create_material` | `POST /documents` | `title`, `markdown`, `projects` (slugs or names → `projectIds`; required unless a system admin), `category`, `summary`, `sourceUrl` (admins). Answer: the card without content, parser warnings in `defects` |
| `update_material` | `PATCH /documents/{id}` | `id` plus any of `title`, `markdown` (replaces the whole content), `summary` (`""` clears), `category`. An empty patch is `E-BAD-INPUT` |
| `link_material` | `POST /documents/{id}/projects` · `DELETE /documents/{id}/projects/{projectId}` | `id`, `project` (slug or name), `unlink` |

**Document links.** Every document reference carries the link a person
should open plus `inOpsCore`: an imported portal page links to the OpsCore
viewer `<public_url>/wiki/doc/<DC id>` (`inOpsCore: yes`, external origin
kept as `sourceUrl`); a link-only page links to its source (Notion / Google
/ Miro). The link falls back to the source URL when `OPSCORE_PUBLIC_URL` is
unset.

Uniform envelope on every tool result:

```json
{
  "key": "PC…", "type": "process", "name": "Off-site events",
  "numbers": { "tasks": 245, "tasksNoDoc": 134, "tasksNoCover": 214 },
  "meta": { "graphId": "P005", "owner": "CMO", "ownerSet": "true" },
  "list": [ { "kind": "position", "key": "PS:…", "name": "…", "tasks": 31 } ],
  "completeness": { "shown": 50, "total": 63 },
  "defects": ["DFec5fa1"],
  "source": { "indexVersion": "v1793…-00242cf5", "builtAt": "…", "checksum": "…",
              "passport": { "v": "3.0", "built": "03.11.2026", "contract": "Контракт індексу графа v1.3", "builder": "…", "scope": "…" },
              "importedAt": "…" },
  "error": "", "hint": ""
}
```

Lists are capped at 50 rows with an honest `completeness` mark. Error codes
travel **inside** the envelope (the agent must see them), never as protocol
errors: `E-NOT-FOUND` (key absent from the graph), `E-AMBIGUOUS` (too many
find candidates), `E-BAD-INPUT` (an argument outside the documented
values), `source_not_filled` (the slice exists, its data is not curated yet
— not the same as absent), `not_matched` (whoami: the caller has no node),
`E-CLOSED` (content closed by sensitivity — "closed", never "missing"),
`E-INDEX-STALE` (rebuilds failing; data served with its build date),
`E-UNAVAILABLE` (no index ever built — the agent must report the outage,
never answer from memory), `E-FORBIDDEN` / `E-REJECTED` (writes). An empty
list with no error code means the empty set is the answer.

### OAuth 2.0 for MCP clients

MCP clients that cannot forward a pre-obtained JWT (claude.ai custom
connectors, MCP inspectors) authenticate through a built-in OAuth 2.0
authorization server — a thin wrapper over the ordinary OpsCore login that
issues the same JWT pair `/auth/login` does. Mounted together with the MCP
endpoint (`mcp.enabled`).

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/oauth/.well-known/oauth-protected-resource` | RFC 9728 resource metadata (also at the domain root) |
| `GET /api/v1/oauth/.well-known/oauth-authorization-server` | RFC 8414 server metadata (also `…/openid-configuration`, and root copies) |
| `POST /api/v1/oauth/register` | RFC 7591 dynamic client registration — public clients only, no secrets; redirect URIs must be https or loopback http |
| `GET`/`POST /api/v1/oauth/authorize` | login page (email + password — same bcrypt check and lockout as `/auth/login`) → single-use two-minute code; PKCE `S256` is mandatory |
| `POST /api/v1/oauth/token` | `authorization_code` and `refresh_token` grants → standard OpsCore access/refresh JWTs in the RFC 6749 response shape |

A 401 from `/api/v1/mcp` carries `WWW-Authenticate: Bearer
resource_metadata="…"`, which is where OAuth-capable clients start the
discovery chain. Registered clients persist in the `oauth_clients`
collection; authorization codes live in memory and are single-use. Users
under forced password change are told to finish that in OpsCore first.

The access token issued through the OAuth flow is **MCP-scoped** (`scp:
"mcp"`): it authenticates the caller on `/api/v1/mcp` only and is rejected
by the rest of the API, matching the access the consent page and the
advertised `mcp` scope promise — a connected client cannot use it to create
tasks or read other company data. Tokens from ordinary `/auth/login` (the
browser app, the bot-guide forwarding a user token) stay unscoped and work
on `/mcp` too. Refresh tokens are never accepted as bearer credentials.

Discovery documents and the `/oauth/*` endpoints allow any CORS origin so
browser-resident MCP clients (the MCP Inspector, web MCP clients) can run
the flow; the rest of the API keeps its configured-origin restriction. The
issuer carries the `/api/v1/oauth` path; the discovery documents live at
`/api/v1/oauth/.well-known/{oauth-protected-resource,oauth-authorization-server,openid-configuration}`
and at the domain root, including the RFC 8414 path-inserted form
`/.well-known/<doc>/api/v1/oauth`. Claude Code probes the root form first,
so Apache must proxy `/.well-known/{oauth-protected-resource,oauth-authorization-server,openid-configuration}`
(`deploy/apache-opscore.conf`) — otherwise the SPA fallback answers 200 HTML. Every advertised URL comes from
`OPSCORE_PUBLIC_URL` — set it to the origin clients actually reach the API on.

### OpenID Connect for company services

The same authorization server signs people in to the company's own services
(`internal/svcaccess` + `internal/oauth/oidc.go`). On while `oidc.key_files`
names a readable P-256 key; the OAuth routes then mount even with MCP off
(registration and the resource metadata stay MCP-only). Full guide, claims and
the key rotation: `docs/OIDC_SERVICES.md`.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/oauth/jwks` | the ES256 public keys (`kid` = RFC 7638 thumbprint); `{ keys: [] }` with OIDC off |
| `GET`/`POST /api/v1/oauth/authorize` | a service's `client_id` → exact redirect URI, PKCE `S256`, `scope` with `openid`, `nonce` carried into the id_token. After the password: account not active or no grant → redirect `error=access_denied`; otherwise a code. Service switched off → error page |
| `POST /api/v1/oauth/token` | `client_secret_basic` required for a service (`401 invalid_client` otherwise). Answers `access_token` (ES256, `aud` = client_id, `role`, `jti`, `typ: at+jwt`), `id_token` (ES256: `sub`, `email`, `name`, `onec_ref`, `role`, `nonce`), `refresh_token` (`scp: "svc"`, `cid`, `sv`), `expires_in` (`oidc.access_ttl`). A refresh re-checks active account, `sv`, the grant and the service; the role is the current one; the presented refresh token is spent (rotation, a random `rid` keeps successors unique); any failure `invalid_grant`. With `mcp.enabled: false` only services are served: an MCP client gets an error page / `401 invalid_client`, and the metadata drops `registration_endpoint` |
| `POST /api/v1/oauth/revoke` | RFC 7009, `client_secret_basic`, `token=<refresh>` → 200 always; the service's own refresh tokens join `revoked_refresh_tokens` |

With OIDC on, the metadata adds `jwks_uri`, `revocation_endpoint`,
`id_token_signing_alg_values_supported: ["ES256"]`, `subject_types_supported`,
`claims_supported`, `scopes_supported` += `openid profile email`,
`token_endpoint_auth_methods_supported` += `client_secret_basic`. An MCP
client's flow, tokens and refresh are unchanged; a service's refresh token is
refused on the MCP path and at `/auth/refresh`, an MCP or session one on the
service path.
