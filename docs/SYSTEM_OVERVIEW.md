# OpsCore — system overview

> This handbook is partly historical: roles, task-closing rights, some screens and
> the Telegram schedule have changed since. Where it differs, the README, `CLAUDE.md`
> and [API.md](API.md) are right.

This document is the user handbook for OpsCore. It describes how the screens are laid out, which principles work behind the scenes and how to handle typical tasks. Technical details (server, database, API) are deliberately left out — look for them in `docs/ARCHITECTURE.md` and `docs/API.md`.

Audience: employees, managers, product owners.

---

## 1. The main principle

OpsCore is not just a task store — it is a management standard built into a product.

What this means in practice:

- A task cannot be set without a clear goal — the system requires the mandatory fields.
- A task cannot be blocked without a reason — you have to explain what is in the way.
- Only the author or an admin can close a task — so that assignees do not "close" their own work.
- A business process does not get the "Done" status until it is described on all 7 points.
- If a deadline is missed, the system creates an escalation by itself and tells whoever needs to know.

These rules run on the server, so they cannot be bypassed either by mistake or on purpose.

---

## 2. Roles and permissions

| Role | What is available |
|---|---|
| **Employee** (employee) | Own tasks, progress reports, comments, escalations. Sees the shared board and a personal list. |
| **Manager** (manager) | All of the above + unpacking tasks (explaining "how to do it"), access to the team directory and the user list. |
| **Admin** (admin) | Full access: creates users, changes roles, resets passwords, can close any task. |
| **Contractor** (contractor) | An external worker with limited access. Used when needed. |

Every sensitive operation is additionally checked against permissions. For example, you see the "Delete" button only if you are the task's author or an admin.

---

## 3. Signing in

### 3.1. First sign-in

1. Open [ops.example.com](https://ops.example.com).
2. Enter your work email and the temporary password the admin gave you.
3. The system takes you to the password change screen automatically. Until you set your own permanent password, the other sections are unavailable.
4. The new password must be at least 8 characters long and differ from the temporary one.

After saving you are taken straight to the main board.

### 3.2. Protection against password guessing

If you (or someone else) enter a wrong password three times in a row, the account is locked temporarily:

- 3rd error — locked for 30 seconds;
- 4th — 1 minute;
- 5th — 5 minutes;
- 6th — 15 minutes;
- 7th and later — 1 hour.

A successful sign-in resets the counter. If you got locked out by accident, wait for the stated time or ask an admin to reset the password.

### 3.3. If you forgot your password

There is currently no self-service "Forgot password" button. Contact an admin — they will reset the password and give you a new temporary one (the system shows it once). After signing in you set your own.

### 3.4. Themes and language

The page footer has two switches:

- **Theme:** System / Light / Dark. System follows the operating system's settings.
- **Language:** EN / UK. All interface labels switch instantly.

The choice is saved in the browser and applied at the next sign-ins.

---

## 4. Installing as an app (PWA)

OpsCore works as a full application on a computer and a phone:

- **On a phone:** open the site in Safari (iOS) or Chrome (Android) and choose "Add to Home Screen" in the browser menu. The icon appears on the home screen, and the app opens without an address bar.
- **On a computer:** an install icon appears in the address bar of Chrome / Edge — click it, and OpsCore becomes a separate window.

When an update is released, an "Update available · Reload" toast appears in the bottom right corner — click it, and the app picks up the new version.

The app can show some data without an internet connection (cache). Creating and changing tasks works only online.

---

## 5. Overview (Dashboard)

Shows the current state of work at a glance. The "Mine / My team / All" filter is the same one as on the "Work" screen and is shared with it; the user's visibility rights apply inside it. The filter drives the metrics, the deadlines, the breakdown by unit and the lessons. The "Needs you now" block is personal and does not depend on the filter; BPs do not depend on it either.

| Block | What it shows |
|---|---|
| **Metrics** | Total tasks, done, overdue, blocked, in review, completion rate |
| **Upcoming deadlines** | Up to 6 nearest tasks with the date and the assignee |
| **Load by role** | How many open, done and overdue tasks each role has |

The figures update in real time — when other people create or change a task, you see the changes immediately.

This is an "operational" screen — for in-depth analytics (management quality metrics) a separate module is planned.

---

## 6. Kanban

The main board with all the team's tasks. The columns correspond to the statuses
of the COO's workflow:

| Status (code) | When a task is there |
|---|---|
| **Draft** (`draft`) | The task is created but not yet released to work |
| **Awaiting acceptance** (`awaiting_acceptance`) | The author has handed the task over; waiting for every assignee to accept it or send it back for rework |
| **Awaiting start** (`awaiting_start`) | Released, waiting for work to begin |
| **In progress** (`in_progress`) | Someone is doing it right now |
| **Blocked** (`blocked`) | A side state — there is a reason (mandatory), the task does not move until it is lifted |
| **Awaiting review** (`awaiting_review`) | The work is handed in, waiting for the reviewer's sign-off |
| **Closed** (`closed`) | Done and accepted |
| **Archived** (`archived`) | Terminal state, long-term storage |

Allowed transitions (the source of truth is `api/internal/tasks/transitions.go`,
the client-side mirror is `web/src/app/shared/models.ts`):

- `draft → awaiting_acceptance` — if an assignee is someone other than the author and the sender; otherwise `draft → awaiting_start`
- `awaiting_acceptance → draft` — the author withdraws it; a return by an assignee is not a transition but a decision (see below); acceptance by the last assignee → `awaiting_start`
- `awaiting_start → in_progress`
- `in_progress → awaiting_review | blocked | awaiting_start`
- `blocked → in_progress | awaiting_start`
- `awaiting_review → closed | awaiting_start | in_progress` (the last one only for the people doing the task: they take their own hand-in back)
- `closed → awaiting_review | archived`
- `archived →` (no transitions)
- without a reviewer, additionally: `in_progress | blocked → closed` (`NoReviewTransitions`)

**Accepting a task.** A task whose assignee is someone other than the author is not released by the author but handed over ("Hand over to assignee"). Every assignee reads it and explicitly accepts it ("Take the task") or sends it back ("Return to author"): a reason from the list (unclear what to do; missing data / access; no success criterion; unrealistic deadline; not my area; other) and a comment are mandatory. One return sends the whole task back to the author as a draft; the author reworks it and hands it over again — a new round, no comment needed. When everyone has accepted, the task moves to "Awaiting start" and from that moment belongs to the assignees. Before acceptance the author runs the task: edits it and may withdraw it; the assignees only read, comment and decide. Everyone accepts — including tasks from their chief. If the author changes the substance of the task (title, description, "why", criteria, priority, dates, "how to do it", resources, metrics, checkpoints, KPI bonus) when someone has already accepted it in the current round, the acceptances are reset and a new round begins: everyone gets a separate notification "The task has changed — accept it again" with a list of the changes, so that it is clear this is not a glitch; a hint warns the author before saving. After acceptance only an administrator changes who does the task — not the assignee, not the chief, not the author. One's own task (the only assignee is the author) and a task the assignee releases themselves (for example, an instance of a recurring one) need no acceptance. Once a day the morning digest reminds an assignee of the tasks waiting for their acceptance, and an author of the returned ones. An employee's profile has statistics: how many of their tasks were accepted and how many the first time, returns by reason; as an assignee — how many they accepted and returned, the median decision time, what is waiting now.

**Reviewer** (`reviewer`) is a task attribute: who signs off the finished
work. The author sets it. By default the author reviews only when the assignee is
their person: the author heads the assignee's unit, or the author is a team lead
and the assignee is in the same department. The assignee closes their own task, a
colleague's request, an agent's task and an ops task themselves unless a reviewer
was named explicitly. A chief is never made reviewer behind anyone's back. With a
reviewer, "Finish" sends the task to review, and only the reviewer (or a system
administrator) closes it; they can also send it back to work. Without a reviewer
the assignee closes the task themselves.

**Department and team lead.** A department is a top-level group of the 1C staffing
schedule; the units inside it (SMM, B2C, HR…) are its parts. All employees of a
department see all the department's tasks except restricted ones. A task can be
given to any employee of the company (see "Who gives tasks to whom"). Tasks are
managed by the chief (the `Руководитель` mark, "head" — from their level down) and
the team lead (the `Тимлид` mark, "team lead", from 1C — their unit and everything
below it). A team lead is not a chief: payment requests, vacation approval and
employees' personal data are not open to them; their team on the "Team",
"Analytics" and "Overview" screens is the whole department.

Role gates on top of the transition graph:

- starting work and handing it in for review (`in_progress`, `awaiting_review`) —
  only the assignee, the author or a system administrator
  (`auth.CanStartTask`);
- sign-off (`awaiting_review → closed`) — the reviewer or a system
  administrator; for a task without a reviewer — the author, the chief of the
  unit or an administrator (`auth.CanFinalCloseTask`);
- closing without review (`in_progress | blocked → closed`, only for tasks
  without a reviewer) — whoever does the work (`auth.CanStartTask`);
- moving to `in_progress` while there are unclosed dependencies
  (finish-to-start) is blocked until they are closed;
- moving to `blocked` requires a non-empty reason.

When a task with a KPI bonus is closed, the system automatically records
an entry about the bonus (with a multiplier for cross-functionality — see the
analytics module).

### 6.1. Search, filters, tags

In the board header:

- **Mine / My team / All** — the scope. "Mine" is the tasks where you are an assignee,
  owner, participant or watcher, plus those waiting for your sign-off; a task you
  only set is not yours. "My team" is the tasks done by your
  subordinates. The same "Mine" rule applies in the calendar, the timeline, the API
  (`lens=mine`) and the MCP tool `list_work_tasks`.
- **Search** — searches by title and process name.
- **Tags** — if tasks have tags, a row of chips appears right under the header. Clicking a tag turns the filter on, clicking again turns it off.
- **Select** — bulk selection mode: checkboxes appear next to the cards, and a bulk action bar appears at the bottom (change the status / priority of everything selected).

### 6.2. Creating a task

Use **New task** or press **C** outside a text field to open quick creation.

- Enter a **title**, check the **assignees** and choose a **deadline**. In the full form, tasks tagged `ops` can have no deadline. **Why** and **Success criteria** can wait until unpacking.
- **Full form** carries the current values in memory, including the reviewer and any edits to a template. Finish a split task in quick creation to keep the separate instructions and dates for each person.
- **Draft** saves the task for later. **Create** in quick creation also tries to send it to the assignees. If the parent stays in draft, its parts stay in draft too.

The full form saves the task before uploading attachments. If an upload fails, **Retry** sends only the remaining files to that task. Leaving the form at this point keeps the saved task and its successful attachments.

### 6.3. Moving a card

A card can be dragged to another column (drag-and-drop). The allowed transitions are limited — for example, the system will not let a task go from `closed` back to `in_progress` (only to `awaiting_review` or `archived`).

When you move a card to `blocked`, a window asks for the reason of the block. Without a reason the move is cancelled.

Only the task's author or a system administrator can move a task to `closed` (Closed).

---

## 7. My tasks

The same data set as on the kanban, but filtered by you. It contains the tasks where you are:

- the author (you created the task),
- the owner (`ownerEmail`),
- an assignee (in the `responsible` list).

Convenient at the start of the day — to see your own picture without being distracted by other people's work.

---

## 8. Task card (panel)

Clicking a card opens a side panel with five tabs.

### 8.1. The "Overview" tab

The fullest page of a task:

- status, priority, overdue mark, unpacked mark;
- title, process / macro process;
- the "Why", "Success criteria" and "Description" blocks;
- assignees and watchers;
- deadline and the reason of the block (if any);
- the list of steps — each step can be ticked as done;
- the "Save as template" button — turns the task into a blank for future ones;
- the "Delete" button — available only to the author and an admin;
- the "Move to" selector — the list of statuses allowed from the current one.

### 8.2. The "Check-ins" tab

A check-in is a short progress report. Fields:

- **Progress** — what has been done since the last report;
- **Metric** — which number / indicator was reached (optional);
- **Blockers** — what is in the way (optional);
- **Next step** — what is planned before the next report.

"Progress" and "Next step" are mandatory. Check-ins are append-only: you can add a new one but not change an old one.

If a task has had no check-in and no updates for a long time (more than a week), the system sends its assignees a reminder in Telegram.

### 8.3. The "Escalations" tab

An escalation is a formal signal that "this task needs attention from above". There are three levels:

| Level | Who gets it in Telegram | When |
|---|---|---|
| **L1** | The assignee; for an automatic one — also the assignee's team lead | First missed deadline or a manual request |
| **L2** | + owner, reviewer; for an automatic one — also the chief of the assignee's unit | Repeated miss, or if L1 did not help |
| **L3** | + owner, reviewer; for an automatic one — the assignee's team lead and chief, for a manual L3 — the chiefs of the unit | Third miss or a manual L3 |

Escalations are created in two ways:

- **Automatically** — when the system sees that a deadline has been missed. Such entries carry an "Auto" chip, and the initiator is "Auto-escalation".
- **Manually** — you choose the level and write the reason.

An escalation can be closed (resolved) by the task's author or an admin. Fields:

- **Resolution** (a text on "how it was sorted out") — mandatory for all levels.
- **New deadline** — mandatory for L1 and L2 (this is the team's new commitment). After the escalation is closed, the task's deadline is updated and the counter of "fresh misses" is reset. L3 needs no deadline — it is a procedural closing.

An automatic escalation is lifted by itself as soon as there is activity on the task: a comment, a check-in, a status change, a moved deadline, a ticked checklist step or a ticked checkpoint. The resolution reads "Lifted automatically: activity on the task (comment, Name, date)". Manual escalations are not lifted this way — they are closed by whoever may resolve them.

A task's miss counter is lifelong: it stays even after L1 is closed (automatically included), and the next miss immediately creates L2, then L3.

**A task in review is not overdue for its assignee.** While the work is handed in and waiting for the reviewer (`awaiting_review`), the deadline is lifted from the assignee: they get no auto-escalations, the miss counter does not grow, and the task does not appear under "Overdue" (bot, "Today", board, list, projects, dashboards, analytics, MCP). If the work was handed in after the deadline, the escalation on the deadline fired earlier, while the task was in progress.

**A review that drags on is the reviewer's business.** A review counts as overdue when the task's deadline has passed and a working day has passed since the work was handed in (that is, the later of two moments: the deadline, or the hand-in + 1 working day; working days are the same as in time tracking). Then, once per hand-in, an automatic L1 "The review is dragging on" is created — in Telegram it goes to the reviewer and the team lead over them (if there is no team lead — their chief), and not to the assignee. The reviewer sees the "Waiting past due" mark in their review section on "Today" and in the bot.

**A return from review gives the assignee their time back.** When the reviewer sends the work back (`awaiting_review → awaiting_start`), the new deadline is the moment of the return plus the time that was left before the deadline at the moment of the hand-in, but at least one working day, and not earlier than the previous deadline. The move is recorded in the deadline history as "after a return from review" and does not count as the assignee moving the deadline; the original deadline does not change.

**Taking a hand-in back is not a return.** Whoever does the task may take it back from review themselves (`awaiting_review → in_progress`, "Undo" right after handing it in or "Take back from review" in the status menu and the bot). The work goes on with the deadline it had — nothing is added and nothing is written to the deadline history; the status history keeps the move, and the reviewer gets an inbox notice. If the deadline has passed meanwhile, the task is overdue for its assignee again.

### 8.4. The "Activity" tab

A feed of all events on the task — comments and the change history in one chronology.

- **Comments** — text any user adds. Append-only: someone else's comment cannot be deleted.
- **History** — an automatic record of status transitions: "from → to", who, when, for what reason.

This is the task's audit log: you can always come back and see what happened and why.

### 8.5. The "Unpack" tab

Available to managers and admins. This is the "4+4" format from the company's management standard: besides the 4 primary fields (title, why, criterion, deadline) a task must receive 4 more:

- **How** (`howTo`) — step-by-step instructions.
- **Resources** (`resources`) — links, access, tools.
- **Report to** (`reportTo`) — channel / person / format.
- **Checkpoints** — intermediate milestones (optional, but mandatory for long tasks, see below).

Until a task is "unpacked", the system considers it formally incomplete. Unpacking is optional: a task can be started without it.

**Checkpoints:** if the task's deadline is more than 7 days after the creation date and there is an assignee, at least one checkpoint must be added when unpacking. A checkpoint is a date + a short description of an intermediate milestone. It is insurance against "a month-long task, nobody is watching, panic on the last day".

After unpacking, the task shows a block with the filled-in fields. The unpack can be updated (by clicking "Update unpack") but not removed.

---

## 9. Templates

The `/templates` section. Blanks for quickly creating tasks of the same type.

- A template is created from any task with the "Save as template" button in its card.
- The new task form has a "From template" drop-down list — a choice fills in the title, description, priority, process and steps.
- A template can be deleted by its author.

Templates are not tied to dates — they only reuse the shape of a task.

---

## 10. Routines

The `/recurring` section. Rules for automatically generating recurring tasks.

Schedule:

- **Daily** — every day;
- **Weekdays** — every working day (Mon–Fri);
- **Weekly** — a particular day of the week.

Every routine has a time in `HH:MM` (in the system's time zone). At that moment a new task is created with the given parameters (title, why, criterion, steps, assignee, priority). The task's deadline is set to the same day at the given time.

Guarantee: a task is created at most once a day — even if the system is restarted, no duplicate appears.

The created tasks carry a link to the routine (`recurringId`), so that the history can be filtered by it.

---

## 11. Business processes

The `/bp` section. Descriptions of the company's established processes under the 7/7 rule.

Seven mandatory points:

1. **Process description** — the essence.
2. **Trigger** — what starts the process.
3. **Steps** — the step-by-step sequence of actions.
4. **Role owner** (Owner role) — who is responsible.
5. **Control method** — how quality is checked.
6. **Consequences of failure** — what happens if the process is not carried out.
7. **Artifact link** — Notion / document / template.

Statuses:

- **Draft** — being worked on and filled in.
- **In progress** — an active process.
- **Done** — closed or completed.
- **Archived** — archive.

The system allows a move to `Done` only when all 7 points are filled in (a score of 7/7). This rule is strict — if even one point is empty, the transition button is inactive and the server refuses.

A BP card shows **"Used by N tasks"** — the number of tasks linked to this BP. The link from a task to a BP (the "linked BP" field) is set in the task's create / edit form.

### 11.1. Responsibility map and process catalog

The `/responsibility` section. The source of truth is the company's real spreadsheets: the **process catalog** (macro process → process → subprocesses, with owners) and the **responsibility matrix** (process tasks with the responsible position, the responsible employee and links to tools / regulations / flowcharts).

- **Import** (`/responsibility/import`, available to admins and chiefs): upload a CSV or XLSX export of the spreadsheet. The system parses the file and checks every position against the real positions from 1C, and every employee against the accounts. The result is shown before anything is written: green — an exact match, yellow — "best guess, check it", red — not found. Red cells are fixed by choosing from a drop-down list; what the file said is always visible next to it. Unresolved cells do not block the import — they are saved as "unlinked" text and highlighted for fixing later.
- **Import modes**: "merge" (update the matching rows, add new ones), "replace" (the file becomes the complete source — rows that are not in it are deleted) or "delete everything and keep only the import" (a full rebuild from scratch; after the catalog is rebuilt, the matrix rows are re-linked by name). The rows to import are chosen with checkboxes.
- **Processes missing from the catalog** can either be imported as text or created in the catalog on the spot (with a macro process and an owner).
- **One matrix row = one process + one subprocess.** The subprocess cell in the file is not split on commas; every process listed becomes a separate entry with the shared subprocess and task.
- **Manual editing**: the processes screen has two tabs. "Table" is a flat register of catalog entries (name + type: macro process / process / subprocess) where entries are created, renamed and deleted; identical names within a type are not allowed. "Tree" is the hierarchy: a process is attached to a macro process and a subprocess to a process only by choosing an existing entry from a list, the link can be removed, and owners are assigned from the list of 1C positions. A new matrix row is created like this: choose one subprocess, then any of its processes in the tree — one entry per process, with a shared or a separate responsible position.
- Any signed-in user can view the map; only admins and unit chiefs can edit it.

---

## 12. Team

The `/team` section. A contact directory of the team's members.

Fields: name, email, phone, Telegram, department.

Available to managers and admins. Not to be confused with the "Users" section — that one holds system accounts (with passwords and roles), while this one is purely a contact directory.

Teams can be added, edited and deleted (manager and admin roles).

---

## 13. Users (admins only)

The `/users` section. Management of system accounts.

### 13.1. Creating a user

The "Add" button opens a form:

- email, name, role;
- password — optional. If left empty, the system generates a strong password itself (12 characters from an "unambiguous" alphabet: without `0/O/1/l/I`, to avoid confusion). The generated password is shown **once** in a modal window with a "Copy" button — there is no other chance to see it.

Pass the generated password on through a secure channel (a private message, or in person) — not to a shared mailbox and not to a group chat.

A user who has been given a password must change it to their own at the first sign-in.

### 13.2. Changing a role

The role selector in the user's row. Changes are saved instantly.

### 13.3. Resetting a password

The "Reset password" button next to the user:

1. A modal window with a warning appears.
2. After confirmation the system generates a new password.
3. This password is shown once — copy it and pass it to the user.
4. At the next sign-in the user is automatically required to change the password.

### 13.4. Deleting a user

The "Delete" button in the row. After an account is deleted, it is no longer possible to sign in with its email; tasks where the user was an assignee or the author remain (the email is kept as text, the link simply stops being "live").

---

## 14. Telegram bot

The bot is an optional but convenient part of the system. It is used only for notifications and does not manage tasks directly.

### 14.1. Linking a chat

1. Find the OpsCore bot (its name depends on the deployment settings, ask an admin).
2. Send `/start`.
3. Send your work email — the same one you use to sign in to OpsCore.
4. The bot replies "Chat linked to ..." — personal notifications now arrive here.

Bot commands:

| Command | What it does |
|---|---|
| `/start` | A greeting and instructions for linking |
| `/status` | Shows which email this chat is linked to |
| `email` | Links the chat to the given email |

### 14.2. Which messages arrive

The bot writes in Ukrainian; the message texts below are translated.

| When | What arrives | To whom |
|---|---|---|
| Deadline today (09:00) | "Deadline today: ..." | Assignee |
| Deadline missed | "Overdue: ..." (once per deadline, at 09:30; moving the deadline re-arms it; a task in review is not overdue) | Assignee |
| A review drags on | "⏰ The review is dragging on" (once per hand-in) | Reviewer + the team lead over them (otherwise their chief) |
| Task in progress >7 days without a check-in or updates | "A week without a check-in" | Assignee |
| Auto-escalation L1 / L2 / L3 | A message with the level and the reason | By level (see [section 8.3](#83-the-escalations-tab)) |
| Manual L3 | "🔺 L3 escalation: ..." | Owner, assignee, reviewer + the chiefs of the unit |
| Every morning 08:30 | A task menu with counters, for a chief — a line on the department | See "Who gets which digest" (if there is anything to show) |
| Wednesday 10:00 | A list of tasks in progress with a request to leave a check-in | Every assignee |
| Task released from `draft` to "Awaiting start" | "🆕 New task" (not at night) | Assignee + participants, except whoever released it |
| Task handed over for acceptance (and again after rework) | "📥 A task is waiting for your acceptance" | Those whose acceptance is awaited |
| Task sent back for rework | "↩️ The task was sent back for rework" with the reason and the comment | Author and sender |
| Everyone accepted the task | "✅ The task is accepted" | Author and sender |
| The author withdrew the task | "↪️ The author withdrew the task" | Those whose acceptance was awaited |

**Who gets which digest.** An employee gets their own tasks; a chief gets their own tasks and those of the department (the units they head, nested ones included); a team lead gets their own tasks and those of their unit. For an admin the position decides, not the access: an admin in a chief's position gets the same as a chief, the others the same as an employee. A task counts as a person's if they are an assignee or a participant, or the reviewer while the task is in review. Restricted tasks (`restricted`) appear only in the digest of the people assigned to them.

**Task menu.** The `/today` command or any message to the bot from a linked chat opens the sections of the "Today" screen as buttons with counters, plus an "In progress" section. A section shows up to 5 tasks, the rest are behind a link to OpsCore. A task opens as a card in Telegram with the actions available to the person: start, send for review, close, accept, send back, continue. Closing and accepting ask for confirmation. Blocking, comments and check-ins are only in OpsCore. The card of a restricted (`restricted`) task shows only the title and the facts. Alerts have an "Open task" button, and the morning digest is this very menu.

If the Telegram bot is switched off in the system (no token), all these messages are simply not sent. The system itself still works in full.

---

## 15. Notifications in the system (without Telegram)

Besides Telegram, changes are shown right in the interface:

- **Real-time updates.** When another person creates a task, changes a status, adds a check-in and so on, the changes appear on your screen without a reload.
- **Toasts** — short pop-up messages in the bottom right: "Saved", "Couldn't move task", "Update available" and the like.
- **Chips and badges** on cards — status, priority, KPI, overdue mark, unpacked mark.

---

## 16. Typical scenarios

### 16.1. Set a new task

1. On the kanban → "New task".
2. Fill in the title, why, criterion and deadline, choose the assignee.
3. (Optional) choose a process, tags, steps.
4. Create.
5. A manager will unpack the task later — add "how", "resources", "report to" and (if the task is long) checkpoints.

**Who gives tasks to whom.** A task can be given to any employee present in the 1C org structure — from any department. This is safe thanks to acceptance: a task does not become someone else's work until the assignee accepts it, and "not my area" is among the return reasons. The task is filed in the assignee's unit, so their chief manages it, while the author reads and comments. If the assignee is the chief of another department and the author heads nobody, the task goes to that department as a request, and the chief distributes it. A person who is not in the org structure can be given a task only by an admin or a participant of the same project. A project's responsible people and the assignees of recurring tasks can still be only oneself, colleagues from the department and chiefs of other departments: a recurring task is a standing order, not a one-off request. **Inside a project** one more rule is added: its members (author, responsible people, participants) give tasks to each other whatever departments they are from — for them the project works like a department. Such a task is filed in the project's department, and from there everything is as usual: it is managed by the project's responsible people and the chief of that department, and the system picks the reviewer by the general rule — if neither of the two participants heads the other, there is no reviewer and the assignee closes the task themselves.

### 16.2. Report progress

1. Open your task.
2. The "Check-ins" tab → the form at the bottom.
3. Fill in "Progress" and "Next step".
4. Add.

Regular check-ins (at least once a week) turn off the "A week without a check-in" reminder.

### 16.3. A task is stuck — raise an escalation

1. Open the task.
2. The "Escalations" tab → choose a level → describe the reason → "Escalate".
3. If you raised an L3 manually, all admins get a message in Telegram (if the bot is on).

### 16.4. I missed a deadline — what to do

1. Open the task. The "Escalations" tab already has an automatic entry marked "Auto".
2. Agree on a new realistic deadline with the team.
3. Click "Mark resolved", fill in "Resolution" (what went wrong) and "New deadline". Save.
4. The task's deadline is updated and the escalation is closed.
5. If the new deadline is missed too, the system creates L2 right away (the miss counter is lifelong).

### 16.5. Turn a task into a template

1. Open the task → "Save as template" → enter a name.
2. The template appears in the "From template" list of the new task form.

### 16.6. Link a task to a business process

1. When creating a task, set `linkedBpId` (the "Linked BP" field), or add it later by editing.
2. A "Used by N tasks" badge appears on the BP's page.

### 16.7. Make a "morning stand-up" routine

1. The "Routines" section → "Create".
2. Title, why, criterion, steps.
3. Schedule: weekdays, time `09:00`.
4. Assignee — all members in turn or a particular person.
5. Save.

Every weekday morning the system automatically creates a task with these parameters and a deadline on the same day at 09:00.

### 16.8. Describe a new business process

1. The "Business processes" section → "Create".
2. Fill in all 7 points of the form.
3. Move it from `Draft` to `In progress` (if 7/7 is already filled in).
4. When the process is running smoothly and the "reference version" has to be fixed — move it to `Done` (only at 7/7).

---

## 17. What cannot be done (on purpose)

These limits are part of the management standard, not bugs:

- **Create a task without a why / criterion / deadline.** The server refuses.
- **Close a task you did not set** (unless you are an admin).
- **Move a task to Blocked without a reason.**
- **Move a BP to Done with gaps in the 7-point form.**
- **Delete someone else's comment or check-in.** Append-only.
- **Ignore L1 / L2 without a new deadline.** It cannot be closed without `newDeadline`.
- **Enter the system right after an account is created without changing the password.** The server does not let you in even to your own tasks.

---

## 18. Frequently asked questions

**I entered the correct password but get "Too many failed attempts".**
You may be locked out because of earlier wrong attempts. Wait for the time given in the message, or ask an admin to reset the password.

**I opened a task and there is no "Delete" button.**
Only the task's author or an admin can delete. If the task was given to you, contact its author.

**I want to see the previous value of a field.**
Open the "Activity" tab — it has a feed of all changes with the time and the author.

**Can an escalation be cancelled?**
Closed with a resolution — yes. Fully "removed" — no, an escalation stays in the history forever.

**What happens if I do not leave check-ins?**
After 7 days of silence you get a reminder in Telegram (if the bot is linked). A week later — again. It does not affect the tasks themselves in any way.

**I am an admin. Can I see another user's password?**
No. Passwords are never stored in plain text. You can only reset one — then the system shows a new temporary password once.

**What does "Auto" mean in escalations?**
The escalation was created not by a person but by the system — because the deadline was missed.

**Why can't I get into the "Team" section?**
This section is available only to managers and admins. If you should have access, ask an admin to raise your role.

**I am on a phone and it is inconvenient.**
Install OpsCore as an app through "Add to Home Screen" — the interface is adapted to a small screen.

---

## 19. Glossary

| Term | Meaning |
|---|---|
| **Backlog** | The initial status of a task: the idea is recorded but not prioritised and not given to work. |
| **Check-in** | An assignee's short progress report on a task. Append-only. |
| **Checkpoint** | An intermediate milestone of a task (date + description). Mandatory for tasks longer than 7 days. |
| **Escalation** | A formal "attention needed" signal. Levels L1/L2/L3 differ by audience. |
| **Unpacking** | Filling in the "how", "resources" and "report to" fields (+ checkpoints where needed). Done by a manager or an admin. |
| **BP (business process)** | An established sequence of actions described by the 7-point standard. |
| **Routine** | A rule for automatically creating recurring tasks. |
| **Template** | A blank for quickly creating a task of the same type. |
| **Project — product** | A permanent system (service, application): no dates and no completion percentage, status "active" or "archive", links (repository, production, documentation). Initiatives and tasks live inside. |
| **Project — initiative** | Work with a goal and a deadline: "Why", success criterion, dates, completion percentage, KPI. May belong to a product. |
| **PWA** | Progressive Web App — a way to install a web application on a device as a full app. |
| **Digest** | A morning summary of tasks in Telegram: what is overdue, what is due today, what awaits review. |

---

## 20. Where to turn

- **About using the system** — to an admin (your chief has the contact).
- **About access and passwords** — to an admin.
- **About integrations and technical questions** — to the developers (their documents are in `docs/`).
- **About the system's development** — the history is in [`CHANGELOG.md`](../CHANGELOG.md).
