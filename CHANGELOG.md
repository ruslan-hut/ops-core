# Changelog

All notable changes to OpsCore will be documented here.

## [Unreleased]

### Added — project overview

- Projects has an overview: a week, a month, a quarter or a year on one screen,
  a row per project with its milestones on a line. The colour of a cell is how
  many open tasks are due in it; overdue tasks and those without a deadline are
  counted beside the scale.
- The total unfolds into people. Any count opens its tasks in a list beside the
  overview, a project opens its panel, and the Work filters apply.
- The list, the materials, the map and the overview share one toolbar — scope,
  search, type, department, direction, mode, inactive projects — and what is
  picked on one stays on the others.
- A material opens in a panel beside the list; its page is one click away. Back
  from the page leads to the list or the project it was opened from, not to the
  wiki.

### Added — project map screen

- Projects now has a map with milestones by direction, related projects and recent decisions.
- The map opens on a quarter, a column per week, with milestone titles on the
  scale; a switch shows four weeks by day. Projects without milestones are folded.
- A project opens in a panel beside the map, with its plan and active tasks, and
  a task opens over it. The milestones it depends on are highlighted on the map.
- The map opens with what needs attention: milestones out of order or overdue,
  tasks due too late, gaps in a plan, unreviewed decisions and overloaded weeks.

### Added — project map in MCP

- Read and filter the project map, update direction and retirement plans,
  and manage milestones, relations and decisions with the work-task tools.
- Task history records dependency changes. MCP shows visible task IDs and
  counts hidden ones on each side of the change.

### Added — project map, the data behind it

- `GET /projects/conflicts` and MCP `project_conflicts` report milestone conflicts, work past retirement, plan gaps, unreviewed decisions and weekly overload.
- A project has a direction, a mode (focus, paused, retiring with a date) and up
  to 30 milestones with the tasks behind them.
- Projects can be linked — depends on, affects, replaces — with the reason, and
  decisions that touch several projects are kept in a log, with a mark that
  their tasks were gone over.
- `GET /projects/map` returns all of it as the caller may read it. Nothing about
  a closed project reaches anyone outside it.
- The project card now shows direction and work mode. Editors manage milestones,
  links and decisions there, including task reviews and replacement history.

### Added — MCP projects and task dependencies

- Read a project brief, task summary and visible initiatives with `get_project`. Edit the brief, dates, parent product, tags and links with `update_project`.
- Set `dependsOn` when creating or updating work tasks. Replacing the list preserves hidden dependencies and reports their count.

### Fixed — creating tasks

- Quick creation carries edits to the full form without putting task text in the URL. Both forms protect unsaved edits and offer a retry when a directory fails to load.
- Split tasks keep the selected reviewer on the parent and report partial results. The full form prevents duplicate submissions, clears dependencies when the project changes and retries failed attachments on the saved task.

### Added — a translation that may be out of date

- When the text of a material's Ukrainian version changes, its other language
  versions are marked "may be out of date" with the day of the first change they
  have not caught up with, in the document and in the wiki list.
- The mark goes when the translation's text is updated, or when its editor
  presses "Translation is up to date".
- Whoever may not open the Ukrainian version sees no mark.
- `graph_find` and `graph_document` name the language versions the asker may
  read, so the bot-guide can give the Ukrainian one, or the language asked for,
  and link the rest.

### Fixed — numbers the bot-guide got wrong

- A training direction is counted by its materials, without its sections.
- Catalogue materials not attached to any task are counted by the graph's links,
  not by the matrix cells.
- A position's tasks without a document include those with only a wrong link, as
  the process and whole-matrix numbers already do.
- Resolved defects are counted apart from open ones and no longer read as open.
- Whole-matrix numbers name the processes that have tasks, beside the whole
  process catalogue.
- A document says whether it is a base one or built on others, by its declared
  dependencies.

### Changed — the bot-guide finds a task by its words

- A matrix task is found by separate words in any order, with one typo in a
  word, and by a name written in either alphabet (Instagram / Інстаграм).
- Exact matches come first. Other word forms are used only when no task name has
  the phrase, so a common word does not return more tasks than before.
- When one word of three or more is in no name, the closest tasks are shown and
  the match is called partial. `graph_search_tasks` says how each row matched.

### Changed — AI models

- The model list offers Claude Sonnet 5.6 and Claude Opus 5.6 in place of the
  5.5 versions, at the same prices; Claude Haiku 5.5 stays. A saved choice of a
  5.5 model moves to its 5.6 successor by itself.
- Invoices for payment requests are read by Claude Sonnet 5.6.

### Changed — Administration on the one frame (docs/SCREEN_LAYOUT.md, step 5)

- The console's pages use the whole width of the window, with the title and the
  actions in the same place as on every other screen; the type and the density
  stay as they were.
- A person's card: the fields keep a readable width; Save, security, Telegram
  and deletion stand beside them. On a narrow window and a phone Save is in a
  bar at the foot of the screen.
- A company service: its connection details are in a column on the right.
- A person's card and a service have a link back to the list before the title.
- On a phone the strip of console pages scrolls to the open one, and a long name
  no longer runs into the page beside the column.

### Changed — summaries and forms on the one frame (docs/SCREEN_LAYOUT.md, step 4)

- Dashboard, Cabinet, Team and Analytics use the whole width of the window:
  figures in a strip, blocks in as many columns as fit.
- New task, payment request, document and material editors: the fields keep a
  readable width, and the properties and the Save button stand beside them; on a
  narrow window and a phone the button is in a bar at the foot of the screen.
- New task has buttons that jump to a section of the form.
- A document's properties are always shown, no longer behind a toggle.
- Imports (documents, responsibility, graph) and the playbook editor stand on
  the same frame, with a link back before the title.

### Changed — records and canvases on the one frame (docs/SCREEN_LAYOUT.md, step 3)

- Work (board, list, calendar, timeline), Knowledge graph and Responsibility use
  the whole window: the title and the tools stay, the content scrolls inside.
  Their filters are the same panel and chips as on the lists.
- Project, payment request, person, playbook run, review report, 1C audit
  object, workstation, document and wiki article: a link back to the list stands
  before the title, properties are in a column on the right, and the rarer
  actions are behind the "More" button.
- Bot-guide stands on the same frame; its dialog keeps a readable line.

### Changed — the other lists on the one frame (docs/SCREEN_LAYOUT.md, step 2)

- Review, Security, 1C audit, Business processes, Projects, Materials,
  Playbooks, Library and Wiki use the whole width of the window, with the title,
  the actions and the toolbar in the same place; from a tablet up the header row
  stays while the page scrolls.
- Each active filter on Projects, Materials, Review and Wiki is a chip that is
  removed on its own. Addresses with filters keep working.
- Tables drop their secondary columns and button labels on a narrow list instead
  of scrolling sideways; a long project name on a material is cut.
- Library: "New routine" stands in the page header.
- Projects: a list emptied by a filter says "Nothing found" instead of "No
  projects yet".
- Switching the language also changes filter names and chips at once; they kept
  the old language until the page was reopened.

### Fixed — My tasks: the table ran under the open task

- A long parent task name no longer widens the table or the cards past the
  page: the line is cut. The open task is drawn above the list's pinned rows.
- Accept / return buttons are gone from the table rows: they are in the task.
  The cards of a narrow window keep them.
- The project and person columns have widths of their own: a long project name
  no longer breaks inside words.

### Changed — notifications by section, the task beside them

- Notifications are sorted into sections — conversations, assignments,
  deadlines, task changes, payments, 1C — each with its unread count. "Mark as
  read" inside a section touches that section only
  (`POST /notifications/read-all` takes optional `ids`).
- A notification about a task opens it beside the list, or over it on a narrower
  window, instead of leaving for the board; previous / next walk the tasks.
- The section and the "Unread" switch are in the address.

### Changed — one frame for screens, first three (docs/SCREEN_LAYOUT.md)

- From a tablet up the header row of these screens stays in place while the page
  scrolls, the running timer with it.
- Payment requests, My tasks and Today use the whole width of the window, with
  the title and the toolbar in the same place. A wide list shows more columns:
  purpose, unit and cash desk of a request, project and the other person of a
  task.
- On a wide screen the open request or task stands beside the list, which stays
  usable; previous / next walk the list. Another task asks before unsaved text
  is left. On a narrower window it opens as before.
- Payment requests: each active filter is a chip that is removed on its own;
  "All / Mine" is a switch.
- The running timer stands in the header row of these screens.
- The matrix and graph imports are no longer in the main menu: they open from
  Responsibility and Knowledge graph.

### Fixed — payment request check: numbers like INV-9802 (T100d3c0f)

- An invoice number with the INV prefix is read from the purpose without a "№"
  before it, and so are a "Дата рахунку:" line and English dates (Dec 7, 2026).

### Fixed — payment request: file viewer under the goods table header

- A file opened from the document column covers the whole page: the header of
  "Товари і послуги" and the "+" button no longer show over it.

### Fixed — payment request check: a purpose that names a delivery note (T100d3c0f)

- When the purpose names no invoice but a delivery note, and that note is the
  document attached, its number and date are compared instead of "no invoice
  number or date in the purpose".

### Changed — payment request check: no invoice is manual control (T0bb8947a)

- A request without an invoice file is no longer a discrepancy, whatever its
  kind of operation; a file that is not an invoice or can't be read is one only
  on settlements with a supplier (or a kind OpsCore does not know).
- Such a request reads "No invoice: manual control by finance" in neutral
  colour in the check, the history and the list. It has no remarks, so finance
  can hand it over from 1C; in `act` mode it is neither returned to its author
  nor sent to the bank.
- Checks made before this keep their remark until the request is checked again.

### Fixed — payment request check: the payee's legal form in full (T100d3c0f)

- An invoice that prints «ФІЗИЧНА ОСОБА - ПІДПРИЄМЕЦЬ» with a spaced hyphen no
  longer gives a false payee discrepancy when 1C's name has a brand in front.

### Fixed — goods and services: a discount is a line, not a discrepancy (T7ce2e7ed)

- A document with a discount under its lines, printed as a sum or only as a
  percent, no longer asks for a check: when the lines less the discount (and
  the VAT, if it is apart) make the total, the list, here and in 1C, gets a
  «Знижка» line. Files read before this stay as they were.

### Fixed — payment request history: the time as in 1C (T4cc69835)

- "Request created" and "changed in 1C" were off by the browser's offset, so a
  request could look created after its own status change. The history and the
  "updated from 1C" line show Kyiv time in any browser.

### Added — language versions of a document (T9542ff0d)

- Documents that are one material in different languages are linked, not guessed
  from "(UA)" / "(PL)" in the title. The wiki shows them as one row under the
  Ukrainian version with a button per language, and counts them as one; a search
  that finds any version brings the whole row.
- A document has a switch between its languages. A version closed to the reader
  is not on it and is not mentioned anywhere.
- "Language versions" on a document's page links and unlinks them, for whoever
  edits every version. Six languages: UA, EN, PL, CZ, DE, RU.
- `PUT /documents/:id/versions`, `versionIds` in `GET /documents`. Numbered
  versions (v1 / v2) still fold by the title.

### Fixed — goods and services: VAT is a line, not a discrepancy (T7ce2e7ed)

- An invoice with prices before VAT no longer asks for a check: when its lines
  and the printed VAT make the total, the list, here and in 1C, gets a «ПДВ»
  line. Files read before this stay as they were.

### Changed — board cards: the answer takes one row

- "Return to author" / "Send back" on a card is an icon button with a tooltip,
  beside "Take the task" / "Approve work", which keeps its words.

### Added — taking a hand-in back from review

- Whoever does a task can take it back from review themselves: "Undo" right
  after handing it in, "Take back from review" in the status menu and in the
  Telegram bot. The work goes on with the deadline it had and the reviewer is
  told. Sending work back stays the reviewer's move, with its comment.
- Board: the bulk status list no longer counts moves the server makes for one
  task at a time only.

### Changed — the board, My Tasks and Today after the second review

- A change to a task that did not reach the server says so, names the task and
  offers "Try again" instead of a page reload. A reason or comment typed for the
  move is kept, and a send-back comment is not posted twice.
- Taking a task on and approving finished work are named apart everywhere:
  "Take the task" / "Return to author" and "Approve work" / "Send back".
- Board: cards waiting for your sign-off carry the two buttons; a bulk move
  shows how many of the selected tasks can make it; "Select several" sits in a
  lane's heading; the arrows go between cards and lanes, and the board is one
  Tab stop. A failed load no longer shows empty lanes.
- My Tasks: overdue work comes first in "Doing" and its heading says how much
  there is; a blocked row shows the reason, a requested deadline its mark; the
  heading's box picks the whole group; the counts follow a task that moved.
- On Windows an arrow key on a row's status, priority or deadline opens the list
  rather than saving the next value.
- Today: the switches take one row on a chief's phone, and the page has help.
- Dates in task lists and the task panel follow a language switch at once.

### Fixed — accessibility of the shell, the lists and the task panel

- Sending a task back: Esc leaves the form, not the task, and what was typed is
  kept until it is sent or cancelled.
- A control reached by keyboard no longer stops under the phone's top and
  bottom bars or under a sticky group header (WCAG 2.4.11).
- Light theme: the sidebar's section captions and active item, the active item
  of the bottom bar and the active tab of the task panel are at 4.5:1 or more.
- The task panel's Edit button has a name on a phone, where only its icon shows.

### Changed — My Tasks: decisions first, rows that stay put

- Tasks handed to you are a group of their own on top, with Accept / Send back
  in the row. "Doing" is only what you do; your drafts are a group. A task you
  only created for someone else is no longer here: it is in Work, or under
  "Following" when you review it.
- Within a status rows go by deadline, then priority; reviews by how long they
  have waited, and a late one says for how many days.
- A row you act on keeps its place until the next visit or another sort.
- "Select several" accepts handed-over tasks or moves their deadlines together.
- The search also finds by assignee, author, process and number, opens folded
  groups, and offers a search of all tasks when nothing matches.
- Arrows or J / K move between tasks, M / D / R open status, deadline and
  comment. Focus stays on the row after an action; Space on a deadline opens
  its list, not the task.
- Cards replace the table wherever the page is too narrow for it, so the row's
  actions are never off screen.
- Everywhere a row changes a task: the toast names it, a refusal is translated,
  priority is a quiet mark filled only when critical, and an unsent comment is
  kept until it is sent or cancelled.

### Changed — the board: lanes, moves and bulk edits

- Draft, Closed and Archived are strips with a count until opened (remembered
  per device; a search opens the ones with a match). The board fits the window
  and only its lanes scroll; an arrow says when more lanes are to the right.
- While a card is dragged, the lanes that take it are outlined; dropping it on
  one that doesn't says why. A card reaches every status its menu offers,
  through the same prompts. `M` on a focused card opens "Move to…".
- Fixed: a card dropped past the last lane that took it (on Archived, beside
  Closed) no longer lands in that lane.
- A move is confirmed with a toast, with Undo where one move takes it back.
- Bulk edits run on "Apply", touch only the cards on the board and say how many
  were skipped; those stay selected. Esc or the close button leaves selection.
- Whoever a task waits for accepts it or sends it back from the card.
- Cards say "Today" / "Tomorrow" for a near deadline and mark a late review.
- An empty board says whether the search, the filters or the lens emptied it.
- On a phone: the search is an icon that opens over the row, the chosen lens
  keeps its word, the open lane stays in sight, and there is no drag.
- The task panel takes keyboard focus on every screen, keeps it while open,
  returns it on close, and is announced by the task's title.

### Changed — Today on a phone, by keyboard and past midnight

- On a phone a task's title takes the full width, up to two lines, above its
  priority and deadline; the bucket hints and the notifications pill (the bell
  carries the count) are hidden there, so the first task sits in the top third.
- Fixed: a Today left open overnight kept yesterday's date, buckets and focus.
- `<ds-seg>` is one tab stop everywhere it is used; arrows, Home and End move
  and choose, or only move (`manual`) where a choice saves, discards or leaves. Buckets are headings, a failed load is announced, and the keyboard
  keeps its place when a task leaves the focus card or a retry fails.
- Muted text and the light focus ring meet WCAG AA contrast in both themes
  (`--text-muted`, `--focus-ring`); `--accent-soft-fg` is the text colour on
  `--accent-soft`.
- "No start date" lists only the tasks the viewer may date. The screen's
  Ukrainian copy uses «ви» throughout.

### Added — company name in the config

- `company_name` (`OPSCORE_COMPANY_NAME`, CI `COMPANY_NAME`) is shown under the
  OpsCore name on both sign-in pages, in the sidebar and in outgoing mail. Empty
  keeps the neutral tagline. The web app reads it from the public
  `GET /branding`.

### Added — the command palette finds a task by number and link (T37ca85d5)

- Cmd/Ctrl+K takes a task number (with or without the T, whole or its first six
  or more digits) or a pasted task link, also for a task outside the loaded
  list. The task is the first row, so Enter opens it.
- Task rows show the short number beside the status.

### Added — goods and services from any file of a payment request (T7ce2e7ed)

- «Goods and services» is read off the attached files too (PDF, JPG, PNG, P7S),
  not only out of a ZIP, on drafts and on requests made in 1C; the block shows
  without an archive. Payment instructions stay out.
- A request 1C pushes is read in the background when it arrives or changes; a
  file added, replaced or removed there recounts the list. The same file is
  never read by the model twice. Requests last changed before this release are
  not read.
- The list goes to 1C in a call of its own, in any status: a refusal of the
  ZIP's files no longer stops it, and a request open in 1C is tried again.
- An invoice and its waybill, or an invoice attached twice, count once.
- Fixed: a list that became empty was never cleared in 1C.

### Added — «Referral payments» on the plan / fact screen (Tc6fa2afa)

- Under the ads table: what each blogger on referral terms is owed, by when and
  whether it is paid, late or waiting — over every month, narrowed only by the
  country (`GET /influence/ads/referrals`). A row opens the ad.
- A referral deal 1C has paid counts as paid without a date typed in the card.

### Added — cash desk and status filters on payment requests (T20a152e7)

- The list narrows by cash desk and by status, together with the other filters
  and in the link (`cash`, `status`); the choices come from the requests the
  person may see (`GET /payment-requests/filter-options`), so a status 1C adds
  shows up by itself.
- The filter panel is two fixed rows from 1024px; on a phone everything but the
  search is in the filter sheet.

### Removed — «Refresh from source» on a wiki document (T18b92f64)

- The button and `POST /documents/{id}/refresh` are gone: a refresh replaced
  the stored text for good and could not read closed Notion pages. A document
  is changed in the editor; the import wizard is unchanged. Old rows of the
  change journal and of a document's history keep their names.

### Fixed — the bot-guide's answers that failed the suite (T18b92f64, G127–G130)

- `graph_search_tasks` finds a task by its sheet row number («row 16», `16`);
  `graph_position` answers with `tasksCovered`, the tasks whose document gives
  the order of work.
- «Brain»: a wrong link is not mentioned even as a fact, a position's slice
  names all three numbers, the catalogue is counted in materials and the guide
  says OpsCore keeps no separate count of registry positions.

### Added — level, audience and layer from the graph build (T18b92f64, G116)

- The graph import reads a material's `level` and `aud` and a concept's
  `layer`, shows their changes in the preview and gives them back in the
  export. `graph_document` and `graph_direction` answer with `level` and
  `audience`, `graph_concept` with `layer`; the first-schema tools are
  unchanged. The portal has no editor for them, so a local edit of a card
  neither blocks nor loses them.

### Changed — a cash desk without bank access is not a discrepancy (T8fb5e3ed)

- The automatic check no longer lists an account the bank gateway may not pay from:
  no remark, no mark in the list. The request's page shows a badge by the
  status instead — connected or not connected; none for cash in hand
  (`bankAccess` in `GET /payment-requests/{ref}`). Old checks are cleaned on
  boot. In `act` mode such a request still goes to manual payment, and 1C's
  hand-over still answers `no_access`.

### Changed — the OAuth sign-in page looks like OpsCore (Tb82401dc)

- Signing in to a service, connecting MCP and the error page look like the web
  login in both themes, with the logo and a tab icon; the return host is no
  longer broken mid-word. The page's CSP adds `img-src data:`.

### Changed — the «ZIP archive» head is one row (T2bab2d7b)

- The files and the skipped ones are toggles in the block's head, the skipped
  and the unread counts are badges; the lists open under it.

### Changed — goods of a ZIP lead to their file (T2bab2d7b)

- On a payment request's page, pressing a line of «Goods and services» shows the
  document it was read from in «Request files» (below 1024px, in the dialog) and
  marks the line; in the request form it opens the file.
  `GET /payment-requests/{ref}/files` gives each file's `sha256`.
- The request form says that an archive holds several suppliers' documents once,
  in the archive block, and no longer repeats it under the files field.

### Added — appeals to finance from the request form (case 4, Te69c9835)

- A draft whose recipient belongs to another counterparty in 1C is no longer
  just refused: Send hands it to finance (`POST /disputes` in 1C) and the draft
  waits «with finance», read only; its author may still delete it
  (the appeal stays with finance in 1C). Finance's decision comes back to the
  draft and to the author's notifications; the author sends again and, if the
  cards were fixed, the request goes to 1C.
- 1C refusing a request with `DISPUTE_OPEN` parks the draft the same way.

### Added — the counterparty card filled from the document (T709715ce, Te69c9835)

- A request filled from a document for a counterparty from 1C sends the payee's
  code the author confirmed (`analytics.fill.edrpou`); 1C writes it only into an
  empty card field. After Send the form says what went into the card, where the
  card holds another value, and why 1C could not write it.

### Added — paying a payment request by link (Te69c9835)

- The request form takes 1C's pay method «URL link»: a required http(s)
  link in place of an account or a card, sent to 1C as `payment_url`. An empty
  or malformed link — and 1C's own complaint about it — shows under the link
  field, not under the pay method. A new supplier may be paid by link.
- A sent draft shows the link as a clickable address; the request card shows
  it once 1C's push carries `СсылкаНаОплату`.

### Added — a ZIP of receipts in a payment request (T2bab2d7b)

- A payment request takes a ZIP (up to 10 MB). OpsCore unpacks it, makes each
  receipt, invoice or waybill a file of the request of its own (`auto`), and
  reads them in the background, with progress, the passed-over entries and
  their reasons, and «Check» / duplicate marks per document.
- The goods and services are listed with a total per currency; equal lines are
  added up, a receipt met twice counts once. A draft's amount follows the total
  when it is one currency, the request's; a request made in 1C keeps its own.
- Paying a supplier for documents of several sellers is a Send error.
- 1C gets the list with the request and the files by
  `POST /requests/{ref}/attachments`; the ZIP is removed once every file in it
  was read as a document. A ZIP attached in 1C is laid out the same way.

### Fixed — bot-guide: process slice numbers and the adaptation reading list (T373611d0)

- `graph_process` returns `positionSlots` beside the unique `positions`, so a
  process slice can give both numbers (Brain §2.3; test T-14).
- `graph_process` returns the process's defective rows (an owner-column
  error bound to a sheet row, or a task without a position — the 17.11
  definition) as `defectiveRows` + `meta.defectiveRows`, and `graph_defects`
  marks such a row with `defectiveRow`, so the guide lists them apart from
  wrong links and the other defects (test T-18).
- Brain §7.9: «what should a new [position] read» is answered from the training
  catalogue by direction (ONBOARDING + the role's direction) as a flat,
  labelled list, without asking back when the matrix names the position
  differently (1C names; test T-31).

### Fixed — a person 1C deactivated gets no Telegram and no mail

- Telegram fan-out (digest, mentions, escalations, review and acceptance
  pushes) skipped only paused links, so someone 1C removed kept getting
  messages about the team's work. A link of an account that can't sign in is
  now silent; it stays bound, so a rehire receives again without relinking.
- «Forgot password» and the bot's linking code no longer mail an account that
  can't sign in; both answer as for an unknown address.

### Changed — Telegram: a blocked bot pauses the link; subscribers searchable by chat id

- When Telegram refuses a message with 403 (the person blocked the bot or
  deleted their account), the bot pauses that link and records when, so the
  fan-out stops writing to it and the log carries one `tg.blocked` line
  instead of an error per message. Writing to the bot again resumes it.
- Administration → Telegram shows such a link as «Blocked the bot» with the
  date, and the subscribers search also matches the chat id from the logs.

### Fixed — matrix duplicates under the placeholder subprocess (T10c53e07)

- «[subprocess not specified]» and an empty subprocess are one task identity: the
  matrix «Duplicates only» filter shows such pairs and the import folds a
  sheet line without a subprocess into the row with the placeholder, instead
  of keeping both (they were the knowledge graph's `TN:` twins).
- A matrix row without a graph id joins the numbered task with the same
  subprocess and text instead of becoming a second `TN:` task; a text two
  numbered tasks share is left alone. Data is not touched.

### Changed — the responsibility matrix holds roles; the people come from 1C (T6f5bb14c)

- A matrix task names one or several positions (main + extra) and nothing
  else; «Responsible» are whoever holds those positions in 1C right now,
  so hiring and leaving need no matrix edits. A matched position nobody holds
  shows «Vacancy», and the new «No holder» filter lists those tasks.
- One task of several roles is one row: the import folds sheet lines of the
  same process, subprocess and task into it, a «Position» cell with several
  values becomes the main and extra positions, and the «Employee» column is
  no longer imported. A task without a position stays plain text and is not
  «unlinked».
- `graph_search_tasks` / `graph_position` find a task under every role and
  answer with its responsible people (or `vacant`). The first-schema MCP
  tools are unchanged.
- The API clears the old named workers on boot (`mongox.MigrateMatrixWorkers`,
  idempotent); `cmd/migrate -migrate-matrix-roles -dry-run` counts what is left.

### Changed — every portal document in the knowledge graph; closed content for its readers only (T6166c204)

- A document has a card (title, access level, owner, links — in the graph,
  visible to all for «Chiefs only», «Department», «Chosen people») and content
  (text, summary, source link, attachments — only for whoever may read it).
  A knowledge-graph document can now be closed: the graph import matches
  documents whatever their access and never changes it (`graph_backed` gone).
- One content gate for the portal, MCP (`get_document_content`,
  `get_material`) and the bot-guide, as the caller; a non-reader gets the
  card with «Content restricted». A section's document or a project's material is
  in the graph but shown only to its readers (admins see the full graph).
- «Chiefs only» is marked closed with a lock in the access choice.
- Journal of closed-document reads (who, what, when, portal / MCP / bot):
  «Who read it» on the document for its editors, Administration → «Closed
  document reads».

### Changed — Marketing «Plan / fact» after the pult of 15.12.2026 (T966a0143)

- The plan table: «Plan» (bloggers, views, budget, price per view),
  «Planned so far» typed by hand (bloggers, views, format, spend, price),
  «Fact» typed by hand or greyed from the published ads, with «% done»;
  ▲ ▼ order the countries, × takes one out of the month; only countries added
  to the plan are listed.
- «Period» offers quarters: the three months added up, read only.
- «Transfer» takes the new plan columns from «3 plans» / the bundle.
- «Ads by country · month» under the plan (spec §4): the plan's countries
  folded, a click lists the period's bloggers (followers, work format, average
  reach, pay); «+ Add blogger» adds an ad by handle and, for a handle not in
  the base, asks «Create a card?» and opens the new card. The ads table is
  «Who runs the ads / report» again.

### Added — sign-in to company services through OpsCore (OpenID Connect)

- Company services (a warehouse service first) sign people in with their OpsCore
  account: authorization code + PKCE, `client_secret_basic`, an `id_token`
  with the person's id, email, name, 1C ref and their role in that service,
  signed ES256 (`/api/v1/oauth/jwks`; the key lives on the server).
- Administration → «Access to services»: register a service (client_id,
  secret shown once, redirect URIs, roles), give a person a role in it, change
  or revoke it; a person's card lists their services. Grants and every sign-in
  are journaled.
- No access or a deactivated account → `access_denied`. A deactivation in 1C,
  a revoked access or a changed role reaches a running session at its next
  token refresh (15 minutes); `POST /oauth/revoke` signs out.
- The MCP connectors' OAuth flow is unchanged.

### Added — Marketing: integrations that are not adverts

- Content for the brand, press packs, lives and stories-only are kept as
  integrations with a kind. They show on the blogger's card and in
  «Parcels», and count in no plan, fact, score, dynamics or ROMI. The
  integration's card picks the kind; the pult's export carries it in «Kind» and
  no longer leaves them out.

### Added — Marketing: period budgets and the team's comment in the goals

- «Budget for a period» under the goals of Plan / fact: a country's sum for a
  period is divided equally into its months' plans, with the pult's rounding;
  a month that came from one is marked «÷3».
- «Team comment»: a comment per country and month beside its goals; a year
  shows all of them.
- The transfer takes both from the pult's export.

### Added — Marketing: a country's partners, and the content queue

- A country's code in «Countries» opens its partners: name, shop, contact, and
  whether and when they were told about the launch.
- «Content»: new products with their samples, and the content orders for
  Instagram and TikTok with statuses, dates and spend by month of payment.
- «Rules»: the rules, the cell glossary with a search, the brand's style
  examples, and the section's settings with a history; the National Bank's
  rates are read every day at nine.
- The transfer takes all of them from the pult's export.

### Added — MCP: ChatGPT can sign in

- chatgpt.com joins the default OAuth redirect hosts, so ChatGPT's custom MCP
  plugin can register and log in like Claude.

### Fixed — Payment requests: no status change lost, edits after a failed send

- A status change from 1C waits in the mirror row itself, written together
  with the new status, until its history entry, the automatic check and the
  author's notice are done. A restart right after 1C's push used to drop all
  three; now the next process delivers them, and a repeated delivery starts
  no second check.
- A draft sent again after its author took it back, or after it gave up, and
  edited in between, no longer gets the request an earlier send made as it
  was: 1C applies the edited draft to it while it is still in `Подготовка`.
  Once the request has moved on, the draft is linked to it and marked, and the
  author is told to make the edits in 1C. A plain retry changes nothing.

### Fixed — Payment requests: late pushes, a refused bank key, a busy request

- A push of a payment request that 1C changed before the stored one (a late
  retry, a reordered batch) changes nothing and is reported as skipped; a push
  without `ДатаИзменения` and the provisional row still give way as before.
- The bank gateway answering 401 (OpsCore's key refused) waits and retries like an
  unreachable bank instead of failing the payment for good.
- 1C's «can it go to the bank» and «hand over» calls wait at most 5 seconds
  for a request the worker is busy with, then answer «The check is running»
  instead of hanging past 1C's timeout.

### Changed — Deploy waits for CI and rolls itself back

A push to master deploys only after CI (Go tests on a real Mongo, web specs
and guards) is green: CI now runs inside the Deploy workflow. The running API
binary and config are kept as `.prev`; when the new build does not answer
`/api/v1/health` within 30 seconds they are put back and the API restarted.
The web bundle is unpacked beside the live one and swapped in whole, the last
one kept as `/var/www/opscore.prev`.

### Added — `/api/v1/health` pings Mongo

`GET /api/v1/health` answers 200 `{"status":"ok"}` while Mongo answers within
two seconds, 503 `{"status":"db_down"}` otherwise. `/health` stays a bare
liveness probe.

### Security — Access fixes from the December review

- `/team/my` hides HR fields the same way `/users` does.
- The Telegram guide never gets a tool that writes (work tasks, the graph,
  projects); MCP clients keep them.
- OAuth clients may only return to claude.ai / claude.com
  (`mcp.oauth_redirect_hosts`) or to loopback; the login form's submit is
  under the 1 request/second limit of `/auth/login`.
- Telegram link codes: a re-sent code keeps the wrong guesses already made,
  and an account is sent at most 10 codes a day.
- A vacation request with no approver is decided by an admin only.
- Task acceptance, file deletion, BP candidates and playbook runs check what
  the caller may see or whom they may assign first.

### Fixed — The supplier's code is read when the buyer is labelled «Recipient»

An invoice that names the seller «Supplier» (in Ukrainian) and the buyer «Recipient»
(with no «Buyer») had both parties' EDRPOU code in the supplier's block, and
two codes read as none. After a seller's label, «Recipient» now closes the
supplier's block — unless it is «recipient of the payment / funds»; a block left
with no IBAN or code is widened back as before.
The supplier's name is also looked for on the line after the label, when
the label's own line carries a brand («Supplier: Brand Name») rather than
a legal name.

### Fixed — An invoice printed from a browser is read line by line

A browser prints a PDF one word at a time, and the reader put a line break
after every word: «13 750,00 ₴» came out as «13» and «750,00», and the check
compared the request with 750.00. Words are now joined into the lines they
stand on, so the sum, and the invoice number and date with it, are read off
such an invoice's own text.

### Changed — The payment check skips what a request doesn't carry

An expense names a cost article where a payee would be, so the automatic
check no longer compares the payee and its EDRPOU/RNOKPP for it. A request
paid from a cash desk with no bank account (cash in hand) is not checked for
IBAN and bank, and the cash desk is no longer a remark: the row reads
«Cash desk: bank details are not checked». Such a request
still never goes to the bank.

### Fixed — A payment request draft comes back as it was left

The request form now saves the draft on its own after every pause in
editing and when the author leaves, and the reading of the document is kept
on the draft: a reopened draft shows the same fields and the same
recognised values. The «Save draft» button is gone. Deleting a file drops the reading, since it may have been
read off that file; a file added after that is read again by itself.

### Changed — A payment request takes only PDF, JPG, PNG and a signed .p7s (Td81b6fb8)

The formats agreed with 1C are the ones the request's page shows and the
automatic check reads: PDF, JPG/JPEG, PNG, and a `.p7s` with one of those
inside. The request form offers only these, and the server refuses anything
else with `bad_type` — on upload, and at Send or when reading the document
for a draft that still holds such a file (the form names the problem under
the files).

### Changed — The automatic check reads only a request's invoice, the page names each file's kind (T6ab85690)

1C now gives every file of a payment request a kind: invoice, payment
instruction or other. The automatic check reads only invoices and files with
no kind (requests filed before 1C had it), so a payment instruction attached
after payment no longer reads as «not an invoice» or «several invoices» on a
re-check, nor passes for the invoice. A request whose files are only payment
instructions or other papers has no invoice, as one with no file. On the
request's page each file is labelled Invoice / Payment instruction / Other.
`GET /payment-requests/{ref}/files` rows carry `kind`.

### Fixed — A request's files up to the agreed 25 MB are read back from 1C (T6892c880)

OpsCore read at most 8 MB of any answer from 1C, and the answer with a
request's files carries them in base64, so anything past about 6 MB of files
was cut off and failed as broken JSON — in the automatic check and on the
request's page. The answer with the files is now read up to 40 MB, enough for
the 25 MB of files OpsCore and 1C agree on; every other call keeps 8 MB. An
answer past its limit is no longer read at all: the check records «couldn't
get the files: 1C's answer is over the limit» as its result (returned to the
author like a missing invoice) instead of retrying forever, and the request's
page says the same.

### Added — The invoice file on the payment request's page (Tbc60049c)

From 1024px the column beside a payment request shows its invoice as 1C keeps
it: a PDF in the browser's own viewer, a photo scaled to fit, a switcher when
there are several files, full screen and download. Below 1024px an «Invoice
file» button opens the same in a window; a phone downloads a PDF rather
than framing it. The files are copied from 1C on the first look and read from
the copy until the request changes in 1C, so a second look does not call 1C;
the automatic check keeps what it reads. A signed invoice (`.p7s`) is shown as
the document inside it. If 1C does not answer, the column says so and offers
to try again. New endpoints `GET /payment-requests/{ref}/files` and
`…/files/{n}`, with the same access as the request (404 otherwise).

### Changed — The payment check compares the basis document only when there is one (T33725aa6)

«Invoice number» and «Invoice date» compared the request's `ДокументОснование`
with the invoice, and a request without one — the norm outside marketing — got
two red «not in the request» rows. Those rows are now left out when 1C sent no
basis, and where it did they read «Based on: number / date», the number
preceded by the kind of document (Invoice, Act of services; another kind as 1C names
it). The remarks 1C reads from the hand-over carry the same titles.

### Fixed — The task card no longer shows a status the task has left (Td3757f30)

A task closed through MCP showed as closed on the board's search results while
its card, opened from the same board, still said «Awaiting review» and offered
the reviewer's decision. The card read the list loaded with the page, and the
realtime event that should have updated it never arrived. One way it gets lost: the hub skipped an
event for a socket whose buffer was full and left the socket open, so the page
never reconnected and never re-read. Now such a socket is hung up — the browser
reconnects and re-reads the list — and the card reads the task from the server
every time it opens.

The lists stopped carrying whole tasks. `GET /tasks?view=summary` answers rows
without the logs and long texts only the card reads — comments, history,
check-ins, time entries, escalations, kudos, the change logs, the description —
and with what the lists used to work out from them: the comment count, open
escalations, the last check-in, when the task entered its status. The board,
the table, the calendar, the timeline, Today, My tasks and the overview hold
rows (`TaskSummary`); the card holds the whole task it read (`TasksStore.body`),
kept current by every write's answer and every realtime event about it.

### Added — Administration: a person's access panel (T371b735e)

On Access → by person, a person's name opens «Access rights» for them
(`?person=`): switches for what they hold themselves — the four grants (graph,
wiki, matrix editor, payment requests, plus «sees every request») and their name
in each section rule — then what comes to them without a switch, each with its
source and where it is changed (system role; head / team lead of a unit in
1C; extra units; a section through a unit or the role; payment requests from
1C), then their access history from the administration and section journals
(`GET /admin/access/{id}/history`). The matrix cells stay read-only. A section
switch is `PUT /admin/sections/{key}/people/{id}`, the rest of the rule
untouched. The graph and matrix editor grants now apply to the person's next
request: the stored grant overrides the token's claim behind
`httpx.CurrentGrants` (an in-memory cache, written through by `PATCH
/users/{id}`, re-read every minute). Desktop-first like the rest of the
console: on a phone the panel reads.

### Changed — Payment request: the check block and the purpose checked by what it says (T33725aa6)

The lawyer's remarks after stage 1. The request's page is laid out wide —
fields as a grid instead of one narrow column — with a column kept from
1024px for the invoice's file (its viewer comes later). A new «Automatic
check» block lists every field the last check compared with a green mark
(checked, matches) or a red one (differs, or could not be checked), its value
in the request and on the invoice, and on top the total and when it ran. The
remarks live only there: the history keeps one line per check with its count
and a link to the block. The purpose of payment is now checked by what it
says: the invoice number and date it names against the invoice's (code), and
whether it fits what the invoice is for (the model reads the invoice's
subject, a second call judges the purpose; out of reach → «Not checked»,
never «OK»). The old text-containment comparison of purposes is gone. Both
new items are remarks like the rest: shown in observation mode, they hold the
hand-over to the bank (`remarks`) and reach 1C's `Замечания` as two new
`Поле` values. The check now always asks the model once per run, plus a short
text call for the purpose.

### Added — Kanban: empty lanes fold, cards and lanes move (T0f8dfc43)

From 768px a lane with nothing in it — after any filter, search or scope —
folds to a 44px strip with its title on end and stays a drop target (the
strip lights up instead of drawing the card's placeholder). A card joining a
lane rises into place with a capped stagger, a changed lane count ticks, and
the lane header fades between its row and strip layouts. Only new nodes
animate; the motion is `translate`/`scale`, leaving `transform` to the CDK.
`docs/DESIGN_POLICY.md` §6 «Motion» writes the motion rules down, with the
kanban as the reference.

### Added — Time tracking through MCP (Tb5c7371b)

An agent can now start and stop its timer, log time by hand (back-dated) and
delete an entry over MCP, with the rights and validation the task panel's
clock bar has: `start_timer_work_task`, `stop_timer_work_task`,
`log_time_work_task`, `delete_time_entry_work_task` and the read
`get_running_timer` (group `mcp.work_tasks_write`), each replayed through the
`/tasks/{id}/time*` routes. A second clock is refused with the task the first
one runs on — the replay now passes a refusal's `details` on. `get_work_task`
(and every write reply) carries `sections.time` — every time entry — and
`sections.status` — the whole status history — beside the capped list, so the
time a task spent in progress can be rebuilt; `meta.timerRunning` marks the
caller's own clock on the task.

### Fixed — A task in the list is a task that opens (T78116ee2)

Whoever heads the whole company saw in `GET /tasks` (the board, the table,
the project and profile lists) the open tasks filed under no unit, and got 404
opening one. The rule of the list is the rule: `tasks.CanView` — the one check
behind `GET /tasks/{id}`, the MCP `get_work_task`, files, realtime fan-out and
the reports — now knows the org tree, and lets the company's head read any task
that is neither restricted nor in a closed project. A chief who reads a task
comments on it, as before; the audience (escalations, kudos) is unchanged.
"Who sees" names them on such a task (`companyHeads`).

### Changed — Project card and person profile: tasks a page at a time (T25ae9339)

The project card and the person profile no longer carry every task. They
open on the first 25 active tasks (nearest deadline first), read closed and
archived ones only when «Show closed» is on (most recently closed
first), and «Show more» reads the next page — `GET /projects/{id}/tasks`
and `GET /analytics/person/{email}/tasks` (`state=active|closed`, `offset`,
`limit`, answer `{ items, total }`), scoped by the same rule as `GET /tasks`.
The project summary is one aggregation instead of a pass over every task, and
gains `archived`; `GET /projects/{id}` no longer returns `tasks`, the profile
no longer returns `openTasks` / `closedTasks` (the 50-task cap is gone). The
project card stops loading the whole task list for the drawer. The profile's
vacation conflicts ask the server for the deadlines inside each vacation
(`dueFrom` / `dueBefore`).

### Added — Payment requests: hand-over to the bank from 1C (T1bb59f66)

With the check observing, nothing goes to the bank by itself: finance
presses «Send to the bank» in 1C. `GET /api/v1/integrations/onec/payment-requests/{ref}/bank`
says whether the request may go (reason code and Ukrainian text, the check's
remarks, when it was checked, the current payment); `POST` to the same path
takes the 1C user and the request as 1C has it, compares it with what was
checked (a difference → 409 and a new check), runs every condition again and
prepares the monobank payment through the bank gateway from the request's cash desk
(`sender_iban`), keyed by ref and submission so a repeat press sends nothing
twice. The history and the card name who handed it over. Payment accounts
are now the bank gateway's `payments: true` rows — sole proprietors' accounts are not senders.

### Changed — Payment requests list: remarks column, one search, filters kept (T6e22eacf)

The remark mark has its own narrow column between the number and the
applicant. The search box finds by number, recipient or amount
(`GET /payment-requests?q=`). The list's filters live in the query string, so
opening a request and going back — the card's button or the browser's —
returns to the list as it was left.

### Changed — Payment requests: the automatic check observes, remarks in OpsCore (T6e22eacf)

The invoice check runs in observation mode by default
(`payment_requests.check_mode`, var `PAYMENT_CHECK_MODE`): it compares the
request with its invoice and its cash desk and keeps what it found as
remarks — nothing is returned to 1C and nothing reaches the bank. The list
marks requests with remarks and filters them («With remarks»); the card
lists each remark (field, value in the request, value in the invoice).

The cash desk and its IBAN are mirrored (1C must add `Касса_Key`, `Касса`,
`КассаIBAN` to the push) and checked against the accounts the bank gateway may pay
from; a payment in `act` mode now carries `sender_iban` and is never left to
the bank gateway's default account. Sums printed with a thin, figure or zero-width
space, an apostrophe or a dot between thousands (1 200,00) are read whole.
Admins can re-check one request or the last two weeks (observation only).

### Changed — Work in review is not overdue for its doer; a slow review is the reviewer's (T58aa18c7)

A task handed in for review no longer counts as overdue for the people doing
it: no automatic escalation, no «Overdue» in the Telegram menu and digest,
no overdue mark on Today, the board, the list, the timeline, the project, the
dashboards and the analytics, and MCP's `overdue` and `due: overdue` leave it
out. A deadline missed while the work was still in progress escalated then, as
before.

A review becomes late once its deadline has passed and a working day has gone
by since the hand-in. Then the reviewer — and the team lead over them, else
their chief — gets one escalation per hand-in, the reviewer's Today row and the
bot's review section mark it «Waiting past due», and MCP rows carry
`reviewOverdue`. Only the sign-off or the return answers that escalation. The
doer's missed-deadline counter stays as it was. Reviews already late at
rollout are marked without an escalation.

Work sent back from review gives the doer back the time they had left when
they handed it in, counted from the return and never less than a working day;
the new deadline is logged as a return from review, not as a postponement. The
hand-in time of tasks already in review is read off their history at boot.

### Changed — The doer's team lead reviews and hears about missed deadlines (Tab29e940)

A new task whose author doesn't run the doer's work goes for review to the
doer's team lead — the nearest 1C `Тимлид` above their post, in their own
department whatever the project. Unchanged: the author over the doer still
reviews, and one's own task, ops, an agent's or the system's, work in a unit
with no team lead and a reviewer chosen by hand get none from this rule. A task
restricted on its own gains no team lead; on a closed project only one in its
circle. Create, the audience preview, playbook runs, recurring tasks and the
hand-off on patch pick alike; existing tasks keep their reviewer.

Automatic escalations reach the doer's team lead from L1 and the chief of the
doer's unit from L2, each once.

### Added — Payment requests: automatic invoice check, return to rework, monobank payment, history (T22fd2e41)

A request 1C moves to `ПринятоКОплате` is checked against its invoice from
1C: payee, code, IBAN, bank, amount, currency, purpose, invoice number and
date — read by the form's parser, compared in code. A mismatch, or no
readable invoice, returns it to the author in 1C (`Доработка`, with the list);
a match goes to the bank gateway as a monobank payment prepared for signing, whose
state is polled. The request's page shows its history: creation, statuses,
the check, returns, resubmissions, the bank. Off until `payment_requests.check`
(var `PAYMENT_CHECK`); the bank gateway via `PAYMENT_BANK_URL` / secret
`PAYMENT_BANK_KEY`.

### Added — Marketing «Parcels»: the pult's list with a month, a quarter or a year (T0419579d)

The «Parcels» tab opens on the pult's list: every blogger of the period with their
ads, one row per blogger and month — date, country, deal, materials,
warehouse and TTN from the parcel, the ad price, goods and packing, delivery,
the total and the stage, «Total for …». «Period» offers the pult's choices:
a month, «Quarter N, YYYY» and «Year YYYY», a quarter and a year the sum of
their months (`GET /influence/shipments`). The parcels to 1C follow under
a «Parcels» block of their own.

### Added — Marketing: «Claude recommendations» and «Recommendation principles» on «Plan / fact» (Ta9a35e99)

The stub under «Dynamics» is the pult's block: a card per country with a goal
of views or a budget — «Goal reached», or what is missing and a table of
whom to add (why, expected views and their source, price per view, budget,
content quality, «+ To plan»), «Total» and who is left out and why — then the
pult's eight principles. The pick is the pult's rules on the server
(`GET /influence/ads/recommend`, `Recommend`), not a model call. Claude's own
reading of the last reels arrives with the Instagram agent (T99c116e0), a
card price in another currency with the rates (T6d8e49f9).

### Added — Marketing transfer: cost in parts and the day 1/3/7/14 snapshots (T3f3e7c33)

The ads transfer reads the export's «Fee / Goods / Box / Delivery»
into the ad's cost parts (they add up to «Budget», so cost and scores stay)
and «Day N» into the ad's snapshots, marked as moved; a repeated transfer
changes nothing. The ad card shows «now N — still growing» from the latest
snapshot while the 14th day is still ahead.

### Added — the 1C audit run journal over a machine route (Te3105868)

`POST /api/v1/integrations/onec-audit/runs` lets the wrapper around the audit
agent's headless run log each run with the tokens, cost and duration only it
knows, without OAuth or a JWT: `X-API-Key` with a key of its own
(`app_settings.onec_audit_runner_api_key`, issued on Administration →
Integrations → 1C audit), an optional source allowlist
`onec_audit.runner_allow_cidrs`. The record goes through the same rules as
`audit_log_run` and is written as the agent account set on that page
(`onecAuditRunnerEmail`) — it must exist, be active and be an agent's, or the
route answers 503 `runner_not_configured` and writes nothing.

### Added — escalations over MCP, and a resolution is one row with its author (T7304696d)

Two MCP write tools: `escalate_work_task` (level 1–3 and a reason, the UI's
rights and its L3 Telegram alert) and `resolve_escalation_work_task`
(resolution, and the new deadline L1/L2 need; the latest open escalation when
none is named). `get_work_task` gives each escalation its id and state and
lists the resolved ones in the feed with who resolved them;
`list_work_tasks` takes `escalated: true`. An escalation now records who
resolved it (`resolvedBy`, `resolvedByName`) — by hand, by activity, or on
finishing the task. In «Activity» a resolution with a new deadline is one
row: «Closed DATE — NAME», the resolution and «deadline 04.12 → 11.12»; the
separate «changed the deadline … after an escalation» row is gone (the move still
counts in the deadline log and the move counts). Older resolutions are paired
with their deadline move by time and take its author.

### Changed — a ticked checkpoint clears the open auto-escalation too (Tad86c6d3)

Ticking a checkpoint now counts as activity on the task, like a ticked
step: it resolves an open auto-escalation with «checkpoint
ticked». A checkpoint now records who ticked it (`doneBy`, `doneByName`);
the boot pass resolves escalations answered by checkpoints ticked earlier,
without a name where none was recorded.

### Changed — activity on a task clears its open auto-escalation (Tad86c6d3)

A missed-deadline auto-escalation kept its «Resolution / New deadline» form
open after the doer had commented or sent the work to review. Now the first
comment, check-in, status move, deadline move or ticked step after it
resolves it — «Cleared automatically: activity on the task (comment, name,
date)» — and the task is broadcast, so the form leaves open screens. Manual
escalations stay; the miss counter stays, so the next missed deadline
escalates one level up. A boot pass resolves the ones activity already
answered.

### Fixed — the activity feed quotes a changed description as text, not HTML (T8166cea2)

«changed the description» quoted the new description with its tags — `<p>`, `<br>`,
`&amp;gt;`. The quote under a description, why or success-criteria change
now reads as text: paragraphs and line breaks as lines, list items as
«- …», entities decoded, a tag cut off at the end dropped.

### Added — the office PCs' cleanup runs and a daily check for the missing ones (Tcdf88c80)

The workspace cleanup script on the office PCs now reports every run to
OpsCore: `POST /api/v1/integrations/workstations/cleanup-runs` under a key of
its own (generated and rotated on the new Administration page «Workstations»,
`/admin/integrations/workstations`; one key for all PCs for now). A resent
report changes nothing. A PC appears with its first report. The new section
«Security» (`/security`, admins and whom its rule names) lists the PCs with
the last run of each trigger, the mode, errors over 30 days and what is
missing; a PC's page has its runs, and an admin marks it retired, sets the
mode it should clean in and a note. Every working day at 09:00 one notice
«Workstation cleanup» (inbox + Telegram, recipients on «1C notices»)
names the PCs without reports for 2 working days, switched on without their
daily run, in DryRun instead of Clean, or with errors.

### Added — notifications from 1C for the team, with recipients per type (T3bac01c9)

1C can now raise a notification in OpsCore: `POST
/api/v1/integrations/onec/notifications` under the 1C key, with a type, a
dedup key (SKU + warehouse + event), an optional link and the data of the
stock crossing — article, product name, warehouse, stock, threshold, day. 1C
sends data, not phrases: OpsCore writes the Ukrainian title and text itself
(«Down to minimum stock: Base 09, 30 ml (SKU0930)», «B2B warehouse
Ukraine: 154 pcs (threshold 160)»), quantities rounded to whole pieces. It lands in the OpsCore inbox of the people set for that type and in
their Telegram where the bot is linked. Two types to start with — «Back in
stock» and «Down to minimum stock» (spec 4). Who receives each is set on
the new Administration page «1C notices» (`/admin/integrations/notices`),
nobody by default; the page also shows what came in and how often it
repeated. The same dedup key within 24 hours reaches nobody. Events of one
type sent in one request come as one inbox row and one Telegram message —
«Down to minimum stock — B2B warehouse Ukraine: 9» and a line per product (the
warehouse on each line when they differ) — instead of nine. Contract
for 1C in `docs/API.md` → «1C notifications for the team».

### Fixed — /me achievements count tenure, archived and restricted work, and credit the right people

«First year» and «Veteran» sat at 0/365 for almost everyone, because they
counted only from the hire date on the HR card, which is rarely filled. They
now count from the hire date when it is set, and otherwise from the day the
person appeared in OPS (`users.created_at`; a row without one counts nothing,
never from year zero). That fallback is for the badges only: the profile's
tenure line and the vacation balance still read the hire date alone. Tenure
progress is shown in months and years («4 / 12 mo.», «1 / 3 yr») — the
achievement carries a new `unit` (`month` | `year`, absent for plain counts).
Archiving a closed task no longer takes anything away: an archived task that
had been closed counts like a closed one for «Workhorse», «Chronicler»
and the kudos badges (a task archived without ever closing still earns
nothing), and kudos count whatever the task's status. The caller's own
restricted tasks, and tasks of closed projects they are on, now count towards
their own badges — counts shown only to them; the kudos leaderboard is
unchanged. «Chronicler» and the «My lessons» list credit a learning note to
whoever closed the task (the latest move to closed in its history; the author
when there is none), not to its author. Kudos go only to the people
responsible for the task, no longer to its author.

### Changed — work sent back from review waits in «Awaiting start», not «In progress»

«Send back» on a task in review used to put it straight back in
`in_progress`, so the automatic time count (`autoMinutes`, which runs on
`in_progress`) started at once — before the doer had even seen that the task
came back. The move is now `awaiting_review → awaiting_start`: the task waits
there until the doer presses Start, and only then does the time count. The
old `awaiting_review → in_progress` move is gone (422 `illegal_transition`);
the gate is unchanged (`CanReturnTask` — whoever submitted it or the
reviewer), the send-back comment is still asked for in the web, and the
people on the task get the usual status-change notice. Same in the task
panel, the review buttons on My Tasks, the status menus, the Telegram
«Send back» button, `stages.json` and the MCP `move_work_task` description.
Moves already in history are left as they were.

### Fixed — the bot-guide no longer decides who it is talking to (T-41)

Asked «What am I responsible for?», the guide used to look the person up by their
account and answer with their position's tasks — the most serious failure of
the acceptance run. The engine's runtime note named the asker and sent the
model to `graph_whoami`, against the Brain's own rule (§7.2). Now the note
carries only the date and the rule: the guide does not know who is talking and
does not work it out — not from the account, not from earlier questions, not
from «I'm a marketer» — and answers «I don't know who you are. Name a position and I'll give
its slice.» A position's or a person's tasks are given when the question
names them. `graph_whoami` stays an MCP tool for external agents but is out of
the guide's view; the account still authorises every tool call.

### Added — «1C audit»: the owner drops an object from the queue; only data-holding types are queued

An object put in the queue by mistake (a document journal instead of the
document) can now be dropped by the owner on its card, with a reason: status
`dropped`, its reports, checks and runs kept. The agent is no longer sent to
it (`NextStep`), MCP `audit_queue` does not list it, it takes no report, and
`audit_enqueue` of the same `Type.Name` answers that it is dropped
(`meta.dropped`) instead of bringing it back. The web lists dropped objects
apart, below the queue and folded; «Put back in the queue» puts one back in the
status it was dropped from. New objects — from the web, REST or the agent —
are refused with 400 unless their type holds data: `Document`, `Catalog`,
`InformationRegister`, `AccumulationRegister`, `ChartOfCharacteristicTypes`,
`BusinessProcess`, `Task`, `DataProcessor` (rule 6 of the `/audit` skill).

### Added — the matrix_editor grant: the responsibility matrix without admin rights

An admin switches «Responsibility matrix editor» on a person's card, and
that person imports the process catalog and responsibility matrix sheets
(`replace` mode included) and edits both on `/responsibility` without being a
system admin. Server-side it is `httpx.RequireMatrixEditor` over every
`/responsibility/{catalog,matrix}` write and import (admins pass as before,
everyone else 403); the grant is `users.matrix_editor`, carried in the token
as `me`, and shows as a column on the admin access screen. The document
portal's import and admin writes stay admin-only.

### Added — «1C audit»: the 1C audit agent's section

A new restricted section `onec_audit` (`/onec-audit`, under Processes) where
an autonomous agent audits 1C configuration objects and the owner decides.
The queue puts objects waiting for a decision on top and says what the agent
does next; an object's card shows a report per stage (0 make-up, 1 intent,
2 fact, 3 failures, 4 plan, 6 conclusions) with every version kept, the
plan of checks with approve / reject / priority / comment, the verdicts
(logic error, user error, intent vs practice, dead code, undetermined), the
acceptance of the conclusions (accept, or return with a comment) and the
run journal with tokens and cost.

The agent works through the MCP `audit_*` tools (`audit_queue`,
`audit_get_object`, `audit_write_report`, `audit_propose_checks`,
`audit_set_verdict`, `audit_enqueue`, `audit_log_run`), offered only to whom
the section's rule admits and replayed through the REST routes as the
caller. Records hold only UUID references (`Type.Name:UUID`, `User:UUID`):
the web names them through onec-mcp's REST resolver
(`onec_audit.resolver_url` / `resolver_key`) with a cache, shows the UUID
without one, and MCP answers never carry names or emails. Reports render as
Markdown without HTML (`<ds-markdown>`). A plan to approve and conclusions
to accept reach the people the rule names in the inbox and in Telegram.

### Changed — Everyone on a task edits it, every change is logged, and analytics shows how tasks change

A task is now edited by everyone on it but the watchers — its doers, its
author, its reviewer — and by the chief or team lead over its unit **or over
the unit of anyone doing it**, up to and including review. A closed or
archived task is the record: only an admin edits it — the doers included. Watchers read and comment; restricted tasks are
unchanged; a doer still can't take the reviewer off their own work. The web,
the Telegram menu and MCP `update_work_task` follow the same gate
(`auth.CanEditTask`).

Every change of the title, description, why, success criteria, priority,
start date, tags, project, unit and linked BP now lands in the task's
`fieldChanges[]` (texts cut at 500 characters), and every row of it, the
deadline log and the people log carries the task's status at the time and
the editor's role. Older deadline and people rows got their status from the
task's history at boot.

The task card always shows «Current deadline» and «Original deadline»
(unchanged, or how many times it moved) — on the web, in the Telegram card
and in `get_work_task` (`meta.originalDeadline`). The Activity feed reads as a
log: grouped by day, the time in its own column, «who — what they did» in
plain words, the status at the time as a small tag, field changes included.

Analytics gains «Task changes» (`GET /analytics/task-changes`): over a period,
narrowed to a unit, a project or a person — the share of tasks changed, the
changes by field, by status, by who and in which role, deadline moves against
the first commitment (count, average shift, share of tasks moved, tasks moved
twice or more), the weeks, and the changed tasks to open (T76e2c4da).

### Fixed — A piece of a task id found on the board no longer vanishes

Typing part of a task id («eb39») into the Work search found the card in the
browser and lost it when the server's answer came back, once the tasks
outnumbered the loaded window: the server matched only the start of an id,
from six hex digits. The search now matches four or more hex digits (dashes
allowed, the leading T optional) anywhere in the id, on the server and in the
browser alike; shorter runs are words. Task references in links and
`/tasks/resolve` still mean the start of an id (T50646a35).

### Added — Word documents attach to tasks, comments and projects and open in the viewer

A `.docx` now uploads like a workbook — on the web and through MCP
`attach_file` — recognised by the parts inside the zip, not by its name. It
opens in the file viewer with its headings, paragraphs, lists, tables and
pictures, read on the server by the wiki importer's reader
(`GET /files/{id}/document`, 25 MiB like `/sheets`). A Word document with
macros (`.docm`), the old binary `.doc`, `.xlsb` and any other zip stay
refused with 415 (T0b9a96c1).

### Changed — A running timer is harder to miss, and long entries stand out in the reports

A running timer leads the browser tab's title («1:45 · OpsCore»), marks
«My tasks» in the phone's bottom bar, and the pill turns to a warning after
2 hours and an alarm after 8. In the profile's «Time», the team report and MCP
`time_report`, entries cut to the cap, stopped at the end of the day or longer
than 10 hours are marked, and the tasks and people that hold them are flagged
(T2ae325f9).

### Changed — The stopwatch stops at the end of the working day and never records more than 10 hours

A clock started during the working day stops at its end (18:00 by default):
the entry ends then, is marked as stopped automatically, and its owner is
told in OpsCore and Telegram to add any further time by hand. A clock started
after hours or on a day off keeps running. No timer entry records more than
`time_report.timer_cap_hours` (10 by default): a longer span is cut to it,
marked, and the stop warns that less was recorded. Such entries are marked in
the task's time log (T3f6deb09).

### Changed — A chief or team lead reassigns the unit's work up to review, and every change is logged

Once a task is accepted, the chief or a team lead over its unit changes its
assignees, reviewer and watchers in any status up to and including review;
the assignees, the author and the project's leads still can't change who
does it, and a person put on accepted work is not asked to accept it. A
closed or archived task keeps its people — only an admin changes them. Every
change of the people on a task — who, when, which list, who was added and
taken off — is logged on the task, shown in the Activity feed and in MCP
`get_work_task`, and the people added or removed are told in the inbox and
Telegram (T877e8b17).

### Changed — An agent may send its task for acceptance

An AI agent's account still releases a task it filed straight to
`awaiting_start`, but may now ask for `awaiting_acceptance` explicitly when
someone besides it is named. The support bot files 1C tasks with no clear
doer on a team lead, who can then hand them to the right person before
acceptance locks who does the work (Tf1e53b5c).

### Added — Tasks: a chief returns accepted work to preparation

The chief over a task's unit (or an admin) can take a task from awaiting
start, in progress or blocked back to draft, or to acceptance for a new
round, with a reason. The responsible and the author are told why; open
parts and dependent tasks are left alone and noted in a comment. Team
leads, the responsible, the author and project leads can't; nor can anyone
but an admin on a restricted task or in a closed project. In the web it is
"Return to preparation" in the status menu, in MCP `move_work_task`.

### Added — Payment requests: the document fills the form, the author confirms

A photo or PDF attached to a request is read on its own; what it gives goes
into empty fields only, and every read value stands next to the form with
how it was read and whether the form agrees. The payee is looked up in 1C by
finance's cases: one counterparty by code and IBAN is taken with its account,
a new IBAN becomes a new account, anything else becomes a new supplier where
the conflict, the candidates or nothing found is shown; a cost article is
never taken for the payee. A request filled from a document is sent only
with the amount, IBAN and payee code ticked as checked against it, and a
recipient finance must decide (case 4) is refused by the server too, not
only by the form (T709715ce).

### Added — Payment requests: a document already in a request

The form takes the supplier document's number and date (and the payee's
code where 1C gives none) and warns when an earlier draft or a mirrored
request's basis carried the same document — same payee code, number without
spaces or case, and date — linking the ones the author may open and only
counting the rest (`GET /payment-request-form/duplicates`). The 1C push may
now send the recipient's ref and code (`Получатель_Key`, `ПолучательКод`)
(Tc0484890).

### Added — Payment requests: reading the supplier's document

`POST /payment-request-drafts/{id}/parse` reads the payment details off the
draft's attached invoice for the form: the NBU payment QR code first, then
the PDF's own text, and only for what is still missing Claude Sonnet 5.5 over
the PDF or the photos (metered in the AI statistics as `payment_parse`).
Every value says how it was read and what its checksum says; nothing is
written to the draft or to 1C. A signed `.p7s` is unpacked first and can now
be attached. `internal/ai` takes pictures and PDFs with a request
(T1705676a).

### Added — Marketing: ad packages, extras beyond the plan, moves between months, flags

«+ Add to plan» on «Plan / fact» opens the pult's form: how many ads
(«at least 1» or exactly 2–10), the price of them all, the views of one, the
window «from / to» and the brand page — one call makes the package and divides
the price. An ad beyond the plan («+ Extra ad» in the ad's card)
waits for ✓ / ✕ on its row and moves the price only by the decision — over
every live ad of the package, other pending ones included, as the pult does;
cancelling an ad of a package moves no price; the
first ad shows «more came out than planned». An ad whose plan moves into
another month (or that comes out in one) is counted there and stays in the
old month as a grey row outside its sums. The date carries the pult's «!»
for a post that is late and for the wrong brand page, with «Resolved». The
transfer now reads «Plan from», «Moved from», «Brand page» and
«Checked off» (Tb0506767).

### Added — Marketing: «Use» and merging blogger cards

The blogger card's delivery details read the pasted message into the cells
with the pult's own rules — the same message gives the same cells — in the
browser, so the address reaches the server only inside the sealed block
(Enter or «Use»). Renaming a card onto a handle another card holds
asks «Merge?» as the pult does and folds it in: its ads and parcels, promo
code, delivery details and old handle move to the other card, and the card
itself is archived pointing there. Two different promo codes are refused
rather than one being dropped (Tecfab938).

### Added — the time report counts time in progress by itself

Beside the time people log, «Time» in the profile, the team report, both
.xlsx lists and MCP `time_report` now carry «In progress (auto)»: how long the
task was in progress, read from its status history — blocked and waiting
for review don't count — within working hours (Monday–Friday 9:00–18:00,
`time_report` in the config), less the time it was deferred («Defer
until…»). A person's working minute is shared between their tasks in progress
at once, so their total never runs past the working day. It goes to the
task's current responsible (T900575f3).

### Added — time report: one's own, a person's, the team's, with Excel

The time logged on tasks (timer or by hand) is now summed over a period:
this month by default, last month, this week or any dates, shown in the
heading. «My space» has a «Time» section — the total, a line per project
(a press narrows the tasks to it), a line per task opening to its entries
(date, time, source, comment) and to the task itself. «Team» has the same
for a chief or team lead over their people: the team total, a row per
person — nobody left out for logging nothing — opening to that person's
tasks and entries. Each list downloads as .xlsx with the period in the
file name: minutes and hours as numbers, days as dates. A person's report
is open to them, the one they answer to and admins (403 otherwise); a task
the reader can't open counts but shows as «Restricted tasks». Closed and
archived tasks count; an entry belongs to the day it started, in OpsCore
time. The MCP connector gets `time_report` with the same rights
(T7da97d9f).

### Changed — figures in Marketing tables are set in Fira

Prices, views, ER and dates in the section's tables use the app's Fira Sans,
narrower than Montserrat; labels and text stay Montserrat.

### Changed — Marketing cards open in the pult's side drawer

A click on an ad in «Who runs the ads / report» or on a blogger in the list
opens its card in a panel on the right over a dimmed page, as the pult does —
the table no longer moves under it. Closed by the circle, the shade or Esc
(Tc67db046).

### Fixed — saving a blogger's card

The card sent the whole stored blogger, which the server refuses field by
field (400 `invalid_json`), so an existing blogger could not be edited. It now
sends the fields of the form, numbers as numbers, and a refusal shows.

### Changed — the transfer keeps the pult's dates

The pult's export (v226) carries when a blogger and an ad were added
(«Added»), the day the follower count was taken and the day the delivery
details last changed; the transfer writes them instead of its own time. A
month's bloggers without a figure yet now stand in the pult's order
(Ta187cbf4).

### Changed — «Who runs the ads / report» is the pult's table

The Marketing plan/fact table now has the pult's nineteen columns in its
order: the blogger's number within the country, the country badge, the plan
window, «reel ↗», ad and total price, fact views with their share of the
expected, the stage as a coloured select, «Waiting for content», the content mark,
the score pill, «Share content», the promo code, sales and paid — edited in
the row, with the «Total» row under it computed by the server. A row click
opens the ad's card under it for the date, link, 14th-day fact and ER
snapshot (Ta187cbf4).

### Changed — the AI page switches like the rest of Administration

The AI assistant and the bot-guide show their state the way every other admin
page does — a status mark and a word — with one button beside it, «Turn on»
or «Turn off». Switching the AI assistant on waits for a key: the button says
so instead of failing. The Anthropic key's state is a row of the same table.

### Fixed — the Integrations links of the admin sub-menu

1C, Telegram, Mail and MCP in the Administration sub-menu opened Today: the
nested path was escaped into one segment no route matched. They open their
pages now, and the command palette reaches them too.

### Added — the administration change journal

«Change journal» lists every change an admin made through the API, newest first:
who, when, what (named — a user changed, a section rule, a new 1C key, an
import), on what (the person or the section by name) and what was sent, keys
and passwords masked. Filters by area and by admin, search, older pages on
demand. The server records it with one middleware on the admin routes, so a
new admin action is journaled from the day it ships; entries are kept a year
(`admin_audit`, `GET /admin/audit`).

### Changed — Telegram's mentions and quiet hours are set in the portal

On the Telegram page an admin switches the copy of @-mentions into Telegram and
sets the quiet hours; the change applies from the next event, no deploy. What
the server configuration says stays the default: the page shows when the
settings depart from it, and one button returns to it. The bot token stays in
the configuration.

### Changed — MCP tool groups are switched in the portal

On the MCP page an admin switches the agent's tool groups — work tasks
(reading, changing), materials (reading, changing), knowledge-graph writes;
the next request of a connected agent sees the change. A write group goes on
only with its reading group. The configuration stays the default, with a
button back to it; the endpoint itself is still switched in the
configuration.

### Changed — outgoing mail is set up in the portal

On the Mail page an admin switches mail on and off, sets the sender, its name
and the reply-to address, and gives a new Brevo key — write-only: the page
shows where the key comes from, never the key. A test message to oneself
checks the whole chain. Changes apply to the next message, no deploy; the
server configuration stays the default, with a button back to it.

### Changed — Administration is one menu entry with its own sub-menu

The sidebar's Administration group is one entry now, «Administration»
(`/admin`), and its pages — users, access, integrations, AI, logs — are its own
sub-menu: a column beside the page on a wide screen, a strip above it on a
narrow one. The old addresses (`/users`, `/sections`, `/integrations`, `/ai`,
`/logs`) open the same pages. The bot-guide's settings moved from Integrations
to the AI page, which runs it; the bot-guide's own screen moved to Processes,
next to the knowledge graph.

Administration opens on «System status»: a tile per part of the installation —
1C feed, Telegram bot, AI, bot-guide, mail, MCP, log errors, accounts — each
with its state, its number and a few facts, and below them the list of what
needs a look, failures first. Every tile leads to where the thing is changed.
The Telegram bot now records what the Bot API answers (last poll, last error,
failures in a day), served with the mail and MCP settings by
`GET /admin/system`.

«Sections» became «Access», two views of one answer. By rule: a table of the
restricted sections, the admin role and the graph and wiki editor rights —
who gets in under each, how many people that is right now, who changed it
last — with the rule edited in a dialog that also holds its journal. By
person: everyone who can sign in against every column, each cell marking how
they came by it (the rule, a unit, a role, the 1C role, a chief's post, an
approver, a right on the card). The matrix is computed by the same checks the
server enforces (`GET /admin/access`), so it can't show access the server
refuses.

Integrations are four pages under one caption: 1C (the feed per entity,
structure problems, the welcome mail and the push key, recent runs — dense
tables instead of tiles), Telegram (is the bot receiving, its last error and
failures, the quiet hours and mention settings, and every person's link —
linked, paused or not — with pause and unlink in the row), Mail (on or off,
provider, sender) and MCP (the connector address, which tool groups are on,
and every OAuth client that has registered, `GET /admin/oauth-clients`).

Users is one dense table: post and department, the platform role, the
account's state (and whether the password must still be changed), the 1C
link, Telegram, the rights switched on the card and when the person last used
the portal — sortable, with one filter for the questions an admin comes with:
admins, agents, no 1C link, must change the password, no Telegram, not seen
for 30 days, no login, departed. The last activity is stamped on every sign-in
and token refresh (`users.last_seen_at`) and shown to admins only. A person's
card opens its access section with what they can open right now, every source
counted, and a link to their row of the access matrix.

Administration reads denser: the whole section is set in Fira Sans instead of
Montserrat — text, headings and figures — and every number is tabular, so
columns of figures line up. The rest of the portal keeps the brand font.

### Added — who reads a wiki document, and who sees it

A document's access has the levels a task has: the whole company, chiefs, a
department, or chosen people — plus a project for project materials. Outside
projects its author always reads it. Whoever edits a document sees «Who has
access» on its page and in both editors: everyone who reads it and who edits
it, recomputed as the choice changes. A wiki section gets a default access in
its settings: a new document filed there starts with it, the author may change
it, and documents already in the section stay as they are.

### Added — wiki sections that their editors keep

The wiki's shelves are sections now (`wiki_rubrics`): a section and its
subsections, each with an owner. An admin gives the «Wiki editor» right on
a person's card (Users); with it a chief creates sections and subsections,
renames, sorts and deletes them (an empty one only) and writes Markdown
documents in them — only their own. Everything else in the wiki they read.
Admins keep editing everything. Server-side, outside projects a document is
edited and deleted by its author and admins only: a unit's chief no longer
edits a document of their unit they did not write. Project materials keep
their rules. The free-text rubrics are turned into admin-owned sections by
`cmd/migrate -migrate-wiki-rubrics` (idempotent, with `-dry-run`).

### Fixed — the Marketing year view shows every ad of the year

«Plan / fact» for a whole year listed at most 500 ads, and 2026 has passed
that: one ad was missing from the year's list and its totals. A month or a
year is now read whole.

### Added — Marketing ads: the pult's stages and its ER snapshot

«Plan / fact» has the pult's seven stages in its order — «Agreed», «Brief
sent» and «Shipped» between plan and publication — and the transfer
reads them from the export's «Stage (pult)» instead of folding them into
«plan» (Tc5c6ad6e). An ad whose 14th day has no likes or comments takes its
ER from the pult's «snapshot for ER only», typed in on the screen or moved in
from the export's «ER snapshot» columns; the country's average engagement takes
it the same way, so the score matches the pult's (T0165df73).

### Fixed — a task that left «Blocked» no longer keeps its reason

Moving a task out of blocked — one at a time or in bulk — clears what blocked
it; before, the old reason stayed on the task and kept showing to agents over
MCP long after the block was over (T35b36489).

### Fixed — the Telegram bot's token stays out of the logs, a dead connection is dropped

A failed Bot API call logged its full URL, token included, to the journal; the
token is now masked in every error the client returns and in the library's own
lines, which go through the app's log instead of stderr. The client pings an
idle HTTP/2 connection, so a dead one is dropped within ~40 s instead of
stalling getUpdates for half an hour (T2b105b63, T056a9b88).

### Changed — an agent's task goes to work without acceptance

A task an AI agent's account (hermes-ops, hermes-support, hermes-assistant)
files on someone else is released straight to «Awaiting start»: a bot never
answered a task returned from acceptance, so the returned draft just hung. A
person's task — in the web, in Telegram or over MCP — still goes through
acceptance as before (T1b7cb1a4).

### Added — a whole year in the Marketing «Period»

«Year 2026» in the period list is now a choice, as in the pult, not just a
heading over the months: the goals add the months' plans up and divide the
year's budget by its views rather than average twelve prices, the ads table
shows every ad of the year read only (no inputs, no «Add»), and the
dynamics show that year's months. Each ad is still graded against its own
month (Tb04ee219).

### Fixed — an ad's score no longer counts uncounted likes as zero

An ad whose likes and comments were never counted got an engagement of 0 and
no points for it, and its zero pulled its country's average engagement down —
so the other ads of that country looked better than they were. Compared with
the MVP on September–October 2026, the score differed in 51 ads out of 101 for
this reason alone. The fact now records whether reactions were counted: the
transfer sets it when the row has a likes or comments cell (a zero included,
as in the MVP), a manual entry when the field is filled. An uncounted ad has
no engagement and is scored on price and content. Separately, with "all
countries" picked, the screen measured every ad against all countries at once
and had no goal for the verdict; every ad is now graded against its own
country and month, whatever the filter (T35b36489).

### Fixed — the MVP transfer keeps a package of reels apart

The ads transfer recognised an ad by blogger, month and date, so a package of
two to ten reels agreed for one day — and ads with the MVP's default date —
collapsed into one: the real export made 553 ads out of 635, and a second run
was not idempotent (the merged rows kept overwriting each other). The MVP's
export now carries the integration id and the transfer matches by it, adopting
an ad already moved without one. The ads file also brings the promo-code sales
and gross profit, the countries file the focus flag (T5c9a0055).

### Fixed — an open task panel no longer falls back to the loading skeleton

A panel opened on a task outside the list window (a closed or restricted task
opened by link) went blank a while later and stayed on the skeleton. The
server closes a socket when the token it opened with expires (4001, every
access TTL, so soon after a page load on an old token); the client reconnects
and reloads the task list, and that reload replaced the list whole, dropping
the task the panel had read on its own. The panel had already asked for that
id once and never asked again. Now a task read on its own stays in the store
across reloads and is read again in the background (a 404 drops it), and the
panel asks again for a task it was showing once it goes missing (T8902ff66).

### Fixed — a payment request sent from the form opens at once

«Open request» right after a successful send answered «The request is not available»
until 1C's next exchange pushed the request (on 2026-11-17: sent 15:21:28,
404 at 15:21:44, pushed 15:22:12). When 1C accepts a draft — the author's
Send or a queued retry — OpsCore now writes the request into its mirror
itself: 1C's ref, number, date and status, and from the draft the applicant,
the author's unit (taken at Send), amount, firm, recipient and purpose, so
the author and the chiefs over that unit see it as they will see 1C's row.
The row is provisional: it is written only if the mirror has no row with that
ref, the read-back to 1C leaves it out, and 1C's push replaces it whole
without a status notification. Approver, currency and payment details come
with the push.

### Fixed — payment request form: Save and Send stay in reach on a phone

The form ended with its buttons in the flow under the card, and on the owner's
iPhone (PWA) the end of the page stopped with them under the bottom tab bar —
only the top edge of «Save draft» showed. Save and Send are now a
sticky bar, as in the wiki and material editors: on a phone it holds just
above the FAB (bottom nav, safe area and FAB accounted for through the
shell's `--main-pad-bottom`), on desktop at the bottom edge, ending before
the FAB. Delete stays in the flow under the card, out of the bar.

### Fixed — payment requests: the period filter reads on an iPhone

The «Payment requests» date filter was two native date inputs: on iOS Safari
an empty one is a blank box, so the row showed two unlabelled boxes and a
dash, and the second box wrapped onto a line of its own. Each date is now a
field of ours — a calendar icon and «Date from» / «Date to» until set, the date
in the app's language after — with the native input invisible over it, so a
tap still opens the system picker. The pair and the dash stay on one line,
full width on a phone. The «to» date can't be set before «from» and back.

### Security — the realtime socket no longer reads a token from the URL

`/api/v1/ws` takes the token only from the `opscore.jwt` subprotocol. The
`?token=` query string, kept since 2026-11-05 for cached clients, put a live
access token into the Apache access log; by 2026-11-16 it came from two or
three stale clients a day. Such a client now gets 401 on the socket — live
updates stop until it reloads and picks up the current build; sign-in and the
REST API are unaffected.

### Added — Marketing: the period picker and the dynamics block as the pult has them

«Plan / fact» picks its period from the pult's list: months that have an ad
or a plan from 2025 on, plus every month up to the end of 2027, newest first
and grouped by year under a bold heading, the current month marked. The past
months come from `GET /influence/ads/months`. A year heading only groups for
now — the pult's year-as-a-sum view is a separate task.

The «Dynamics» block is no longer a stub: one country — the filter's, or with
every country shown, picked by pills and remembered — and its published ads
by month over the twelve months ending at the chosen one, with the pult's five
rows and a total. The server computes it (`GET /influence/ads/dynamics`); a
click on a month opens it.

`ds-select` options can be `heading`: a group title the user cannot pick, that
the arrows step over and typing hides.

### Changed — the AI hourly limit is an admin setting

The cap on AI requests per person per hour (30 until now, fixed in code) is
set on the admin AI screen, 1–1000, and applies from the next request. It
covers every AI feature, the bot-guide included — a full test-suite run is 41
questions and used to stop at the thirtieth.

### Changed — the bot-guide test suite is imported, paged and sorted

The `/guide` test suite no longer ships as a static file: a graph editor
imports the architect's edition (xlsx as he sends it, csv or json) and each
test is upserted by its id — tests missing from the file stay, verdicts are
kept. A withdrawn test (T-20 in v1.10) stays visible, marked "retired", and
drops out of the score. The list is ordered by key (T-2 before T-10) and
paged by ten, with a pager above and below; the CSV export carries the test
columns beside the run, in the same order, and imports back.

### Added — project materials in the UI

A project's card lists its materials — the briefs, specs and mock-ups it is
built from — and whoever edits the project writes a new one in Markdown, binds
a document that already exists (one they created or already edit), or unbinds
one; admins also import one through the wizard, which then files it under the
project. `/projects/materials` lists every material across projects, filtered
by project, category and a search, behind a Projects | Materials switch in the
section's header. A document's page names the projects it serves and offers
"Copy link" and "Copy as Markdown"; a project editor edits a material there as
Markdown with a preview. The preview is the server's own parse, through the new
`POST /documents/markdown-preview`, open to everyone signed in —
`parse-preview` stays the admins'.

### Changed — a document is edited on a page of its own

Editing a document moved off the import screen to `/wiki/doc/:id/edit`, and
back from it — saving or cancelling — lands where the editor was opened from
(the document, the catalog), not on the import list. The sections run one
under another across the page, each field as tall as its text, with no list
scrolling inside the page; a section can be added before any other or at the
end, and headings of a third level, code (with its language) and the rest of
the text types are among those offered. Preview is a mode of its own showing
the draft as a reader will see it, unsaved changes included. Cancelling with
changes asks first. `/wiki/import?edit=<id>` still opens the new page. Editing
a checklist's lines no longer leaves its ticks out of step with its items,
which the server refused.

### Added — the task list answers every Work filter itself

`GET /tasks` takes the filters the Work views used to apply only to the
newest thousand tasks they had loaded: `status` and `priority` as comma lists,
`open=1`, `lens=team` (the dashboard's "My team"), `deadline_from` /
`deadline_to` (the span overlaps the window) and `project=any`. `search` now
also matches the process, the responsible's name and address, the owner and
the unit's name, as the browser did. Unknown statuses, priorities and dates
answer 400 instead of an empty list.

### Fixed — a bracket in the task search broke the list

The search reached Mongo as a pattern, so `(` or `[` answered 500 and a crafted
pattern could slow the query. It is literal text now — and the MCP
`list_work_tasks` tool, which escaped it on its own, no longer escapes it twice.

### Added — the wiki searches what documents say

A search on /wiki from three characters also looks inside the documents with
content in OpsCore — imported and pasted documents, project materials, the
matrix regulations — not only at their titles and summaries. What their text
matches is listed under what the titles match, each row with the passage that
matched and the words marked; the search stays in the address. Behind it is
`GET /documents/search?q=`: an in-memory index over the documents' sections,
rebuilt on every document write, matching every word as a substring after the
same normalisation as the wiki's own search (case, apostrophes, the letter yo) — Mongo's
`$text` has no Ukrainian stemming. Every hit goes through the caller's read
rule on the document's access as stored at that moment, so a closed document
never comes back, nor a word of it in a snippet.

### Fixed — a document closed to its department stayed in the knowledge graph

Closing an open document (to its department, its projects or a restricted
section) left it in the knowledge-graph index — the /graph screens, the MCP
graph tools and the bot-guide — until the next five-minute rebuild. A closed
document's events reach only its readers, through the hub's scoped broadcast,
and the tee that marks the graph indexes for a rebuild listened to the
unscoped one alone. It now listens to both.

### Changed — the wiki is a catalog

/wiki was a grid of tiles, one per document, and with two hundred and more of
them nothing could be found. It is now a card index: a search over titles,
aliases, summaries and rubrics, and every document on a rubric shelf — the
rubric set by hand, else the section of the training-materials register, else
a shelf named after its type (regulations, instructions, process flows, forms
and trackers). The handbook articles are one more shelf. Language and version
variants of one document (UA / ENG / PL, v1 / v2) fold into one row with a
chip per variant. From 1024px the rubrics stand beside the list; on a phone
they are the first screen and a rubric opens its list. Type, source and «only
with content in OpsCore» sit in the filter sheet; search, shelf and filters
are in the address. «My space» lists the caller's department documents and
project materials. The document editor takes a rubric, with the existing ones
offered; `<ds-input>` gained `suggestions` for that.

### Changed — documents of a department or a project are closed to their scope

A portal document now says who reads it (`access`): the whole company (every
document so far, and every document the knowledge graph knows), its owner
department (`ownerUnitId` — that department and its heads), or the people of
its projects (an open project's circle and its unit's department; a closed
project's circle alone). A project material created by a non-admin — through
the API or the MCP material tools — is closed to its projects from now on;
citing a company document in a project closes nothing. Whoever heads or leads
the owner unit edits the document. Closed documents stay out of the list, the
reader (404), the images, the realtime events, the knowledge graph and MCP.
The wizard's editor sets the owner unit and who reads the document, and the
wiki and the reader mark a closed document with its department or «Project».

### Fixed — Work's filters showed only part of the matching tasks

Work loads the newest 1000 tasks and filters them in the browser, so for
anyone who sees more than that (admins, root heads) picking an employee — or a
tag, unit or project — showed only the recent matches. Once the list comes back
full, the board, list and timeline now also ask `GET /tasks` with the picked
filters and add what the window missed, the way search already did. `GET
/tasks` takes `tag`, `unit` and the new `done_by` / `project` as comma lists,
plus `zone=1` for the caller's own units.

### Changed — Work remembers the search

The search box on the board and the list is kept with the filter picks: it
survives leaving Work and coming back, a reload and a switch between views.
A `?q=` link still sets it; switching views drops `q` from the address so a
search since edited isn't replaced by the link's. A newly saved view always
carries its search (empty too), so opening it sets the box rather than keeping
what is typed. Resetting the filters leaves the search alone, as it is on screen.

### Changed — import wizard: paste or upload without a link

The document import page (`/wiki/import`) has «Paste text» and
«Upload a file» next to «Add document». A document that lives nowhere
else — a review report, a note written for OpsCore — no longer needs a link to
start from; before, paste and upload opened only from a link's row or after a
link failed to fetch. Such a document is saved without a source.

### Added — MCP tools for project materials

An agent connected over MCP reads a project's materials before working on its
tasks and keeps them itself: `list_materials` (by project, `none` for unbound,
category, title search) and `get_material` (the card plus the content as
Markdown, paged) behind `mcp.materials`; `create_material`, `update_material`
(Markdown replaces the content) and `link_material` (bind / `unlink`) behind
`mcp.materials_write`. Every call is replayed through the `/documents` handlers
as the caller, so the rights are the UI's — a review report stays closed to its
section. `list_projects` rows and `get_work_task` show how many materials a
project has. Both flags are off by default (CI vars `MCP_MATERIALS`,
`MCP_MATERIALS_WRITE`); the bot-guide is not given these tools.

### Changed — the knowledge graph and the bot-guide are closed while in testing

`/graph`, `/graph/import`, `/guide` and Telegram `/guide` are now a restricted
section, «Knowledge graph and bot-guide» (`knowledge_graph`), on the admin screen
«Sections». System admins enter it by role; anyone else only when the rule
names them or their unit. Importing and editing the graph still also take the
graph editor grant on the user card. The MCP graph tools are unchanged.

### Added — graph import remembers matches, lists Sheets duplicates and empty subprocesses

- **Remembered matches.** The position and worker matches picked in one
  import are saved (`graph_meta.corrections`) and offered by the next
  preview, preset and changeable; clearing one forgets it. Before the first
  saved pick, a text the portal's own rows link to one position or person
  is reused the same way — the 12.11.2026 picks need not be made again.
- **Duplicates from Sheets.** The preview lists Sheets rows that repeat a
  graph task under another or no subprocess; checked rows are deleted on
  commit and their links move to the graph task.
- **Empty subprocesses.** Subprocesses under the build's processes with no
  task are listed; those the build does not place there itself can be
  detached on commit.
### Added — the review screen

Review reports from the 1C configuration repository have a screen of their own, «Reviews» (`/review`),
open to the review section only (the admin's rule on «Sections»; the report
documents were already closed to it). The list shows each report with its
projects, date and findings counted by severity; a report opens with a table of
contents over its headings and findings beside the text (folded on a phone),
1C listings highlighted. Every heading and finding has an address
(`/review/<id>#f-2-1`), derived from the finding's number or the heading's
text, so a link survives the report being uploaded again. Under each finding
are the tasks that point at it and a button that files a new one through the
quick-create overlay with the finding's title, the report's project and the
link — not the finding's text, since the report is IT's and the task may be
read wider. API: `GET /reviews`, `GET /reviews/:id` (document + outline),
`GET /tasks?wiki_doc=<id>`; a task's `wikiLinks` takes `doc:<id>#<anchor>`.
A link with an anchor opens the review screen from the task panel.

The Markdown parser now splits a paragraph that opens with a bold line
followed by a line break into the bold title and the body — a finding written
as `**2.1. Title**` and its text on the next lines used to come out as one
plain paragraph. Stored documents don't change until they are written again.

### Added — documents in and out as Markdown, `code` sections

A document's content can now be written and read as one Markdown text:
`POST`/`PATCH /documents` take `markdown` instead of `sections`, and
`GET /documents/:id?format=markdown` gives it back. Section text is plain, so
the serializer (`documents.ToMarkdown`) escapes everything Markdown would read
as markup; Markdown → sections → Markdown → sections is stable for all the
parser produces, checked over the repository's own `docs/`. Two lists in a row
take different markers so they don't merge on the way back. A note card, a
headerless table and a Miro board have no exact Markdown form and come back as
a quote, a table with a header and a link.

A fence that names its language (` ```bsl `) is now a `code` section
`{ lang, text }` — meant for review reports with 1C listings. A bare fence
stays `example`, so documents already stored don't change. The parser also
stopped keeping backslash escapes in text (`\*` used to come through as `\*`).
The reader shows a `code` section monospaced, unwrapped, with its language
above it. BSL (`bsl`, `1c`) is highlighted — keywords in Russian and English,
strings and date literals, comments, numbers, `#` preprocessor lines and `&`
directives — by a small tokenizer of our own (`core/code-tokens.ts`, no new
dependency); other languages are shown plain. It lives outside `features/`
because its keyword list is Cyrillic, which the CI guard keeps out of UI code.

### Fixed — search on Work finds a task older than the loaded window

`GET /tasks` answers at most 1000 tasks (`maxListLimit`), newest first, and
every Work view filtered that array in the browser. With 1461 tasks visible
the window reached back twelve days, so a task from before it could not be
found by title or by id — only opened by its link. The board and the table now
ask the server (`GET /tasks?search=`, title + id prefix, already there) when
the list is capped and upsert the hits, after which the views' own wider match
(responsible, unit, process) applies to them like any other loaded task. The
query is debounced and each term is asked once per load.

### Added — 1C can read back the catalogue it pushed

`GET /integrations/onec/products` and `GET /integrations/onec/stock` answer
under the 1C key, next to the read-back of units, employees and assignments.
Only live rows come back, keyed as 1C pushed them (`Ref_Key`; `Товар_Key` +
`Склад_Key` for a stock row), which is what the driver's nightly full upload
needs: it retires in OpsCore every product its own selection no longer
contains. The 1C half was already written and was getting a 404 — the only
`GET /influence/products` is in the user group, behind a session, and a
machine key cannot reach it. With the module unconfigured both answer 503
rather than an empty list, which would read as "nothing is live" and retire
the whole catalogue.

### Changed — the Marketing section wears the pult's own skin, down to the values

The section already carried the MVP pult's colours; what it did not carry was
its scale, its layering and its type. Measured against a copy of the pult,
the gaps were closed:

- **One font.** `--font-compact`, `--font-compact-narrow` and `--font-mono` are
  pointed at `--font-sans` on the section's host, so Fira Sans Condensed and
  JetBrains Mono leave the section entirely — tables, chips, buttons, country
  codes, parcel numbers, promo codes, articles and waybills are all Montserrat,
  as the pult is one family throughout. Montserrat stays the agreed stand-in
  for Gilroy, so the pult's 300/800 weights read here as 400/700.
- **13px.** The section is set at the pult's base size, and its own rules are
  written in px — a rem measured the app's 16px root, not the pult.
- **Two levels, not one.** A block is a grey band (28px) with a white glass
  panel inside it, as in the pult, instead of a table dropped straight into a
  white card. The glass is back as well: a highlight gradient over 92% white
  with `blur(18px) saturate(170%)`, on the top bar, the tabs, the panels, the
  KPI tiles and the filter pills.
- **The pult's own geometry:** field 12, cell field 10, panel 20, band 28,
  buttons and chips round; the active tab fills grey *and* turns red, as it
  does there.
- **Brand red for «bad».** The three places that had borrowed the app's blocked
  status (`#9C2A2A`) — an ad that cost too much, a broken ER, stock below three
  weeks, a card's own errors — are the pult's `#A71F1F`.
- **Filters are pills with their name on them**, not bare selects in a row.
- **One table, not six.** The pult's table, KPI row, filter pills and text
  roles live on the section host as `.inf-*` classes; six screens that each
  carried a near-identical copy now carry only their own column widths.
- The block head takes the pult's proportions (mark inline with the name, 14px
  caps, a 12px line under it) and gains the right-hand slot the pult uses for
  «last updated» and sorting. Its icon is inline again: Tailwind's preflight
  had made every `img` a block, which stacked the mark above the name.
- **Empty states are the pult's**: a white panel with the sentence on the left
  and the way out under it, instead of a column centred on a 32px icon — which
  also takes six Material icons back out of the section's data.
- **A form is a white window.** The blogger card stood on the bare beige; it
  now sits in a panel where each section has its frame and beige title strip
  and the fields are grey with an edge, as a card in the pult is. Text that
  does stand on the beige is black, which is the pult's own rule.

Written down in `docs/INFLUENCE_PULT_DESIGN.md`: the reference, the palette,
the type scale, the geometry, the deviations taken on purpose and what is still
open.

### Added — deferring a task until a date, and it comes back by itself

A task can now be put off until a date instead of being left in place with a
comment saying when to look at it again: `POST /tasks/:id/snooze` takes
`until` and a note of what to come back and do, `DELETE` the same path picks
it back up. Who may defer is who may report progress (`auth.CanProgressTask`);
a closed or archived task is refused.

- A deferred task keeps its status, its deadline and its place in every list.
  What it loses is Today's nudges: it drops out of *Blocked* and *Ready to
  start* and is listed under a new **Deferred** bucket with its date. It stays
  in *Overdue*, *Due today* and the acceptance and review buckets — a snooze
  silences the nudges, never the commitments, and **it moves no deadline and
  stops no escalation**.
- `tasks.SnoozeSweeper` (every 5 min) brings it back: a `snooze_due` inbox row
  to the responsible plus whoever deferred it, carrying their note, and the
  task moves to a **Back from deferred** bucket at the top of Today, where it
  stays until a person answers it — picks it up, or puts it off again. A
  reminder that clears itself is a reminder that can be missed by not looking.
- In the task panel the properties card gains a **Deferred until** row with a
  picker (tomorrow / in 2 days / Monday / in a week / any date, plus the note),
  available in view mode because deferring is a move, not an edit. Every
  deferral, cancellation and wake-up is a row in the Activity feed, from the
  task's own `snooze_log[]` — `history[]` stays the record of status moves.
- MCP: `snooze_work_task` (one tool for both directions — a new `until`, or
  none to wake it), and `snoozedUntil` / `snoozeReason` / `snoozeDue` on
  `get_work_task` and the `list_work_tasks` rows, so an agent asked what to do
  next doesn't pick up work already put off until Friday.

### Fixed — the installed app on iOS: attachments upload, the screen stays put

- Attaching a photo from an iPhone failed with *could not process multipart
  message*. The service worker answers every request, and the ones it doesn't
  cache it re-issues from inside the worker — which WebKit cannot do for a
  `FormData` body. Multipart requests now carry `ngsw-bypass`, so the page's
  own fetch reaches the network untouched (`core/sw-bypass.interceptor.ts`).
- The screen rode up and the controls went with it — in the task window the
  header's status, edit and close were simply gone, with no way back. iOS
  zooms the page in whenever it focuses a field whose text is under 16px, and
  it never zooms back out: our fields are 13–14px, so every one of them did
  it. Fields are now lifted to 16px wherever the pointer is coarse; the
  pointer-fine layouts keep the smaller type.
- While the shell is on screen the document itself no longer scrolls (the
  shell scrolls inside `.shell__main` and its bars are fixed), and `op-root` /
  `op-shell` are block boxes rather than inline ones. Together they take away
  the few pixels of root scroll range that let the fixed top bar drift
  off-screen when the keyboard opened. The login and password screens sit
  outside the shell and keep their scroll.

Reproduced and checked on an installed PWA in the iOS Simulator (iPhone 17
Pro, iOS 26): attaching a photo to a comment now reaches the server, and
focusing the comment field leaves the panel at scale 1.

### Added — a task exports as a Markdown file

- The task panel's **more** menu, beside copy link and copy id, now has **Export to Markdown**: the task is saved as `<id>-<title>.md`.
- The file carries what the task says (description, why, success criteria), its properties (status, priority, deadline, start date, doers, reviewer, participants, unit, project, tags, blocked reason), its parts with their state, its attached file names, and links — to the task itself, to the task it is a part of and to what it depends on. The conversation (comments, check-ins, escalations, history) stays out: an export of it is a transcript, not a brief.
- Parts filed in a department the reader can't see are counted, not listed, the same way the panel states them.

### Changed — the brand font outside the web app

Emails, the OAuth sign-in page and the meeting-protocol PDF named Fira Sans,
which the web app left behind in the Montserrat switch. All three now name
Montserrat, and machine strings — the password in the welcome letter, the
Telegram verification code — name JetBrains Mono.

The PDF is the one surface where this is visible to everyone: it embeds the
TTF (`//go:embed`), so the protocol really renders Montserrat SemiBold
headings now. Mail clients and the sign-in page load no font file and fall
back to Arial / the system stack for a reader without Montserrat installed;
`docs/DESIGN_POLICY.md` §1.7 records why that is deliberate.

### Added — download all of a task's files

The task panel's Files section has a "Download all" action once a task
carries two or more files. It saves them as one zip named after the task,
built on the server by `GET /files/archive?scope=task&scopeRef=`. Files
attached to comments are not included.

### Added — bot-guide web dialog and test-suite run

`/guide` (admins only for now) asks the bot-guide from the browser — the
same engine, hourly AI limit, `ai_usage` metering and request registry as
the Telegram `/guide`. Two views:
- **Dialog**: free conversation, "New conversation" clears the server
  session;
- **Test suite**: the v1.7 tests plus two closed-data checks, each asked
  verbatim in a fresh dialog; the answer is judged PASS / FAIL with a
  comment, kept in `guide_test_results` and exported as CSV.

API: `POST /guide/ask`, `POST /guide/reset`, `GET /guide/test-results`,
`PUT /guide/test-results/{test}`. `/guide/ask` is exempt from the 30 s
request timeout; the guide's own timeout bounds it.

### Fixed — closed-data refusal text

The spec No. 6 §2 refusal lowercased its category byte-wise and cut the first
Cyrillic letter in half (the Ukrainian for «This data is closed (�…»). It now lowercases by rune.

### Changed — knowledge graph: focus mode, trail, readable map

Opening a node on `/graph` no longer swaps the map for a separate force
view. The node comes up in **focus mode**, a panel laid over the map. The
map stays mounted underneath, so going back lands at the same zoom and
position.

The neighbourhood is drawn as lists grouped by kind (processes, documents,
tasks, concepts, …), either side of the node:
- each group has a header with its count;
- a long group collapses into "+N more";
- each line keeps its link-class colour;
- hop-2 nodes hang under the neighbour they link to.

Labels can no longer overlap; this replaces the 60-spoke star.

A corner panel shows where you have been:
- an overview of the whole map, with the viewport frame and the focused
  nodes joined in order; clicking or dragging it moves the map;
- the trail of focused nodes, where any row is one click back.

Esc and browser Back step back one node at a time. `/graph` and
`/graph/:key` are now one route (`graphMatcher`), which keeps the screen
mounted.

The map itself:
- Links are drawn on demand. Only the hovered or selected node's links are
  drawn, and hovering dims everything not linked to it. `?links=all` in the
  filter sheet brings back the full set.
- Labels go first to what you are looking at, then to bubbles by size, then
  to the most-linked dots.
- **Path to…** draws the shortest route between two nodes and lists its
  steps. Pick the second node through search or on the map.

### Added — restricted sections, administered in one place

Closed sections of OpsCore (Review for IT, Marketing / influence, and the ones
to come) now share one access system instead of a flag per feature. A section
is declared in code; who may open it is an admin's rule on the new
**Administration → Sections** screen: org units (with everything beneath them)
plus individual people, with a journal of every change. Rules only grant, and
a system admin is not let in by the role — add yourself to enter, as with
payment requests. A change applies at once, without signing in again.
`GET /me/sections` drives the menu, `sectionGuard` the routes and
`sections.Require` the API. Payment requests are listed read-only for now:
their access still comes from the module and moves here in a separate step.

Portal documents can be closed to a section (`section`): a review report goes
to the Review section by default. Outside the section such a document is not
listed, opens as 404, its images are unreadable, its realtime events do not
arrive and it never reaches the knowledge graph or MCP. Project editors can now
also upload images to their project's documents.

### Added — project materials: documents bound to projects (API)

A portal document can now be a project's material: `projectIds` (one document
may serve several projects) and an optional `category` (`brief`, `spec`,
`instruction`, `plan`, `notes`, `review`, `other`). `GET /documents` filters by
`projectId`, `category` and `search`; `POST/DELETE /documents/:id/projects`
bind and unbind. A project's editor (its responsible, the chief over its
department) creates and edits documents of their own project and binds or
unbinds only projects they can edit; deleting is for admins or the author of a
document that serves only projects they edit. Deleting a project unbinds its
documents, they stay. Other writes (import, refresh, status, source) stay
admin-only. Restricting `review` materials to the IT department is the next
step of the materials work.

### Added — the knowledge graph as one map, clustered

`/graph` now opens on the whole graph instead of the stat tiles: every node,
grouped into clusters drawn as nested circles. Zoomed out, a cluster is a
bubble with its name and member count; zoom in (or click it) and it opens
into its sub-clusters and then its nodes. A cluster stays a bubble until its
members would have room to be told apart, so a subprocess of 600 tasks does
not spill hundreds of dots at fit. Links between what is visible are merged
into one line whose thickness is the number of links.

- Four groupings in the header: processes (macro → process → subprocess),
  the 1C org structure (unit chain above each position), directions
  (direction → catalog section), and «all links» — no clusters, every node
  laid out by its links.
- Detail switch: clusters / auto / all nodes («all nodes» opens every
  cluster at any zoom). Grouping, detail and hidden kinds are in the URL.
- Filters: node kinds, link classes, defects, hide unassigned.
- Search flies to the node on the map; a picked node offers its
  neighborhood (the existing `/graph/:key` view) or its card in place.
- `GET /graph/map?by=process|org|direction|none&defects=1` (docs/API.md):
  every node placed in one cluster, deterministic, ETag'd per index version.

### Fixed — graph import: same-named tasks keep their own rows

Two tasks of a graph.json build with the same process, subprocess and text
(five such pairs in the 03.11.2026 build) used to land on one matrix row:
one task had no row and the shared row's position flipped on every import.
Each task now claims its own row, preferring the one whose position matches.

### Fixed — MCP agents set up before the knowledge graph work again

The knowledge-graph rewrite had replaced the 14 original MCP graph tools'
logic and renamed their answer fields, which broke agents built on them.
The original tools are back exactly as they were — same names, inputs,
descriptions, answers and instructions — served by the restored original
engine. The knowledge graph moved to new tools: `graph_whoami`,
`graph_find`, `graph_stats`, `graph_process`, `graph_position`,
`graph_document`, `graph_coverage`, `graph_gaps`, `graph_direction`,
`graph_connectivity`, `graph_defects`, `graph_dependencies`,
`graph_search_tasks`, `graph_list_keys`, `graph_concept`. The bot-guide uses
those. `get_document_content` is registered again for everyone (it had
disappeared behind `mcp.document_content`), now gated by each document's
sensitivity card; the `mcp.document_content` switch is gone.

### Added — the knowledge graph (bot-guide package, 05.11.2026)

The company knowledge graph from the architect's `graph.json` (Contract
v1.3) now lives in the portal: processes, subprocesses, tasks, positions,
employees and documents are the portal's own records; document↔task links
with their class (describes / describes_media / tool / concerns / wrong),
document dependencies, concepts, training directions and the defects
registry are the new graph layer. `/graph` explores a node's neighborhood
(d3-force canvas) with a drawer for the card, links, defects and history;
`/graph/import` brings a build in as a reviewed diff (new / linked /
changed / conflicts with portal edits / missing) with the file's own
consistency check, and exports `graph.json` back. Editing needs the new
**graph editor** grant on the user card (admins always may).

The MCP endpoint now serves the 16 access methods of spec No. 4 v2.2 from the
graph index (`get_concept` is new; every document row carries its link
class, never filtered), accepts pipeline ids (`P005`, `R015`, `C363`), and
gains opt-in graph write tools (`mcp.graph_write`) and the gated live
document read (`mcp.document_content`, sensitivity `low` only). The Sheets
import keeps graph-owned fields, keeps graph-backed rows on `replace` and
refuses `wipe` while the graph addresses them.

The bot-guide «Brain» is live in the Telegram bot: `/guide` opens a
dialog that answers from the knowledge graph through the MCP toolset as
the asking user (closed data refused before the model, outages reported
instead of guessed), `/reset` and `/stop` leave it. Admins read the
request registry at `/guide/requests` and `/guide/stats`. The guide runs
on the AI assistant's Anthropic key (one key for the whole system, set on
the AI screen) and counts against its hourly limit and usage statistics;
its own switch, model (from the AI allow-list) and limits are set on the
admin Integrations screen and apply to the next question — no config, no
CI secret, no redeploy. The AI module moved to the Anthropic Go SDK v2,
the one SDK the codebase now uses.
The Brain instruction is editable on the same screen: CI still ships the
repository version to `/etc/conf/brain.md`, an edit in the portal
overrides it until an admin reverts to the shipped version. Every save
and revert is kept in a version history (author, time, optional note,
full text); any earlier version can be opened in the editor and restored.
### "Doing" — only the tasks you do

- A fourth scope, **Doing**, in front of Mine on the board, table, timeline, calendar and dashboard: only the tasks you are responsible for (or own). «Mine» stays as it was — it also holds the tasks you take part in, watch or review, which is why it could not answer "what do I have to do".
- Like the other scopes it is one choice for all the Work views, remembered per device and carried in `?scope=doing`; the board shows its count.
- Server side: `GET /tasks?lens=doing`, `GET /dashboard?scope=doing`, `GET /calendar/events?scope=doing` (people events stay your own, as on `me`), MCP `list_work_tasks` `lens: doing`.
- «Today» is unchanged: it was already built from the tasks you do, plus the separate «for my review» and «returned to me» buckets.

### Anyone puts a task on anyone

- A task can now be put on **any colleague placed in the 1C structure, in any department** — not only yourself, your department and other units' chiefs. Acceptance is what makes this safe: the work is not theirs until they accept it, and «not my area» is among the reasons to send it back.
- The task is filed under the doer's unit, so **their own chief manages it** and sees it with the rest of the unit's work; the author keeps reading and commenting.
- People the structure doesn't place (no 1C post) still take an admin, or a shared project. Projects' responsible, a task's owner and recurring routines keep the old, narrower rule — a routine is a standing order, not one request.
- The staff directory gains `taskAssignable`; the task pickers offer everyone it marks. A refusal now says the person is not in the org structure (`assign_forbidden`).

### A task is accepted before it is anyone's work

- **New status «Awaiting acceptance» (`awaiting_acceptance`)** between draft and «Awaiting start». A draft that names anyone besides its author (and whoever sends it) is handed over with **Hand over to assignee**; every person named responsible then **accepts** it or **returns it for rework** with a reason (unclear / missing data / no success criterion / unrealistic deadline / not my area / other) and a comment. One return sends the whole task back to the author's draft; they rework it and send it again, as a new round, with no comment required. The task reaches «Awaiting start» when the last person accepts. Chiefs' tasks too: whoever puts work on someone, that person accepts it.
- **Until it is accepted the task is the author's.** The author edits it and can take it back (**Take back**); the people it waits for read, comment and decide — nothing else. After acceptance the rights pass to the responsible as before, and `awaiting_start → draft` is gone: accepted work is changed, not silently handed back.
- **An edit after someone accepted starts the round over.** If the author changes the task in substance — title, description, why, success criteria, priority, deadline or start, the unpacked how-to / resources / report-to, target metrics, checkpoints, KPI bonus — while it waits and someone has already accepted, those acceptances are void: a new round opens and everyone is asked again with a notice of its own, «The task changed — accept it again», naming what changed and saying it is not a glitch. The author sees a warning before saving; tags, visibility, colour and the like change nothing.
- **Who does accepted work is settled.** Once a task is past acceptance (or released without one), only a system admin changes its responsible — not the doer, not the chief, not the author (403 `responsible_locked`; a list saved back unchanged passes). In the panel the pencil gives way to a lock with the reason.
- A task only its author does — or one the responsible send themselves, a routine's instance for one — skips the step and is released as before. The ops shortcut `draft → in_progress` no longer skips acceptance.
- **Both sides hear about it**, in the inbox and in Telegram: the doer when a task reaches them (and again after a rework), the author on a return (with the reason and comment) and when everyone has accepted. Every morning the digest opens with **📥 Awaiting your acceptance** and lists **↩️ Returned to you for rework** for authors. A Telegram card accepts with one tap; a return, needing a comment, opens OpsCore.
- **Statistics of task statements**: the person profile shows, for the window, how many of the person's tasks were accepted and how many at the first pass, the returns they got by reason, and — as a doer — how many they accepted and returned, their median time to decide and what waits for them now.
- API: `POST /tasks/{id}/acceptance` (`{decision: accept|return, reason, note}`); the task carries `acceptance[]` (the log of rounds), `acceptanceReturns`, `acceptedAt`. MCP: `respond_work_task`; `get_work_task` meta gains `canAccept`, `awaitingAcceptanceBy` and the last return.

### Splitting a task takes the right to edit it

- The **Parts** block with **+ Part** shows in edit mode only, and only to whoever can edit the task. In view mode parts already made stay as a list, without the controls.
- The server agrees: creating a part of a task, or moving a task under another, answers 403 unless the caller can edit that parent. Reading the task used to be enough.

### Payment requests: filters and amounts

- The list filters by period (both days included), by applicant and by recipient text, case-insensitive, together or apart. The filter applies within what the viewer may see, and the total and paging count the filtered rows. The applicant list holds only people whose requests the viewer can open (`GET /payment-requests/applicants`).
- Amounts always show two decimal digits: `5 211,70`, `80 028,00`.

### "My team" is your own unit

- The My team lens on Work, the dashboard and the calendar now means the unit you work in — plus any unit you head or lead — rather than everyone your department read-scope reaches. A designer's lens is the brand design unit; the marketing department around it is what **All** is for.
- **An employee has the lens now.** It used to appear only for someone who heads people, so most of the company had Mine and All and nothing between them.
- A team lead's team narrows the same way, on `/team` as well: the people of the unit they lead, not every colleague and the department's own head. Reading the department's work is unchanged — that is a different question, and it stays wide.
- The calendar's `scope=team` stops answering 403 to everyone outside the management tier. Vacation and sick-leave entries inside it are unchanged: who you may see those for is still decided by the server, and still the management tier's.

### A draft belongs to whoever is writing it

- Until a task is released it is the author's own unfinished writing, so they can finish it and put it into work whatever their post. An employee could file a task and then be locked out of it — unable to add a description or release it — because the rights on a task belong to the people doing it. That rule is right for work under way and wrong for a draft; now it starts where the draft ends.
- Nothing else moves: the moment the task leaves draft it is the responsible's, and the author is back to reading and commenting. A closed project still comes first.

### Quick create, recomposed

- The dialog now asks for what a task needs and in the order people fill it: title, **description**, deadline, start, doers, **project**, **reviewer**. Description and reviewer are new here — both used to mean a trip to the full form.
- **Watchers moved under "More".** They sat next to the doers, and people were naming doers in them: two person pickers in a row read as interchangeable, and the roles are not.
- The first comment and the wiki-link picker are gone. A comment belongs in the task's feed once the task exists, and a documentation link is not something anyone attaches while jotting a task down.
- The "I review it before it closes" checkbox gives way to the reviewer field. Left empty, the server picks as it always did: the author when a doer is on their team, nobody otherwise.

### A project is a department for the people in it

- The people of a project — its author, its responsible and its participants — can now file tasks in it and put work on each other, however many departments they come from. Until now a project that spanned departments could only be filled by its leads, an admin or a chief: everyone else worked in a project they couldn't hand anything to.
- The task that comes out is an ordinary one. It is filed under the project's department, and from there the usual rules decide everything else — who manages it (the project's leads stand where a chief does), who may close it, who reads it. A reviewer is picked by the ordinary rule, which between two members who oversee neither is none: the doer closes it.
- Being able to *read* an open project still grants nothing. The rule is membership, and whoever is outside the circle is refused exactly as before.
- Routines stay narrow: a member may not point a recurring spec at another member. One request is not a standing order.
- The person pickers in the create form, the quick-create overlay, the task drawer and the subtask row now offer the project's people beside the caller's own department.
- The full create form asks for the project in **Details**, right under the title, as the searchable picker the rest of the form uses. Picking one no longer replaces a doer you have already named — it takes the project's people only while the form still holds nobody but yourself. It was in the collapsed "advanced fields" block next to KPI and tags — which is the wrong company for a field that decides who may be put on the task and how widely it is read.
- Quick create loads the project list itself. The overlay opens over any screen, and until now its project row appeared only if something else had happened to load the list — so from Today or My Tasks there was no way to file the task under a project, and with it went the reach of the project's own people.

### Status in one pick

- The status menu on a task and the status pick in list rows list every status. A status several moves away is reached in one pick: the moves between are made in order, each checked and written to history, and the question the target needs (blocked reason, lesson on close) is asked once.
- The whole move is **one request**, walked by the server: it either lands or changes nothing, the people on the task hear about it once instead of once per step, and the history shows every step it passed through. Before, the browser made the moves one at a time, so a failure halfway left the task somewhere in the middle and sent three notifications for one decision.
- A status the reader can't reach stays in the list, disabled, with the reason: the reviewer signs off (by name), or no rights.
- The rules are unchanged: reviewed work is closed only by its reviewer; sending work back and reopening stay separate, deliberate moves. A move the reader may not make is now refused outright rather than reached the long way round — closing a hole where an ops task could be released through "in progress".
- A move planned while somebody else was moving the same task is refused instead of landing on top of theirs, and says where the task now is.
- The AI agent moves tasks the same way: `get_work_task` and every write now answer with the statuses that caller can reach, each one a single `move_work_task` call away.
- The status pick in list rows has one width for every row.

### Edges: surface first, a border second

- A design rule written down in `CLAUDE.md` and applied outward from the
  sidebar: a region is told apart from what surrounds it by its surface value,
  a border stays only where it is the affordance (fields, chips, segments),
  a fixed bar content scrolls under keeps its hairline, and inside a region
  space separates before a rule does.
- The sidebar lost five of them — its right edge, the rule under the brand,
  the box around the logo, the outlined search button and the rule above the
  user row. It sits on the new `--surface-chrome`, which recedes below the
  page in light and lifts above it in dark, since that is where the step shows
  in each theme; hovers inside it follow `--surface-chrome-hover`. The command
  palette trigger is now the first row of the menu instead of a box drawn on
  it.
- `<ds-card>` is borderless everywhere, on `--shadow-card`, and its footer
  dropped the rule above a surface change that already separated it.
- The task panel went from 36 border declarations to 10. Gone: the drawer's
  left edge (`--shadow-4` already draws it), the rule under the header and
  under the tab strip, the frames around callouts, the properties card, the
  clock bar, the unpack brief, the forms, the menus, the feed entries and
  every chip that already carried a fill. Kept: the fields you type in, the
  unfilled mode toggle, the image thumbnail's frame, and the two dividers
  that separate groups with no surface change between them. Its stylesheet
  lost 1.2 kB along the way.
- Quick create went from 12 to 7: the dialog's own frame (`--shadow-2` is the
  edge), the help button, the keyboard hints, the similar-tasks guard and the
  option chips, whose fill was already both the chip and its selected state.
  The sticky footer keeps its rule — the form scrolls under it.
- The responsibility map went from 11 to 7: the frames around unattached
  entries, attach-dialog rows and the process list under a macro node, plus
  the legend's rule above a header that carries its own fill. Row rules stay —
  a table has no surface change to separate rows with — but the last row of
  the catalog and of the legacy matrix no longer draws one against the card's
  bottom edge, where the card's own border used to hide it.
- The new-task form went from 10 to 1 — only the fields you type in keep an
  edge. Three dashed outlines went with the rest: none of them was a drop
  zone, they were decoration on a file picker and two "add a row" buttons.
  The parent banner keeps its accent wash and drops the accent border that
  repeated it; the warning and error blocks do the same with their status
  tints.
- Analytics went from 9 to 4, all four of them row rules. The table headers
  carry a sunken fill, so the rule under them was saying it twice; the
  management-health legend now closes its table on a fill the way the header
  opens it; workload rows and trend tiles drop their frames, and a warning or
  overloaded row is told by its tint alone. Last rows no longer draw a rule
  against the card's bottom edge.
- The workload gauges line up again. Each row is its own grid, and the
  counters column is content-sized — one to three numbers depending on the
  person — so the bar between the name and the counters started and ended at
  a different place in every row and the gauges could not be read against
  each other. Name and counters now share the top line and the bar has the
  full width of the row below them, on every viewport.
- The timeline was already close to the policy: 9 border declarations, 7 of
  them chart structure — the sticky axis, the frozen title column's edge, day
  ticks, row rules and the stroke that keeps a pale status bar legible. Only
  the rule inside the axis went, between the month caption and the day
  numbers; one rule closes the axis now. The window buttons, a hand-rolled
  copy of the secondary button, at least wear the system's edge instead of a
  lighter one beside the filter toggle.
- The BP drawer went from 9 to 4: its left edge, the rule under a header that
  isn't sticky, the frames around the review block and the error, and the
  owner chip's own. The primary owner was marked by an accent border alone
  and now wears an accent wash, beside the accent name it already showed.
  Kept: the fields, the checklist divider, the hairline between an owner's
  name and its remove button, and the sticky footer the form scrolls under.
- Document import went from 9 to 4. The filter pills, the raw dump and the
  sticky commit bar (which carries `--shadow-2`) drop their frames; the
  import warnings swap a diluted tint plus an outline for the full
  `--priority-high` tint; and a parsed section, which matched the surface of
  the card holding it and needed an outline to be seen at all, now recesses
  into it instead. Last table row no longer rules against the card's edge.
- The file viewer went from 8 to 6, and that is the point: most of its lines
  are the document's, not ours — a spreadsheet's cell grid, a Markdown table,
  an `<hr>`, a blockquote's bar, a rendered checkbox. What went is the rule
  under the sheet tabs, which already carry a fill, and the one under the
  "showing the start only" note, which now joins that same band.
- The filter sheet went from 6 to 4. On desktop its disclosure panel is a
  card and now looks like one, on `--shadow-card` with no frame; on a phone
  the bottom sheet drops the rule above a rounded edge that `--shadow-3`
  already draws. The sheet's header and footer keep theirs — the filter list
  scrolls between them — and so does the toggle, which is the secondary
  button's edge.
- Attachments went from 6 to 4, and the four that stay are the point of the
  component: the dashed drop zone and its compact "add" twin, where the
  border is the affordance, and the frames around an image tile and a
  thumbnail, which hold a picture of unknown colour apart from the page. The
  file rows and an upload in flight drop theirs to the fills they carry, and
  a failed upload is told by a blocked tint instead of a red outline.
- The project card went from 8 to 3. The summary tiles are raised things on
  the page and now sit on `--shadow-card` with no frame; an overdue or
  blocked tile is told by its blocked tint alone, without the red outline
  beside it. The "why" and "success" callouts and the KPI strip are told by
  their fill; the rule under the task list's sunken header and the one under
  the "closed" caption went. Kept: the row rules of the task list, the
  fields of the edit form and the dashed "add metric" button.
- New token `--edge-contrast` for a flat block told apart by its fill (a
  tinted callout, a sunken strip): nothing in either theme, the hairline at
  `prefers-contrast: more` — what `--shadow-card` does for a raised one,
  without the lift.
- My Tasks went from 7 to 2. The column header and the group rows carry a
  sunken fill, so the rules under them went; so did the frames of the group
  count, the comment row and the phone's comment composer. The comment
  toggle, once pressed, is told by its accent wash, not an accent outline
  beside it. What stays is the row rules — minus the one a row drew right
  above a group header or an open comment, where the surface already changes
  — and one rule between two sunken bands that would otherwise merge: two
  collapsed groups in a row, or a comment row and the next group.
- Routines went from 7 to 2: the input fields and the row rules. The
  new-routine form is a raised panel on `--shadow-card`; the error is told by
  its blocked tint; the table header by its fill. In the empty state the
  three steps and the example routines lose their frames, the examples their
  dashed outline too — they were never a drop zone — and sit on the same
  sunken fill as the steps.
- The task table went from 6 to 3: the search field, the Columns button and
  the row rules. The Columns menu drew a border next to `--shadow-2`, which
  in dark is itself a ring — the edge twice; it keeps the shadow alone. The
  header loses the rule under its fill, the pressed comment toggle its
  accent outline, and the last row and the row above an open comment no
  longer draw a rule onto an edge that is already there.
- The overview went from 6 to 4: the row rules of its lists and tables and
  the outlined "create BP" link, whose outline is the button. The "Needs you
  now" rows sat on the page's own colour and needed a frame to be seen at
  all; they are raised now, on `--shadow-card` and its hover, and keep the
  coloured stripe that says what kind of attention each needs.
- Playbooks went from 6 to 3: the inputs and two kinds of row rules. The
  table header loses the rule under its fill, the run dialog's per-role block
  is separated from the default assignee by space instead of a rule, and the
  step list no longer rules against the bottom of its block.
- Wiki articles went from 6 to 4: the section toggles' rule, the frame that
  holds a picture of unknown colour apart from the page, the frame around a
  table, which has no fill of its own, and the cell rules. Examples and
  callouts are told by their fill; the warning and danger callouts swap a
  diluted tint plus an outline for the full `--priority-high` /
  `--status-blocked` tint, as document import did; a table header no longer
  rules under its own fill.
- `<ds-button>` has two toolbar sizes: `icon`, a square icon-only button, and
  `toolbar`, its text neighbour, both 32px from 768px and 40px on a phone —
  the height of the filter toggle beside them and the icon-button target R9
  asks for. The timeline's window buttons (previous week, Today, next week)
  are `<ds-button variant="secondary">` now instead of a hand-written copy of
  it.
- On a phone the timeline's toolbar fits again. Scope, the window buttons
  and the filter toggle needed about 370px side by side, so the toggle hung
  past the right edge of a 360–390px screen. The window now steps down to a
  row of its own above the list: previous and next weeks either side, the
  window's dates in the middle, and a tap on the dates returns to today, as
  the calendar's month does. The dates also say which weeks the list covers,
  which the phone list never showed.

### The board reads by surface, not by rules

- The kanban lost its vertical lines. A card had a border, the lane it sat in
  had a border, and the app scrollbar drew a third edge inside the lane — four
  rules between two neighbouring cards, before any content. Cards and lanes are
  now borderless and told apart by surface value: a sunken lane, a raised card,
  and in light a soft shadow under it.
- New tokens: `--surface-lane` (the well a column of cards sits in),
  `--surface-raised-hover` (hover lift in dark, where a shadow on a near-black
  lane shows nothing) and `--shadow-card` / `--shadow-card-hover`. At
  `prefers-contrast: more` the hairline comes back, in both themes.
- The lane's scrollbar is a hairline that colours up only under the pointer,
  and the column count lost its pill — on a well it read as a small card.

### My Tasks shows open work only

- Closed and archived tasks no longer appear on My Tasks: the page is what is
  still on your plate, and a long history buried it. The filter is on the
  client — the task list is shared with the board and the other Work views,
  so a separate "open only" request would not have saved the download. A
  link to a closed task (`?open=`) still opens it in the panel.
- The empty state now says "no open tasks". A separate Archive view with
  server-side paging is planned.

### Department = the top-level group; team leads

- "By department" now means the whole department — the top-level group of the
  staffing schedule — and not the unit a post sits in. The live tree has
  units nested under several departments, and the
  people in one could not see the rest of their own department's work.
  Everyone in a department now reads every task of it that isn't closed on its
  own, may put work on anyone in it, and sees colleagues across it in the
  calendar and person metrics.
- Team leads: a new 1C flag `Тимлид` on a position row (boolean, any number per
  unit, `Совместитель` included). The holder manages the tasks and projects of
  the unit the post sits in and everything beneath it, sees their whole
  department as their team (Team, Analytics, Overview, the Today team lens,
  the calendar's team view) and gets that unit's escalations and digest counts.
  No headship: payment requests, vacation approval, HR fields and the
  chief-only authoring screens stay with `Руководитель`, which keeps working
  from its own level down. Until 1C sends the flag nobody is a team lead.
- The default reviewer is no longer "always the author": the author signs off
  only when a doer is on their team — a chief over that person, or a team lead
  in the same department. A task one makes for oneself, a colleague's request
  and an agent's task close without review unless someone asks for one. The
  chief is no longer named reviewer behind anyone's back (on a move to review
  with nobody to review, on agent tasks, on a split job). Quick-create's
  "I review it" box is ticked for chiefs and team leads, unticked for everyone
  else, and is now sent explicitly either way.
- My team is split by unit, in the org tree's order; the org chart on
  the Team page shows units as nested sections instead of folding their
  people into the department.
- Tokens carry `dept` and `lead` next to `unit` / `scope`; a token signed
  before the change keeps its own-unit read until it is refreshed.

### Colour marks on projects and tasks

- A project's settings carry a colour, and every task in it wears that mark: a
  stripe down the left edge of the card, a dot beside the project's name. One
  glance says which cards on the board are one body of work.
- The colour comes from a fixed palette of eight (slate, blue, teal, green,
  amber, red, violet, pink) — no free colour picker. Each swatch has its own
  value per theme, so a mark reads on the light canvas and on the dark one, and
  the board keeps to a vocabulary however many projects there are. The brand
  accent is deliberately not among them: a card wearing it would read as
  selected.
- A stripe rather than a tinted card or a coloured border: the border is
  already spoken for by the selected state and the settle flash, and a wash
  behind seven lanes of cards muddies the status chips it sits under.
- A task that belongs to no project sets its own colour, on the task's Details
  tab. In a project the project's colour wins — the mark means "one body of
  work", so a task opting out of it would say the opposite. The task keeps its
  own value while it is filed in a project and gets it back when it leaves.
- Marks show on the board, the task list (desktop rows and the mobile cards),
  the projects list, the project page and the task panel's header.
- The palette is light and saturated, its hues spread round the wheel: the
  first cut was eight dark, muted tones of one lightness, which on a 3px stripe
  read as one grey-brown. Too light for text, so the project's name on a card
  stays muted and the dot beside it carries the colour.
- On the board a task in a project opens with its project: a band in the
  project's colour across the top of the card, flush with its edge, the name
  on one line (white on the light theme, dark on the dark one). A project with
  no colour gets a solid warm-grey band with a folder, so it still stands
  apart from the card. The band replaces the stripe and the
  project row at the foot of the card; a task with its own colour and no
  project keeps the stripe.

### Task parts: one job, a piece for each person

- Quick create: with two or more doers, choose "Together" or "A part each". A part each makes the job (you coordinate it, the doers follow it) and one part per person with its own title and due date.
- The job's Overview shows a "Parts" block: who, what, status, due, progress, "+ Part" in place, and "Finish the job" once every part is done. A part offers no parts of its own.
- How far along a job is comes from the server (`GET /tasks/{id}/parts`): the block lists the parts you may open and counts every part there is, saying how many it isn't showing you. Progress counted from your own task list told whoever can't see into another department that a job was finished while somebody's part was still open.
- Finishing the job while parts are still open asks first, and the server is the one that refuses (422 `parts_open`) — so it holds for a chief or an admin who can't see the part that is holding the job, and for bulk-close, which skips such a job instead.
- A part can't be split again (422 `parent_is_part`), and a part's doer is put among the job's participants by the server, not by a second request from the browser.
- **One rule of subordination.** Whoever holds a task holds its parts: the same rights the responsible have — deadline, who does it, unpack, delete, read — the way a project's responsible already reach the project's tasks. A restricted part doesn't cut them off, since its restriction is the job's own. The part's reviewer is the job's holder too, whoever filed the part, so who checks a part no longer depends on who happened to open the task.
- A job split between people is no longer signed off by the person coordinating it: the moment it has parts, the work is somebody else's, so the job goes to the chief of whoever holds it — the same rule a task without a reviewer already follows when it reaches review.
- Lists show which job a part belongs to.
- Activity on the job has a "Parts" filter: each part's status moves, deadline changes and ticked checklist items.
- Quick create rows keep their height when the form scrolls (the people picker no longer paints over the next row on a short window).

### Role migration is gone

The `/role-migration` screen, the `/admin/role-migration` endpoints and the
`rolemigration` package are removed — the remap they existed to perform is
behind us and the process-role axis they read has already been dropped from
the rest of the code (the CI ratchet loses its exemption for them). The
`role_migration` document stays where it is: `cmd/migrate
-migrate-drop-process-roles` still reads its applied-at stamp in its
preflight, and on a database that never ran the remap that check can now only
be passed with `-force`.

### Administration is its own menu section, and Notion import is gone

Users, integrations, the AI switch, logs and role migration leave Management
for an Administration section of their own, with its own hue and an
admin-only gate throughout — the user table included, so a chief manages
their people on /team rather than in the account list. The `/users` route
moved to the admin guard with them.

Notion import is removed end to end: the admin screen, the
`/notion-import/preview` + `/commit` endpoints, the `notionimport` package
and the cutover CLI and wrapper script. The cutover is done and nothing
imports tasks from Notion any more. The HR JSON patch that package also
carried moved into `cmd/migrate`, which keeps `-import-hr` and
`-migrate-drop-process-roles`. `OPSCORE_NOTION_TOKEN` stays — the document
portal still fetches Notion pages with it — and so do `notion_url` on
existing tasks and its unique index.

### Profile: Telegram connect moved into settings

The Telegram card on /me now lives behind the settings disclosure instead of
taking a block on the main screen. `/me#telegram` opens the disclosure, so
the Today banner and the bot's reply still land on the card.

### New task on a phone: Save stays on screen

On a phone the quick-create form is now a bottom sheet that sits on the top
edge of the keyboard. The floating dialog ran to the bottom of the screen, and
the keyboard (open from the start, since the title is focused), Safari's bottom
bar and the home indicator covered the Save button — a tap beside the field hit
the backdrop and closed the form. The sheet follows the visible part of the
screen (`visualViewport`) and is never taller than it; the form scrolls inside
and Save stays pinned at its bottom. Desktop is unchanged.

### Today: today, tomorrow, week — and when to start

Today gets a switch, "Today · Tomorrow · Week", with the count on each. Tomorrow splits into what to
start (the task's start date) and what is due (its deadline); Week lays out Monday to Sunday the same
way, free days marked, with "No start date" on top: this week's tasks nobody said when to begin. A
start date is set in one click, "When to start?" next to the task (today, tomorrow, in 2 days, Monday,
a date, or clear), and in quick create, "Start: Today · Tomorrow · Mon · Date...", lined up under the
deadline row. Every block on Today now says what to do with it, and "Next: tomorrow — N, this week —
N" replaces the week list at the bottom. A start on or after the deadline is refused before it is sent.

### A changed login takes the person's work with it

When 1C moves someone to another address, OpsCore now carries their references
there: the people on a task or a project, the reviewer, the authors of
comments, check-ins and history, and the addresses standing on their own
(owner, recipient, uploader). Access is email-keyed throughout, so what stayed
behind was a door that no longer opened for anyone — a project's participants
read as bare, dead addresses. Addresses left over from a move made before this
are repaired with a loopback-only `POST /admin/email-move {"old","new"}`.

### Deadline history, and the chief hears when a deadline moves

Moving a deadline is now one click: the date in My Tasks, the Work table and the task card drops
down a list — +1, +2, +3 days, +week, by Friday, each with the day it lands on, and "Date..." for the
calendar — and applies at once, with Undo in the toast. Every move is logged on the task
(`deadlineChanges`): from, to, who, how (by hand, an approved request, an escalation) and why. The
card shows "moved N times" under the deadline with the first commitment beside it, opening into the
list, and the moves are rows in the Activity feed. The chief over the unit and the chief of whoever
does the work get each move in the inbox and in Telegram, with the count so far.

Analytics gets a "Deadline moves" block for chiefs, the CEO and the COO: moves in the last 30 days
and how they came about, the average move, on time by the first deadline next to on time by the
current one, moves by department and by assignee, and the open tasks moved most often. A chief
sees their own departments; an admin or a root head sees the company. An undone move doesn't count.

The Overview shows it too. "Needs your attention" gets a row for open tasks whose deadline moved
three or more times (yours, and for a chief, the team's). Under the Mine / My team / All lens, "Who
keeps moving deadlines" lists each assignee's moves in the last 30 days, tasks moved and overdue
now, marking a pattern (three moves, or two tasks); a row opens their most-moved open task.

Every Overview tile now opens into the tasks behind it, under the tiles: why each blocked task is
stuck and for how long, how late each overdue one is, who is to review what and how long it has
waited, when the done ones closed (and which closed late), and a new "Deadline moved" tile with how
often and how far. A row opens the task. Tile counts come from the same tasks as the lists, in the
lens, so the number and the list always agree. The list the browser holds is one page of tasks — a
thousand, the server's maximum — and the tiles say so when there are more.

### Security — the rest of the access audit

With an empty 1C tree the task list no longer opens to everyone: it narrows to what the token itself
grants. The last active admin can't be demoted or deleted (409 `last_admin`). Every change of the right
to payment requests goes to a journal that isn't overwritten, shown on the person's profile, and a change
that can't be recorded isn't made. When 1C removes someone, their 1C role on requests goes, and so do an
admin's grants unless the account stays. Naming a task's or routine's owner takes an admin or a chief
(403 `owner_forbidden`). Someone who only reads a parent task can't drop a subtask on the project's leads.
A dependency on a task the caller can't read answers like one on a missing task. A running timer no longer
shows the title of a task its owner has lost sight of. The Telegram bot answers only in direct messages.
Task lists match addresses whatever their case. Error texts stopped promising rights to authors.
An admin no longer switches their own access to payment requests (403 `self_grant`): another admin
does. A closed task, or one in a closed project, isn't sent to the AI assistant (403 `ai_restricted`).

### Security — a chief sees what they run

The head of any unit could read the whole company: home addresses and phones in the user list, every
payout, the executive summary and the meeting protocol across departments. The user list now shows
those fields only to an admin, the person and whoever runs a unit they work in. Payouts, the summary
and the protocol cover the units a chief runs, and a person's page lists only tasks the viewer may
open, its counts unchanged. The document portal and the responsibility matrix and catalog are
written by admins only; everyone still reads them.

### Security — document import stays on the internet

Importing a document downloads images from URLs people and imported pages supply, so a chief could
point the server at its own local network. Every connection is now checked as it's made, redirects
included, and only public addresses on ports 80 and 443 pass. A .docx is limited in entries and in
what it unpacks to, since a small upload could expand without bound.

### Security — a project's and a task's rules hold on every path

Who leads a project and who takes part in it now change only by its leads and admins: a chief over
its department could add themselves and gain rights over other departments' tasks. Work under way
with a reviewer is deleted only by the reviewer or an admin, since deleting went around the
sign-off. A comment's text no longer goes to someone outside a closed project's circle. Tasks' copies
of their project's access are re-stamped every 15 minutes, not only at boot.

### Security — the sign-in page says where access goes

Any site can register an OAuth client under any name, so the name on the MCP sign-in page proved
nothing. The page now shows the site that receives the access and calls the name what the client
calls itself. It can't be framed. The code exchange must repeat the redirect URI, and a refresh
token no longer renews for another client.

### Security — a forged address no longer passes the limits

The API took the first X-Forwarded-For entry, which comes from the client, so rotating it walked
past the limits on sign-in, password reset and OAuth and past the 1C address allow-list. It now
takes only the entry the local proxy adds, and looks at forwarded headers only on a connection from
loopback.

### Security — 1C can't take an account

With the 1C key, or the right to edit an employee in 1C, one could change a person's address and
reset their password from it. Now 1C changes neither the address nor the state of an admin or agent
account, a row can't bind an account already linked to another employee, and any other address
change ends the sessions and mails the old address. A merge remains the way to settle a person
recreated in 1C.

### Security — a session can be ended

Nothing used to end a refresh token before its 30 days. Now a password change or reset, an email
change from 1C and deactivation in 1C end all of a person's sessions and OAuth connections; whoever
changes their own password stays signed in on that device. Logging out ends that one session.
Admins get "End all sessions" on the user page. Access tokens already issued run to their expiry,
up to 15 minutes.

### Security — absences stay with those they concern

Sick records and vacation requests went to every open socket, notes included, though the API
shows them only to the person and their approver. They now reach just those people. A team
calendar shows that someone is out, not the note they wrote. Routines reach over the socket only
those `GET /recurring` shows them to.

### Security — a token does only what it was issued for

`/auth/refresh` exchanged any signed token for a full-authority one, so an MCP token or an OAuth
refresh token could leave the MCP surface and be renewed indefinitely. It now takes only an app
session's refresh token, and OAuth's refresh tokens carry the `mcp` scope. Tokens OAuth issued
before this still work at `/auth/refresh` until they expire or the JWT secret is rotated, since
they can't be told from a session's. The WebSocket takes what the REST API takes: no refresh
tokens, no MCP tokens, no account that still has to change its password. The web client sends
its token as a subprotocol instead of in the URL, which ended up in access logs; `?token=` stays
for cached clients.

### Added — read files in place

Pressing a file's name on a project or a task now opens it in a viewer instead of downloading it:
text, Markdown (formatted, with the source a press away), CSV and TSV as a table, Excel workbooks
sheet by sheet, and PDF from a tablet width up, where browsers can show one. Excel's `.xlsx` and
`.xlsm` can now be attached at all; they were refused before. A workbook shows values as Excel
displays them, formulas as their last saved result, without charts or formatting, and a long sheet
stops at 2000 rows. Hints on attachments no longer claim a 10 MB limit, the real one is 200 MB.

### Changed — work sent to review goes to the doer's chief

Work sent to review with no reviewer now names the chief of whoever does it, so it doesn't come
back to its author or wait for nobody. A task an AI agent files takes that chief as its reviewer
too, instead of the agent. Ops tasks stay without one.

### Changed — the responsible hold the rights on a task and a project

The field "responsible" now decides the rights, not authorship. A responsible changes a task's
content, deadline, assignees and access, moves it and deletes it; only admins, the chief over its
unit and the responsible of its project stand level with them. An author who isn't responsible
reads and comments. The sign-off stays with the reviewer, whom the responsible can't remove. A
project's responsible do the same on the project and on every task of it, its author reads. A new
task with nobody named falls to the project's responsible, else the author. The author's way of
adding co-doers and the chief-only clearing of a start date are gone. A new system role, agent,
lets an AI agent's account carry on with the tasks it filed: statuses, checklist, check-ins and
comments, without the sign-off or editing them. Run `cmd/accessaudit` first:
it lists the authors who lose management.

### Added — an agent can attach files to a task or project

Two MCP tools: `attach_file` puts a brief or an analysis of up to 2 MiB on a task or project, and
`list_files` shows what is already there. They go through the upload route as the caller, with the
UI's rights and allowed types, and are switched on with the other MCP writes.

### Fixed — a task closed on its own no longer hides from its project by accident

A task created through MCP with `restricted` in a closed project now takes the project's access;
the agent closes it further only as a separate step. The access block names that choice "Closed
separately", the new-task form returns to "As in the project" on picking a closed project, and
"who has access" says when people of the project are left out.

### Changed — one filter pattern on every list

Projects, Users, Library, My Tasks, Team, Responsibility and BP now follow the Work screen:
search and the main lens in the toolbar, everything else in the filter panel, closed by
default, with its count and reset. On a phone the first content starts in the top third of the
screen on all of them; Projects was at 56%.

- Projects: type, departments and inactive moved into the panel. Departments are a picker, so
  they no longer grow with the company.
- Library: "only mine" is the same Mine / All switch as elsewhere. Routines got a search.
- My Tasks and BP got a search. BP's status tabs became a switch.
- Filters live in the URL (`q`, `scope`, `kind`, `unit`, `inactive`, `status`; `core/list-query.ts`),
  so a filtered list can be shared and survives a reload.
- On a phone, a create button is an icon. It stays in the header on these screens, because the FAB
  there creates tasks.

### Added — "who has access"

The access block, the task's properties card and the project page list the groups and people
with access and what each may do: reads, comments, works on it, manages. The server computes
the list (`auth.WhoSeesTask`, `WhoSeesProject`; `GET …/audience`, `POST …/audience` for a form
not yet saved), and a test checks it against the permission gates for every combination. In a
form it follows the choice as you make it.

### Changed — one access block; a tidier task properties card

- Who sees a task or project is now chosen in one place and one way: `<ds-access-block>`, a
  separate vertical list in the new-task form, the project forms and the task panel, read-only
  for whoever may not change it. In the new-task form it left "advanced".
- The task panel states it in words, in the properties card; the header keeps a lock only for
  closed tasks. Project cards and pages show every non-default level.
- Properties card: one row height, text size and left edge. The reviewer suggestion is tinted
  as a hint. Section add buttons are icons. In the expanded panel the caption column is
  narrower, so a date stays on one line.

### Added — closed projects; a task is never wider than its project (agreed with the product owner)

- **Closed projects.** A project can be closed to its author, responsible and participants,
  plus system admins. Everyone else, the department's chief included, gets 404: not in lists,
  project events, MCP or its files. A closed product closes its initiatives.
- **Tasks inherit their project's access.** A task with no level takes the project's and may
  narrow it, never exceed it. The project's people read all its tasks, read only, except one
  closed on its own. Before this a task read at the wider of the two levels, and a project's
  people got nothing from being on it.
- **Nobody outside a closed project lands on its tasks.** Naming them is refused, and so is
  closing a project, or dropping someone from one, while an unfinished task names someone
  outside; the error says who.
- **Closed stays closed.** Only those who edit the project take a task out of it, and the
  task, like every task of a deleted closed project, stays closed on its own. A subtask takes
  its parent's project and closed flag, and its parent must be readable.
- **A chief who can see a task may comment on it,** whether through a visibility level, a
  project's circle or anything else (`auth.CanCommentTask`), with files on their own comment.
  Only comments: no escalations, kudos or rights, and other readers stay read only.
- **Filing tasks.** A project's author may now file tasks in it; into a closed project, a chief
  only from its circle. Notion import refuses closed projects.
- Fixed: the attach-file button showed for a chief who edits a project, who then got a 403;
  the file gate compared emails with case.

**Before deploying:** `go run ./cmd/accessaudit -conf=<config>` lists the tasks that lose
readers (own level differs from the project's). It only reads. The first boot backfills the
copied access onto existing tasks.

### Changed — who puts tasks on whom (agreed with the product owner)

- **Anyone may file a task with another unit's chief.** Putting a chief of another unit
  among the assignees makes the task a request into that unit: it lands there
  (`tasks.requestUnit`, on create, whoever comes first in the list), and that chief hands
  it to their people. Chiefs and admins keep the ordinary routing, and moving existing
  work across units stays a chief's move. An event manager asks the design lead
  directly instead of going through the head of marketing.
- **Colleagues from your own unit** can be assignees from the start (`tasks.Assignable`).
  Routines are standing orders, so only a chief may point one at another unit's chief
  (`tasks.AssignableRoutine`).
- **Only the author adds co-doers later** (`auth.CanAddCoDoers`), still only adding and only
  from their own unit; removing or reaching another unit stays with the chief. An assignee
  who didn't write the task no longer changes who does it.
- Fixed: the author-adds-colleague path never ran for an author who isn't a chief — it was
  checked only for callers who couldn't edit the task, so the author fell through to the
  chief-only routing gate and got a 403.

### Added — wiki: "How to work in OpsCore"

A first-stop guide in the wiki (`ops-guide`, uk + en) with nine screenshots: where things
are, creating a task, who is who on a task, My Tasks, the task card, moving a task,
comments, the Work board, the phone. Static wiki articles can now carry images
(`{type: 'image', src, alt}` under `assets/wiki/img/`, already covered by the service
worker's wiki asset group). The quick-create guide's "Full guide" link opens it.

### Changed — Telegram hides link addresses

A comment full of URLs was hard to read in Telegram. A bare address now shows as a link
symbol, and a markdown or editor link as its label, in comments, mentions, L3 reasons and the
task card. The length limit counts what the reader sees, so it no longer cuts an address.

### Fixed — help texts match the new role names and what Telegram sends

The rename to assignees left "responsible" and "doer" in the playbooks, analytics, field
help and the wiki; those now say assignee. Project roles keep their own names. Help texts
no longer promise Telegram reminders by priority or deadline, and say who really gets an
escalation (assignees, owner and reviewer; a manual L3 also the unit's chiefs).

### Changed — My Tasks in three groups

My Tasks showed only tasks the caller authored, owned or did, so a task someone was
watching or had to review was on the board's "Mine" and missing here. It now shows all of
them in three groups (`groupMyTasks`): **Waiting for my review** at the top, with Accept /
Send back in the row; **Doing** (assignee, owner, author); **Following** (watcher, or
reviewer of work not handed in yet), whose rows show who does the task. Each group folds,
remembered per device. The status moves from list rows now live in one `TaskMovesService`
(the blocked reason and the send-back comment are asked the same way everywhere). Long titles
wrap on a phone instead of being cut off. On a narrow window the title keeps a readable width
(the table scrolls), the priority column goes first and the review buttons stack, so Accept /
Send back stay in view.

### Added — a guide inside quick create

The quick-create overlay has a help button in its header that opens a step-by-step guide:
the fields in order, who the assignee, the watcher and the reviewer are, and what happens
after "Create". Its row hints were hover-only, so nobody found them. `<ds-help>` gained
`[trigger]` and a two-way `[(open)]`, so a host whose transform would clip a fixed modal can
render the guide outside itself. Quick create now closes when the page changes.

### Changed — task roles: assignees, watchers, reviewer

People read "participant" as someone who works on the task and could not see why they
couldn't move it. The roles are now named for what they do: **assignees** (UI, was
"responsible") do the work and send it for review, **watchers** (was "participants") see
and comment, the **reviewer** accepts and closes. Same names in the Telegram bot.
- An assignee can add colleagues from their own department to the assignees without a
  chief (`auth.CanAddCoDoers` + `tasks.CoDoersAdded`) — only ever adding, nobody removed,
  nobody from another department. `GET /people` marks those colleagues (`colleague`).
- The reviewer is suggested from the 1C tree: the task card offers the assignee's chief
  ("Assignee's chief: … — Make reviewer") while the author is still the default reviewer
  (not on "no review", a reviewer the author picked, ops or finished tasks) and lists the chiefs first in the reviewer
  picker. `GET /people` carries each person's `chiefEmail` (`Tree.ChiefOf`).
- An author who made a task for themselves and then hands it to others becomes its
  reviewer, so the colleague doesn't close it unchecked.

### Changed — screens reopen the way they were left

Opening Work or Library without a view in the link now lands on the view last used
(board / list / calendar / timeline, templates / routines) instead of always the first.
The board's sort, the My Tasks sort and the Projects kind filter are remembered per
device too, like the Work filters already were. A link that names a sort still wins.
The quick-create title field has a visible "Task title" label above the box — people read
the placeholder as a hint and kept looking for where the title goes.

### Removed — separate Telegram deadline reminders

"Deadline today" (09:00) and "overdue" (09:30) were sent per task, on top of the morning
digest that already lists both. The 08:30 digest is now the only deadline reminder.
Automatic escalations for a missed deadline are unchanged.

### Changed — Overview: Mine / My team / All, a lighter attention block

Overview showed everything the caller may see. It now has the Work screen's filter and
shares its choice; visibility still applies inside it. The attention block lost its frame
and only its rows stay highlighted. "On your review" counts only the tasks waiting for
your sign-off, as Today does.

### Changed — Telegram: escalations only to the people on the task

Automatic L2 and L3 escalations went to every head of the task's unit and to all system
admins. They now go to the responsible, the owner and the reviewer. A manual L3 goes to
them and to the heads of the unit. System admins get neither unless they are on the task
or head its unit.

### Changed — toasts appear at the top centre

In the bottom right corner they covered the quick-create button. The top right corner
holds the page actions, so toasts now sit in the band above the page header, below the
timer while it runs; on a phone, under the top bar and the timer.

### Added — start date in the task panel

The date could be set only at creation. Whoever may manage the task can now change
it in the panel. Clearing it takes a chief who may manage the task, or an admin.

### Fixed — `PATCH /tasks/{id}`: `startDate: null` clears the date

JSON null reached the handler looking like an omitted field, so the date stayed.

### Changed — Telegram: mentions carry the whole comment, comments link to the task

A mention used to carry the first 140 bytes of the comment, with its editor markup.
It now carries the comment as text, like the comment notification. Both have a
button that opens the task in OpsCore, next to the one that opens its card in the bot.

### Changed — participants: set them at creation, and the responsible may edit them

Neither create form had the field, so an employee looking for a colleague found
only the responsible picker, which rightly offers them nobody but themselves. Both
forms now have it, open to every colleague. The responsible may also change the
participants of their task, except on a restricted one, where a participant gains
access to its contents.

### Added — Telegram: review and comment notifications, @handles

- The reviewer gets a message when a task is sent to them for review.
- The responsible get a message with the comment's text when someone comments on
  their task, unless they wrote it or were @-mentioned in it. The comment now also
  lands in their inbox, which is where it waits during quiet hours.
- The bot records each person's Telegram @handle: at linking, and daily for
  everyone already linked. Notifications name people by it ("From: @handle"),
  falling back to their name. The user card shows it next to the chat id.

### Added — MCP `list_work_tasks`: rows carry `updatedAt`

A report over a period had to open every task with `get_work_task` just to read when it
last changed. The list row now has the time, so only the tasks of the period need opening.

### Fixed — `ds-select`: the list stays at the field with the iOS keyboard up

WebKit measures element rects from the visual viewport but places fixed boxes from the
layout viewport, so with the keyboard up the list sat `visualViewport.offsetTop` above the
field. The field's rect is now converted to fixed-box coordinates. The list also follows
viewport changes at once: under an OnPush host the new position used to wait for the next
keystroke, which made the list jump on the first letter. A list opened upward hangs from
`top` and is shifted up by its own height.

### Changed — one set of Work filters on every view; quick-create lines up

- The timeline had its own project and responsible pickers that nothing
  remembered, so a filter picked on the board was gone after switching to it.
  It now uses the shared Work filters (people, tags, departments, projects —
  `rememberWorkFilters` + `op-work-filter-fields`), so a pick holds across
  board, list and timeline and after leaving Work; Reset clears it everywhere.
- Quick create: every field sits in an icon row, so template, title, deadline
  and people start on one vertical line. "More fields" gains an optional first
  comment, posted right after the task is created.

### Added — status, priority and comments right in the Work table

The Work table (and My Tasks) change status and priority in the row: each is
a picker dressed as its chip, offering only what the reader may do — status
through `PermissionService.movesFor`, priority to whoever manages the task.
A new **Comments** column (on by default, also for saved column sets) shows
the count and opens a comment box under the row; typing `@` offers the people
on the task and tags them (they are notified). The three controls are shared
components in `features/work/` (`op-task-inline-pick`, `op-task-comment-box`,
pure `task-mentions.ts`), and the task panel takes its mention audience from
the same function. Phone cards no longer show status and priority twice.

### Changed — clearer spacing and type; search on Projects and Templates

- Explanatory sentences no longer use the uppercase caption style: hints,
  policies, balances, list metadata (dates, names) are set in sentence case
  (`.ds-hint`). Uppercase stays for short labels. On My Space the profile
  facts wrap as readable lines next to their icon, and the vacation and sick
  sections have room between them.
- Quick create: the title is drawn as a real input box, so it is obvious where
  the task itself is typed. The template and project pickers are searchable
  (`ds-select`) — a template is found by any word of its name or description.
- New `<ds-search-box>` primitive: the list-page search field. Projects (name,
  slug, description, tags, parent product) and Templates (name, process,
  description, steps) now have one; Users uses it too.
- The Projects page hint is written in plain words instead of "a manual
  playbook-run container".

### Added — change status and comment from My Tasks

On `/my-tasks` the status chip is now a picker of the moves the reader may
make, and every row has a comment button that opens a box under the row —
no need to open the task. Blocking asks for a reason and sending reviewed
work back asks what to fix, exactly as the task panel does; the comment is
posted before the move so the doer's notification carries it. The per-move
permission rule moved from the task panel into
`PermissionService.canMoveTask` / `movesFor`, so the panel and the list
offer the same moves.

### Added — project people, priority and status over MCP

`create_project` now takes `responsible`, `participants` and `priority`. The
first responsible also places the project in their department, so a project
an agent files for a team no longer lands in the caller's own unit. A new
`update_project` tool sets status (active / completed / archived), priority
and people on an existing project, through the same `PATCH /projects/{id}`
and permission check as the UI. Needed to move a department's projects from
Notion with the right owners and with past events marked completed.

### Changed — Work filters are remembered

The filters behind the board's and the list's filter sheet (people, tags,
departments, projects) used to reset on every visit. They are now remembered
per device and shared by the two views, like the scope lens: a department
picked once is still picked the next time Work opens. Each change is also
written into the URL, so a reload or a switch between board and list keeps
the picks. A link or saved view that names a filter still wins on arrival;
Reset clears the memory. Since the picks now stick, Reset is a visible button
next to the filter toggle on every screen with a filter sheet — an icon on a
phone, icon and word on desktop — instead of a faint desktop-only word.

### Added — search on the Users page

`/users` lists the whole company, so finding one person to change their access
meant scrolling. A search box above the list now narrows it as you type: every
word must match the name, email, any post (secondary posts included) or the
department. An empty result says so instead of "No users yet".

### Changed — who gets the morning digest; the Monday digest is gone

The morning digest now follows the person's post, not their access. An employee
gets their own tasks; a department head also gets a line of department counters
(overdue, due today, in review, blocked), which is a reason to send it on its own;
a system admin gets whatever their post gives them. A task is someone's own when
they are responsible or a participant, or the reviewer while it is in review. The
Telegram task menu shares these sections, so it now lists tasks where the person
is a participant.

The Monday digest (`weekly.monday_digest`) is removed: the morning digest says
more. It was also where system admins got counts over every open task.
### Fixed — task panel on a phone: pencils can be tapped, person search on iOS

In Ukrainian the caption of "Responsible" and "Reviewer" did not fit its 120px
column, so the pencil was squeezed to 14px and slid under the value, which took the tap.
While editing on a phone each caption now has its own line, with the pencil at its far
end; from 480px the caption column is 11rem. On touch screens the `ds-select` field is
16px, because iOS zooms the page when a smaller field takes focus and the list then no
longer lines up with the zoomed view.

### Changed — the blocking reason can be edited while a task is blocked

The reason can change while the task stays blocked, so in edit mode the task panel
now offers to edit it. Everyone who may move the work forward can do so, including
the responsible, who can't edit the rest of the task. Each change goes into the
history with the new reason, the author and the department chief get a notification,
and the time spent blocked keeps counting from the original block.

### Added — task menu in Telegram

`/today`, or any message to the bot from a linked chat, opens the Today sections
as buttons with counts: overdue, due today, awaiting my review, blocked, ready to
start, plus "in progress", which Today doesn't have. A section lists up to 5 tasks
and links to the web for the rest; a task opens as a card in Telegram with the
moves this person may make and a link to the web. Closing and accepting ask first,
because a close records a bonus. Moves run through the same handler as the web,
and every click re-reads the person and the task. A restricted task's card shows
the title and facts only. Blocking, comments and check-ins need typing and stay in
the web.

Alerts carry an "open task" button. The morning digest is now the menu itself, and
a task ready to start counts as a reason to send it; work merely in progress does
not.

### Added — Telegram: a new task has come to you

When a task is released from draft to "ready to start", its responsible and
participants get a message, except whoever released it. Quiet hours apply: at night
nothing is sent, and the responsible find the task in the morning digest. A return
to "ready to start" from work sends nothing; neither does an ops task started
directly.

### Fixed — task panel view mode: the moves a task is opened for

- The clock works in view mode: "start work", the running time and "stop"
  show for whoever can progress the task. A running timer was hidden until
  the panel was switched to edit mode. Logging time by hand stays in edit mode.
- Checklist steps and checkpoints can be ticked in view mode (by whoever may
  manage / progress the task, as before); adding, renaming and reordering
  steps stay in edit mode.
- A watcher or a colleague with no edit mode can raise an escalation and give
  kudos again — view mode had hidden both from them for good.
- A status-menu action that opens a tab (unpack, check-in) and the `S`
  shortcut switch the panel to edit mode first; before, the click did nothing
  because the tab was not there.
- The mode button always reads "Edit" and shows as pressed while editing; the
  filled "Done" check read as "complete the task".
- Switching modes no longer shifts the checklist sideways (the drag grip hangs
  in the gutter), and field help stays quiet on hover in view mode too
  (`data-field-help="off"` on a region switches `[dsFieldHelp]` off).
- Details: the time log uses the same section header as the rest, and its
  total reads "2h 15m" rather than "2H 15M". "Add" on participants puts the
  caret in the person search. The kudos box closes only once kudos is sent.
- The mode button's tooltip names the `E` shortcut only where there is a
  keyboard.

### Added — task panel view and edit modes

The task panel opens to read. View mode shows only what the task has: the
filled content and properties (no pencils, no field help, no empty rows),
the checklist and checkpoints as they stand, the time spent as one line,
files without the drop zone, only the Details sections that have something
(the tab is hidden when none do), and in Activity the feed with a comment
box — no check-in or escalation composer, no comment edit. The status menu,
the reviewer's approve / send back, a deadline decision and resolving an
escalation stay in view mode: they are why a task gets opened. An "Edit"
button in the header (or `E`, which used to start editing the title) turns
on edit mode — the full panel as before, Unpack tab included. A draft opens
in edit mode for whoever may manage it. The mode is a display default; no
server rule changed.

### Changed — task panel Details: actions behind a button; comments only in Activity

- Details: every section (documentation, project, run, dependencies,
  participants, parent, subtasks, kudos) is one pattern — a caption row with
  its action on the right ("Add", or "Change" for participants), then its
  items. The pickers (wiki select, project select, dependency select, person
  picker, kudos input) open only when the action is pressed, with a cancel
  button and Escape; a select opens its list straight away where the browser
  allows it. The "nothing linked yet" sentences, the divider rules and the
  kudos box are gone; sections are set apart by space. The project reads as
  a linked row with its icon, like the other linked items.
- Overview no longer carries the latest comments and a comment box: comments
  live in the Activity feed only.

### Changed — task panel header and more menu

- The header layout from the phone applies on every width: the chips share
  the first row with the buttons, and the header menus (status, more) and
  the title take the panel's full width below — on desktop a short title
  wrapped beside the buttons' column and the more menu was as narrow as it.
- The more menu no longer copies a Markdown link: Telegram clients neither
  parse `[text](url)` typed or pasted (only the Bot API does) nor keep a
  pasted HTML link. Link, id and "id title" stay.
- "Save as template" is gone from the more menu (and from the panel).

### Fixed — task panel on a phone; person search lists under the keyboard

- `ds-select` (every person field: responsible, reviewer, participants,
  owner): the visual-viewport listener added for the phone keyboard threw on
  every event (`contains()` got the VisualViewport, not a Node), so the list
  never moved once the keyboard was up and stayed where it opened — under
  the keyboard or away from the field. Guarded; it now also follows the
  visual viewport's scroll (iOS brings the field into view after the
  keyboard), and a list opened upward counts from the layout viewport
  (`clientHeight`), not `innerHeight`, which differ on iOS.
- Field help no longer pops up when a tap focuses a field — it stayed for
  as long as the keyboard did and covered the fields above. Keyboard focus
  still shows it; a tap still flashes it briefly.
- Task panel header below 768px: the chips share the first row with the
  buttons and the title takes the full width (it was squeezed into half,
  a long title ran to six lines); "expand" is hidden there, the panel is
  already full width.
- Touch screens: the property edit pencils and the header chips get a 32px
  hit area (were 14–22px).
- A long URL in a description, "why" or comment wraps instead of pushing the
  panel into horizontal scroll (`.ds-rich { overflow-wrap: anywhere }`).
- Details: the "no wiki page" / "no dependencies" hints read as sentences,
  not as caps captions.

### Added — the short task id is unique, on show and understood by MCP

The short form of a task id ("T" + 8 hex, `Tc32d41b2`) is how a task is
named outside the app — links, chat, repos — and is now guaranteed to name
one task: every path that inserts a task (create, playbook run, recurring
worker, Notion import) takes its id from `tasks.NewTaskID`, which redraws
the UUID while its short form is taken. The task panel shows the short id in
the header chips (one click copies it), and the more menu copies the task
four ways: link, id, "id title", Markdown link (`[Tc32d41b2 Title](url)`,
with an HTML link alongside so Telegram, docs and mail paste a real link).
The MCP work-task tools take the full id, the short form, a longer prefix or
the task link (`/task/…`, `?open=…`); an ambiguous prefix answers
`E-BAD-INPUT` with the candidates; rows and `get_work_task` carry `ref`, the
short form to cite the task by.

### Added — "File #N" links where a file was pasted into a description

A picture or file pasted or dropped into a task's description is attached to
the task as before, and the text now gets a "File #N" link where the caret
was (N is its place in the task's Files). In the rendered description the
link opens the viewer for a picture and downloads anything else; a link to a
file removed since says so. `ds-rich-textarea`'s `filesPasted` now hands the
host the files and an `insertLink`, which puts the link at the remembered
caret once the upload is done. The create form, where the task has no id
yet, still only queues the files.

### Fixed — a picture pasted into a description became part of the text

Pasting a screenshot (or a file copied in Finder, which macOS hands over as
its icon) into the description editor let the browser insert it as an
inline `<img>` with the whole picture as a data: URI inside the stored HTML.
`ds-rich-textarea` now hands pasted or dropped files to its host
(`filesPasted`) instead: in the task panel they become task attachments (the
Files grid, viewer), in the create form they join the files attached on
create. Pictures in pasted HTML are cut out; the text stays. Pasted pictures
are named `screenshot-<local date-time>.<ext>` everywhere
(`namePastedFile`).

### Added — the expanded task panel uses two columns

Expanded on a screen 1024px or wider, the task panel splits in two: the
open tab (Overview, Activity, Unpack) on the left, the properties card and
the details (links, dependencies, participants, subtasks, time log, kudos)
in a column of their own on the right — no Details tab to switch to.
Collapsed, or on a narrower screen, the panel stays one column as before.

### Changed — task panel: properties card, Details tab, attachments in Overview

Deadline, owner, assignees and reviewer are one card of one-line rows —
icon and label, then the value — on a sunken background, instead of a
caption over every value. "Ask for more time" is an icon in the deadline
row. The "Task details" disclosure is now the **Details** tab (with a count):
links, wiki, run, project, dependencies, participants, subtasks, kudos and
the time log. The clock stays on Overview as a bar of its own, without the
"Time" heading: "Start work" (or the running time and Stop), the total, and a
pencil that opens logging time by hand. Attachments moved out of it into Overview — screenshots are
part of what the task says — as a thumbnail grid that opens the image viewer,
other files as rows, and a small "Add a file" control (`ds-file-drop
[compact]`) instead of the drop zone; dropping onto the block still uploads.
The remembered `taskPanel.detailsOpen` state is no longer read.

### Changed — task panel: one status menu instead of the guide strip and "Move to"

The status chip in the panel header opens the status menu: the stage's line
for the caller's role and its verbs ("Release", "Unpack", "Send for review")
first, then every other move the caller may make. The "your next move" strip
under the header and the "Move to" row near the comments are gone — they
split one action over two places. The stage's time hint (overdue, deadline
soon, not unpacked, no check-in) is a chip next to the status, replacing the
plain "overdue" chip. Copy link, save as template, delete and delete forever
moved into a "more" menu in the header, freeing the row at the bottom of
Overview. The reviewer's approve / send back block stays. Header menus open
one at a time; `S` still runs the stage's first verb.

### Fixed — task pictures and attachments: they show, open and download; assignees can attach

`GET /files/{id}` takes the token in the Authorization header only, so the
`<img src>` thumbnails and `<a href>` downloads of task attachments and
comment files got 401 — pictures never showed. They now load through
HttpClient: `ds-file-src` (moved from the wiki into the design system) for
pictures, `StoredFileService` for downloads. A picture opens in the new
`ds-image-viewer` (above the task drawer, previous / next, arrow keys,
download) instead of a new tab. A read-only file list (`ds-file-drop`
disabled) no longer blocks opening its files.

Attaching to a task or a comment needed CanManageTask, so the assignee
writing a comment with a screenshot got 403 on the file. The gate is now
CanProgressTask — whoever moves the task along. A screenshot pasted into
either comment box (Ctrl+V / Cmd+V) joins the comment's attachments, and the
Overview's recent comments show their attachments too. HEIC stays a file to
download: only Safari renders it.

### Changed — board and list filters: four fields of one kind, project instead of department

The filter sheet of the board and the task list is now a grid of four
fields of the same shape — People, Tags, Units, Projects — each a
`ds-multi-select`: type, pick, the value becomes a chip, type the next.
Within a field a task matches any picked value, across fields all of them.
Options come from the tasks on screen, so the sheet stays the same size
however many tags or projects there are. "My zone" is an option of Units;
Projects offers "No project". People lists everyone responsible for a
loaded task (was: only a chief's own team, one person at a time). The
"Departments" filter — the free-text department of a task's project on the
board, the assignee's department in the list — is gone; Projects replaces
it. Sort (board) and Group by (list) are now design-system selects in the
row above the fields.

Links and saved views keep working: `responsible`, `tag`, `role`, `zone`
take comma lists (a single value reads as a list of one), `project` is new,
`dept` is no longer read.

### Added — short task links and task ids that find the task

`/task/Tc32d41b2` opens a task by its id or the leading part of it (at least
6 hex digits; the `T` and the case are optional). One match opens the task
panel on the board; a prefix shared by several tasks lists them to pick
from; a task the caller cannot read reads as not found. Behind it,
`GET /tasks/resolve/{ref}` resolves within the caller's visibility. The
panel's "Copy link" now copies this short form, and the MCP task tools hand
it out as `url`. Task ids written in comments and descriptions — `Tc32d41b2`
or a full id — render as links to it. Search on the board, the task list
and `GET /tasks?search=` (so MCP `list_work_tasks`) also matches a task id
or its start. Old `/work/board?open=` links keep working.
### Changed — Telegram alerts: recipients, repeats, activity

- Task alerts go to the responsible people only: deadline today, overdue, a
  week without a check-in, kudos and the L1 escalation. The author and owner
  no longer get them unless they are responsible, which the author is by
  default. L2/L3 escalations reach the responsible plus zone managers and
  admins, without the author. Before, "a week without a check-in" reached the
  author alone.
- The overdue alert fires once per deadline instead of every day. Moving the
  deadline re-arms it. The morning digest still counts overdue tasks.
- The Monday digest's "no check-in" counter uses the alert's rule: tasks in
  work with no check-in and no update for 7 days. It used to count every open
  task without a recent check-in, drafts and blocked ones included.
- Recipient lookups ignore email case, so an address spelled differently on a
  task no longer drops the message.

### Removed — Telegram reminder about unpacking

Unpacking is optional, so the bot no longer sends "task not unpacked for 48h"
to the author (`daily.unpack_alert`). The `notified_unpack_at` stamp is gone
from the task model; values already stored are ignored. The task panel's
"not unpacked for Nh" hint is gone with it.

### Added — MCP: the 1C employee register

`list_employees` lists everyone 1C pushes as `Справочник.Сотрудники`, with the
1C ref (`ref`, the UUID other systems keep as `external_id`), name, email,
account state and every post held — main or part-time, with the department.
Filters: `department` (part of the unit name), `query` (name, email or ref
words), `state` (default: active and no_login; `all` adds people deleted in
1C), paged by 50. Unlike `find_people` it includes the no_login accounts —
people 1C sends without an email, who cannot sign in and so never appear in
the staff directory. System admins only; no contact or HR data.

### Changed — closed tasks hidden in a project and a person's profile

A project's task list and a person's profile show only active work by
default; closed and archived tasks come back with "Show closed · N". The
profile now lists up to 50 active tasks (was 10) and, behind the toggle, up
to 50 closed or archived ones from all time, newest first, with the closing
date. Paging for longer lists is a follow-up.

### Changed — tag filter: a search box instead of a wall of chips

The Tags filter on the board and the task list was one chip per tag and took
over the filter sheet. It is now a single field: type and pick a tag from the
suggestions; the cross clears it. Still one tag at a time, `?tag=` links and
saved views keep working.

### Added — MCP: list the tasks outside any project

`list_work_tasks` takes `project: none` for the tasks not linked to any
project — before, `none` was rejected and the agent had to page through the
whole board to find them.

### Changed — board cards: priority dot and a red lock

A board card shows its priority as a coloured dot in the top-right corner,
as the project cards do, instead of a text chip; the task list keeps the
labelled chips. The lock on a closed task is red, as in the task panel.

### Changed — the projects page: priority first, inactive out of the way

Cards no longer carry an "Active" chip. Completed and archived projects are
hidden until "Show inactive" is switched on (remembered per device), and then
show greyed among the active ones; the status filter chips are gone. Priority
is a coloured dot in the card's corner instead of a text chip, and cards are
ordered by it, highest first.

### Changed — a task shows its project at a glance

The task panel kept the project behind the "Details" disclosure, so an open
task did not say which project it belonged to. The project now sits as a chip
next to the status and links to the project page; linking and unlinking stay
in Details. The task list gets a "Project" column, on by default for new
layouts (a saved column choice keeps it off until picked in "Columns").

### Changed — the org chart lists current employees only

"Outside the structure" on the Team page was mostly people who had left and
bots. The chart now shows only accounts linked to 1C and not deactivated, so
that section lists a current employee the tree lost. People who left get an
admins-only "Deactivated" section; bots and hand-made accounts stay on the
users screen.

### Added — visibility levels for tasks and projects

A task can now be opened for reading beyond its department: "All chiefs" or
"Everyone", chosen with the lock in one selector (closed / by department /
all chiefs / everyone) by the task's author or an admin. A project carries
the same level for all its tasks; a task reads at the wider of its own and
its project's. Such readers see the task in lists and can open it, but get
no rights, no notifications and cannot comment, give kudos or escalate. A closed task
stays closed whatever its project says. The MCP `create_work_task` /
`update_work_task` tools take `visibility` too.

### Fixed — a departed employee no longer blocks their address

When 1C moved an address onto someone and the row holding it belonged to a
person who had left (inactive, still linked to 1C), the push kept the address
back and logged a duplicate. Any inactive account now gives the address up
(its email is cleared); a live holder still keeps it.

### Fixed — units deleted in 1C are no longer reported as problems

A unit 1C deleted (deactivated in OpsCore) stays in the tree so old
references resolve, but the Integrations list kept reporting it — a test
position marked for deletion still showed as a vacant or duplicate chief
post. Problems on inactive units are no longer recorded, and an inactive
chief post no longer competes with the live one for a department's head.

### Fixed — people who left are no longer listed as having no position

1C retires every post of a deleted employee, so each former employee sat in
the Integrations problem list as `unassigned_employee` for good. Inactive
accounts are now skipped there (they still count as known, so their old
assignments don't read as `unknown_employee`). The row's explanation names
what to check in 1C — no record, a future date, a position marked for
deletion — and the list's footnote no longer claims nothing needs fixing.

### Changed — the org chart lists people under every post they hold

Someone with several actual 1C posts now appears under each of them on the
Team org chart, part-time ones marked "part-time", so a department headed
part-time shows its head. Department and company counts are of distinct
people. The profile hints no longer say part-time posts never affect access.

### Fixed — a chief post held part-time makes its holder the head

A department's head is whoever holds its chief post through any actual 1C
row, `Совместитель` included; before, only primary posts counted, so a CMO
who also runs the product department part-time had chief scope over
marketing alone, product showed `vacant_chief_position`, and its people's
chief resolved further up. A full-time holder still wins a double-staffed
chief post. Department membership stays with the primary post, so an
ordinary secondary post still grants nothing. The responsibility map lists
part-time holders of a position too.

### Changed — projects belong to a department

A project's department is now a unit of the 1C org structure (`ownerUnitId`)
instead of free text: a "Department" select for admins and chiefs, else the
first responsible's unit or the author's; the list filters by it. The free
text was mapped to units by name at boot. The chief of that department edits
the project (deleting stays with the author and admins), and the project's
responsible follow the task assignment rule. Tasks are filed under a project
by admins, chiefs and the project's responsible only — the pickers offer just
those projects — and a new task inherits the project's responsible and
department; a chief reassigns it afterwards.

### Changed — chiefs hand tasks to other departments

A chief now puts a task on themselves, their own people and any other
department's chief (`tasks.Assignable`; a plain employee still only on
themselves), and files a task under any department (`tasks.CanRouteTo`): a
"Department" select in the create form and in the task card for admins and
chiefs. Without a choice the task goes to the first responsible's unit — for
a chief, the unit they run — and reassigning to another department's chief
moves it there. That chief then manages the task and puts it on their own
people. `GET /people` flags other chiefs as assignable for a chief.

### Added — MCP ticks checklist steps

`add_step_work_task` adds a checklist item and `update_step_work_task` ticks,
unticks or renames one, through the same REST handlers as the UI
(`POST /tasks/{id}/steps`, `PATCH /tasks/{id}/steps/{stepId}`, progress rights).
`get_work_task` now gives step rows their `id`, and a check-in row shows its
metric, which was stored but not returned.

### Changed — the reviewer sees the task in "Mine" from the start

A task showed up in its reviewer's "Mine" only once it reached
`awaiting_review`, so a reviewer could not follow the work they would sign
off. The reviewer now counts as attached in every status — the board and
timeline "Mine" lens, `GET /tasks?lens=mine`, the calendar and MCP
`list_work_tasks` (`tasks.Task.IsMine`, `Query.AttachedTo`, `taskIsMine`).

### Added — MCP finds people by name

`find_people` searches the staff directory (`GET /people`, as the caller) by
the pickers' rule — every word anywhere in name or email, any order — so
a first name, a piece of a surname or part of an email finds the account with its email,
position, department and whether the caller may assign it. `responsible` and
`reviewer` of `create_work_task` / `update_work_task` take a name too when it
matches exactly one person; several matches are refused with the candidates
listed, no guess is made.

### Fixed — a 1C push no longer fails on an address another account holds

When 1C moved an address onto a person and another row still held it, the
whole update (name included) failed with a duplicate-key error and the batch
stopped there. Now the leftover of an earlier merge gives the address up, and
a live account keeps it: the address change is held back with a note in the
sync log, the rest of the row is applied. A merge now also frees the absorbed
account's address, and the org chart hides merge leftovers like the users list.

### Changed — names read "First name Surname"

People were shown as 1C composes them, "Surname First name Patronymic". OpsCore
now stores the parts separately (`users.last_name` / `first_name` /
`middle_name`, from 1C's `Фамилия` / `Имя` / `Отчество`, recovered from a
three-word Description when `Имя` is blank) and shows "First name Surname"
everywhere (`auth.DisplayName`). On boot, existing 1C users get their parts
from the stored name, and every copy of a name kept next to an email — task
people, comments, check-ins, history, projects, routines, leave, bonuses,
notifications — is rewritten to the current form; the same rewrite runs after
a 1C push or an admin edit renames someone. The staff directory sorts by
surname. People 1C sent without a first name or surname are listed on the 1C
health screen as "Incomplete name" — fixed by filling the fields in 1C.

### Changed — one person search everywhere

Picking a person — a task's responsible, reviewer and participants, a
project's people, a routine's assignee — now goes through one field
(`<ds-person-picker>`) with one search rule (`ui/search.ts`): every typed
word, anywhere in the name or email, in any order, and the typed text stays
visible. The start of a first name, a full name in either order and part of an email all find the same person;
before, only the first letters of the surname did. The same rule now drives
every `ds-select`.

The pickers read a new directory, `GET /people`, open to every signed-in user
(name, email, post, department — no HR fields) and flagged with who the caller
may assign. Quick create used to build its list from cached tasks, so someone
new could not pick anyone; the project form hid its people fields from anyone
who could not read `/users`; and editing a project had no people fields at all.

### Fixed — creating a task no longer lets anyone assign anyone

`POST /tasks` (and so the MCP `create_work_task` tool) put the task on
whoever was named in `responsible[]`, with no permission check. It now uses
the rule recurring specs already had (`tasks.Assignable`): yourself always,
anyone else only as a system admin or as the chief over that person's unit —
403 `assign_forbidden`, shown translated in both create forms. Reassigning
through `PATCH /tasks/{id}` now also checks each newly added person's own unit,
not only the task's.

### Fixed — closed tasks keep no open escalations

Closing or archiving a task (move, bulk move, delete) now resolves the
escalations it still had open, so a task closed after a missed deadline stops
counting in `activeEscalations`, the open-escalations report and the digest.
A pass on every boot resolves the ones left open on tasks finished earlier.

### Changed — Team: a compact org chart in department → post → people order

People hung off their department, so a department listed its people first
and then a run of empty post rows. They now sit under their post: department,
then each post with the people holding it (a post nobody holds is left out).
Rows are a dense list instead of one bordered card per row; the chart has a
search (person, email, post or department), a department picker and
foldable departments with head counts. The "Platform admin" chips are gone —
a person opens their profile instead, and the profile's back link returns to
Team when you came from there (`/people/:email?from=team`), not to Analytics.

### Added — edit and delete your own comments; check-ins and comment edits over MCP

The author of a comment can now change or remove it: pencil and bin icons
on their own comments, in the Overview list and the Activity feed. An edited
comment is marked "edited"; a deleted one takes its attached files with it.
Nobody else — not a chief, not an admin — can change someone's comment.
API: `PATCH` / `DELETE /tasks/{id}/comments/{commentId}`. MCP gained
`checkin_work_task` (progress + next step, optional metric and blockers),
`edit_comment_work_task` and `delete_comment_work_task`; `get_work_task`
comment rows now carry `id` and `byEmail`.

### Added — edit a task's description, why and success criteria in place

The description could only be written at creation, and "why" / "success
criteria" only through unpack. The task panel now has "Edit" under the
content block (and "Add description" on a task without one) for the author,
the chief over the task's unit and admins: description (rich text), why and
success criteria in one form. `PATCH /tasks/{id}` accepts `description`,
`why`, `successCriteria`; an unpacked task can't have why / success criteria
cleared (422 `missing_purpose`). Changes reach the responsible and the author
as a "changed" notification. MCP `update_work_task` takes the same three
fields.

### Changed — one Mine / My team / All lens across Work, "Mine" by default

The board, table, calendar and timeline share one scope control and one
value: pick "Mine" on the board and the other three views open on "Mine"
too. Work opens on the last choice, "Mine" for a first visit. The table
gained the lens, the timeline moved it out of the filter sheet and gained
"My team", the calendar gained "All" (`GET /calendar/events?scope=all`: the
deadlines of every task you can see). Old `?scope=reports` / `?scope=me`
links keep working. The calendar now answers an unknown `scope` with 400
`invalid_scope` instead of treating it as `team`. Projects got a
"Mine / All" switch (mine = responsible or participant — as with tasks,
authorship does not count), also remembered.

### Added — project slug and create_project over MCP

A project has a slug — the repository name for a product, a short handle
for an initiative — required at create, unique regardless of case, and never
changed afterwards; the name stays free text. Tasks and MCP tools link by
the slug (the name still works as a fallback). New MCP tool
`create_project` creates a product or an initiative inside a product.

### Added — projects over MCP

`list_projects` lists the projects (products first, initiatives with their
product). `list_work_tasks` filters by `project`, `create_work_task` and
`update_work_task` take `project` by name (`none` detaches), and task rows
and `get_work_task` carry the project's name.

### Added — projects are products or initiatives

A project now has a kind. A **product** is a standing system — a service, an
app — that never completes: no dates, success criteria, completion %, KPI or
target metrics, and its status is active or archived. An **initiative** is
what projects were until now — a goal and an end — and may sit inside a
product. Both carry links (repository, production, docs). A product's page
lists its initiatives; deleting a product leaves them standing alone.
Existing projects become initiatives on boot. API: `kind`, `parentId`,
`links` on create / patch / get, `initiatives` on a product's detail; 422
`not_for_product`, `invalid_parent`, `invalid_link`,
`product_has_initiatives`.

### Added — reviewer: who signs the finished work off

Tasks carry a `reviewer`, chosen by the author. With one, finishing sends the
task to review and only the reviewer (or an admin) closes it — or sends it
back; the author and the chief no longer close past a reviewer the author
named. With none, the doer closes the task straight from work. New tasks get
the author as reviewer, except ops tasks and tasks the author does
themselves; quick-create has an "I review it" tick for delegated work, and the
task panel shows and edits the field. Existing tasks are backfilled on boot
with the same rule (`mongox.MigrateTaskReviewer`), so work that went to its
author for review still does. The reviewer sees the task even when it is
restricted, is pinged when work reaches review, and finds it in Today's
review bucket and the Telegram digest. API: `reviewer` on create / patch /
get, 422 `reviewer_is_responsible`; MCP `create_work_task` /
`update_work_task` take `reviewer` (`none` = no review). Ops tasks keep their
direct close because they have no reviewer — `OpsTransitions` lost its
`→ closed` entries to `NoReviewTransitions`.

### Changed — "Mine" means you are doing it, not that you created it

"Mine" counted tasks the caller had created: a task you set for someone else
showed up as yours, while the same task filed by the helpdesk bot did not.
Mine is now one rule everywhere — the Work board and table count, the
timeline, the calendar's "me" scope, `GET /tasks?lens=mine` and MCP
`list_work_tasks`: owner, responsible, participant or watcher, plus tasks
awaiting your review. The calendar's team scope likewise drops the creator,
matching the "My team" chip.

### Changed — no "New task" button in the Work and My tasks headers

The Work screen (board / table / calendar / timeline) and My tasks duplicated
the floating "New task" button that is on every page. The header buttons are
gone; the FAB (and the C shortcut) is the create path everywhere.

### Changed — timeline opens with today near the left edge

The timeline window was today ± 28 days, so today landed far right and the
weeks ahead were off-screen. It is now 7 days before today and 49 after (same
57 columns); the < / > buttons still shift it by a week.

### Changed — restricted tasks show a lock, not "Closed"

The "Closed" label on restricted tasks read like the *closed* status. The board
card now shows only a lock icon (tooltip "Access restricted"); the task panel
always shows the lock — red when access is restricted, grey when it is not —
with the open/restrict toggle on it for the creator and admins. "Closed task"
wording is replaced by "Restricted access" in the create form and hints.

### Added — AI assistant (draft the unpack with AI)

New `ai` module, configured on the admin screen **AI assistant** (`/ai`):
on/off switch, Anthropic API key (write-only — only its last four characters
are ever shown), default model (Claude Haiku 5.5 / Sonnet 5.5 / Opus 5.5, with
prices), a key test, and usage stats — 30-day calls, failures, tokens and
estimated cost per model, all-time totals, and the latest requests.

On a task's Unpack tab, admins and chiefs get **Draft the unpack with AI**: pick
a model, and the why / success criteria / how / resources / report-to fields
and checkpoints are filled from the task's content. Nothing is saved until the
person presses the usual unpack button; **Put it back** restores the form.
Limited to 30 requests per person per hour.

### Changed — unpacking is optional

A draft can be released to work without unpacking. The release itself stays
the author's / chief's / admin's call; `not_unpacked` is no longer returned.
The Unpack tab, its required fields, and the "not unpacked yet" nudges stay.

### Added — copy a link to a task

A link icon in the task panel header copies the task's direct link
(`/work/board?open=<id>`). Opening any deep link while signed out now returns
to it after login instead of dropping the user on `/work`.

### Added — reassign a task from the task panel

The server has accepted `responsible` on `PATCH /tasks/{id}` for a while, but
the panel only listed the assignees. An admin or a chief over the task's unit
can now add people (picked from the user directory or by email) and remove
them, down to the last one. People who become responsible get the same
"you were assigned" notification as at creation, instead of a generic
"task changed" one.

### Changed — task history shows names, not emails

The Activity feed named whoever moved a task by their email ("name@… moved
Awaiting review → Closed"). History entries now carry the person's name
(`history[].byName`); entries written before this are filled in once from the
user list on the next API start.

### Fixed — layout across screens

Comment box in the task panel now spans the panel; Today, Overview and the
other capped pages are centred; wide tables scroll inside their card instead
of overflowing; dense tile grids and page headers collapse properly on narrow
screens.

### Changed — Work shows tasks first

Filter rows (tags, units, departments, person), sort, "save view" and
"select" sat above the board and took half the screen on desktop and most of
it on a phone. They now open from a "Filters" button at the end of the
toolbar, which shows how many filters are on and offers "Reset" beside it.
On desktop the filters open as a panel under the toolbar; on a phone, as a
sheet from the bottom. The page title, the view switch and "New task" share
one row (on a phone, "New task" gives way to the round + button). On a phone
the board shows one status at a time: a strip above it lists every status
with its count, and you tap one to see it. List and Timeline get the same
filters button, and Calendar puts the month and the me/team switch on one
row.

### Changed — the task panel leads with what the task says

The description, why, success criteria, the brief from unpacking, the target
metric and the learning note used to be hidden under "Task details". They
now open the Overview tab; a long text is cut to a few lines with "Show all".
Task details keeps the reference material: links, project, dependencies,
files, subtasks. The "add why and success criteria to unpack" banner is gone
— a warning mark on the Unpack tab says the same thing (hover it for the
text). Banners that carry an action, such as "check in" or "send for
review", stay.

### Fixed — Work › List was empty on a phone

A task with no one assigned stopped the phone's card list from rendering, so
the list stayed blank even though it reported tasks.

### Added — closed tasks

A task can be marked closed when it is created (or later by its author or an
admin, with the lock in the task panel). A closed task is seen only by the
people on it and by system admins: not by the rest of the department, not by
chiefs up the chain, and it stays out of reports, analytics and digests.
Meant for work whose details are sensitive — infrastructure addresses,
accounts, paths. AI agents can set it too (`restricted` on the MCP task tools).

### Security — task data reaches only people who may read the task

Live updates used to push every task change — title, description, comments —
to every signed-in browser, whatever the visibility rules said. They now go
only to people who can open that task. The same rule now also guards task and
comment attachments (any signed-in user could download them), the task list
inside a project page (it showed every task of the project) and kudos (could
be given on a task you cannot see).

Live updates also stop when the sign-in they were opened with expires: the
browser refreshes it and reconnects on its own, and re-reads the task list
after any reconnect so nothing missed in between is lost. Signing out now
reloads the page, so nothing of the previous user stays in memory for the
next one, and the app no longer keeps API answers in its offline cache — that
cache was shared by everyone who signed in on the same browser.

### Fixed — archiving a closed task no longer erases its lesson

Moving a closed task to the archive used to wipe the "what did this teach us"
note captured when it was closed, as if the task had been reopened. Only a
real reopen clears it now; archived tasks keep their note (bulk archive
already did).

### Added — work tasks writable over MCP (opt-in)

An AI agent connected to OpsCore can now create tasks, change their title,
priority, dates, tags or assignees, move them between statuses and comment
on them — acting as the signed-in person, with exactly their rights. Every
call goes through the same code as the web app, so the same rules,
notifications and live updates apply. Off unless `mcp.work_tasks_write`
(`OPSCORE_MCP_WORK_TASKS_WRITE`, CI var `MCP_WORK_TASKS_WRITE`) is on together
with the read tools.

### Added — lightweight ops tasks (tag `ops`)

Tasks tagged `ops` skip the ceremony that suits business work but not
operations chores: the deadline is optional (the full create form drops the
required mark once the tag is added), there is no unpack step and no 48-hour
"not unpacked" reminder, and the board and task panel offer
`draft → in progress → closed` (and `blocked → closed`) directly. Closing that
way is the doer's call — responsible, author or admin — since there is no
review step. Everything else about the workflow, permissions and visibility is
unchanged.

### Added — work tasks over MCP (opt-in)

The MCP endpoint can now answer about the board, not only the
responsibility map: `list_work_tasks` (mine or everything visible; open by
default; overdue / due this week; tag; title search; nearest deadline
first) and `get_work_task` (the brief as plain text, steps, checkpoints,
open escalations, latest comments and check-ins, deep link). Reads are live
and scoped exactly like `GET /tasks`. Off unless `mcp.work_tasks`
(`OPSCORE_MCP_WORK_TASKS`, CI var `MCP_WORK_TASKS`) is true — with the flag
off the tools are not registered and the graph tools are unchanged.

### Added — tasks can link to wiki documentation

Task details get a "Documentation" block: whoever can edit the task picks
handbook articles or portal documents from /wiki, and everyone who can see the
task opens them in one click. Stored as refs (`wikiLinks`: `article:<slug>` /
`doc:<id>`) via `PATCH /tasks/{id}`, so titles always follow the current
language and the document's current name; a page that was removed shows as
unavailable until someone unlinks it.
Links can also be picked while creating a task — under "More" in the quick-create
dialog and in the Extras section of the full form (`wikiLinks` on `POST /tasks`).

### Added — admins can permanently delete a playbook run

System admins get a "Delete" button on every run (playbooks list and run page,
any status, active included). It removes the run and all of its tasks for good,
with the same cascade as the task hard delete — comments, files, inbox rows and
bonus records go too. `DELETE /api/v1/runs/{id}`, admin-only. Cancelling a run
(archive its tasks) stays the everyday path for creators and chiefs.

### Changed — playbook step role is picked from the 1C positions

The "Role" column of the playbook editor was a free-text box. It is now a
searchable dropdown of 1C positions (the same list the responsibility matrix
uses), saved as the step's `ownerUnitId`. On launch the step's task is filed
under that position's department, and the launch dialog's per-role assignment
lists positions by name. Steps saved with an old text role keep it (shown as
"Legacy role: …" in the editor) until a position is picked.

Fixed alongside: editing a playbook in the UI used to drop the steps'
`ownerUnitId` (backfilled by the role migration) on save.

### Added — people can find and connect the Telegram bot themselves

Until now the bot's handle wasn't shown anywhere in the app. It now appears in
three places, and the handle is read from the bot itself (`getMe`), so no
config or GitHub variable is needed:
- **/me → Telegram**: `@handle`, an "Open in Telegram" deep link, a QR code
  (desktop), step-by-step instructions, and pause/resume/unlink once linked.
- **Today**: a banner for anyone not linked yet ("Later" hides it for two
  weeks on that device).
- **Admin user page**: the bot link with a copy button, to send to someone.

Linking: after sending their email to the bot, the user picks where the code
goes — **by email** (as before) or **In OpsCore**, where it shows on /me live
together with the Telegram account that asked for it. New endpoints
`GET /telegram`, `POST /telegram/pause`, `DELETE /telegram`. New primitive
`<ds-qr>`; `<ds-button>` takes `[href]` for external links.

### Added — API log file and an admin Logs screen

The API now writes its log to daily JSONL files next to `log_path`
(`/var/log/opscore/api-YYYY-MM-DD.log` in production, dated in `time_zone`).
Files older than `log_retention_days` (default 14) are pruned. Until now
`log_path` was read but never used, and everything went only to journald.
stdout/journald output is unchanged. `log_path: stdout` (the dev default)
keeps the file off.

System admins get a new **Logs** screen (`/logs`, under Management). It shows
the last `log_buffer` (default 5000) records the API holds in memory:
- per-level counters and a last-hour activity chart;
- level, text and "hide HTTP" filters;
- live tail that polls every 2 s and pauses when the tab is hidden;
- expandable rows with copy-as-JSON, and JSONL export.

Backed by `GET /admin/logs` (system admin).

### Changed — everyone can read the responsibility map

`/responsibility` (process catalog + responsibility matrix) is now open to
every signed-in user, not just admins and chiefs — the server already served
these reads to anyone. Employees get it read-only: no add/edit/delete, no
import, and none of the data-quality tooling (red unlinked marks, the
unlinked-only and duplicates-only filters), since they can't fix anything
there. They land on the matrix narrowed to their own rows ("Mine"), and see
the sheet's names for employees without needing the chief-only `/users`
list. The import page and all writes stay admin/chief-only.

The view is now in the URL: `?view=matrix|processes`, `?tab=tree|table` and
`?mine=1|0`, with each person's default left out, so a reload or a shared
link keeps your place and `/responsibility` stays the canonical address.

### Added — pick who a routine's tasks land on

Admins and chiefs now choose the responsible people when creating a routine
(it used to always assign the author). An admin can pick anyone; a chief can
pick people in the units they head. Everyone else's routines stay on
themselves — the server enforces this on `POST`/`PATCH /recurring` with
`CanAssignTask` against each new assignee's unit (`403 forbidden`); people
already on a spec are not re-checked, so a re-org never locks the author out
of pausing it. The routines list shows a Responsible column.

### Added — hover help on form fields

Newcomers met terms like macroprocess, unpack, check-in, escalation level,
1C position or matrix row with nothing to explain them. Form fields across
the app now carry a short explanation (UK + EN, under `fieldHelp.*`) that
appears when you hover the field's name or the input, or focus the input
from the keyboard; a small info mark next to the name shows that help is
there. New design-system pieces: `[dsFieldHelp]` (a `[dsTooltip]` with a
short hover delay, for a field wrapper), `<ds-help-tip />` (the info mark),
and a `help` input on `<ds-input>` / `<ds-select>`. Only one tooltip is
shown at a time now, so field help never stacks with a disabled-reason
tooltip. Anyone who already knows the terms can switch hints off under
**Field hints** in the user menu (next to theme and density); the choice is
kept per device like those two. The recurring "time" hint also no longer claims the deadline is
set 24h later — it is that day at the given time.

### Fixed — dialogs hidden behind the task drawer, and a UI-wide review

The task drawer and the BP form sat at z-index 1001 and every dialog at
1000, so a confirm or prompt raised from a drawer ("Delete?", the blocked
reason) rendered underneath it. On a phone the drawer is full-width, so the
dialog was invisible. Layers now come from one scale in `tokens.css`
(`--z-dropdown` … `--z-tooltip`): drawer < palette/quick-create < modal <
select popover < toast < tooltip. Esc is owned by the top layer only
(`ui/overlay.ts`), so it no longer closes a dialog *and* the drawer under it,
and global shortcuts (C, Ctrl/Cmd+K, ?) do nothing while a dialog is open.

The same review fixed, among others:
- **Security:** the rich-text editor wrote template HTML into the page
  unsanitised; it now sanitises on write and on paste.
- **Broken screens and controls:** the org chart on /team threw on every
  render. Task-table search, Gantt "hide done", the BP 7/7 score, and the
  new-task owner/tag/people suggestions never updated.
- **Data loss and wrong actions:** saving a playbook dropped its step
  dependencies. Adding a responsible person could submit the new-task form.
  After creating a user, the page turned into an edit form.
- **Task drawer states:** on a cold page or a deep link the drawer loaded
  forever; it now fetches the task, or says it is not available.
  It also re-requested `/projects` (and, on an empty board, `/tasks`) in an
  endless loop for anyone with none — enough to freeze the page.
- **Mobile layout:** toasts, the FAB, the kanban bulk bar, the notifications
  panel, the timer pill and the sticky import bars no longer cover the bottom
  nav or page content. Several grids no longer force horizontal scrolling at
  360px. The shell no longer loses all navigation at fractional widths
  between 767 and 768px.
- **Loading and error states:** screens that used to show "empty" while
  loading or after a failed load now show loading, error and retry states.
- **Ukrainian dates:** date pipes now use Ukrainian month and day names.
- **Accessibility:** focus trap and restore in dialogs, the palette,
  quick-create and the mobile sheet; accessible names on icon-only buttons;
  keyboard-reachable rows and cards.

### Fixed — Library templates table broke on every visit

A template saved without steps was stored as `steps: null`, and the table's
`t.steps.length` threw during render. The throw cut each row short: author,
date and the Edit/Delete buttons never appeared, even for an admin. Each
navigation away and back left the view more broken. The server now always
returns `steps: []` (normalised on read, so old rows are covered too), and the
client store guards older payloads.

### Added — templates are usable from where tasks are made

The template picker used to live behind "Show advanced" on the full form,
so in practice nobody found it. Now there are three ways in:
- Each Library template has a **Create task** button, which opens the full
  form pre-filled (`/tasks/new?template=<id>`).
- The picker sits at the top of the full form.
- The quick-create overlay has the same picker. It sends the template's
  description, process and checklist steps too, and hands the pick over when
  you switch to "Full form".

One mapping (`taskFieldsFromTemplate`) serves both surfaces. The picker's hint
no longer claims a template fills "why" and success criteria (it never did).

### Fixed — creating a task from a template failed with "invalid body"

The server dropped `ownerRole` from `POST /tasks` with the legacy process-role
axis and decodes with `DisallowUnknownFields`, but the client kept sending it.
"Save as template" stores the task's unit in the template's `ownerRole`, so
every task made from such a template was rejected with 400 `invalid_json`. The
full form broke the same way whenever a macro-process was picked, because that
also filled `ownerRole`. The client no longer sends it. `ownerRole` and the
dead singular `targetMetric` are gone from `CreateTaskPayload`, so the compiler
catches a stale field instead of the server rejecting it at runtime.

### Fixed — "Check in" opened Overview instead of the check-in form

When Check-ins was folded into the Activity tab, `stages.json` still pointed
the in-progress "check in" action at the old `checkins` tab. The panel treated
the unknown tab as Overview. The action now targets `activity` with the new
optional `composer: "checkin"`, which also selects the check-in form.
`KnownTabs` in the stages spec lists only the three real tabs, so CI now
rejects a dead tab name.

### Added — checkpoints can be ticked

Checkpoints set at unpack were display-only. Nothing ever wrote `done_at`, and
the list sat collapsed under Task details. The new
`POST /tasks/:id/checkpoints/:cpId` endpoint (`{done}`, gated like a check-in)
ticks or unticks one. The panel shows checkpoints in the visible layer under
the checklist, with a tick button, a done count, a one-line explanation and a
red date on an overdue one.

### Fixed — a task created without "why" could never be unpacked

"Why" and success criteria are optional at create and required at unpack. The
Unpack tab had no fields for them and never sent them, so on such a task the
button always failed with the server's raw English text ("…fill them in the
form or beforehand via patch"). The Unpack form now has both fields,
pre-filled from the task and required. It checks all required fields before
sending, and every unpack refusal (`missing_fields`, `missing_purpose`,
`missing_checkpoints`, `invalid_checkpoint`, `forbidden`, `not_found`) shows a
translated message instead of server text.

### Fixed — rich-text placeholder floated over the page

The Description placeholder ("Context, details, links, notes…") was absolutely
positioned with no positioned ancestor. It stayed pinned on screen over other
UI while the form scrolled. It is now anchored to its editor.

### Added — "Only mine" filter in Library

Templates and Routines each have an "Only mine" checkbox, on by default. It
resets on every visit.

### Changed — every user can write their own routines

Library (templates + routines) and the Work screen's list view were chief-only
in the UI, although the server never gated them: both landed behind a guard in
the nav consolidation, which guarded whatever the sidebar happened to hide.
They are open to everyone now. Editing, pausing and deleting a routine or a
template stays creator-or-admin on the server, and the routine pill is disabled
on someone else's row instead of answering with a 403. The list view shows the
same server-scoped `GET /tasks` the board does, so nothing new becomes visible.

`GET /recurring` is now scoped for employees: they see the routines they wrote
and the ones that put work on them. Admins and chiefs still see the whole
library.

Tasks spawned by a routine now carry the routine's author as their creator
(was `"system"`), and a routine with no backfilled unit routes its task the way
`POST /tasks` does: the first responsible person's unit, else the author's.
Before this, a routine task was usually unrouted and authored by nobody, so only
an admin could sign it off, move its deadline or delete it. That was already
true for chiefs' routines.

Playbooks stay chief-tier: the server gates their writes to chiefs and admins.
Business processes also stay chief-tier in the UI, by product choice; the
server does not gate `POST /bp`.

### Added — admin hard delete for test tasks

A system admin can now permanently delete any task from the task panel
("Delete permanently"), next to the ordinary delete, which only archives. The new
`DELETE /api/v1/tasks/{id}/purge` and the existing kanban bulk delete
(`POST /tasks/bulk-delete`) now share one purge path. It removes the task together
with its inbox notifications, attached files and bonus records. It also drops the
task from other tasks' dependencies and detaches its subtasks. Test tasks created
before release therefore leave nothing behind in real users' inboxes, archives or
payouts.

Deleting a task also clears its notifications for everyone. This covers both the
admin hard delete and the ordinary delete (the task still stays in the archive).
Open bells and `/notifications` pages drop those rows live. Notifications left
behind by tasks deleted earlier are swept once when the API starts.

### Fixed — internal codes and 1C GUIDs no longer surface as labels

Several screens were printing an identifier where a name belonged. A status
change in the notifications inbox read `status → in_progress`; the kanban and
task-table "Roles" chip row listed 1C unit GUIDs; the org-structure problems
table on `/admin/integrations` showed a bare `Ref_Key` next to an untranslated
English sentence. Each one is the same mistake — a value that is a key to the
system was handed to the interface as though it were copy.

**Notifications.** The server used to compose the "what happened" line itself
(`"status → in_progress"`, `"title, deadline"`, `"approved the deadline change
on this task"`) and store it in `payload.excerpt`. It cannot: it does not know
which language the reader will open the inbox in, and `in_progress` is a code.
The row now carries `payload.changeKey` + `payload.changeArgs`, and the
phrasing happens on the client in `shared/notification-text.ts`, shared by the
bell dropdown and `/notifications` so the two can't describe the same row
differently. Arguments whose value is itself a code — a task status, an
assignment role, the list of edited fields — are resolved through their own
dictionaries. `excerpt` keeps its real job (comment bodies, mention excerpts)
and rows written before the change still render from it.

**Unit chips.** The kanban and task-table filter row was built from each task's
`unitId` and rendered the id. It now shows the unit's name, sorts by that name
rather than by GUID, loads the unit list so a name is available, and is
labelled "Units" — which is what it has filtered on since authority moved onto
the org tree. Free-text search matches the unit's name for the same reason:
nobody types a GUID.

**`OrgStore.pathOf`** fell back to the raw id for a unit the tree no longer
has. The fallback itself is right — an owner must not silently vanish — but it
now reads "Unit not in 1C". `nameOf()` joins it for the tight spots where a
full path doesn't fit. Same change on the role-migration screen.

**Org-structure problems.** `GET /integrations/onec/health` now pairs each
problem's 1C keys with what they resolve to (`refName`, `relatedRefName`), and
the second key involved in a problem travels in `relatedRef` instead of being
embedded in English prose. The keys stay in the response — an operator fixing
the push searches 1C by `Ref_Key` — but the screen leads with the name and
phrases the row from `kind` in the reader's language.

Also: the document-import section badge showed the raw section type, and the
analytics and person screens still rendered process-role code chips from a
field the server stopped sending in Phase O4.


### Changed — logging time by hand, and fixing a note afterwards

Manual entry asked for a duration as free text — "90", "1:30", "1h 30m". The
parser behind it was accurate and read both languages, and it was still the
wrong trade: it made everyone compose a string before they could record an
hour, and an input that can be typed wrong is an input that gets typed wrong.
It is now a row of the amounts an entry usually is (15m through 4h, one tap
each) over two number fields for everything else. There is no invalid state
left to report, so `amountInvalid` and the format hint are gone, and so is
`parseDuration` — `git log` has it if free-text entry ever comes back.

A logged note could not be changed at all. New `PATCH /tasks/:id/time/:entryId`
takes `{ comment }` and the drawer's log rewrites a note in place. Only the
note: `minutes` stays fixed, because the task's total is denormalised from the
rows and a log whose amounts can be revised after the fact stops being evidence
of anything. A wrong amount is still corrected by deleting the row and logging
it again, which leaves the correction visible. Same gate as the delete — your
own entry, or a task you manage — now shared by both handlers as
`canAmendTimeEntry` so the two cannot drift.


### Added — the running timer is visible from every screen

A stopwatch was startable only from the task drawer, and the drawer is the
first thing you close. Once it was shut, nothing on any screen said time was
still being recorded — which is how a timer gets left running overnight and
the log stops being worth reading.

There is now a small pill fixed above the interface at the top centre of the
content column — the one band every screen leaves empty, since page headers
put their title on the left and their action on the right — rendered only
while your own clock runs: a pulsing dot, the live elapsed figure, the task
title, and stop. The body deep-links to `/work/board?open=<id>` — the same
task link the command palette and notifications use.

Stop opens the same one-line note field the drawer shows, rather than
recording the span silently: the moment you stop is the only moment you still
remember what the span was, and an hour in the log with nothing attached to it
is the entry nobody can audit later. Enter saves, Escape backs out without
stopping. Discard sits beside save and asks once before throwing the span
away — the clock you want to bin is almost always the one still running, and
the pill is where you notice it.

New read: `GET /tasks/time/running` → `{ taskId, title, startedAt }`, 204 when
nothing runs. A dedicated endpoint rather than a scan over the loaded task
list, because the indicator has to be correct on `/wiki`, `/users` and every
other screen that never fetches `/tasks`, and correct immediately after a hard
reload — precisely the moments a forgotten clock matters. It is a single
indexed read against the existing partial `time_timers_author` index.

Client state is `state/timer.store.ts`: one snapshot with two writers that
cannot disagree, because one clock per person is a server invariant. The cold
read fills it on boot; every `Task` the app receives is funnelled through
`TasksStore` into `observe()`, so a start from the drawer, a stop from the
pill, and a `task.updated` from another device all land without a round trip.


### Changed — templates and routines are one Library screen

A routine is a template plus a schedule. `recurring.Recurring` carries the
same task spec as `templates.Template` — name, process, owner, priority,
description, steps — and adds `Schedule` / `Weekday` / `Time`. Two sidebar
entries for one idea, so they are `/library/templates` and
`/library/recurring` now, two views of one screen with a switcher, built the
same way as the Work views. `/templates` and `/recurring` redirect.

**Playbooks and business processes were named in the same plan and left
alone.** A playbook is a sequence that spawns runs with their own detail
route; a BP is a scored process document with a 7/7 gate and its own status
machine. They sound like the same idea as a template and are not built like
one, so merging them would have grouped different things under a label.

Chief nav: 16 entries → 15. With that, every phase in
the UI simplification plan is resolved: employee nav 8 → 6, chief
20 → 15, task panel 21 blocks → 8 and 5 tabs → 3, steps from login to a
created task 4 → 2.

### Refactored — one rule for "which path segment names the view"

`core/segment-view.ts` now holds it, with its own spec; Work and Library both
read from it. Two copies would have been two chances to disagree about what an
unknown segment means. The Today screen's lens deliberately stays separate —
it is a query param over one component, which looks like the same rule and is
not.

### Changed — a task opens on what needs doing

The task panel's Overview rendered twenty-one blocks in a row: the purpose,
the target metrics, the learning note, the description, the how-to, the Notion
link, the run link, the project link, the dependency list, the participants,
the files, the subtasks and the kudos, all at the same weight as the deadline
and the checklist. Opening a task in flight should answer "what now".

Eight blocks stay: deadline and owner, assignees, the deadline-change ask, the
blocked reason, the checklist, the time tracker, the secondary moves, and
comments. The other thirteen sit behind one **Task details** disclosure that
carries a count of what is actually in it, so it is not a mystery box. The
choice is remembered per device — a reader who wants everything open pays the
click once rather than on every task. The purpose block lost a nested
disclosure of its own, which inside Details would have been a toggle in a
toggle.

The checklist deliberately stayed out of the fold: it is task execution, not
reference.

### Changed — check-ins and escalations are rows in the activity feed

They were tabs, which meant reading what happened to a task required knowing
which of three places an event had been filed under. The panel now has three
tabs instead of five, and Activity shows comments, check-ins, escalations and
history in one feed, newest first — with the escalation row keeping its inline
resolve form and the check-in row its progress, next step, metric and
blockers.

A composer selector at the top picks what you are adding, offering only the
kinds the caller may post: a check-in is a progress report (`CanProgressTask`),
a comment and an escalation follow readability, matching the server. When
there is only one option the selector does not render at all.

`buildTimeline` and `timelineCounts` are pure functions in
`kanban/task-timeline.ts` with their own spec — the merge is the kind of thing
that goes wrong silently at a sort boundary.

### Changed — Triage is the Today screen's team lens

Today and Triage were one shape wearing two names: both bucketed the same
tasks by "what needs attention", built from the same `{kind, icon, tone,
tasks}` rows, differing only in which gap they looked for. Today asked what is
mine and late; Triage asked what in my team has nobody on it.

They are one screen now. A chief gets a lens chip — **Mine** / **Team** —
and the chip carries the team lens's count, so "there are two unrouted tasks"
is visible without switching. That count matters: removing the nav entry
removed the thing that used to remind a chief triage existed.

An employee sees no chip at all, and a typed `?lens=team` falls back to their
own buckets rather than stranding them on a list with no control to leave.
`/triage` redirects onto the team lens, so a bookmark lands where it used to.

The lens is a query param rather than a path segment — the opposite call from
the Work screen's views, because both lenses are one component rendering a
different list, and `/today` has to stay the canonical URL that the Telegram
digest links to.

Chief nav: 17 entries → 16. The UI simplification plan has the
remaining phases.

### Changed — creating a task starts with three fields, not a form

"New task" opened a seven-section form with an advanced toggle. The server has
only ever required three fields — title, deadline, one assignee — and the
quick-create overlay already collected exactly those, but nothing on a routed
screen could reach it: the overlay lives in the shell, so the buttons
navigated to the long form because that was the only create surface in reach.
A small `QuickCreateService` removes that accident, and the Work and My Tasks
buttons now open the overlay. The full form is one click away from inside it
and carries across whatever has already been typed.

The same service replaced the component reference the command palette was
being handed by the shell, so there is now one way to open the overlay rather
than two.

### Added — quick-create asks for context when the task is someone else's

When you write a task for yourself you already hold the purpose and what
"done" means. When you hand work to someone, they do not — and the server will
demand both before the task can be unpacked. So the overlay now reveals those
two fields the moment anyone other than you is on the assignee list.

The trigger is the assignee, not the caller's role: a chief writing their own
task gets nothing extra, and an employee handing work to a peer gets the
prompt. They stay optional — the server accepts blanks and asks again at
unpack, and a client-only requirement the server does not share is how the two
drift apart.

### Fixed — the create form misstated when "why" is required

The help text under `why` said the task could not be closed without it. The
gate is *unpack* (`handler_unpack.go`, 422 `missing_purpose`), which is much
earlier and much more useful to know. Both hints now say what is actually
enforced, and that neither field is needed to get the row in.

### Fixed — a never-fetched document claimed to have been imported

`Source.FetchedAt` is a `time.Time` tagged `json:"fetchedAt,omitempty"`, and
`omitempty` has no effect on a struct — so a document that was never fetched
was served `"fetchedAt":"0001-01-01T00:00:00Z"` rather than nothing at all.
Both places the portal reads the field check presence, not value, so the zero
date read as a real one:

- a `link_only` document's header said "Imported from Notion · Dec 31, 1"
  where it should have said "Linked source: Notion";
- refreshing a `manual` or `link_only` document always warned that the refresh
  would overwrite edits made since the import, because `updatedAt` is always
  later than year 1. A confirm that always fires is a confirm people learn to
  click through.

The Go side already had the convention right — `inventory.go` checks
`IsZero()` — so only the tag failed to express it. Now `omitzero` (Go 1.24+,
already used by `orgstructure.Post.Period`). `rolemigration.Migration`'s
`UpdatedAt` / `AppliedAt` were the only other non-pointer `time.Time` fields
with the same tag and got the same treatment; nothing renders them in their
zero state today, but a truthiness check on either would have been the same
trap.

`documents/model_json_test.go` asserts on the marshalled bytes, which is the
only way to catch this — a round-trip through the same struct passed the whole
time.

### Fixed — a link-only document showed a raw translation key

`wiki.docs.linkOnlyNote` was referenced by the document viewer but had never
been added to either dictionary, so the one card that explains what a
link-only document *is* rendered the key itself. Added in both, UK first.

### Changed — the board, the table, the calendar and the timeline are one screen

Four sidebar entries rendered the same dataset — the tasks you can see — as a
board, a table, a month grid and a timeline. Six of an employee's eight nav
entries were views of one list, which made "which screen do I use?" a decision
every new person had to make before doing anything.

They are now four views of `/work`, chosen with a segmented control in the page
header. Nothing was removed: the same four components render, each still behind
its own `loadComponent`, so opening the board does not pull in the timeline's
code. Switching views preserves the query string, so a board narrowed to one
person stays narrowed on their calendar, and an open task panel survives the
switch.

`/kanban`, `/tasks-table`, `/calendar` and `/gantt` redirect to the new paths
and carry their query string across, so bookmarks, Telegram messages the bot
has already sent, and every notification row written before this change still
open the task they named. In-app links point at the new paths directly.

The table stays chief-gated: its segment does not render for an employee, and
the route guard still turns a typed `/work/list` away.

Employee nav: 8 entries → 6. Chief: 20 → 17. See the
UI simplification plan for the phases still outstanding, including
the two places this landed differently from the plan as written.

### Added — time tracking on tasks

A task now carries a log of the work actually spent on it, filled two ways: a
stopwatch you start and stop, or an amount you type in after the fact. Both
produce the same row, so the panel, a report and analytics sum one list and do
not care which way the number was arrived at.

The stopwatch is one per person, company-wide: starting a second one answers
409 and names the task already holding your clock. Two running timers would
bill the same hour twice, and nobody is doing two things at once. Stopping asks
for a comment ("what did you work on?") and rounds the span to the nearest
minute with a floor of one, so a two-minute fix does not record as nothing; a
timer left running overnight can be discarded instead of recorded.

Writing follows the check-in rule (`auth.CanProgressTask`) — logging time is a
progress report, so whoever may move the work along may log against it. Removal
is narrower: your own entry, or someone who manages the task. A colleague who
is merely responsible cannot quietly shrink your hours, which is the only thing
that makes the total worth keeping.

Endpoints: `POST /tasks/:id/time/{start,stop}`, `POST /tasks/:id/time`,
`DELETE /tasks/:id/time/:entryId` — see `docs/API.md`. The total lives on the
task as `time_spent_minutes`, maintained with `$inc` rather than re-summed.

### Added — `cmd/devseed`, a demo org for local work

`go run ./cmd/devseed -conf config.yml` fills a local database with a
department, a chief, an employee and an admin, plus four tasks. It exists
because the UI's whole shape depends on the 1C org tree — an employee sees
eight nav entries and a chief twenty — and there was no way to see either
without a 1C push behind you.

Deliberately a separate binary rather than a step in `mongox/seed`: a flag
whose wrong value ships fake people to production is a worse trade than a
command someone has to run. It refuses to start unless `env: local`.

### Fixed — a chief's sidebar was an employee's sidebar

`unitId` and `scope` are derived from the org tree, not stored, and they were
reaching the browser only inside the signed JWT — which the client does not
decode. `SessionStore.isChief` is a length check on `user.scope`, so it was
false for every real chief, and all twelve `chiefOrAdmin` nav entries — the
dashboard, the table, triage, team, analytics, users, and every authoring
surface — stayed hidden from the people they were built for. Only a system
admin ever saw the management tier, by a different check.

`docs/API.md` has described `user.unitId` / `user.scope` in the login response
since the field was introduced; the server just never sent them. Login, refresh,
change-password and `/auth/me` now all mirror the resolved pair onto the user
object through one helper (`auth.ResolveScope`, extracted from `issueAccess` so
the token and the response body cannot give different answers). The token
remains the authority — this is a presentation copy and the server never reads
it back.

### Fixed — `npm start`

`serve.defaultConfiguration` named a `development` configuration that was never
defined, so a bare `ng serve` — which is what `npm start` runs — failed to
resolve it and exited 127.

### Added — UI simplification plan

A proposal, not yet scheduled: five phases
that cut the employee's sidebar from eight entries to five and the chief's from
twenty to eleven, without removing a single capability. The finding behind it
is that six of an employee's eight nav entries render the same dataset.

### Added — My Team: a chief can finally see their people and their work

The chief concept stopped at a boolean. The org tree has always known who
reports to whom and `GET /team/my` has always returned it, but the only thing
rendering it was a card grid buried under an org chart, with no task counts
and no way to get from a person to their work. Asking "what is this person sitting
on" meant knowing to type their address into a search box on another screen.

`/team` is now a My Team table: the people you head, each with open, overdue
and blocked counts, heaviest load first, linking to that person's profile and
to their work on the board. People come from the tree; counts come from
`GET /analytics/workload`, which was already per-person and already scoped by
`auth.CanViewPerson` — no new endpoint was needed.

The board gained the matching filter. Its "Reports" lens used to derive
subordinates from `users.managerEmail`, a hand-typed field: the wrong axis, and
empty on most rows, so the lens never appeared for the very chiefs it was built
for. It now reads the same tree-derived team, and a new person picker (plus the
`/kanban?responsible=<email>` deep link My Team uses) narrows the board to one
person. Task cards show their assignee, which they never did — a chief scanning
the board could not tell whose card was whose.

### Removed — the hand-maintained team directory

`team_members` was a second staff roster, typed by hand and never in step with
1C. It shared the `/team` URL with the tree-derived reporting line, which made
the two look like one feature. The collection's CRUD endpoints, the
`internal/team` package, its index and the client store are gone; the org chart
that hung off `managerEmail` now renders departments and posts from
`GET /org/tree` with people placed by their resolved unit, and reports accounts
the tree cannot place instead of silently flattening them into roots. The Mongo
collection is left in place — dead data, no migration.

### Added — `GET /tasks` filters for people and units

`responsible=<email>`, `unit=<id>` and `lens=mine` (sugar for "work I am
personally on", resolved server-side across all five ways a person attaches to
a task). They land in `baseFilter`, so `buildFilter` keeps `$and`-ing the
visibility clause around them: the params can only ever narrow what a caller
already sees, never widen it. Two tests pin that property, including the case
where the lens emits its own top-level `$or` next to visibility's.

### Added — the assignee can ask for more time, and the chief can answer

Deadline-change requests had a complete server implementation, a store method
and three permission mirrors, and **no UI on either side**. So the assignee who
lost the right to move their own deadline in Phase O3 had no way to ask, and the
chief had nothing to approve. The task panel now offers "ask for more time" to
whoever is doing the work, shows a pending request to everyone who can see the
task, and gives approve/reject to anyone with manage authority.

### Changed — the task panel stops showing an employee things they cannot use

The panel opened with five tabs (three typically empty, one a
permission-denied message) and around two dozen Overview blocks, most of them
management concerns. The subtraction pass kept every feature and moved it:

- **The unpack brief is readable by the person it was written for.** `howTo`,
  `resources`, `reportTo` and the checkpoints live read-only in Overview.
  They used to exist only inside the chief-gated Unpack tab, so the assignee
  could never see their own instructions. This is the single biggest fix here.
- **One action surface.** The raw transition row rendered the whole graph with
  no permission filter, so an employee was shown a "close" button the server
  answered with 403. It is now the overflow for moves the caller can actually
  make that the guidance strip has not already offered.
- **Tabs appear when they hold something or the caller can act.** Check-ins and
  escalations surface on content or permission; the denied Unpack tab is gone
  now that its content is in Overview. A tab the caller is standing on never
  disappears under them.
- **The owner field shows a department name** rather than the raw 1C GUID it
  printed before.

### Changed — one navigation model instead of three

The sidebar, the command palette and the mobile bottom bar each carried their
own copy of the nav, and they disagreed: playbooks, templates, recurring and
responsibility were management-gated in the sidebar but open in the palette,
and the bottom bar was ungated entirely. A gate that holds in one of three
places is not a gate. They now share `core/nav.model.ts`.

Five routes — dashboard, tasks-table, bp, playbooks, templates — were hidden
from the nav but had no `canActivate`, so typing the URL reached them; they are
guarded now, along with recurring and responsibility, which moved to the
management tier. An employee's sidebar goes from twelve entries to seven:
authoring surfaces they never open are no longer in front of them.

### Changed — a chief now has full authority over their subtree (task overhaul, phase 1)

Authority moved onto the org tree in Phase O3, but half of it never arrived:
a chief could retitle and re-deadline a subordinate's task, yet could not
start it, send it back, close it, unpack it or delete it. If the assignee
left and the author was gone, only an admin could move the work at all.

The gate set collapses to two honest tiers. **Progress** — responsible,
`owner_email`, plus anyone who can manage — moves the work along.
**Manage** — admin, the creator, or the chief over the owning unit — owns
the commitment: reshape, unpack, accept, reassign, delete. `CanStartTask`
becomes an alias of `CanProgressTask`; `CanFinalCloseTask`, `CanUnpackTask`
and `CanDeleteTask` become aliases of `CanManageTask`. The names survive
because `stages.json` pins them as gate vocabulary. `CanCloseTask`, which
had no callers left, is gone.

One layer still narrows, deliberately: `CanFinalCloseTask` excludes the
assignee, so nobody signs off their own work. Two gates also got *tighter*.
`CanUnpackTask` is now scoped to the task's own unit instead of being
granted to every chief in the company — `TaskRoleFor` had always refused to
advertise cross-department unpack, so this makes the server agree with the
UI. And delete widens to chiefs only inside their scope: unrouted work
(`unit_id == ""`) is in nobody's scope and stays admin-and-creator.

### Fixed — reads and writes that ignored the permission layer

`GET /tasks/{id}` had **no view gate at all**: any authenticated user could
read any task by id, including its history, comments and `kpiBonus`. It now
applies `CanViewTask` and answers 404 rather than 403, so ids cannot be
enumerated. `repo.go` has documented since Phase O3 that this endpoint and
`GET /tasks` must agree; now they do.

Three writes were ungated. `AddCheckin` now requires `CanProgressTask` (a
check-in is a progress report). `AddComment` and `AddEscalation` require
`CanViewTask` — flagging a problem stays open to watchers and to colleagues
in the same department, which is the point of an observability primitive,
but a stranger can no longer raise an L3 that DMs every admin and every
chief over the unit. Posting a comment was also, in itself, a way to read a
task you had no access to, since the handler returns the full document.

Three aggregate reads leaked the whole company to everyone. `GET /dashboard`
computed totals, a per-unit breakdown and six full task documents from an
unscoped `repo.List`; `GET /bp/{id}/tasks` ignored visibility despite being
documented as an alias for `/tasks?linked_bp_id=`; and the calendar loaded
every task in the company before narrowing in the lens. All three now scope
through one shared `tasks.VisibilityFor`, so an aggregate cannot drift into
becoming a way around the list filter. `GET /projects` is knowingly left
unscoped: a task can link to a project owned by another unit, and hiding the
project would break that link — project visibility needs its own decision.

### Fixed — the chief was never told about work in their unit

`CanManageTask` has said since Phase O3 that the chief over a unit may
decide a deadline-change request, but `deciderEmails` only ever notified the
author and `owner_email`. A request whose author had left simply rotted. The
in-app inbox had no chief arm at all, so a chief learned about their unit's
work only through Telegram L2/L3 escalations.

Both fan-outs now include the unit's chief, resolved through a new
`Resolver.ChiefEmailForUnit` (`Tree.HeadOf` plus a ref→email reverse index
built in the same refresh pass and published in the same atomic swap, so the
two indexes cannot disagree about who someone is). `changedRecipients` and
`deciderEmails` stay pure functions — the chief is passed in, not looked up
inside them.

### Changed — `progress` joins the stage-spec gate vocabulary

With check-ins gated on `CanProgressTask`, the spec's `any` gate on the
check-in action was a lie. `stages.json` gains a `progress` gate (mirrored
byte-for-byte into `web/public/assets/stages.json` and in the client's
`guideGatePasses` switch), so the guidance strip offers a check-in only to
someone who could actually file one.


### Added — matrix editor: fix all rows with the same value at once

Fixing an unlinked position/employee (or moving a role to another unit) in
the matrix row editor now offers a fan-out: when the picked dropdown value's
previous value also appears on other rows, a prompt asks "apply to similar
rows?" with two choices — only this row, or also update the others. Backed
by `POST /responsibility/matrix/relink` (admin/chief): matches other rows by
the previous unit id/email, or — for unlinked rows — by the raw sheet text
under the import matcher's name normalization, and writes only the resolved
id (raw text stays, as everywhere). Employee relinks heal `extraEmployees`
entries too. Turns "click through 30 red «Marketer» rows" into one click.

### Added — MCP knows who is calling: `whoami` + personalized task lookup

The MCP connection was already personally authenticated (each OAuth token
carries the user's identity), but the tools were identity-blind — the agent
had to ask "what is your position / full name?" before answering "What are my tasks?".
New `whoami` tool (M-00) returns the caller straight from the JWT
claims: name, email, their worker node (`WK:<email>`) when the matrix names
them, and one position node (`PS:<unitId>`) per 1C post — resolved through
the org tree (`RefForEmail` → `PostsOf`), with per-node task counts. A
caller with no 1C link and no matrix presence gets an empty list plus a
hint, not an error. `search_tasks` now also accepts an exact
`PS:`/`PSR:`/`WK:`/`WKR:` key and lists that position's or worker's task
rows (rows naming another worker stay visible, marked with that worker's
name), so "my tasks" is `whoami` → `search_tasks(key)`. The server's MCP
`instructions` tell connected agents to call `whoami` first and never ask
the user who they are.

### Added — MCP endpoint: the responsibility graph as an AI-agent toolset

New `POST /api/v1/mcp` (Model Context Protocol, streamable HTTP, stateless)
gives the external "Brain" agent fourteen read-only tools over the process
catalog, responsibility matrix and document portal, per spec No. 4 v2.0: `find`,
`graph_overview`, `get_process`, `get_position`, `get_document`,
`get_coverage`, `get_gaps`, `get_direction`, `check_connectivity`,
`get_defects`, `get_dependencies`, `search_tasks`, plus two OpsCore
extensions — `list_keys` (enumerate any node type's value space for key
recovery after misspelled queries) and `get_document_content` (portal
document sections rendered as paged text; link-only documents return their
source URL instead).

Every answer is a uniform envelope (key, type, name, numbers, ≤50-row list,
build-time `completeness` mark, touching defect ids, index version/checksum)
with the contract's error taxonomy: empty list ≠ error, `E-NOT-FOUND`,
`E-AMBIGUOUS`, `source_not_filled`, `E-INDEX-STALE`, `E-UNAVAILABLE`. Data
comes from an immutable in-memory index (derive-don't-store, the org-tree
pattern) rebuilt on every responsibility/document mutation; closed data
(task bodies, finances, document contents) never enters the index by
construction. A derived defect registry with stable `C-<hash>` ids covers
unlinked references, undocumented tasks, zero-covered subprocesses,
unregistered matrix links, duplicate rows and ownerless processes.
Document↔document dependency edges come from the wiki's related-pages links
(`origin: page_links`), ready to be superseded by a curated graph. The
endpoint mounts inside the JWT group (per-user tokens) and is gated by
`OPSCORE_MCP_ENABLED` — enabled by default; set it to `false` to unmount.

### Changed — MCP document references link into OpsCore when the page is imported

Every document reference the MCP tools return (`get_document`,
`get_document_content`, task `documents[]`, direction/dependency edges) now
carries the link a person should open plus an `inOpsCore` flag: an imported
portal page links to the in-app OpsCore viewer (`/wiki/doc/<id>`), while a
link-only page or an unregistered matrix link returns its external source
(Notion/Google/Miro) instead. Requires `OPSCORE_PUBLIC_URL`; falls back to
the source URL when unset.

### Added — OAuth 2.0 sign-in for MCP clients

opscore-api is now an OAuth 2.0 authorization server for the MCP endpoint,
so clients that can't forward a pre-obtained JWT — claude.ai custom
connectors, MCP inspectors — connect through a standard sign-in flow:
RFC 9728/8414 discovery documents at `/.well-known/*`, RFC 7591 dynamic
client registration (`POST /api/v1/oauth/register`, public clients only),
a self-contained login page at `/api/v1/oauth/authorize` (PKCE S256
mandatory, same bcrypt check and lockout as `/auth/login`), and
`POST /api/v1/oauth/token` with `authorization_code` + `refresh_token`
grants. The access token issued through this flow is confined to the MCP
endpoint (`scp: "mcp"`) — a connected client can read the responsibility
graph but cannot drive the rest of the API; tokens from ordinary
`/auth/login` stay unscoped. Refresh tokens are no longer accepted as bearer
credentials on any route. 401s on `/api/v1/mcp` now carry the
`WWW-Authenticate` discovery challenge, and the discovery + `/oauth/*`
routes allow any CORS origin for browser-based MCP clients. Discovery
resolves under the already-proxied `/api/*` (the issuer carries an
`/api/v1/oauth` path), so **no Apache change is needed** — deploying the new
binary is enough; just set `OPSCORE_PUBLIC_URL` to the origin clients reach
the API on.

### Changed — Link inventory covers wiki-internal "related pages" links

`GET /documents/link-inventory` now also scans the link sections inside
stored documents (the "Related pages" lists), so
a page referenced only from another wiki document — never from the matrix —
appears in the import wizard instead of staying invisible. Such references
carry `field: "document"` with `docId`/`docTitle` (one per referencing
document; a document's link back to its own source is skipped), and the
wizard's reference list labels them as wiki-page links.

### Changed — Responsibility screen: tree-first tab, per-column filters, process-first row creation

The processes view now opens on the **Tree** tab (hierarchy is the primary
working surface); the flat table registry moved to second place. The matrix
shows process and subprocess as two separate columns, each carrying the
catalog node's owner position under the name. Both the catalog table and
the matrix gained per-column filters: a filter row under the desktop table
header (name/type on the catalog; process, subprocess, their owners, task,
position, employee and links on the matrix) and the same controls stacked
above the card list on mobile. Process, subprocess, the two owners and
position filter as dropdowns (subprocess scoped to the picked process,
positions over the 1C position list); task, employee and links as
free-text search, with a "mine only" toggle next to the employee filter
that keeps rows where the signed-in user is the manual, extra, or
auto-assigned worker. The matrix toolbar's standalone process dropdown
moved into the new filter row; the unlinked/duplicates review toggles stay
in the toolbar.

The matrix row dialog can attach wiki documents directly: pickers under
the tools and regulations fields append the chosen document as a titled
link entry (the external source URL for imported documents, an in-app
/wiki/doc route for manual ones — both render as internal reader links),
and a diagram picker under the flowchart field fills the URL from the
wiki's diagram documents.

The matrix row dialog's create flow is reversed: processes are added
first (one at a time via an add-process picker, each removable), and the
single subprocess dropdown then offers only subprocesses attached to
**every** added process — the list narrows as processes are added, and a
pick that falls out of the intersection is cleared. Saving still creates
one row per process through the batch endpoint; the shared/per-process
position modes are unchanged.

### Changed — Processes page reworked: table + tree tabs, single-pair matrix rows, wipe import

The responsibility hub's processes view now has two tabs. The **Table**
tab is a flat registry of every catalog entry (name + type:
macro/process/subprocess) where entries are created, renamed and deleted —
a duplicate name within a type is now always rejected (409), because a
process or subprocess name identifies exactly one node. The **Tree** tab
is where hierarchy lives: attaching a process to a macro or a subprocess
to a process happens only by picking an existing entry from a dropdown,
each link can be detached (down to zero parents — such entries surface in
an "unattached" section), and owners are assigned from the position
dropdown as before.

The manual merge tool (`POST /responsibility/catalog/{id}/merge` and the
tree's merge buttons) is removed: name-unique entries can no longer be
duplicated by hand, and legacy duplicates are cleaned by a wipe-mode
re-import rather than pairwise merging.

Matrix rows now carry exactly one process/subprocess pair — the
`extraLinks` multi-link mechanism is gone. A task performed in several
processes is several rows sharing the subprocess and task: the new row
dialog picks one subprocess, then any of its tree processes, with the
responsible position either shared or set per process, and creates one
record per process (`POST /responsibility/matrix/batch`). The duplicates
filter keys on process+subprocess+task, so this fan-out no longer counts
as duplication.

The import wizard follows: the matrix sheet's subprocess cell is no
longer split as a list (one subprocess per row, commas are part of the
name), each listed process becomes its own record, and both wizards gain
a third **wipe** mode — delete everything and keep only the imported
file (fresh ids, no merging; a catalog wipe re-links matrix rows by
name). Existing data is not migrated: re-import both sheets with wipe
mode to rebuild the catalog and matrix in the new shape. Old multi-link
rows still render (their first pair) until then, but a merge-mode import
can't see their extra links and may insert near-duplicates — use wipe.

### Fixed — Dialogs guard unsaved input; dropdowns close on outside clicks

Pressing Escape (or clicking the backdrop) on a dialog with unsaved
input no longer drops the work instantly: the dialog asks "close without
saving?" with an explicit keep-editing / discard choice (`ds-modal
confirmClose`, wired to dirty checks on the responsibility editors). An
untouched dialog still closes on the first Escape. Dropdown panels
(`ds-select`) now close when clicking anywhere outside them — inside
dialogs the modal panel swallowed the click event before the dropdown's
close handler saw it, leaving panels stuck open; the handler now listens
in the capture phase.

### Changed — File attachments up to 200 MiB via GridFS

The per-file upload cap rose from 10 MiB to 200 MiB so video
walkthroughs (screen recordings run tens of MB) can be attached to
documents and tasks. Blobs at or under 10 MiB keep the original inline
storage — every existing file is untouched; larger blobs stream into
the database's GridFS bucket, never held in memory, and the `files`
row carries an `in_gridfs` marker. Download streams from whichever
store backs the file; delete and the document media sweep cascade the
GridFS chunks with the row. The `/api/v1/files` routes are exempt from
the router's 30-second request timeout and extend their connection
deadlines, so a large transfer on a slow link isn't cut mid-flight.
Deploy note: the Apache vhost's `LimitRequestBody` rose to 210 MB in
`deploy/apache-opscore.conf` — the live server's conf must be updated
by hand (CI ships only the binary and the web bundle).

### Added — Zoom, pan and full screen for mermaid diagrams

Wide process charts were squeezed to the article column and became
unreadable. The diagram viewer now carries its own controls: zoom in/out
buttons and ctrl/cmd + mouse wheel (anchored on the cursor), a percentage
readout that snaps back to fit-to-width, drag-to-pan, double-click to flip
between fit and 100%, and a full-screen overlay (Escape closes it). Zoom
is a width override on the rendered SVG, so vectors stay crisp at any
scale; touch scrolling stays native. A source toggle in the same toolbar
opens the diagram's mermaid text with one-click copy — diagrams are
stored as machine-readable graphs by contract (`docs/DIAGRAMS.md`), and
the source panel makes that text reachable for humans too.

### Fixed — Ordered lists keep their start number through import

A numbered list that opens at a number other than 1 (Notion step lists
split by interleaved screenshots) now carries `list.start` through the
parser and renders resuming its numbering (`<ol start>`), instead of
every fragment restarting at 1. Imports can keep each screenshot next to
its step without sacrificing sequential numbering.

### Added — Video sections in the document portal

Documents gained a `video` section type rendered as an in-page
`<video controls>` player (blob-loaded through the authed file fetch, same
as images). Videos are manual-upload only — Notion's connector exposes no
fetchable URL for video attachments and the 10 MiB file cap rules out
remote fetch — so the flow is: upload the file (`POST /files`,
`scope=document`, video MIME already whitelisted), then reference it from
the pushed markdown as `![caption](/api/v1/files/{id})`. The materialiser
resolves such own-file references for images and videos alike, adopting
the section type from the stored MIME; a remote video URL downgrades to a
link with a warning. Content-replacing writes (import re-push, refresh,
PATCH sections) now sweep only files no section references anymore instead
of deleting the whole document scope, so a referenced manual upload
survives re-imports.

### Added — Ordered lists and emoji in the document portal

Numbered lists survive import as numbered lists: `list` sections gained an
`ordered` flag (markdown `1.`, HTML `<ol>`, Notion `numbered_list_item`)
and the reader renders them with real `1./2./3.` markers instead of
bullets. Emoji are now first-class document content: the import runbook no
longer strips them from headings, table cells and callouts (the no-emoji
design rule stays for UI chrome only), and a document's `icon` may be the
Notion page's emoji glyph — the client renders emoji icons as text and
Material Symbols names through the icon font, distinguished by shape.
Fully bold paragraphs (FAQ questions, checklist group labels) keep their
lead-in weight through the parse (`p.strong`) instead of flattening into
plain text indistinguishable from the answers around them.

### Added — Agent push-import for company documents

`POST /documents/import` (admin/chief) accepts raw markdown/HTML plus the
source URL it was fetched from, parses it server-side with the same pipeline
as the import wizard, and upserts by normalized source key — re-pushing a
page updates the existing document in place, keeping its id, matrix
attachment and history. Built for external agents (Claude Code with a
Notion connector) pushing pages OpsCore's own integration token cannot
reach, instead of connecting the Notion integration page-by-page. A
`dryRun` mode returns the parsed sections and parser warnings without
saving, so the agent can inspect parse quality — and stop to improve the
parser — before committing.

### Added — Notion-grade document rendering: charts, checklists, callouts, toggles

Imported documents now read like their Notion originals instead of flat
text. Mermaid code fences parse into `diagram` sections and render as
actual charts (theme-aware, mermaid lazy-loaded on first diagram so the
initial bundle is untouched; render errors fall back to the source text).
GFM task lists keep their checkbox states (`list.checked[]`) and render
with checkbox icons. GitHub-style admonitions (`> [!NOTE]` / `[!WARNING]`
/ `[!CAUTION]`) map onto the existing toned callout cards. And the
document reader folds content under each h2 into a Notion-style toggle
block — collapsed by default with an expand-all control — so long
regulations open as a scannable outline (the static wiki and the import
wizard's preview keep flat rendering). A new `h3` section type keeps
`###`-and-deeper headings as styled sub-headings inside their h2 group
instead of collapsing every heading level into a toggle, and toggle-group
content is inset Notion-style so the hierarchy stays readable.

### Added — In-portal cross-links between documents

The markdown parser now turns paragraphs and list items that are exactly
one link into `link` sections (previously links flattened to plain text and
lost their URLs), and the document reader resolves `link` sections whose
URL matches another imported document onto the in-app copy — the same
normalized-URL match the responsibility matrix uses. A Notion page's
"related pages" list becomes in-portal navigation once the linked pages are
imported; links to not-yet-imported sources keep opening externally.

### Added — Company document portal: matrix links become readable in-app documents

The wiki is now the company's document portal. External documents the
responsibility matrix links to (Notion pages, Google Docs/Drive files, Miro
boards) can be imported into OpsCore as structured typed-section content, so
every authenticated user reads them on `/wiki` without Notion/Drive
permissions. A new admin/chief import wizard (`/wiki/import`) lists every
unique link found in the matrix (`tools`, `regulations`, `flowchart_url`),
shows which tasks/processes reference it, and imports per link: fetch
(Notion API, public Google export, Miro board metadata + preview picture),
paste, upload (DOCX / PDF best-effort / Markdown / TXT / HTML — always
parsed into sections, never stored raw), or register link-only. Images are
downloaded at commit into the `files` collection (new scope `document`)
because Notion image URLs expire. Diagrams are a first-class entity: Miro
imports become `kind=diagram` documents with a board preview + external
link, and the schema reserves a Mermaid format for a future in-portal
diagram editor. Documents refresh manually per document (overwrites edits,
UI warns); matrix links whose URL matches an imported document now open the
in-app copy. Matrix attachment is derived by normalized-URL match — nothing
persisted. The wizard's editor shows the fetched source both parsed and
**raw** (Notion block JSON / exported HTML / extracted text, copyable) so
conversion losses are visible and reportable, and the reader gains a "make
link-only" action that reverts an imported document to a plain external
link without losing the stored content. New config: `miro.token`
(`OPSCORE_MIRO_TOKEN`); Notion reuses the existing `notion_import.token`.

### Added — Matrix auto-assigns the worker from the row's position

A matrix row with a linked 1C position but no manually picked employee now
shows the position's current holder(s) automatically — derived from the
live org tree on every read (`autoEmployees` on `GET /responsibility/matrix`,
never persisted, so 1C re-assignments show up without any repair pass;
inactive accounts are skipped). Manual assignment still wins: any `employee`
/ `extraEmployees` value renders exactly as before, and the row editor keeps
the employee dropdown. Auto-assigned workers are visually distinct (italic,
secondary color, `autorenew` icon with an explanatory tooltip), the editor
hints who the row resolves to while no manual pick is made, and the matrix
search matches auto-assigned names too.

### Added — Matrix import keeps cell hyperlinks; links are clickable on /responsibility

Google Sheets XLSX exports attach the real URL to the cell while the text
stays a human title ("Request form for a new counterparty card") — the
import used to read only the text, so tools, regulations and flowchart
references arrived as dead titles. The parser now extracts cell-level
hyperlinks: a titled tools/regulations cell becomes one `[Title](https://…)`
entry (bare-URL cells stay bare URLs), and `flowchartUrl` takes the
hyperlink target over the display text; internal workbook links (other
tabs) are ignored. The matrix view on /responsibility now renders these as
clickable links (desktop table and mobile cards) instead of a bare count —
markdown pairs split back into label + href, plain-text names stay text,
and a flowchart URL shows under the generic "Flowchart" label.

### Changed — Subprocess identity is global: one node shared across processes

Subprocesses now work exactly like shared processes: identity is the
normalized name alone, and the same node may sit under several processes
(primary in `parentId`, the rest in `extraParentIds`). Before, "Running
promotions" under "Gift activities" and under "Work with content" were two
unrelated nodes — the import treated them as different, the correction
dropdown listed near-duplicates, and a fix in one row didn't reach the same
name in another. Now: catalog imports fold same-named subprocesses into one
shared node (unioning parents; re-imports only ever *add* memberships); the
matrix preview matches a subprocess by name anywhere in the catalog, and the
commit attaches the row's process as an extra parent instead of failing or
re-pairing; the wizard's subprocess dropdowns list each name once (parent
process shown as a hint) and offer the whole catalog, not just the row's
processes; fix-once propagation for subprocess picks crosses processes; the
auto-create toggle mints one draft per name instead of one per process; and
the manual editor attaches an existing name to a new process instead of
erroring with `duplicate_name`. Merging a process moves shared children by
swapping the parent instead of re-homing them, and the responsibility map
renders a shared subprocess under every process it belongs to.

### Added — Import wizard: "skip during import" for unmatched cells

Every correction dropdown in the import preview (process, subprocess,
position, employee, owner) gained a "Skip during import" option: the cell
imports its raw sheet text without a match, on purpose. Unlike simply
leaving a cell unresolved, a skip is a recorded decision — the cell drops
out of the needs-attention count and the red highlighting, spawns no
auto-create catalog draft, and the fix-once rule propagates the skip to
every other cell carrying the same file value. The skip is a wizard-only
decision: the cell commits exactly like an unmatched one (raw text, no id),
so after the import the saved record flags it as unlinked again — visible
on the responsibility screen and fixable there like any other unresolved
reference.

### Added — Catalog import wizard: merge renamed processes with existing nodes

A sheet entry whose process/subprocess name matches nothing in the catalog
used to import as a brand-new node — a rename in the Google Sheet silently
minted a duplicate next to the old node that the matrix rows still pointed
at. The catalog import preview now shows a "Merge with existing" dropdown on
every unmatched process and subprocess: pick the catalog node it really is,
and the commit updates that node in place — it keeps its id (matrix rows
follow automatically), takes the sheet's name, and the rename propagates
into the rows' denormalized name columns. A merged subprocess re-homes under
the sheet's process. Macros stay unmergeable, mirroring the manual merge
endpoint; unknown or wrong-kind targets fall back to normal name resolution
instead of blocking the import.

### Added — Multi-link matrix rows: list cells import as real references

Matrix sheet cells for process, subprocess, owner and employee may hold
comma-separated lists (`Tips, Testers, "Test zones, brand zones
(offline)"` — double quotes protect embedded commas), with owners aligned by
position (the i-th process gets the i-th owner; a single owner spans the
whole list). The import now splits those lists and matches **every unique
value**: the preview shows one match cell per list item (numbered, each with
its own correction dropdown, fix-once propagation covering repeats), and the
row stores the first reference in its familiar singular fields plus the rest
in `extraLinks[]` / `extraEmployees[]` — no data is flattened away. The
unlinked filter, catalog rename/delete propagation, the relink-by-name pass
and the /responsibility screen (display + row editor with add/remove
process and employee entries) all cover the extra references. Row merge
identity became order-independent (`sorted process names + sorted subprocess
names + task`); single-value rows keep their old identity, so re-imports
keep updating the same rows.

### Added — Chunked import commits: big sheets save in batches

Commit payloads above ~1000 rows now stream to the server in sequential
batches under one session id; the server accumulates them and applies the
whole plan atomically when the last batch lands, so `replace` mode and
merge-identity planning still see the complete import. The UI shows batch
progress next to the import button. Supporting changes: the import row cap
rose to 20 000 data rows, the upload cap to 10 MiB, the matcher memoizes
verdicts per unique cell text (sheets repeat the same names thousands of
times), and the preview renders at most 1500 cards at once with a "narrow
with the filter" note — selection and commit still cover everything.

### Added — Import wizard: attention filter + fix-once corrections

The responsibility import preview gained a segmented toggle (All / Needs
attention, with a live count) that narrows the list to rows still requiring a
human decision: unresolved references, fuzzy auto-guesses, and exact matches
against deactivated 1C positions (previously shown as clean green — they now
render with a warning chip and a correction dropdown). Fixing a cell now
auto-propagates: the pick is applied to every other cell carrying the same raw
text in the same value domain (position/owner cells cross-propagate; employees,
processes, and subprocesses stay in their own domains, subprocesses scoped to
their process), a toast reports how many extra cells were fixed. Manual picks
are never overwritten and clearing a cell stays per-cell.

### Added — Process catalog + responsibility matrix, imported from the real sheets

The seeded `process_map` blob (scraped from the legacy `processes.html`) is
superseded by two live collections sourced from the company's actual Google
Sheets: **`process_catalog`** (macro → process → subprocess nodes, flat
parent-pointer list, stable `PC…` ids) and **`responsibility_rows`** (task
lines of the responsibility matrix, `RR…` ids). Owners are 1C position
references `{raw, unitId}`; responsible workers are `{raw, email}` — the raw
sheet text is always kept next to the resolved reference, so "what the file
said" stays visible.

**CSV/XLSX import with matching.** `POST /responsibility/{catalog|matrix}/import/preview`
parses an export (format sniffed from content; BOM, semicolons, junk columns,
wide catalog rows and merged-cell blanks all handled), matches every
role/worker cell against real 1C positions and users (exact → word-order-folded →
Levenshtein with a unique-best rule), and returns per-cell verdicts
(green/yellow/red in the wizard). Commit takes exactly the rows the user
selected, with dropdown corrections applied, in `merge` or `replace` mode.
Unresolved cells never block — they import as red "unlinked" text and are
fixable later from the same dropdowns. Missing catalog processes can either
import unlinked or be auto-created (editable in the preview); a catalog import
re-links matrix rows imported before it, by normalized name.

**The /responsibility screen became the hub.** With a populated catalog it
renders the live tree and matrix with inline editing for admins and chiefs —
every field except task text and links is a searchable dropdown (new
`ds-select` primitive) over real data. Until the first import it shows the
legacy seeded map read-only, so nothing breaks on deploy. `GET
/responsibility-map` keeps its URL and shape, now computed from the catalog
(owner labels = live position names, glossary = current position holders) with
the frozen doc as fallback; the `GET /seed/process-map` alias and the
process-map seed step were removed.

### Fixed

- Import `too_many_rows` false positive: the 5000-row cap counted raw grid
  rows, and XLSX exports carry thousands of styled-but-empty trailing rows
  (excelize `GetRows` returns every formatted row) — a few-hundred-row real
  sheet could refuse to import. The cap now counts parsed data rows only; the
  catalog parser also stops turning fully-empty rows into phantom data rows
  via the macro carry-down.
- Spurious logout under parallel 401s: with an expired access token, every
  concurrent request fired its own `/auth/refresh`, the auth rate limiter
  (1 rps, burst 5) 429'd the surplus, and the interceptor treated any refresh
  error as a dead session. Concurrent refreshes now coalesce into one shared
  request, and only a definitive 401/403 verdict on the refresh token clears
  the session — a 429, network blip or 5xx keeps you logged in.
- `POST /bp` silently dropped `ownerUnitIds` — every new business process
  started ownerless and could never reach score 7 without a follow-up PATCH.

### Added — Secondary roles, a real reporting line, and "my reports" on /team

**`Совместитель` is a secondary role, not a discarded row.** `assignEmployees`
picked one primary assignment and dropped the rest, so anyone holding a second
post looked like they only had one. Every actual post is now recorded in
`Tree.PostsOf`, primary first, with `Совместитель` rows flagged `Secondary`, and
`GET /users` returns them as `posts[]` when there is more than one.

Only the *primary* post still feeds `unitOf` and `members`. That split is the
whole point and there's a test pinning it: if a secondary post fed scope, a
part-time role would silently grant read access to a second department's work.
Display reads `posts[]`; permissions read `UnitOf`.

**Direct manager is gone from the HR card**, replaced by the tree-derived chief.
Removing the input alone would have been a regression — `vacations.Create` read
`self.ManagerEmail` to pick an approver, so every new request from someone
without one would have landed in the admin queue. The handler now resolves the
approver through the new `Tree.ChiefOf`, falling back to the stored
`manager_email` for anyone 1C hasn't placed (TRANSITIONAL — no longer editable,
so it only ever matches pre-tree data) and finally to the admin queue.

`ChiefOf` is deliberately not `HeadOf(UnitOf(ref))`: that returns *you* if you
head your own department, which would route a leave request back to its
requester. The walk skips self and continues upward.

**`GET /team/my`** returns the people the caller heads — everyone whose primary
position sits in a unit in their `scope` claim, subtree included, plus anything
granted through `extraUnits`. Not gated on being an admin: an admin who heads
nothing gets an empty list, because the question is "who reports to me", not "who
may I administer". The /team screen renders it above the legacy `team_members`
directory, and hides the panel entirely for a non-chief rather than showing an
empty box. Served by the users handler despite the path — it's the derived
reporting line over `users`, not the hand-maintained directory.

**Position and department read more clearly.** Position takes the condensed face
at full contrast instead of default body text, department becomes a `<ds-chip>`
so it scans as a category, and the HR card's facts are set heavier than their
labels. Extra posts show as a `+N` badge with the role names in its tooltip.

### Added — Position and department on the users screen, sortable

The user card showed Position and Department as empty for everyone. They were reading
the free-text HR fields, which nothing populates: since the org chart moved to
1C, where someone actually sits comes from `org_units` + `onec_assignments`, and
the sync deliberately doesn't copy it onto the user document.

`GET /users` now derives `positionId` / `positionName` / `departmentId` /
`departmentName` from the tree snapshot on each read — not stored, for the same
reason `path`, `depth` and `unit_id` aren't: they'd go stale the moment 1C
re-parents a unit, and a tree read is a single atomic pointer load. `PATCH
/users/:id` and both Telegram endpoints return the same decorated shape, because
the client swaps their response into the list in place and would otherwise blank
the two columns after any edit. Needed a new `Tree.PositionOf` accessor — the
map was already built for chief-post resolution, just not exposed.

They render in the HR card, where a reader already looks for someone's job: as
read-only facts for a 1C-linked person, with a hint saying where they come from
and that empty means no actual assignment. The editable free-text inputs show
only for an unlinked account — the one case where nobody else can supply a value
— so "Position" never appears twice under different sources. A linked user's patch
omits both keys rather than echoing the stale stored value back, since omitted
and empty string mean different things to the handler. The stored fields stay:
analytics, `/me` and the kanban department filter still read them.

The list also drops the 1C duplicates already folded into an earlier account.
`POST /users/:id/merge` moves `onec_ref` onto the target and deactivates the
source, leaving a tombstone that can't log in and that nothing routes to.
`inactive` + no `onecRef` identifies those exactly, with no marker field to add
or backfill: merge is the only writer of that combination, since delete
hard-deletes, `account_state` isn't patchable, and 1C-side deactivation keeps
`onecRef`. A departed employee therefore stays listed, which is correct — their
tasks and comments still reference them.

The table gains Position and Department columns and is sortable on all five, header
click to toggle direction, `aria-sort` on the cell and a keyboard-reachable
button inside it. Mobile has no headers to click, so the card list gets its own
sort picker driving the same signals. Blank values sink to the bottom in both
directions — an unassigned person is never what you flipped the sort to find.
Sorting is client-side because the endpoint returns the whole directory in one
response; a round-trip per column click would buy nothing.

Also dropped the dead `users.col.orgRole` / `users.col.processRoles` keys, left
behind when those columns were removed.

### Fixed — Per-department breakdowns were about to go blank

Four aggregations still bucketed on `tasks.owner_role`: the exec dashboard's
`overdueByRole`, the main dashboard's `byRole`, the top-blockers list's owner
label, and the meeting-protocol task rows. Phase O4's migration `$unset`s that
field, so each would have kept working right up until the migration ran and
then collapsed every row into a single unlabelled bucket — a chart that reads as
"no data by department" rather than as a bug. They now bucket on `unit_id`:
`overdueByUnit` and `byUnit`, keyed on the department that owns the work.

Ids, not names, cross the wire — the client already loads the unit list from
`GET /org/units` to label ids it receives elsewhere, and resolving display names
in the analytics service would couple it to the tree for a string it doesn't
otherwise need. An empty id is kept as a real bucket, labelled "no department"
by the client: it counts work the remap couldn't route, which is exactly the
number that tells you the migration is incomplete. Ties sort on the id so the
same data always renders in the same order.

`tasks.owner_role` is gone from the model and no longer accepted on create.
Nothing read it once ownership moved to `unit_id`, and leaving it writable meant
a task created after O4 could carry a code no reader consults. The
role-migration apply step still reads it off raw documents to derive `unit_id`
for pre-migration rows, which is why the *field in Mongo* has to survive until
the remap is applied even though the *struct field* does not. Removing it
surfaced three more shadow copies: recurring specs and playbook steps were
stamping their legacy code onto every task they generated (now they pass their
`owner_unit_id`, so generated work lands in a real department), and the playbook
run view read a step's role off the task instead of the step definition.
`reports.TaskRow.OwnerRole` turned out never to have been printed by the PDF
renderer at all, so it went rather than becoming a GUID nobody reads.

### Changed — Processes can have several owners

`business_processes.owner_role` (one functional code) became
`owner_unit_ids[]` (an ordered list of org units). A single owner could not
describe the company as it actually works: `Pricing` has been recorded as
`"CPO + CFO"` in the responsibility map for as long as the map has existed, and
the migration's first cut resolved that by picking a half and leaving an
apologetic comment. Now the admin maps the code to both departments and both
are stored, so no half has to win.

Authority follows the list, not a primary: `auth.CanReviewBP` uses the new
`auth.InAnyScope`, so the chief of *any* owning unit can patch, move and review
the process. An ownerless process still fails closed to admin and creator.

`role_migration.mappings[].unit_id` became `unit_ids[]`, ordered, **first entry
primary**. The distinction matters because the two consumers want different
things: a task, template or recurring spec belongs to exactly one team (they
take the primary — otherwise "my department sees this" stops meaning anything),
while a process or a responsibility-map row can hold several (they take the
whole list). The remap screen picks owners as chips with a click-to-promote
primary rather than a single `<select>`.

Two things had to move with it, because both keyed off the field that changed:

- **The 7-point BP score** counted `owner_role` as one of its seven. Deleting
  the field would have quietly capped every process at 6 and made `done`
  unreachable — the gate requires exactly 7. It now counts
  `len(owner_unit_ids) > 0`: the same question, asked against the org chart.
- **The BP candidate detector** clustered tasks by `owner_macro_role` and
  suggested the most-represented code as an owner. Both are org-chart questions
  now, so it clusters and suggests by `unit_id` (`suggested_owner` →
  `suggested_unit_id`), with ties broken by unit id so the same task set does
  not yield a different hint on each run and look like new information.

The BP form had been left posting `ownerRole` after Phase O4 dropped it
server-side — the owner row was writing to a field nobody read, so the
checklist could never reach 7 from the UI. It now picks units.

Rendering those ids as names needed a unit list available to whoever edits a
process, which is the creator, not necessarily a manager — and `GET /org/tree`
is management-gated because it carries the staff directory. Hence
**`GET /org/units`**: labels only, no members, no heads, no emails, open to any
authenticated user. Department names are already visible to everyone through
the unit label on a task; who reports to whom is not, and stays gated. The
dashboard's upcoming-deadline rows were printing a raw unit GUID for the same
missing-lookup reason, and now read as department names.

### Changed — Permissions move onto the org tree (Phase O3)

Authority now derives from the 1C org structure rather than from process-role codes. A caller's token carries `unit` (where they sit) and `scope` (every unit they head, subtree flattened); `auth.IsChief` is a length check on that scope, and whoever heads a root unit has the whole company in it — which is why `IsTopExec` and its hardcoded `CEO`/`COO` constants could be deleted from the permission path entirely.

**`GET /tasks` is now scoped server-side.** It used to return every task to every authenticated user, with "my department" applied in the browser — so the filter could be bypassed by calling the API directly, and `CLAUDE.md` invariant 9 documented that as deliberate. It no longer is. The list returns work the caller is attached to, work in their own department, and work anywhere in a unit they head. `List` and `Count` share one `buildFilter`, so `X-Total-Count` can't advertise rows the caller can't page to, and the visibility clause is combined under `$and` rather than merged — a caller-supplied `$or` would otherwise have silently replaced it and returned the whole collection.

**The manage/progress split.** `CanManageTask` (retitle, move the deadline, change priority, resolve an escalation) is now admin, creator, or a chief over the owning unit — being merely responsible is no longer enough. A new `CanProgressTask` covers what the assignee actually needs: status transitions, checklist steps, check-ins, escalations. The step handlers and `Move` moved onto it, because otherwise the person doing the work could no longer tick their own checklist.

That split would be a dead end without a way to ask, so **deadline change requests** ship alongside it: `POST /tasks/{id}/deadline-requests` (assignee, reason required, one pending at a time) and `.../decide` (approve moves the deadline and writes history). Stored inline on the task like check-ins and escalations. `original_deadline` stays frozen — an approved extension against the first commitment is exactly what analytics needs to see.

**Reassignment is possible at all now.** `responsible[]` had no mutation path anywhere in the API: a task's assignee was fixed at creation, so moving work between people or departments meant deleting and recreating it. `PATCH /tasks/{id}` accepts `responsible` and `unitId`, gated by a second narrower check — `CanAssignTask` against the *target* unit, so a chief can pull work into a team they run but not push it into one they don't. New tasks route to their first assignee's department automatically.

**The four duplicate zone implementations are gone.** `auth.InZone`, `tg.userHoldsZone`, `me.inMyZone` and the calendar's inline role loop had drifted into genuinely different answers — the first three matched `ownerRole ∪ ownerMacroRole` while triage matched `processMacro` against macro owners, so a task tagged one way appeared in one screen and not another. There is now one `auth.UserCoversTask` for the paths that work from stored rows and one `auth.InScope` for the paths that work from a token, both reading the same tree. `me`'s zone block also stopped keying off process codes, which had been hiding it from any chief whose work was routed by unit.

**Rollout safety.** Every legacy path is retained as a *fallback*, marked TRANSITIONAL, and consulted only where the tree grants nothing: the org tree is populated by an external system and remapped by hand, so a manager whose department hasn't arrived yet would otherwise silently lose their zone mid-migration. Two further guards: `GET /tasks` stays unscoped (with a warning logged) while the tree is empty, because scoping by a structure that doesn't exist would collapse every board to its owner's own tasks the moment this deploys; and an employee with no resolvable unit gets no department scope rather than a wide one.

Also fixed: bulk move skipped the `CanStartTask` / `CanFinalCloseTask` layers that single-task move applies, so a batch request could start or close tasks the caller couldn't touch one at a time — the endpoint was a way around the author's sign-off. And email comparison is now case-insensitive everywhere; there were three conventions in the codebase (exact in `perm.go`, `EqualFold` in vacations, lower-cased in the kanban), which meant a mixed-case address could pass one gate and fail another.

### Changed — 1C ingest: documented batch bodies, batch caps, async welcome mail

`docs/API.md` now carries a full request body per entity — a department with its two positions plus a second department, three employees covering all three provisioning paths, and assignments including a part-time second post and a superseded historical row — each with a field-by-field table of what is read and what is ignored. Sending a list always worked (`decodeRows` accepts an object, an array, or a raw OData `{"value": […]}` response), but the examples only showed single objects, which made one-row-per-call look like the contract.

Writing that up surfaced a real limit. Provisioning a new account runs bcrypt at cost 12 — measured at ~230 ms per hash on this hardware — against the 30 s request timeout in `httpx.Router`. Roughly 130 new accounts would exhaust it, and with the welcome mail sent inline (Brevo, up to 10 s per recipient) far fewer, leaving an import half applied with no clear error and 1C unsure whether to retry.

Two fixes. The welcome mail now goes out on a detached goroutine — `context.WithoutCancel` plus a 30 s bound, because the request context is cancelled the moment the handler returns and would abort every in-flight send — matching the best-effort pattern the Telegram mention push already uses. And batches are capped: 2000 rows for units and assignments (one indexed upsert each, so the cap is about bounding memory), 100 for employees, returning 422 `batch_too_large` with `{max, got}` *before anything is written* rather than timing out partway. A unit test asserts the employee cap still fits the timeout budget at 80% utilisation, so raising it fails there first instead of in production.

Splitting an oversized payload is safe: upserts are keyed on `Ref_Key`, so already-applied rows are no-ops and nobody is re-mailed.

### Added — Role migration: legacy codes onto the org tree (Phase O2)

The bridge between the two ownership models. A new system-admin screen at `/role-migration` lists every process-role code from the responsibility map — with the people who currently hold it — beside a picker of departments and positions from the 1C tree, and rewrites ownership across the system once every code has a home.

It is an interactive screen rather than a migration script on purpose: no rule derives which department `Head of purchasing` means from a 1C `Ref_Key`. Someone who knows the company has to decide, and the decision has to be recorded and auditable. Both departments and positions are offered as targets, because some legacy codes name a single post rather than a whole unit.

**Additive, never destructive.** Apply writes `unit_id` on tasks and `owner_unit_id` on business processes, templates, recurring specs, projects and playbook steps, *alongside* every existing `owner_role` — nothing is removed or overwritten. The old zone checks keep working unchanged, so the system is never in a half-migrated state where some permission paths read units and others read codes. A wrong mapping is corrected by remapping and running again rather than by restoring a backup. Retiring the code axis is a later, separate step.

Resolution runs most-specific-first: `owner_role`, then the snapshotted `owner_macro_role`, then `process_macro` resolved live through the map's macro owner. That last hop earns its keep — it rescues tasks created before `owner_macro_role` existed, and projects, which turn out never to have had an `owner_role` field at all (the plan assumed they did). The chain lives in exactly one function, which is also the one the unit tests exercise: an earlier draft expressed the same rule as an ordered sequence of `UpdateMany` passes, which was faster but meant the tested helper and the code that actually ran were two implementations of one rule, free to drift. A migration runs once; correctness is worth more than the round-trips. Dry-run and apply now share that single path too, so the numbers an admin approves are the numbers that get written.

**`process_map` is annotated, not rewritten** — a deliberate departure from the original plan, which called for replacing the textual owners with unit ids. The codes are what humans read on the responsibility screen, and swapping them for GUIDs would have turned 106 processes into an unusable wall of identifiers. `owner_unit_id` / `secondary_unit_id` are added beside `owner` / `secondary` instead, with the previous document still copied to `_id: "pre-migration"` as a restore point. Compound owners (`"CPO + CFO"`) match no code exactly and are left alone: choosing which half wins is precisely the human decision the screen exists to force, and the map's two long-flagged gaps — `Pricing` and `Client training` — are surfaced on the screen for that reason.

**Rows that can't be resolved are left alone**, counted as `leftBehind`, and their codes named in `unmappable` with row counts. Better an unowned task than one silently handed to a department it was never part of. In practice these are stale codes still sitting in data but absent from the map's `roles[]` — the three legacy Russian aliases, for instance — which is exactly why they can't be mapped on the screen and need reporting instead.

Two guards on apply: 422 `unmapped_codes` while any known code lacks a unit (a half-mapped migration is harder to reason about, and to undo, than not having started), and 409 `already_applied` unless `?force=1`, so a second silent pass can't overwrite ownership someone corrected by hand afterwards. `users.process_roles` is snapshotted into the migration document before the rewrite so the pre-migration permission state stays reconstructible.

The screen tracks mapping progress, blocks the apply button until every code is mapped and every edit is saved, and puts the run behind a confirm that explains what changes. `ApiService` gained a `put` method for the whole-set mapping replace — mappings are replaced wholesale rather than patched because a partial update can't express "this code is deliberately still unmapped".

### Added — 1C owns the org structure (Phase O1)

The company org chart is now pushed in from 1C instead of being typed into OpsCore by hand. Three machine-authenticated resources mirror the three 1C entities — `ШтатноеРасписание` → `org_units`, `Сотрудники` → `users.onec_ref`, `ДолжностиСотрудников` → `onec_assignments` — each with an upsert and a soft delete, under `POST/DELETE /api/v1/integrations/onec/{units,employees,assignments}`. Payloads are accepted in 1C's native OData shape, Cyrillic field names and all (`Руководитель`, `Актуальность`, `Совместитель`, `Емейл`, `Фамилия`), so nothing has to be transformed on their side; single objects, arrays and `{"value": […]}` wrappers all work, unknown columns are tolerated, the zero-GUID becomes `""` and 1C's year-1 null date becomes absent.

**The design decision everything else follows from: nothing derived is stored.** `org_units` holds `parent_id` and nothing more — no materialised path, no depth, and no `unit_id` on the user. Subtree closure, "which department is this person in" and "who is their chief" are computed by `orgstructure.Build` into an immutable snapshot published through an `atomic.Pointer`, rebuilt after every write and every five minutes. The alternative (Mongo's documented array-of-ancestors pattern) is the better model when writes are whole snapshots, but these are per-entity upserts, so a stored path would go stale on any re-parent and buy a repair pass, a reindex endpoint, and the problem of noticing the repair didn't run. Deriving on read deletes that whole failure class, and two more properties fall out for free: writes need no ordering (a position may arrive before its department, an assignment before its employee) and no lock (each upsert touches one document by `_id` and computes nothing). Cost is a full rebuild per refresh — microseconds at dozens of nodes, with the closure precomputed once per build so the permission path stays a map read.

**Reporting, not repairing.** Broken references are never fixed on the way in. `Tree.Problems` collects them (`dangling_parent`, `self_parent`, `cycle`, `depth_exceeded`, `unknown_position`, `unknown_employee`, `unassigned_employee`, `headless_unit`) and they surface three ways: `orgtree.<kind>` log warnings emitted when the problem *set* changes rather than on every build (otherwise the five-minute ticker would reprint the same lines forever and the signal would be worthless), the `problems` array on the health and tree endpoints, and a table on the new admin screen. They clear themselves when the missing row arrives. While a reference is broken the system fails closed: an unresolvable unit grants no department scope, and a unit with a missing parent is treated as a root so its head gains nothing above it. A cycle in 1C data is recorded and its nodes treated as roots — one malformed row must not take down every permission check in the company.

**Account provisioning with a kill switch.** An employee with an email gets generated credentials, `must_change_password`, and a new `welcome` mail template carrying login and password. An employee without one — 1C leaves `Емейл` blank often enough that skipping them would leave visible holes in the org chart — becomes `account_state: no_login`: present in the tree and headcount, unable to sign in, unassignable. When 1C later supplies an address the row is promoted and mailed. An account that already has credentials never gets re-promoted on an address change: 1C owns the identity, not the secret. `onecWelcomeMail` gates the mail and **defaults off**, so a first import can be rehearsed against real data without emailing the company.

**Runtime settings, not config.** A new `app_settings` single-doc collection holds the push API key and the mail switch, because both need to change without a deploy — rotating a credential shouldn't require a pipeline run, and the mail switch exists precisely to be flipped during a rehearsal. `POST /api/v1/admin/settings/onec-key` generates a 32-character key and returns it exactly once (same show-once contract as an admin-issued password); no read path returns it again, and `GET /admin/settings` reports only whether one exists and who last set it. `onec.allow_cidrs` deliberately stays in config: it can lock 1C out, and a typo entered through the UI would leave no UI path back.

**Security posture**, since this is the first non-JWT authenticated surface and it can write the org structure: `X-API-Key` compared with `crypto/subtle.ConstantTimeCompare`, an unset-or-short key answering 503 rather than falling open, an optional source-IP allowlist (`httpx.RequireCIDR`, empty = allow any, unparseable entries logged and skipped so a broken allowlist can't silently sever the integration), and a 1 rps / burst 5 rate limit — generous for a batched backfill, hopeless for brute force. `RequireAPIKey` takes a getter rather than a string so rotation takes effect on the next request instead of the next restart. Deleting a unit that still has active children or members is a 409 unless `?cascade=1`: accidentally removing a parent is the one destructive mistake per-entity pushes make easy.

Nothing is ever hard-deleted — units go inactive, people go inactive, assignments lose `Актуальность`. A departed employee still authored tasks and comments; a retired department still owns closed work. Re-upserting the same `Ref_Key` revives the row, which is the documented way to undo a deletion.

New admin screen at `/integrations` (system admin): per-entity write age with a staleness warning, the structure-problem table, the welcome-mail toggle, key generation behind a confirm that warns the old key dies immediately, and the recent-run audit trail. Because pushes are incremental, "nothing changed" and "the job died" look identical from the server — write age is the only available signal, so it's surfaced rather than buried. The `GET /integrations/onec/{units,employees,assignments}` read-backs exist for the same reason: drift can't be prevented, so it's made findable.

### Fixed — mixed-case emails could lock a user out

`auth.Repo.FindByEmail` matched exactly while `ForgotPassword` lowercased first, so a user stored with a mixed-case address could not be found by the lowercase form — and every 1C payload sends lowercase. It now tries exact match first, then falls back to an anchored case-insensitive lookup (input regex-quoted so an address with metacharacters can't widen the match). Exact-first keeps existing mixed-case rows working rather than locking those people out, which is what lowercasing the query alone would have done.

### Fixed — a deactivated account could keep minting tokens for a month

`POST /auth/refresh` didn't check account state, and refresh tokens live 30 days. A person deactivated in 1C would have kept getting fresh access tokens for a month after leaving. Both `Login` and `Refresh` now reject non-active accounts with 403 `account_disabled`; on login the check runs *after* password verification so an unauthenticated caller can't probe which addresses exist.

### Fixed — `users.email` unique index rejected email-less employees

The index was unqualified, so it treated every blank address as the same value: the first `no_login` employee would have been accepted and every one after it rejected on DuplicateKey. Replaced with `email_unique_present`, partial on `$gt: ""` (the same shape as `notion_url_unique`). `mongox.migrateIndexes` drops the retired index on boot, tolerating IndexNotFound and NamespaceNotFound so it's a no-op on a fresh database and on a second run — necessary because Mongo rejects `CreateOne` with IndexOptionsConflict when a same-named index exists with different options, which would have failed boot.

### Added — Contextual help (`<ds-help>`)

A new design-system primitive: a small round `?` trigger that reveals the action sequence for the current screen — what to fill in, what comes next, how to finish or cancel — as a numbered, icon-led step list inside a `ds-modal`, with an optional deep-link to the full `/wiki` article. It sits between the dynamic per-task "your next move" stage strip (one role-aware action) and the long-form wiki (full reference). Content is **registry + i18n**: structure (icons, order, wiki slug) lives in `web/src/ui/help/help.registry.ts`, prose lives in both dictionaries under `help.topics.<id>.*` (keys derived, never spelled out per step), so language toggles instantly and adding help to any page is one registry entry plus its keys. First three topics — `task-board` (kanban header), `task-create` (creation page header), and `task-flow` (task-panel lifecycle) — ship it across the task section. An unknown topic renders nothing (fails silent).

### Added — Density toggle + high-contrast support

- **Density** (comfortable / compact) joins theme & language in the shell settings, owned by `ThemeService` (`<html data-density>`, persisted as `opscore.density`). New `--density-row-y` / `--density-card-y` tokens drive the vertical rhythm of every dense work surface (tasks-table, my-tasks, kanban cards, /today rows) — compact tightens rows and the semantic gutters without shrinking type.
- **`prefers-contrast: more`** now strengthens borders, secondary text, accent washes, and the focus ring in both themes. The full LCH-generated theming pass (Linear's 98→3 variable collapse) stays deliberately deferred — it re-derives every colour and needs visual review, not a code-only change.

### Added — Duplicate guard in quick-create

As a title is typed (4+ chars), up to 3 open tasks with word-overlapping titles surface under the input — clicking one opens that task instead of creating a twin. The cheapest moment to kill a duplicate is before it exists; the cache is warmed on overlay open so the guard works even on a fresh session.

### Added — Person page: vacation × deadline conflicts

`/people/:email` (which already carried workload, windowed performance, open tasks, closures, and escalations) gains a conflict tile: approved, not-yet-finished vacations crossed with the person's open-task deadlines. Renders only when something actually collides — reschedule or reassign before they leave. Data is the viewer's role-filtered `/vacation-requests`; no new endpoint.

### Added — Responsibility map: the human layer

Role codes on `/responsibility` now resolve to the people holding them (from the users directory; employees gracefully see codes only since `/users` is manager-tier): holder names appear next to owner chips in the tree, as tooltips on matrix column headers, and the search matches people — typing a name finds their zones. The zone map reads as an org chart, not an abstraction.

### Added — Review as a first-class verb

When a task is `awaiting_review` and the viewer is its reviewer (author / admin), a dedicated decision block replaces the generic guide strip at the top of the panel: **Approve & close** (with the existing learning-note capture) or **Send back** — the send-back requires a comment, which lands in the activity thread before the task moves back to `in_progress`. On /today, the "Awaiting your review" bucket now carries the heaviest visual weight (review-tinted header + left bar): someone else is blocked on that decision.

### Added — Keyboard verbs + shortcut coaching

Linear's "keyboard-first means mutation, not navigation" applied:

- **With a task open** (and typing focus elsewhere): `E` edit title, `P` priority menu, `D` deadline editor, `S` the stage's primary action (start / submit / approve — exactly what the most prominent button would do).
- **`?`** opens a keyboard cheatsheet (new `<ds-kbd>` primitive — one canonical key-cap style); the command palette now teaches shortcuts on its rows (`C` next to "New task").

### Added — Today: daily focus ritual

Sunsama's planning posture: pick up to 5 tasks as "today's work". A hover/touch target on every /today row (buckets + week-ahead) adds the task to a **Today's focus** card pinned above the buckets; the pick list lives in localStorage keyed by calendar date, so tomorrow starts with a clean slate. Closed tasks drop out automatically. The all-clear empty state gets a designed entrance instead of just appearing.

### Added — Motion: realtime pulse, completion draw, staggered reveal

- Kanban cards flash the settle pulse when a **realtime event** mutates them — changes made by other people are seen, not silently swapped (the payoff of the WS hub).
- Closing a task draws a small check stroke in the card corner (SVG dash animation, `--status-done-fg`) — restrained, no confetti.
- /today buckets and kanban columns cascade in on first paint (30–40ms stagger, CSS-only, honors `prefers-reduced-motion` via the global tokens.css rule).

### Added — Inbox: mark-read without opening

/notifications rows get a hover-revealed (always visible on touch) check button that clears the row in place — previously the only way to clear a row was to open its task. Snooze was considered and deferred: it needs a `snoozed_until` field + sweep on the server, not just UI.

### Added — Saved views: named kanban filter presets in the sidebar

Linear/Attio-style first-class views: the board's filter combination (scope / search / tag / roles / departments / my-zone / sort) can be named and pinned.

- **"Save view"** button on the kanban header → name prompt → the view lands in the sidebar's **Work** section right under Kanban (indented, bookmark icon, hover-delete), in the mobile "More" sheet, and in the command palette (jump by name).
- A view is nothing more than a bookmarked `/kanban?…` deep-link — `ViewsStore` persists `{id, name, params}` to localStorage (`kanban.savedViews`, same per-device-preference tier as `tasksTable.prefs`).
- The board now applies filter params via a **live** queryParamMap subscription (was a one-shot snapshot), so picking a view while the board is mounted re-filters in place. A distinct-guard on the filter keys keeps unrelated param traffic (`?open=`) from resetting interactively-changed filters. New `?tag=` and `?sort=` deep-link keys join the existing `?role/dept/zone/q/scope`.

### Added — Routable task panel (`?open=` everywhere)

The task panel's state now lives in the URL on **all ten** host screens (kanban, my-tasks, today, triage, tasks-table, dashboard, gantt, /me, project detail, run detail) — previously only kanban *read* `?open=` and no screen wrote it.

- Opening a task pushes `?open=<id>`; a task is therefore shareable as a link, survives reload, and the browser Back button closes the panel (close replaces history, so Back from a closed state doesn't re-open it).
- One shared composable — `core/task-panel-url.ts` (`taskPanelUrlState()`) — replaces ten per-component `openTaskId` signals; the URL is the single source of truth.

### Added — Inline editing of title / deadline / priority in the task panel

The three fields most often wrong after quick-create are now fixable in place (Asana/Height pattern: inline for single-field edits, no modal):

- **Title** — click-to-edit in the panel header (Enter/blur commits, Esc cancels), same idiom as checklist steps.
- **Priority** — the header chip becomes a menu of the four priority chips for anyone with manage rights.
- **Deadline** — the overview field swaps to a `datetime-local` with explicit Save/Cancel (half-picked dates must not commit on blur).
- Server side: `PATCH /tasks/:id` accepts `title` (non-empty after trim, 422 `missing_title`), `priority` (validated like Create), `deadline` (move-only — never cleared; `start_after_deadline` is validated against the pair in effect after the patch; `original_deadline` stays frozen). Title/deadline/priority changes fan out via the existing `changed` inbox ping to responsible[] + creator. Gate unchanged: `auth.CanManageTask`.

### Added — Optimistic status moves with a settle flash

Linear's "100ms rule" applied to the board: `TasksStore.move` paints the new status immediately and rolls back to the pre-move snapshot on server error (the caller's toast still reports the failure). The moved card plays a one-shot `--accent-soft` settle pulse (`--motion-slow`) so the change visibly lands; kanban cards also show the first line of `blocked_reason` on blocked cards — the board answers "why is this stuck" without opening the task.

### Added — Natural-language deadlines in quick-create

The "Date…" preset chip on the quick-create overlay now reveals a free-text input that parses UK / RU / EN expressions instead of a `datetime-local` picker.

- Accepts: `tomorrow 3pm`, `friday`, `in 3 days`, `next week` and their Ukrainian and Russian equivalents, `15.06`, `15.06.26`, `2026-12-31T08:30`. Default time when none is given is 18:00 — same as the preset chips, so "tomorrow" and the **Tomorrow** chip resolve to the same moment.
- Weekday names follow the Todoist rule — soonest occurrence ≥ now (today only if its default time is still ahead, otherwise next week).
- Live preview under the field: parsed dates show in green as `→ Fri, 19 Jun, 18:00`; unrecognized or past inputs show a red inline hint instead. Submit is gated on a successful parse.
- Parser is a pure function in `core/parse-natural-date.ts` (multilingual word lists ship there to stay outside the features/ Cyrillic guard), covered by 16 karma specs — empty / garbage / multi-language tomorrow / weekday-with-time-past / DD.MM rollover into next year / 31.02 rejection / ISO escape hatch / past-date rejection.

### Added — Triage screen: the manager's "needs routing" inbox

Linear-style separation between *moving* work (kanban) and *not-yet-moving* work (triage), scoped to the manager's zone. Cleared at the top of the day, the kanban then shows only tasks that actually have a chance to progress.

- New `/triage` route, managerOrAdmin-gated; first item in the **Management** nav cluster. Pure-client filter on top of the existing tasks store — no new endpoint.
- Four buckets, most-fundamental gap first (a task lands in exactly one): **Unrouted** (no zone, no responsible, no deadline — a ghost row) → **No assignee** → **No deadline** (no escalation can fire without one) → **Stuck in draft** (drafts >4 days unpacked). Each carries a one-line "why this matters" hint.
- Zone resolution reuses the responsibility map already in the store: a manager sees macros whose owner code matches one of their `process_roles`. Admins bypass the zone filter. **Untagged tasks** (no `process_macro`) surface for everyone — they're a shared triage pool that would otherwise rot.
- Bucketing extracted as pure `buildTriageBuckets()` with karma specs covering claim priority, owner_email-as-responsible, zone scoping, admin bypass, untagged shared pool, aging threshold, closed/archived exclusion, newest-first within bucket.

### Added — Personal morning TG digest + quiet hours

The "summary over spark" half of the notification policy (Basecamp's calm posture, per the competitor research): one message at breakfast instead of pings through the night.

- **`daily.today_digest` (08:30 local)** — the /today screen pushed into Telegram, one message per linked user: Overdue / Due today / Awaiting your review / Blocked counters (a task counts once, in its most urgent bucket — same claim order as /today), the unread-inbox counter, the top-3 most urgent titles, and a deep link to `/today`. Users with nothing pending receive **nothing** — no "all clear" spam. Fires ahead of the existing 09:30 alert batch.
- **Quiet hours for event-driven pushes** — `OPSCORE_TG_QUIET_FROM` / `OPSCORE_TG_QUIET_TO` (default 21 → 8, window may wrap midnight, equal values disable). A night-time @mention skips the TG push; the in-app inbox row still lands and the morning digest's unread counter picks it up — deferred, not lost. Cron digests ignore the window (they own their schedule).
- Bot gains chainable wiring (`WithNotifications` / `WithPublicURL` / `WithQuietHours`); digest bucketing and the wrap-around window logic are pure and unit-tested (`digest_test.go`).

### Added — «Today»: personal landing screen (new default route)

The first screen after login now answers the employee's actual question — "what needs me right now" — instead of showing org-wide statistics (Things-3 posture, per the competitor research).

- New `/today` route, one column: attention buckets in urgency order — **Overdue** (I'm responsible, deadline passed) → **Due today** → **Awaiting your review** (I created it, status awaiting_review) → **Blocked** → **Ready to start** (awaiting_start) — then **Next 7 days**. A task appears in at most one bucket (most urgent claims it); empty buckets collapse; an all-clear state replaces the list when nothing needs the viewer. Unread-notifications chip links to the inbox. Clicking a row opens the same task panel as everywhere.
- Bucketing extracted as pure functions (`buildTodayBuckets` / `buildWeekAhead`) with karma specs covering claim-priority, review-mine semantics, foreign/closed exclusion.
- Default route `''` now redirects to `/today`; the org-wide **Overview** dashboard moved to the management tier of the nav (managerOrAdmin) — for employees it duplicated Today's personal blocks. Mobile bottom bar leads with Today.

Note: the planned «Control» workload view turned out to already exist — the analytics cockpit (`GET /analytics/workload`, per-person LoadScore heatmap + performance scoreboard) shipped on master independently. Today's work continues the queue from there.

### Changed — Subtraction pass: the everyday surface got lighter

Usability goal: setting a task, its goal and its assignee must be easy; everything else on request.

- **Task form reads like a sentence now**: what (title) → goal (why / success criteria / metrics) → who (responsible) → when (deadline / start) → files. The process cascade, template picker, KPI bonus, tags, and project link — the blocks the COO flagged as attention-heavy — moved behind a collapsed "Advanced fields" toggle (the form previously *led* with the process cascade). Project-task mode still hides them entirely.
- **Nav de-cluttered for employees**: org-wide Table, Playbooks, and Templates are now manager+admin entries (employees keep Kanban / My tasks / Projects / Gantt / Calendar; playbook runs still land as ordinary tasks for them). Routes stay open — this is presentation, not permission.
- **Fixed a missed Wave-4 regression in My tasks**: the status-sort ranking still listed the retired `review/ready/backlog/done` names, so every current status ranked equal and the sort silently degraded. Re-ranked with the COO model (blocked → in_progress → awaiting_review → awaiting_start → draft; closed/archived always sink — that part already worked).

### Changed — Notification policy aligned with the COO spec

«Notifications go to the author and the responsible by default; to participants only when @-tagged» is now exactly what the code does:

- **Participants no longer receive "you were added" pings** — neither at task create nor when added via Patch. Being looped in for visibility isn't an interruption-worthy event; participants hear about a task only when someone @mentions them (which also mirrors to Telegram).
- **The author now hears about changes by default.** `changed` inbox pings (field edits via Patch, status moves) go to responsible[] **plus the creator**, de-duped, minus the actor — previously the creator was silently excluded, so e.g. the responsible sending work to review didn't ping the author who has to review it. New `changedRecipients` helper with a policy test (`notify_policy_test.go`).

### Changed — Process owner suggested instead of macro owner

The task form's "suggested owner" hint now resolves the owner of the chosen **process** (the person who actually runs the work), falling back to the macro-process owner only when no process is picked or its owner has no glossary entry — per the COO remark «show the owner of the process, not the owner of the macro-process».

### Added — Auto-generated wiki reference "How task stages work"

`web/scripts/gen-wiki-stages.mjs` renders the stage-guidance spec + i18n strings into `wiki/{uk,en}/task-stages.json` (slug added to the wiki index). One source of truth, two consumers: the task panel shows the spec live per-role, the wiki shows it as a full reference. CI re-runs the generator and fails on a stale diff, so editing the spec without regenerating the page can't merge. The hand-written task-standard page stays editorial.

### Added — Stage guidance: "your next move" strip in the task panel

Users opening a task no longer have to reconstruct "what should I do next" from scattered knowledge (transition graph, role gates, unpack rules). A guidance strip at the top of the task panel answers it directly, per stage and per viewer.

- **Canonical spec** `api/internal/tasks/stages/stages.json` (embedded via `go:embed`, package `tasks/stages`): per status — an explainer line, role-specific copy slots, and an ordered action list. `spec_test.go` pins it to the live `Transitions` graph (every stage exists, every `move` action is a legal transition, gate/when/kind/tab vocabularies are closed), so a status rename or illegal move fails CI instead of rendering a dead button. The web client consumes a verbatim copy at `web/public/assets/stages.json` (fetched at runtime like the wiki; added to ngsw assets); CI compares the two files byte-for-byte and verifies every referenced `stages.*` i18n key exists in both dictionaries.
- **Role resolution** `auth.TaskRoleFor` (Go) + `PermissionService.taskRole` (TS mirror): creator → responsible (incl. `owner_email`) → manager-in-zone → participant/watcher → bystander. Two deliberate choices: a structurally-unrelated system admin reads the manager copy (their extra authority comes from the gates, not the slot), and a manager *outside* the task's zone reads the bystander copy — guidance never advertises cross-zone intervention even though the server's permissive `CanUnpackTask` would allow it. Matrix-tested on both sides (`task_role_test.go`, `permissions.service.spec.ts`) so the mirrors can only drift by failing a suite.
- **The strip** renders the role's copy line, up to two actions (first = primary; `move` actions run through the panel's existing `moveTo` with its blocked-reason / learning-note prompts, `tab` actions jump to the unpack form or check-in composer), and at most one time-aware hint — overdue > deadline-soon (<24h) > unpack-overdue (>48h) > stale check-in (>7d) — mirroring the TG bot's trigger conditions read-only (the panel never touches the bot's dedupe stamps).
- Buttons are filtered by the same permission gates the server enforces (`canManageTask` / `canStartTask` / `canFinalCloseTask` / `canUnpackTask` mirrors; `canStartTask` + `canFinalCloseTask` added to `PermissionService`), so the strip can never offer a move the server would 403.
- ~66 i18n strings under `stages.*` (UK source + EN).

### Added — Quick-create overlay (key `C`) + relaxed task-create invariant

The "I just thought of a task" path was three screens deep — open menu, navigate to /tasks/new, fill 5 required fields. Competitor research (Linear, Todoist) plus Nielsen / Capterra adoption data point at the same thing: every extra required field is an adoption barrier, and the most common task-create case (someone catches a TODO in a meeting) needs to be unweighted.

Backend:
- `POST /tasks` now requires only `title` + `deadline` + ≥1 `responsible` (dropped: `why`, `successCriteria`). Error code `missing_fields` replaced with the narrower `missing_title`. The discipline isn't lost — `why` and `successCriteria` are required at unpack instead, so a task can still never be marked actionable without a stated purpose and definition of done.
- `POST /tasks/:id/unpack` accepts optional `why` + `successCriteria` in the body and merges them with whatever the task already carries; after merge, both must be non-empty or the request is rejected with 422 `missing_purpose`. CLAUDE.md / docs/API.md / docs/ARCHITECTURE.md updated.

Frontend:
- New `<op-quick-create>` overlay mounted in the shell. Triggers: global `C` keypress (when no input is focused), floating "+" FAB in the bottom-right corner of every screen, and the command palette's "New task" action (no longer navigates to `/tasks/new` — opens the overlay in place).
- Form is title + deadline-presets (`Today` / `Tomorrow` / `By Friday` / custom datetime) + responsible (defaults to current user, picker for others), with collapsed "More" revealing project picker and priority chips. Esc closes; ⏎ on the title submits.
- The full `/tasks/new` form is still one click away via "Full form" — the overlay forwards `?title=<text>` so nothing typed is lost.
- The full form's `why` and `successCriteria` inputs are no longer marked required (mirrors the new server contract); the asterisks are gone.
- i18n block `quickCreate.*` added in EN + UK.

### Added — Notion import is now a UI tool (import tasks by URL)

The one-shot cutover importer (13 hardcoded source DBs, CLI / on-boot) is replaced by an on-demand, system-admin-only screen that imports tasks from any pasted Notion page or database URL.

- `api/internal/notionimport/urlimport.go`: `fetchNotionForURL` + `buildPreview` / `commitRows` drive the existing fetch/parse/map/upsert engine from a single URL instead of the hardcoded `notionSources` slice. `parsePageID` extracts the 32-char Notion id from any page/DB URL shape (dashless slug, dashed UUID, with query/fragment). Idempotency is unchanged — rows upsert by `notion_url`.
- `api/internal/notionimport/handler.go`: `POST /api/v1/notion-import/preview` (dry-run, returns rows + new/refresh/skip counts) and `/commit` (writes, credits the requesting admin as creator, optional `projectId` link). Both `RequireSystemAdmin`; both `503 notion_not_configured` when `OPSCORE_NOTION_TOKEN` is unset.
- `web/src/app/features/notion-import/`: preview-then-confirm screen (URL input + optional owner & project pickers → preview table with status chips, Notion creation date, new-vs-refresh badges, sortable + per-row import marks → import selected). System-admin nav entry + route guard.
- Each imported task's `created_at` is Notion's `created_time` (the preview's "Created" column and default newest-first sort), falling back to `last_edited_time`. Choosing a task owner sets `owner_email` (now a refresh-mutable field) and prepends the owner to `responsible[]`; the owner is applied in the preview too so the displayed assignees match the import. Commit reuses the previewed Notion fetch for up to 10 min (no double round-trip, no drift) and broadcasts `tasks.reload` so open boards refresh.
- **Removed the on-boot importer**: the `cfg.NotionImport.Enabled` boot path in `cmd/api/main.go` and the `Enabled / ImportUsers / ImportTasks / WipeTasksFirst / TasksWindowDays / ImportAs` config fields are gone; only `NotionImport.Token` (`OPSCORE_NOTION_TOKEN`) remains. `cmd/migrate` still exists for ad-hoc CLI runs.

### Added — Command palette (Cmd/Ctrl+K)

A global fuzzy launcher so the user never has to remember which screen a thing lives on — Linear's core interaction, ported.

- Cmd/Ctrl+K opens it anywhere inside the app; ↑/↓ move, Enter runs, Esc closes. Mounted once at the shell level.
- Searches across **navigation** (every screen the user's role allows), **tasks** (jumps to `/kanban?open=<id>`), and **projects** (`/projects/:id`), plus a **New task** action. Tasks/projects appear only once you start typing so an empty palette stays a clean "go to" list.
- Warms `TasksStore` / `ProjectsStore` on open so search has data even if those screens weren't visited yet this session.
- Discoverable without the shortcut: a "Search ⌘K" trigger sits at the top of the sidebar, and a search icon in the mobile top bar.
- New i18n block `cmdk.*` (EN + UK). No backend, no route changes.

### Changed — Navigation restructured into role-based groups

The flat 17-item sidebar became a grouped, scannable map. The everyday board stays uncluttered; rare and admin surfaces moved out of the daily path.

- Sidebar is now four buckets: a standalone **Overview**, then **Work** (Kanban / My tasks / Projects / Gantt / Table / Calendar), **Processes** (BP / Playbooks / Recurring / Templates / Responsibility), and **Management** (Analytics / Team, manager+admin only). Empty groups (e.g. for an employee who can't see Management) collapse away.
- Personal + admin links (My space, Wiki, Users) moved into the account dropdown under the avatar — out of the main nav.
- Mobile bottom bar trimmed to five essentials (Overview / Kanban / My tasks / Projects / Gantt) plus a **More** button that opens a bottom sheet with the full grouped nav + account links + theme/language/logout. (Previously the bottom bar tried to horizontally-scroll all 17 items.)
- New i18n keys `nav.sections.{work,processes,manage}` + `nav.more` (EN + UK). No routes changed — pure shell reorg, fully revertable.


### Added — Telegram push on @-mentions + `@all` fan-out (COO spec #5)

Every @-mention in a comment or check-in is now mirrored into Telegram for the mentioned user, in addition to the existing in-app inbox row. Per-recipient pushes run in a goroutine each so a slow Telegram API can't hold the comment-create response; missing chat or paused TG silently skips.

- New `tg.Bot.NotifyMention(ctx, email, taskTitle, actorName, excerpt)`: resolves chat by email, respects `telegram_paused`, no-ops on nil receiver. Excerpt truncated to 280 runes + HTML-escaped.
- `notifications.InboxSink.WithTelegram(MentionTGPusher)`: optional hook fired from `WriteMentions` after the inbox write. The interface lives in notifications so the package doesn't import tg (would cycle tg→tasks→notifications). main.go wires it only when the bot is up AND `OPSCORE_TG_MENTION_PUSH=true` (default; flip off to disable without code).
- New config block `Telegram.MentionPush` / env `OPSCORE_TG_MENTION_PUSH` (default `true`).
- Frontend mention picker gains an **`@all`** sentinel row pinned at the top: selecting it expands the mention into every audience member (responsible + participants + watchers + creator/owner) minus the comment author and de-duped against whatever was already picked. The textarea token renders as `@all`; the wire payload is the expanded `mentions[]` array.

### Changed — Multi-KPI: target metric is now an array (COO spec #1)

Tasks and projects now carry zero or more target metrics instead of a single one — the spec's "Target metric: several KPIs can be added".

- Backend models switch from `*TargetMetric` to `[]TargetMetric` on both `tasks.Task` and `projects.Project`; persisted BSON field renamed `target_metric` → `target_metrics`. Boot migration `mongox.MigrateTargetMetrics` lifts every legacy single-metric document into a one-element array on both collections and `$unset`s the old field. Idempotent (filters on `target_metric $exists`); safe to call unconditionally.
- Wire shape on the JSON API: `targetMetrics: { name, value, unit }[]`. Patch semantics: omit = no-op, `[]` = clear, `[{…}]` = replace. Server `cleanTargetMetrics` drops blank-name entries on both Create and Patch.
- Task-new form, task-panel display, project create form, and project detail/edit all switched to a list of rows with "Add metric" / per-row remove. The task-panel summary chip renders metrics inline separated by `;`. New i18n key `task.targetMetric.add` (EN + UK).
- Test: `tasks.cleanTargetMetrics` covered for nil/blank/trim/dedupe.

Bonus computation is unaffected (uses `KPIBonus`, not metrics) — no payout-side risk in this change.

### Added — Process placement on projects (COO spec Package B #8)

Projects can now record which process they belong to (`processMacro` / `processName`) via a macro→process cascade on the create form and edit modal, backed by the responsibility map (same source as the task process picker). The detail header shows the process. These are descriptive labels only — projects deliberately don't derive zone-permission from them (project authority stays creator/admin), so no `OwnerMacroRole` is resolved. Additive: no migration, existing projects read back with empty process fields.

### Added — Project file attachments (COO spec Package B)

Files can now attach to a project (`scope=project`), mirroring the task/comment attachment surface ("File attachments: the same rules as for tasks"). `POST/GET/DELETE /files` accept the new scope; the project detail page renders the same `<ds-file-drop>` primitive the task panel uses. Attach gate: system admin OR project creator OR a listed responsible. Project-scoped files carry no `parent_task_id` and are listed via `?scope=project&scopeRef=`.

### Added / Changed — COO spec backlog (Package A)

- **KPI bonus is managers-only.** `POST /tasks`, `POST /projects`, and `PATCH /projects/:id` reject `kpiBonus > 0` from a non-manager with 403 `kpi_bonus_forbidden` (`auth.IsManager || auth.IsSystemAdmin`). The task-create form already hid the field for non-managers; the server now enforces it too.
- **Task delete is now a soft delete.** `DELETE /tasks/:id` no longer physically removes the document — it moves the task to `archived`, stamps `deleted_at` / `deleted_by`, appends a `history` entry (`reason: deleted`), keeps attached files, and broadcasts `task.updated`. The task leaves the active board but survives in the archive (COO spec: "delete a task and it still stays in the archive"). The physical `tasks.Repo.Delete` is retained for internal rollback paths only (playbook instantiate undo).
- **Projects gain `priority`** (`low|medium|high|critical`, default `medium`) — create form select, edit modal, header + list chips, mirrors the task priority palette.

### Changed — Notion task import is now idempotent

A second `-import-notion-tasks` run (or boot with `OPSCORE_NOTION_IMPORT_ENABLED=true`) used to silently duplicate every task: each row was a blind `InsertOne` with a fresh UUID and there was no unique constraint on `notion_url`. The package's own doc-comment claimed the opposite of what the code did.

- `api/internal/notionimport/tasks.go`: tasks now upsert by `notion_url` via a `splitTaskForUpsert` partition — Notion-owned fields (title, status, responsible, description, deadline, project link) go into `$set` and refresh every run; OpsCore-owned fields (history, comments, check-ins, escalations, manually-added tags, unpack output, original `created_by`/`created_at`) go into `$setOnInsert` so operator changes survive a re-sync.
- `api/internal/mongox/indexes.go`: partial-unique index `tasks.notion_url_unique` (where `notion_url $exists`) makes duplicate imports physically impossible at the DB layer.
- `notionTaskStats` gains `TasksUpdated` (existing `notion_url` refreshed), `DroppedNoEmail` (workspace user without primary email), `DroppedNotInMap` (Notion user id not in `/v1/users` at all — removed user, bot, integration). All three surface in the final import log.
- `upsertProject`: matches first by stable `notion_source` marker (Notion page id), falls back to `(name, created_by="system")` for legacy projects. Human-created projects sharing a name with a `notionSources` entry are no longer clobbered. Project `department` is backfilled only when empty — operator UI edits survive.
- `docs/INTEGRATIONS.md` + the Notion cutover runbook: status table refreshed to the COO model (`draft / awaiting_start / in_progress / blocked / awaiting_review / closed / archived`), path to `api/internal/notionimport/tasks.go` corrected, "empty `responsible[]`" line replaced with the actual dept-head fallback behaviour, `auth.CanCloseTask` reference updated to `auth.CanFinalCloseTask`. Operator log sample now lists the new drop counters.

### Changed — Task status model rewritten to the COO workflow (Wave 4)

The kanban status set moved from the legacy `backlog / ready / in_progress / blocked / review / done / archived` to the COO workflow model: `draft / awaiting_start / in_progress / blocked / awaiting_review / closed / archived`.

- New transition graph in `api/internal/tasks/transitions.go`, mirrored client-side in `web/src/app/shared/models.ts` (`TRANSITIONS`). `archived` is terminal; `closed` re-opens only to `awaiting_review`.
- Role gates layered on the graph: starting work / sending to review (`in_progress`, `awaiting_review`) requires `auth.CanStartTask` (responsible, creator, or admin); final close (`closed`) requires `auth.CanFinalCloseTask` (creator or admin). Blocked still requires a reason; the finish-to-start gate still blocks `in_progress` while deps are open.
- Idempotent boot migration `api/internal/mongox/migrate_status.go` remaps legacy values on `status` and every `history[].from/to` entry. Runs unconditionally; re-runs no-op.

### Added — Project KPI bonus + target metric

Projects carry the same KPI shape as tasks: optional `kpiBonus` (numeric) and optional `targetMetric { name, value, unit }`, editable on create and edit, shown on the detail header. Clearing the metric follows the task convention (`{ "name": "" }` → stored null). Touches `api/internal/projects/{model,handler}.go`, `web/src/app/features/projects/*`, both i18n dictionaries, `docs/API.md`.

### Added — Project authoring fields + people pickers

Projects gained `why / successCriteria / responsible[] / participants[] / tags[]` (mirroring tasks), with responsible + participant pickers on the create form and display on the detail page.

### Added — Frontend test harness restored + first specs

`npm test` was non-functional (no `test` target, no karma/jasmine, zero specs). Added the `@angular-devkit/build-angular:karma` target, `tsconfig.spec.json`, and `karma.conf.js` pinned to puppeteer's bundled Chromium for reproducible runs everywhere. First specs cover the client `TRANSITIONS` mirror and `ChipComponent` token→CSS-var resolution. CI now runs `npm run test:ci` and enforces the two CLAUDE.md grep guards (Cyrillic-in-features, emoji).

### Added — Backend unit tests (recurring / deps / bonuses / status remap)

Unit tests for previously-untested pure logic: recurring scheduling (`FiresOn`, `parseDeadline`, `buildTask`, `ValidSchedule`), task dependency helpers (`cleanDepIDs`, `mapDepError`), bonus policy (`Multiplier`, `PeriodOf`, `round2`), and a boot-time contract test pinning `statusRemap` to the current status set.

### Fixed — Stale status references after the Wave 4 rename

- Dashboard by-role table labelled its open-tasks column with the removed i18n key `task.status.ready` (rendered the raw key to users). Replaced with `dashboard.metrics.open`.
- Gantt bar colour classes (`.gt__bar--backlog/ready/review/done`) no longer matched the status values bound via `[class]`, so `draft / awaiting_start / awaiting_review / closed` bars rendered with no fill. Renamed to the current status values via the status alias tokens.

### Added — Notion task import (Stage-1 cutover)

`cmd/migrate` gains `-import-notion-tasks` + `-wipe-tasks-first` + `-tasks-window-days` flags. Walks every page on the canonical 13-source list (the departments' task pages plus the 6 operational projects), discovers embedded `child_database` blocks via Notion's blocks API, queries each DB, and lands the rows in OpsCore as tasks.

- **Schema-tolerant**: heterogeneous property names (`Task name` vs `Name`, `Due date` vs `Deadline`, `Assignee` vs `Person`) handled by `type`-based discovery rather than per-DB column maps.
- **Status mapping**: standard Notion groups + company-specific custom statuses ("On hold" → `blocked` with reason; "In discussion" → `blocked` with original label; `Review` → `review`). Unknown statuses fall through to `backlog`.
- **Done filter**: `-tasks-window-days=30` (default) skips closed-long-ago noise. `0` = include all done tasks.
- **Project mapping**: 1:1 with sources. Each Notion source creates / reuses an OpsCore Project (matched by name — re-runs are idempotent); every task carries `linked_project_id`.
- **Wipe-first**: optional, destructive. Drops every doc in `tasks` before the first row reads. Documented as cutover-window-only.
- **Orphan assignees**: Notion `people` IDs whose email isn't in OpsCore `users` still land on the task — the import doesn't drop data — but get counted in the run summary so the operator can backfill via `-import-users`.

See `docs/INTEGRATIONS.md` for the operator playbook.

Touches: `api/cmd/migrate/notion_tasks.go` (new), `api/cmd/migrate/main.go`, `docs/INTEGRATIONS.md`.

### Added — Stage-1 integration skeletons (Sheets / 1C / migrate)

Three Stage-1 integration surfaces ship as **skeletons** today — wiring, config, admin endpoints, and operator playbook in place; the real client code lands in follow-up commits as the team confirms the data shape with the source systems. Each surface returns a clear stub-mode signal (HTTP 501 / explicit error code) rather than fake success, so an operator who triggers the path during testing knows immediately whether the work has landed. See `docs/INTEGRATIONS.md` for the full playbook.

- **Google Sheets sync** (`api/internal/sheets/`) — bidirectional. New loopback endpoints `GET /health/sheets`, `POST /admin/sheets/push`, `POST /admin/sheets/pull`. Config block `sheets.{enabled, spreadsheet_id, credentials_file, sheet_title}` with `OPSCORE_SHEETS_*` env overrides. Today Push/Pull return `501 sheets_stub`; the real Google Sheets v4 client lands next.
- **1C CSV ingest** (`api/internal/onec/`) — multipart upload at `POST /admin/onec/import`, capped at 5 MiB, parses + samples the first row for an operator sanity check. Config block `onec.{enabled, encoding}` with `OPSCORE_ONEC_*` env overrides. Stage-1 supports utf-8 only; windows-1251 transcoding (the typical UA 1C export) lands next.
- **Migration script** (`api/cmd/migrate`) — already shipped for Notion + HR sync (Phase H1). Stage-1 adds `department` write-through to the HR import path so the new kanban dept filter populates without a second pass over the HR JSON.

Both Sheets and 1C are loopback-only at the HTTP layer — no end-user-facing buttons, no public routes. An operator runs them from a shell on the production box. Once the real integrations land we may relax to a system-admin gate so the UI can drive them.

Touches: `api/internal/sheets/{service,handler}.go` (new package), `api/internal/onec/{import,handler}.go` (new package), `api/cmd/migrate/main.go`, `api/internal/config/config.go`, `api/cmd/api/main.go`, `docs/INTEGRATIONS.md` (new).

### Added — Gantt timeline V1 (`/gantt`)

A horizontal time-axis view of every task with a deadline, anchored on `[today − 28d, today + 28d]` (an 8-week window). Bars derive from `(startDate ?? deadline, deadline)` — single-day tasks (no `startDate`) render as a thin point bar on their deadline cell, multi-day tasks as a span. Status-tinted (kanban palette), overdue tasks get a red ring.

- **Route** `/gantt`, new nav entry between Table and Calendar (icon `timeline`). Deep-link `?project=<id>` pre-filters; `?scope=mine|all` sets scope.
- **Filters**: scope (all / mine), project picker (when at least one active project exists), hide-done toggle (default on).
- **Window controls**: prev/next-week buttons, "Today" jump. No zoom yet — day-width is fixed at 32px.
- **Today line**: a 2-px accent stripe drawn per row so a row overflow can't clip it. Weekend bands tint Sat/Sun for readability.
- **Dependency arrows**: an SVG overlay sits above the bars and renders a faint right-angle path from each dep's bar end to its dependent's bar start. Lines whose endpoint isn't currently visible (filtered out or outside the window) are skipped — half-lines are misleading. Blocking deps (parent not yet done|archived) draw red, satisfied deps draw muted grey.
- **Click a bar** → opens the same `<op-task-panel>` overlay the kanban uses. Read-only for V1; drag-to-reschedule is a future iteration.
- **Mobile (<768px)**: the per-pixel timeline doesn't fit a phone naturally — the page falls back to a vertical card list of tasks in the window (CLAUDE.md R4 — never horizontal-scroll a wide visualization on mobile).

No backend change — the view consumes the existing `GET /tasks` plus `GET /projects` (for the filter picker).

Touches: `web/src/app/features/gantt/gantt.component.ts` (new), `web/src/app/app.routes.ts`, `web/src/app/features/shell/shell.component.ts`, both `web/public/assets/i18n/{en,uk}.json`.

### Added — Finish-to-Start task dependencies

Tasks gain a `dependsOn[]` of task ids — a Finish-to-Start gate. Moving a task INTO `in_progress` now requires every listed dep to be in `done|archived`; otherwise 422 `deps_not_satisfied`. Other transitions stay free: once started, a task can react to the world regardless of dep state.

- `tasks.depends_on` — new array field; `POST /tasks` and `PATCH /tasks/:id` accept it. Server dedupes, rejects self-refs (422 `self_dependency`), cycles (422 `dep_cycle`), and missing direct ids (422 `invalid_dependency`). Cycle check is a bounded BFS from each new dep through the existing dep graph — capped at 500 hops as defence against pre-existing bad data. Missing transitive deps inside the walk are tolerated; only direct write refs must exist at write time.
- Runtime "missing = satisfied" rule: when a referenced dep has been deleted, it counts as satisfied for the move gate — referencing a vanished task shouldn't lock the dependent forever.
- `POST /tasks/bulk-move` mirrors the gate: tasks with unmet deps are counted under `skipped` rather than aborting the whole batch.
- `summariseChanges` now emits "dependencies" so the inbox `changed` trigger fires for responsibles when the dep list shifts.

UI: new "Depends on" section on the task panel (right below "Part of project"). Shows each dep as a chip with its title + a check icon when satisfied. Clicking a chip switches the panel to that task (same `switchTo` pattern the parent breadcrumb uses). × on hover removes it; a picker at the bottom adds new deps — filtered to exclude self, current deps, and subtasks-of-self (server still validates cycles). Saves go through `PATCH /tasks/:id` with the full new list.

Touches: `api/internal/tasks/{model,deps,handler_crud,handler_status}.go` (deps.go is new), `web/src/app/shared/models.ts`, `web/src/app/state/tasks.store.ts`, `web/src/app/features/kanban/task-panel.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — Project entity (manual playbook-runs)

A user-built container that groups several tasks under one umbrella without a pre-baked playbook template. Sits next to playbooks/ as a sibling concept: playbooks are reusable step templates that fan out into PlaybookRuns at instantiate time; projects are ad-hoc collections of tasks the user composes themselves.

- New `projects` collection. `Project = { id, name, description?, startDate?, endDate?, status: active|completed|archived, createdBy, createdAt, updatedAt }`. Indexed at no extra cost (the collection is small; query patterns are by id + a list scan).
- `tasks` gain optional `linked_project_id`. Indexed (`tasks.linked_project_id`) so `GET /projects/:id` can fan out without scanning the full collection, and `ClearProjectID` (called on project delete) hits a single indexed UpdateMany.
- New endpoints: `GET /projects`, `POST /projects`, `GET /projects/:id` (returns project + tasks + summary), `PATCH /projects/:id`, `DELETE /projects/:id`. Edit + delete are gated by `auth.CanDeleteOwnedArtifact` (creator OR system admin), matching the playbook authority bar. `POST /tasks` + `PATCH /tasks/:id` now accept `linkedProjectId`.
- Container, not parent: deleting a project clears `linked_project_id` on its tasks but does NOT delete them — the tasks keep their place on the kanban / table / calendar. Cleanup order is "clear references first, then drop the doc" so a mid-failure leaves recoverable state.

UI:
- New route `/projects` — list of projects with status filter chips (`all | active | completed | archived`). Modal-based create form. Cards link into `/projects/:id`.
- New route `/projects/:id` — header (name + status chip + date range), six summary tiles (total / done / completion% / overdue / blocked / next-deadline), a tasks list that opens the same `<op-task-panel>` overlay the kanban uses. Edit + delete modals gated by the same `creator-or-admin` bar.
- New nav entry "Projects" between Calendar and Templates.
- Task create form gains an optional "Project" dropdown (hidden until at least one active project exists). Deep-link `/tasks/new?project=<id>` pre-fills the picker — useful for a future "+ Add task" CTA on the project detail page.
- Task panel gains a "Part of project" row beneath "Part of run": shows the linked project as a clickable chip + an × to unlink (canManage). When no project is linked AND canManage, a picker dropdown lets the user attach the task without leaving the panel.

Realtime: server broadcasts `project.created` / `project.updated` / `project.deleted`; the ProjectsStore reconciles. A `project.deleted` is paired with a `tasks.reload` broadcast so any open kanban / table view drops the now-cleared project chips without a manual refresh.

Touches: `api/internal/projects/{model,repo,handler}.go` (new package), `api/internal/tasks/{model,repo,handler_crud}.go`, `api/internal/mongox/indexes.go`, `api/cmd/api/main.go`, `web/src/app/shared/models.ts`, `web/src/app/state/{tasks,projects}.store.ts`, `web/src/app/state/projects.store.ts` (new), `web/src/app/core/realtime.service.ts`, `web/src/app/features/projects/` (new), `web/src/app/features/tasks/task-new.component.ts`, `web/src/app/features/kanban/task-panel.component.ts`, `web/src/app/features/shell/shell.component.ts`, `web/src/app/app.routes.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — Notion-style interactive checklist on tasks

`task.steps[]` already existed as a data field, populated at task-creation time and rendered read-only on the task panel. It's now a fully interactive checklist with add / toggle / inline-edit / delete / drag-reorder, gated by `auth.CanManageTask` on every mutation.

- **Add**: `POST /tasks/:id/steps {title}` (201). 200-item hard cap per task; past that, 422 `too_many_steps` (the methodology favours small, focused tasks — if a checklist hits 200 items, split into subtasks).
- **Patch**: `PATCH /tasks/:id/steps/:stepId {title?, done?}` (200). Pointer-semantics so a pure done-toggle or pure rename doesn't clobber the other field. When `done` flips to `true`, server stamps `doneBy` (caller email) + `doneAt`; flipping back to `false` clears both.
- **Delete**: `DELETE /tasks/:id/steps/:stepId` (200, returns the updated task). Idempotent.
- **Reorder**: `POST /tasks/:id/steps/reorder {stepIds[]}` (200). Step IDs missing from the request are appended at the end in original order so a malformed drag-drop can't lose data.
- Every mutation broadcasts `task.updated` over the realtime hub so a collaborator sees the change live.

UI lives on the existing overview tab — replaces the read-only step list with a Notion-like surface: drag handle on hover, click checkbox to toggle, click text to inline-edit (Enter to save, Esc to cancel), × on hover to delete, `Add a checklist item…` input at the bottom. Drag-reorder via Angular CDK `cdkDropList` + `cdkDrag`. Participants and readers still see the same list, just without the affordances — same gate as field edits.

Touches: `api/internal/tasks/{handler_steps,repo}.go` (new + extended), `api/cmd/api/main.go`, `web/src/app/state/tasks.store.ts`, `web/src/app/features/kanban/task-panel.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — Tasks table view (`/tasks-table`)

The read-only alternative to the kanban board: every visible task is a row, columns are toggleable, click a header to sort, pick a group-by axis to fold rows under section headers. Same data the kanban shows, different shape — for triage, weekly review, and any "scan a wide set" workflow that the column board doesn't fit.

- **Route**: `/tasks-table`, lazy-loaded standalone component, available to every authenticated user. New nav entry "Table" between Kanban and Calendar.
- **Columns** (toggleable, default 5 visible): `title`, `status`, `priority`, `responsible`, `deadline`, `startDate`, `processMacro`, `subprocess`, `tags`, `updatedAt`. Per-user visibility preference is persisted in `localStorage` under `tasksTable.prefs`.
- **Sort**: click a column header to cycle asc → desc → none. Unsorted falls back to the natural status-then-priority-then-deadline order. Multi-value columns (`responsible`, `tags`) are not sortable. Sort state is persisted alongside columns.
- **Group-by**: dropdown picker — none / status / priority / processMacro / subprocess / department / responsible. Group keys sort in their natural order (kanban status order, priority severity, alphabetical for everything else); `_none` buckets sort last. Group headers collapse/expand. Tasks with multiple responsibles or multiple cross-department responsibles appear in every matching group when grouping by responsible / department.
- **Filters** mirror the kanban toolbar — search, tag chip, role chip, department chip. Deep-link shape matches kanban (`?q=`, `?tag=`, `?role=`, `?dept=`, `?open=`).
- **Mobile**: collapses to a card list under 768px (CLAUDE.md R2 — never horizontal-scroll a wide table on a phone). Group headers stay; rows become `<ds-card>` rows.
- **Row click** opens the same `<op-task-panel>` overlay the kanban uses, so the entire edit/comment/file/check-in flow works identically.

No backend change — the view consumes the existing `GET /tasks` plus `GET /users` (for the department mapping). No new API endpoints.

Touches: `web/src/app/features/tasks-table/tasks-table.component.ts` (new), `web/src/app/app.routes.ts`, `web/src/app/features/shell/shell.component.ts`, both `web/public/assets/i18n/{en,uk}.json`.

### Added — Department field on users + dept filter chip on kanban

A free-text org-unit label on `User` (e.g. "Marketing", "Sales", "Production") distinct from the existing `processRoles` codes (which are functional roles like CTO / CMO). Lets a manager scope the kanban to "show me only Marketing's board" without conflating it with role-based zone filtering.

- `auth.User.Department` — optional, free-text, trimmed on persist. No allow-list — the team populates organically; if the taxonomy stabilises we can add validation later.
- `POST /users` and `PATCH /users/:id` accept `department`. `GET /users`, `GET /me` expose it.
- Surfaced on the user-detail form (next to Position), the org chart (alongside the position chip), and the personal cabinet header.
- New "Departments" filter chip row on the kanban (`/kanban?dept=Marketing,Sales` for deep links). Multi-select; a task passes when any of its `responsible[]`'s user.department is in the set. Tasks with no responsible (or whose responsibles have no dept on file) are excluded when the filter is active.
- The existing kanban "Roles" chip row was renamed from "Departments" to "Roles" — accurate to what it actually filters by (`ownerRole` / `ownerMacroRole` process-role codes), and frees up the "Departments" label for the new chip.

Touches: `api/internal/auth/model.go`, `api/internal/users/handler.go`, `api/internal/me/dashboard.go`, `web/src/app/shared/models.ts`, `web/src/app/state/users.store.ts`, `web/src/app/features/users/user-detail.component.ts`, `web/src/app/features/team/org-chart.component.ts`, `web/src/app/features/me/me.component.ts`, `web/src/app/features/kanban/kanban.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — In-app notification inbox (Stage-1 spec 2.5)

A persistent counterpart to the realtime hub: every task lifecycle event that a user "would have wanted to know about" now writes a row to a per-recipient inbox (`notifications` collection), broadcasts `notification.created` on the hub, and surfaces in the bell + dropdown + `/notifications` page. All five trigger kinds from Stage-1 spec 2.5 are now live:

- **`mention`** — `@email` in a comment, audience-validated (only people who are creator / responsible / participant / mentioned in this thread / system admin can be tagged).
- **`assigned`** — fires on `POST /tasks` and `PATCH /tasks/:id` when a user is newly added to `responsible[]` or `participants[]`. One row per added person; the actor is excluded. Role (`responsible` | `participant`) rides in `payload.excerpt`.
- **`changed`** — fires on `PATCH /tasks/:id` and `POST /tasks/:id/move` when a field shifts that responsibles care about (status, startDate, parentId, participants). Per spec 2.5#3, participants are intentionally *not* notified — they're elevated watchers, not change subscribers. Multiple field updates in one patch coalesce into a single row with a comma-joined summary.
- **`deadline_soon`** — cron, every 15 min. Fires once per task per deadline when the deadline crosses into the next 24h with the task still open. Fans out to `responsible[]`.
- **`deadline_passed`** — same cron tick, fires once per task per deadline when it passes with the task still not done.

Implementation notes:

- New `notifications` package (`Repo`, `Handler`, `InboxSink`) backs three endpoints: `GET /notifications?unreadOnly=&limit=`, `POST /notifications/:id/read`, `POST /notifications/read-all`. List is always scoped to the caller's email — no cross-user lookup.
- `InboxSink` is the canonical write surface: `WriteMentions`, `WriteAssigned`, `WriteChanged`, `WriteDeadlineSoon`, `WriteDeadlinePassed`. Shared `writeMany` core lower-cases + dedupes recipients, persists in one `InsertMany`, and per-recipient broadcasts `notification.created` on the realtime hub. Errors are logged at the sink boundary — an inbox hiccup never fails the user-facing mutation.
- Cron-driven triggers (`deadline_soon`, `deadline_passed`) run under a new `tasks.InboxDeadlineSweeper` — twin of the existing `EscalationSweeper`, but with distinct dedupe stamps on the task doc (`inbox_deadline_soon_at`, `inbox_deadline_passed_at`) so a flake in one channel can't silently swallow the other.
- `ResolveEscalation` clears both inbox stamps alongside the existing `last_missed_at` when `newDeadline` is set, so a task whose L1 / L2 was resolved with a fresh date earns a fresh pair of soon / passed pings.
- The cron sweeper logs and skips on sink errors (the next tick retries) but stamps after a successful write — accepted trade-off vs. losing the notification on a transient DB hiccup.
- Frontend: `NotificationsStore` signal store, `<header>` bell with unread badge + dropdown of recent rows, a `/notifications` page for the full list. Live updates via `notification.created` hub events scoped per-recipient.

Touches: `api/internal/notifications/{model,repo,handler,sinks}.go` (new package), `api/internal/tasks/{model,handler,handler_crud,handler_status,escalations,inbox_deadline_sweep}.go`, `api/cmd/api/main.go`, `web/src/app/state/notifications.store.ts`, `web/src/app/features/notifications/`, `web/src/app/shell/shell.component.ts`, both `web/public/assets/i18n/{en,uk}.json`.

### Changed — Backend hardening (inspection sweep)

Surface area unchanged for clients except for `POST /tasks/bulk-move`, which now returns `{ updated, skipped }` and enforces per-task transition + permission gates.

- `BulkMove` now applies `CanMove`, `blocked_reason`, and `CanCloseTask` per task; failures are counted under `skipped` rather than failing the whole batch. Bulk endpoints hard-cap `len(ids)` at 200 (400 `too_many_ids`).
- `httpx.DecodeJSON` wraps the body with `http.MaxBytesReader` (1 MiB).
- HTTP server gains `ReadTimeout=30s`, `WriteTimeout=60s`, `IdleTimeout=120s` alongside the existing `ReadHeaderTimeout`.
- `httpx.Claims` exposes `IsSystemAdmin()` / `IsManager()` methods so middleware no longer compares role string literals directly.
- `tg.Bot.userByChat` uses a targeted `auth.Repo.FindByTelegramChatID` query (no more full users scan); new index on `users.telegram_chat_id`. New index on `tasks.linked_bp_id`. Telegram cron `allTasks` capped at 5000 to bound runaway scans.
- `NotifyL3Escalation` and `NotifyAutoEscalation` goroutines run under a 30-second `WithTimeout` instead of `context.Background()`.
- `bp.Delete` now requires `auth.CanDeleteOwnedArtifact` (system admin or creator), matching `tasks.Delete`.
- Telegram HTML escape uses `html.EscapeString`; `joinWeekdays` uses `strings.Join`.

Touches: `api/internal/tasks/{handler,repo,sweep}.go`, `api/internal/httpx/{middleware,response}.go`, `api/internal/auth/repo.go`, `api/internal/bp/handler.go`, `api/internal/tg/{bot,jobs,notify,scheduler}.go`, `api/internal/mongox/{indexes,processmap}.go`, `api/cmd/api/main.go`, `docs/API.md`.

### Added — BP-candidate pattern detector (Phase L4)

A daily Layer-3 generation hint per the "three layers" methodology: when the team keeps creating similar tasks across multiple zones, the system suggests "this might belong in a BP" instead of waiting for someone to notice.

- **Detector** (`api/internal/bp/candidate.go`) — runs at 09:30 alongside the other crons, scans the last 60 days of non-archived tasks, tokenises title + why (lowercased, mixed UA/EN stopwords dropped, ≥4-rune tokens), clusters by keyword, and keeps clusters with ≥3 tasks across ≥2 distinct `OwnerMacroRole` zones. Co-occurring keywords whose task pools overlap ≥80% are merged into a single hint. Each hit writes one row to a new `bp_candidates` collection. A 30-day dedupe window keyed on `keywords_hash` keeps the same pattern from firing every morning.
- **New collection + indexes**: `bp_candidates` indexed on `{keywords_hash, created_at:-1}` (dedupe lookup) and `{dismissed_at, created_at:-1}` (dashboard listing).
- **Endpoints** (admin/manager-only): `GET /bp-candidates/:id` and `POST /bp-candidates/:id/dismiss`.
- **Dashboard widget**: `recentLearnings` neighbour `bpCandidates: []BpCandidate` (top 5 un-dismissed, newest-first) populated only for admin/manager callers — the dashboard handler reads the role off the JWT claims and passes a flag through to the service. Frontend renders a "Patterns detected" section with trigger keywords, task count, suggested owner, a "Create BP" CTA, and a dismiss × button. CTA navigates to `/bp?fromCandidate=<id>`; `BpComponent` reads the param on init, fetches the candidate, and opens the create form pre-filled.
- **Scheduler change**: when the Telegram bot is disabled (no token), the scheduler now launches its own `Run` goroutine so the detector still fires. Previously the scheduler was bot-coupled.
- The keyword extractor is deliberately dumb-and-honest — no stemming, no embedding, no ML. Good enough for a hint, not a search engine.

Touches: `api/internal/bp/{candidate,handler}.go`, `api/internal/dashboard/{model,service,handler}.go`, `api/internal/mongox/indexes.go`, `api/cmd/api/main.go`, `web/src/app/shared/models.ts`, `web/src/app/features/dashboard/dashboard.component.ts`, `web/src/app/features/bp/bp.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — Kudos and learning-notes on tasks (Phase L3)

The people-management methodology calls for an "education layer" balancing the existing control + consequence layers — public praise with numbers and lessons captured at the moment work closes. Two new shapes on `Task`:

- **`Task.Kudos []Kudos`** — append-only feed `{id, author, name, text, at}`. New endpoint `POST /tasks/:id/kudos` (any authenticated user; 422 `missing_text` on whitespace-only). The bot fans the praise out to `AudCreator` (creator + responsible[], deduped per linked chat) via a new `NotifyKudos` method. There's deliberately no edit/delete endpoint — a public "thank you" you can't take back.
- **`Task.LearningNote string`** — optional capture set on the move-to-done flow. The close prompt asks "what did this task teach you?"; empty just means "no lesson", the close still proceeds normally.

Dashboard widget: `GET /api/v1/dashboard` now returns `recentLearnings: []LearningEntry` (top 5, newest-first by the latest move-to-done history entry, fallback to `updated_at`). Surfaced on the dashboard as a new "Recent lessons from closed work" section that hides itself when the list is empty.

UI: kudos panel on the task-panel overview tab (list + inline send form), accent-tinted callout when `learningNote` is set. Telegram body uses plain `<b>` formatting (no decorative emoji) so the OpsCore no-emoji UI lint guard stays clean — the bot text is a separate channel.

Training-record / shadowing tracking deliberately deferred until the team asks for it.

Touches: `api/internal/tasks/{model,handler}.go`, `api/internal/tg/notify.go`, `api/internal/dashboard/{model,service}.go`, `api/cmd/api/main.go`, `web/src/app/shared/models.ts`, `web/src/app/state/tasks.store.ts`, `web/src/app/features/kanban/task-panel.component.ts`, `web/src/app/features/dashboard/dashboard.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Changed — BP artefact link is now a validated URL (Phase L1)

The 7-point BP checklist already existed as seven distinct fields with a per-field tick icon and a `score == 7` gate on move-to-done. The remaining methodology gap was that the artefact row accepted any free text — users could "satisfy" the 7th point with a placeholder. Now the server validates `artifactUrl` as an absolute `http(s)` URL on every `POST /bp` and `PATCH /bp/:id`; an empty value is still fine (the row just stays unticked). The move-to-done handler also re-checks the URL so legacy BPs with bad data can't sneak past the gate. Frontend uses `<input type="url">` with inline validation (red border + error caption) and blocks save until the value is either empty or valid.

New error code `invalid_artifact_url` (422). New i18n keys `bp.fields.artifactPlaceholder` and `bp.fields.artifactInvalid` in both `en.json` and `uk.json`.

Touches: `api/internal/bp/handler.go`, `web/src/app/features/bp/bp-form.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — Quantitative `TargetMetric` on tasks (Phase L2)

`Task.target_metric` (struct `{name, value, unit}`) is a new optional field that replaces the prose-as-goal pattern (`successCriteria: "increase sales by 15%"`) with three structured fields. Accepted on `POST /tasks` and `PATCH /tasks/:id`; the server trims string fields and stores `null` when `name` is empty after trim — so analytics can later count "tasks without a measurable target" by a single `target_metric == null` filter. UI: three-field row on the create-task form (name / value / unit) with a hint "leave empty if there's no target"; task-panel overview tab renders an accent-soft callout with a `flag` icon when set.

Touches: `api/internal/tasks/{model,handler}.go`, `web/src/app/shared/models.ts`, `web/src/app/state/tasks.store.ts`, `web/src/app/features/tasks/task-new.component.ts`, `web/src/app/features/kanban/task-panel.component.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/API.md`.

### Added — BP cadence health tone (Phase L5)

`/analytics/management-health` now also returns `bpCadenceTarget` (constant `6` BPs per 90 days, matching the methodology's Layer-3 generation cadence). The management-health table colours the BPs cell against the target — green ≥ target, yellow ≥ half, red below — and prints `bpsCreated90d / target` so the row is readable without a tooltip. Legend i18n in both `en.json` / `uk.json` updated to spell out the rule.

Touches: `api/internal/analytics/management.go`, `web/src/app/state/analytics.store.ts`, `web/src/app/features/analytics/analytics.component.ts`, both `web/public/assets/i18n/{en,uk}.json`.

### Added — Playbooks: multi-step launch templates (Phase M1.1–M1.8)

A first-class primitive for the "30 related tasks with computed deadlines" pattern that previously lived in Notion (a product launch template). A **Playbook** is a template of ordered steps with relative dates, owner roles, and dependencies. A **PlaybookRun** is a concrete instantiation — picking a start date fans out into N tasks with deadlines = `startDate + step.offsetDays + step.durationDays` and back-references on each task (`linked_run_id` + `step_id`).

- **Backend** (`api/internal/playbooks/`): full CRUD on `/playbooks` (list, get, create, patch, archive, delete), `/playbooks/{id}/instantiate` (creates run + tasks), `/runs` (list/get/reschedule/cancel). `GET /runs/{id}` returns a rich `RunDetail` payload: run + playbook ref + summary (total / byStatus / overdueCount / blockedCount / completionPct / nearestDeadline) + steps array (per-step task ref + dependency status). Reschedule shifts all open task deadlines via a single Mongo `$dateAdd` aggregation pipeline (atomic). Cancel archives all non-done/non-archived run tasks via `UpdateMany` with `$nin`. Permissions: edit/archive/delete/reschedule/cancel are gated by `auth.CanDeleteOwnedArtifact` (system-admin OR creator). Realtime events: `playbook.{created,updated,archived,deleted}`, `run.{created,rescheduled,cancelled,completed}`.
- **New collections + indexes** (`mongox/indexes.go`): `playbooks` (indexed by `created_by`, `archived`), `playbook_runs` (indexed by `playbook_id`, `status`), and a new `tasks.linked_run_id` index for reverse lookups + bulk shift/archive.
- **Task model**: `linked_run_id` + `step_id` fields added; tasks created via `instantiate` carry both. Two new repo methods: `tasks.Repo.ShiftDeadlinesByRunID` (aggregation pipeline `$dateAdd`), `tasks.Repo.ArchiveByRunID` (bulk status flip), `tasks.Repo.ListByRunID` (sorted by created_at).
- **Frontend** (`web/src/app/features/playbooks/`): `/playbooks` route with library + active runs tables, inline create form with step editor, instantiate modal (run name + start date), reschedule modal, cancel-with-confirm. New `/runs/:id` route → `RunDetailComponent` with breadcrumb, header (status chip + progress bar), four summary tiles, filter chips (all / mine / overdue / blocked), and a steps table that opens the existing task slide-over on click.
- **New design-system primitive** `<ds-progress>` (`web/src/ui/primitives/progress.component.ts`): value/max → %, accent fill, role=progressbar. Added to the `ui/index.ts` barrel.
- **Kanban + task-panel integration**: task-card shows a `rocket_launch` badge with the run name when `linkedRunId` is set; click navigates to `/runs/:id`. Task-panel overview tab gained a "Part of run" section with the run name link and a dependency list (icons: `check_circle` / `radio_button_unchecked`); the section turns yellow when at least one predecessor isn't `done`/`archived` (advisory only — auto-blocking is M2).
- **State + realtime**: `PlaybooksStore` (signal store) handles list/runs/runDetail; `RealtimeService` dispatcher routes all `playbook.*` and `run.*` events. New `RunDetail` typed payload mirrored in `web/src/app/shared/models.ts`.
- **i18n**: full `playbooks.*` and `runs.*` key trees in both `en.json` and `uk.json`; new `taskPanel.labels.{partOfRun,dependsOn}` keys.
- **Migration CLI** `api/cmd/migrate`: one-time idempotent script that pulls all rows from the launch template's Notion DB, maps Notion fields → playbook step fields, two-pass to resolve `dependsOn` via Notion-page-URL stable IDs, inserts the result as a Playbook into MongoDB. Skip-if-exists by playbook name. The same import logic is exposed on the API binary as `opscore-api -conf=/etc/conf/opscore.yml -migrate-playbook-notion=secret_… [-migrate-author=…]` so prod hosts can run it without Go installed; the standalone `cmd/migrate` is kept for dev (`NOTION_TOKEN=… go run ./cmd/migrate -conf=config.yml`). Mongo URI / database come from the same YAML config the API uses.
- **Spec**: written before the build. Deferred items: M2 hard auto-block on open deps, transactional `instantiate`, Gantt-style timeline view, playbook versioning, run ↔ business-process linking.

Touches: `api/internal/playbooks/{model,repo,handler}.go`, `api/internal/tasks/{model,repo}.go`, `api/internal/realtime/hub.go`, `api/internal/mongox/indexes.go`, `api/cmd/api/main.go`, `api/cmd/migrate/main.go`, `web/src/app/features/playbooks/{playbooks,run-detail}.component.ts`, `web/src/app/state/playbooks.store.ts`, `web/src/app/core/realtime.service.ts`, `web/src/app/shared/models.ts`, `web/src/app/app.routes.ts`, `web/src/app/features/shell/shell.component.ts` (nav), `web/src/app/features/kanban/{task-card,task-panel}.component.ts`, `web/src/ui/primitives/progress.component.ts`, `web/src/ui/index.ts`, both `web/public/assets/i18n/{en,uk}.json`, `docs/{ROADMAP,API,playbooks-spec}.md`.

### Added — In-app wiki (methodology handbook)

Frontend-only feature. New `/wiki` index + `/wiki/:slug` reader, available to every authenticated user. Four articles ported from the legacy methodology pack, served as static JSON so the team can read the rules and jump straight to the part of OpsCore that enforces them.

- **Articles**: `people-management` (Task → Control → Consequence → Education), `task-standard` (4 CEO + 4 manager fields), `three-layers` (Unpacking · Control · Generation), `working-bp` (7-point checklist + 30-day liveness review).
- **Content** lives at `web/public/assets/wiki/{en,uk}/<slug>.json` — typed sections (`h1`, `h2`, `p`, `list`, `callout`, `example`, `quote`, `note`). The `note` section is a project-link card that anchors a methodology rule to the OpsCore route that implements it (e.g. step-3 escalation → `/analytics`; 7-point gate → `/bp`; 30-day BP review → `/dashboard`).
- **Plumbing**: `WikiStore` (`web/src/app/state/wiki.store.ts`) fetches slugs in parallel via `HttpClient`, reloads on language switch, falls back to UK if the EN file is missing. `WikiComponent` (index) + `WikiDocComponent` (reader) under `web/src/app/features/wiki/`. Nav entry `nav.wiki` (`menu_book`). Routes `wiki` and `wiki/:slug` added to `app.routes.ts`.
- **PWA**: `/assets/wiki/**` added to `ngsw-config.json` assets group → offline-first after first visit.
- **Adding a new article**: drop `<slug>.json` into both `assets/wiki/en/` and `assets/wiki/uk/`, append the slug to `DOC_SLUGS` in `wiki.store.ts`.
- Touches: `web/public/assets/wiki/{en,uk}/{people-management,task-standard,three-layers,working-bp}.json`, `web/src/app/state/wiki.store.ts`, `web/src/app/features/wiki/{wiki,wiki-doc}.component.ts`, `web/src/app/features/shell/shell.component.ts` (nav entry), `web/src/app/app.routes.ts`, both `web/public/assets/i18n/{en,uk}.json` (`nav.wiki`, `wiki.*`), `web/ngsw-config.json`, `README.md`, `docs/ARCHITECTURE.md`.

### Changed — First-boot bootstrap replaces hardcoded seed users; migrations dropped

The migrations from G1 (`-migrate-roles`, `-migrate-task-macros`, `-migrate-drop-legacy-role`) all ran in production already. Their files have been deleted — the audit trail lives in git history + the G1 changelog entries — so the binary's CLI surface shrinks back to just `-conf`.

The user seed has been replaced with a true first-boot bootstrap:

- **`SEED_ON_BOOT=true`** still drives the seed (idempotent, empty-collection gated).
- **Bootstrap admin**: when `users` is empty AND `OPSCORE_ADMIN_EMAIL` is set, the API creates one admin (`system_role=admin`, `org_role=manager`, empty `process_roles`) with an auto-generated 12-char password logged once at WARN level. `must_change_password=true` forces rotation on first login. Set `OPSCORE_ADMIN_NAME` to customise the display name (default "OpsCore Admin"). Empty admin email logs a warning and skips — the API still boots; the operator just sets the env var and restarts.
- **Process-map seed**: unchanged — embedded `process_map.json` lands in the empty `process_map` collection.
- **Hardcoded seed users gone**: the seven legacy team accounts (`admin@`, `coo@`, `cfo@`, …) and their 4-digit PIN cleartext are no longer in the binary. Production already migrated past those passwords via the J1 reset flow, so no behaviour changes for live users; future deployments to a fresh DB get the bootstrap-admin path instead.

Touches: `api/internal/mongox/seed/seed.go` (rewrite), `api/internal/mongox/migrate/` (deleted), `api/internal/config/config.go` (`Seed.AdminEmail`/`AdminName` fields), `api/cmd/api/main.go` (drop CLI flags + migration handler), `api/{config,opscore}.yml`, `.github/workflows/deploy.yml` (new `ADMIN_EMAIL` / `ADMIN_NAME` GitHub Actions vars).

### Removed — Two-axis role architecture, cleanup (Phase G1, PR4)

The legacy single-axis `role` field is gone end-to-end. PR1 added the new schema; PR2 wired it on the backend; PR3 cut the frontend over; PR4 removes the back-compat scaffolding so the surface area is clean.

- **Backend**: `User.Role`, `Claims.Role`, `auth.RoleAdmin/Manager/Employee/Contractor`, `auth.DeriveFromLegacy`, `auth.LegacyRoleFromAxes`, `User.Normalize()` — all removed. `httpx.RequireRole` middleware also removed (every caller is on `RequireSystemAdmin` / `RequireSystemAdminOrManager` since PR2). The repo no longer calls `Normalize()` on read.
- **`ManagerStats`** (analytics management-health response): `role` field replaced by `systemRole` + `orgRole`. Frontend renders a system-admin chip when set + the org-role chip always.
- **`./api -migrate-drop-legacy-role [-dry-run]`** — one-shot cleanup that `$unset`s the deprecated `role` field from every users document. Idempotent; safe to leave as a CLI flag indefinitely. The `-migrate-roles` flag is gone (the migration ran in PR1; the file is removed and the audit trail lives in git history + CHANGELOG).
- **Seed**: fresh DBs no longer write the legacy `role` tombstone. Existing prod docs keep it until you run the cleanup migration.
- **Frontend**: `role.{admin,manager,employee,contractor}` translation keys removed from `en.json` and `uk.json`. Pre-existing fall-through bug where `('role.' + t.ownerRole)` was used to render process-role codes (CFO/CTO/...) — fixed by displaying the code directly. Codes are stable identifiers (also used as zone keys), no translation needed.

### Changed — Two-axis role architecture, frontend cutover (Phase G1, PR3)

PR3 finishes the migration on the Angular side. The legacy `Role` type union, the `ROLE_LABEL_KEYS` table and the inline role-edit UI are gone. **Sessions are invalidated** — the storage key bumps from `opscore_session_v1` to `opscore_session_v2`, so every user re-logs in on the first load after this deploy.

- **Types** (`web/src/app/shared/models.ts`): `SystemRole` (`admin | user`) + `OrgRole` (`manager | employee`) + `processRoles[]` on `AuthUser`. New `SYSTEM_ROLE_LABELS`, `ORG_ROLE_LABELS`. `Task.ownerMacroRole` mirrors the new persisted backend field.
- **Session store**: storage key bumped to v2; new computeds `systemRole()`, `orgRole()`, `processRoles()`, `isSystemAdmin()`, `isManager()`. `updateUser()` lets a self-edit propagate immediately. `refresh()` now also updates the user payload so admin-issued role changes land within the access TTL without a re-login.
- **Guards**: `roleGuard(...)` replaced by two thin guards — `systemAdminGuard` (admin-only routes) and `managerOrAdminGuard` (`/team`, `/analytics`, `/users`).
- **`PermissionService`** (`core/permissions.service.ts`): frontend mirror of `auth/perm.go`. UI hides buttons / disables forms for actions the user couldn't perform; the server is still authoritative.
- **Users page reshape**: list view (`/users`) becomes a read-only navigation table. Every editable concern moves to a dedicated detail/edit screen at `/users/new` and `/users/:id` — Identity / Access / Security / Telegram (placeholder for future J6 link UI) / Danger sections. System admin only via `systemAdminGuard`.
- **Component rewrites**: kanban task panel uses `PermissionService.canManageTask` for resolve/edit, `canDeleteTask` for delete, `canUnpackTask` for unpack. Templates and recurring deletes use `canDeleteOwnedArtifact`. Analytics `isAdmin` now reads `session.isSystemAdmin()`. Shell nav filter switched to a `gate: 'managerOrAdmin' | 'systemAdmin'` flag on each NavItem.
- **i18n**: new keys under `role.system.*`, `role.org.*`, `users.col.*`, `users.actions.*`, `users.detail.*` in both `en.json` and `uk.json`. The legacy `role.admin/manager/employee/contractor` keys are kept for one more release because the management-health analytics row still surfaces the legacy `role` field; PR4 drops both together.

### Changed — Two-axis role architecture, backend cutover (Phase G1, PR2)

PR1 added the new schema + helpers without wiring; PR2 wires every backend role check to the new model. **Users see real behaviour change** — managers can now do operational work (edit / unpack / resolve / close-to-done) on tasks in their zone, even when they didn't create them. PR3 will mirror the cutover on the frontend.

- **Endpoints re-gated**: `GET /analytics/exec-dashboard`, `POST /reports/meeting-protocol`, `GET/POST/PATCH/DELETE /team`, `GET /users` now use `RequireSystemAdminOrManager` (system admin OR org manager). `GET /analytics/management-health`, `POST/PATCH/DELETE /users`, `POST /users/{id}/reset-password` now use `RequireSystemAdmin` (system admin only).
- **Tasks**: move-to-done, edit, resolve-escalation now use `auth.CanManageTask` — system admin, creator, anyone in `responsible[]`, owner_email match, OR a manager whose process roles cover the task's `OwnerRole` / `OwnerMacroRole`. Untagged tasks (no zone signal AND no responsible) fail closed: only system admin and creator. Delete keeps the narrower "system admin OR creator" rule.
- **Unpack**: `auth.CanUnpackTask` (system admin OR any manager). Same shape as before, new vocabulary.
- **BP review**: `auth.CanReviewBP` — system admin OR creator OR (manager AND `BP.OwnerRole ∈ ProcessRoles`).
- **Templates / recurring delete**: `auth.CanDeleteOwnedArtifact` — unchanged shape (system admin OR creator), new accessor.
- **`POST /users` and `PATCH /users/{id}`** now take the new tri-field shape (`systemRole`, `orgRole`, `processRoles[]`) instead of the legacy `role`. Process-role codes are validated against the live `responsibility-map.roles[]` list. Patching `orgRole=employee` without an explicit `processRoles` array clears the codes (a former CFO doesn't keep their zone after losing manager).
- **Telegram fan-out** uses the new `recipientsForTask(task, audience)` helper. L1 auto-escalation = creator + responsible[] (unchanged). L2/L3 auto-escalation, L3 manual = creator + responsible[] + zone managers + system admins (no more "every admin" fan-out, so a CTO doesn't get every L3). Monday digest: system admins still see all open work; managers see only their owned/responsible tasks plus tasks in their zone.
- **Analytics management-health**: row filter switched from `Role ∈ {admin, manager}` to `SystemRole=admin OR OrgRole=manager` — same set of users today, future-proof against admins-who-aren't-managers.
- **`Task.OwnerMacroRole`**: new persistent field. Set on create from the responsibility-map macro owner; lets the permission path stay pure (no per-request map lookup). Backfilled by `./api -migrate-task-macros [-dry-run] [-force]`. Only meaningful for tasks that already carry `processMacro`.

### Added — Two-axis role architecture, foundation only (Phase G1, PR1)

Split the legacy single `role` field into two orthogonal axes per user. **No behaviour change in this PR** — existing handlers still call `claims.Role` and the legacy field is still emitted on the wire. PR2 wires the new helpers; PR3 migrates the frontend; PR4 drops the back-compat.

- **`User.SystemRole`** (`admin | user`) — platform authority. Gates user management, password resets, management-health analytics, future responsibility-map editing.
- **`User.OrgRole`** (`manager | employee`) — org-chart position. Managers own a responsibility zone and (after PR2) get full operational access inside it.
- **`User.ProcessRoles`** — list of process-role codes (CEO/COO/CPO/CFO/CTO/...) the user holds. Drives zone matching for managers; ignored for employees.
- **`Claims.SystemRole/OrgRole/ProcessRoles`** added to the JWT alongside the legacy `role` claim. Both are emitted for one release so an in-flight binary parses tokens minted afterwards.
- **`auth/perm.go`** — pure permission helpers `IsSystemAdmin`, `IsManager`, `HasProcessRole`, `InZone`, `CanManageTask`, `CanCloseTask`, `CanUnpackTask`, `CanDeleteTask`, `CanReviewBP`, `CanDeleteOwnedArtifact`. Fully unit-tested. Untagged tasks (no owner role, no responsible) are reachable only by system admin or creator — fails closed.
- **Seed update**: a fresh DB writes the two-axis fields directly. The process roles of the seven seeded accounts are a hard-coded mapping per planning. Two of these (CEO and CTO) override the responsibility-map glossary, which assigned different emails.
- **Migration**: `./api -migrate-roles [-dry-run] [-force]` (one-shot, NOT run on boot). Reads the responsibility-map glossary, applies the same two overrides, walks every user, sets `system_role`/`org_role`/`process_roles`. Idempotent — re-runs are no-ops without `-force`. Leaves the legacy `role` field in place as a tombstone for PR4.
- `auth.User.Normalize()` is called on every repo read so handlers see both shapes regardless of whether the underlying document has been migrated.

### Added — Weekly meeting protocol PDF (Phase H)

- **`POST /api/v1/reports/meeting-protocol`** (admin / manager) returns `application/pdf` for the requested `[from, to]` window. Bare `YYYY-MM-DD` dates are parsed in `OPSCORE_TZ`; RFC3339 timestamps also accepted. Window capped at 90 days.
- **PDF stack**: `github.com/go-pdf/fpdf` (pure-Go, MIT). Fira Sans Regular + Bold TTFs (Mozilla, OFL-1.1) ship embedded in the binary via `//go:embed`, registered with `AddUTF8FontFromBytes` — no host font cache dependency, deployment stays single-binary.
- **Content**: seven sections — Done in window, In-progress, Not-done (with blocked reasons), New tasks, Top 3 blockers (window-clipped to avoid one long-blocked task dominating every weekly recap), Open escalations (highest level first), BPs needing review at end of window. Body copy is Ukrainian to match Telegram and email templates.
- **UI**: header button on `/analytics` opens a small date-range modal that defaults to the last 7 days. New `ApiService.postBlob(...)` returns the PDF as a `Blob`; the modal triggers a browser download via a programmatic anchor click and parses any JSON error body that comes back so the user sees the real message.

### Removed — Legacy `pin` aliases (Phase J5)

- `POST /auth/login` no longer accepts `pin` as an alias of `password`. Send `password`.
- `POST /users` no longer accepts `pin` as an alias of `password`.
- `POST /users/{id}/reset-pin` is gone; use `POST /users/{id}/reset-password`.
- The migration window opened with J1 has elapsed — every active client is on the `password` field already, so the soft aliases are dropped without a deprecation cycle.

### Added — Management-health table on /analytics (Phase E4)

- Per-manager table appears on `/analytics` when the session role is `admin` (server is still authoritative — managers get a 403 so the section just stays hidden client-side). Columns: manager (name + role chip + email), unpack rate with denominator, check-ins per week, overdue / no-action with denominator and tone escalation, self / received split, BPs created in the last 90 days.
- Section eyebrow surfaces both windows from the server response so the constants stay defined in one place.
- Drill-through to the manager's tasks deferred — neither `/my-tasks` nor `/kanban` accepts an owner filter today, and inventing a dead link is worse than landing the table. Will wire when the kanban grows a per-role filter.

### Added — Management-health endpoint (Phase E3)

- **`GET /api/v1/analytics/management-health`** (admin only) returns a per-manager (admin + manager roles) snapshot: unpack rate over the manager's created tasks, avg check-ins per week (last 30d), share of overdue-responsible tasks with no post-deadline action, self-created vs received split, and BPs they created in the last 90 days. Both windows surfaced on the response (`windowDays`, `bpCreatedWindowDays`) so a future UI doesn't hard-code them.
- "Action" on an overdue task = any check-in OR any escalation (resolved or not) timestamped after the task's deadline. Helper `taskActedOnAfter` is unit-tested.
- Manager rows sort by most `overdueResponsible` first, ties by name then email — the row that needs the most attention surfaces at the top.

### Added — Analytics page (Phase E2)

- New `/analytics` route, admin/manager only via `roleGuard`. Nav entry uses the `insights` icon.
- Headline tiles: on-time completion %, avg time-to-close (days, one-decimal), active escalations split into L1 / L2 / L3 cells whose tone escalates as the count moves up the ladder.
- BP score distribution renders as three horizontal bars (7 / 4–6 / 0–3) sharing one denominator so the proportions are honest. Overdue-by-role table reuses the dashboard role-table pattern. Top-blockers list shows compact `Xd Yh` durations (no library — formatter lives on the component).
- Metric labels read "last {days}d" off the server-supplied `windowDays`, so the 30-day constant lives in one place (the analytics package) and never drifts.

### Added — Exec-dashboard analytics endpoint (Phase E1)

- New `api/internal/analytics/` package.
- **`GET /api/v1/analytics/exec-dashboard`** (admin/manager only) returns `taskCompletionRate30d`, `avgTimeToCloseDays`, `activeEscalations` `{l1, l2, l3}`, `bpScoreDistribution` `{0_3, 4_6, 7}`, `topBlockers` (top 5 by accumulated seconds in `blocked`), `overdueByRole`, and `windowDays` so the UI doesn't hard-code the 30-day window.
- Completion-rate / time-to-close mine the task `history[]` for the most recent move-to-done event (no `completedAt` field exists; the move-to-done row is the authoritative timestamp). On-time = `doneAt <= deadline` (or no deadline set).
- BP score distribution excludes archived BPs so buckets reflect live work.
- Pure helpers (`blockedSeconds`, `lastMoveTo`) unit-tested; service composition is exercised end-to-end by the upcoming UI.

### Added — Grey-zone reminders on create-task (Phase D5)

- New static rules table `web/src/app/shared/grey-zone.rules.ts` codifies the TZ §4.4 ambiguities (complaints → CPO, payments → CFO, supplier terms → CFO, client training → L&D, tips → CMO, marketing planning ≠ production, EU/export gap). Each rule is `{id, keywords[], messageKey}`.
- Create-task modal evaluates the title + picked macro against the rules on every keystroke and renders a yellow "Grey-zone reminder" card listing every active warning above the submit row. Doesn't block submission — these are reminders, not validation.
- Rules live in code so PRs can see the matchers; we'll move them to a DB-editable table only when the team wants to maintain them in-app.

### Added — Auto-suggest task owner from macro (Phase D4)

- Create-task modal grew a "Macro process" select sourced from the responsibility map. Picking a macro:
  - Pre-fills `ownerRole` with the macro's owner code (only when the field is empty so a template that already set it isn't clobbered).
  - Resolves the macro owner through `glossary[role]` → person record, and uses that `{name, email}` as the submitted `responsible[0]` instead of defaulting to the creator. Inline hint shows the resolved person + role so the assignment is visible before submit.
  - "Assign to me instead" checkbox lets the user override per-task without unpicking the macro.
- When the picked macro has no glossary entry (legacy roles), suggestion is silently skipped and `responsible[0]` falls back to the creator — same shape the form had before.

### Added — Responsibility-map matrix view (Phase D3)

- Tree / Matrix segmented toggle in the responsibility page header. Matrix mode renders processes (rows) × roles (columns) with `A` for the primary owner (accent surface) and `C` for the secondary owner (sunken surface) — no full R/A/C/I yet because `process_map.json` only carries primary + secondary owner; the legend on the page makes the mapping explicit so it's not mistaken for a finished RACI grid.
- Process column is sticky-left, table scrolls horizontally on narrow viewports. Search input is shared between both views (filtering tightens both the tree and the matrix); grey-zones section stays beneath both.

### Added — Responsibility-map browser (Phase D2)

- New `/responsibility` Angular route + nav entry (`hub` icon). Loaded for every authenticated role — the process map is shared context, not a permission gate.
- Accordion: macro processes collapse/expand to reveal a row per process with primary owner, optional secondary owner, and any flags (`multi_owner` → "shared owners" chip).
- Live search across macro names, process names, and owner codes; both the macro list and per-macro process list show empty states when filtered out.
- Grey-zones surfaced as a second section so the team can spot the documented edge cases without leaving the page.
- Click-through to the owner's task list intentionally deferred — neither `/my-tasks` nor `/kanban` accepts an `?owner=` filter today; we'll wire it when the kanban grows a per-role filter rather than ship a link that goes nowhere useful.

### Added — Responsibility-map read API (Phase D1)

- New `api/internal/responsibility/` package wraps the seeded `process_map` collection behind a typed `Map`/`Macro`/`Process` model so the rest of the codebase stops handling free-form `bson.M`. `mongox.ProcessMapHandler` (and its `/seed/process-map` route) stays as a back-compat alias; new code should target the routes below.
- **`GET /api/v1/responsibility-map`** — full doc (macros + roles + glossary + situations + grey-zones + Notion / Drive roots).
- **`GET /api/v1/responsibility-map/macros/{macro}`** — one macro plus the situations and grey-zones that reference any of its processes (server-side filter so the consumer doesn't ship the whole map for a single page render). 404 `not_found` covers both an unseeded map and an unknown macro name.

### Added — BP 30-day liveness review (Phase C)

- **Model.** `business_processes` grew `last_review_at`, `next_review_at`, `notified_review_at`. New `bp_reviews` collection is the immutable audit trail (`{_id, bp_id, is_alive, notes, reviewed_by, reviewed_at}`). Compound index `{status, next_review_at}` covers both the dashboard widget and the cron query in one shot; `{bp_id, reviewed_at desc}` covers per-BP audit lookups. `bp.ReviewInterval = 30 * 24h`.
- **Move side-effect.** Entering `done` schedules `next_review_at = now + 30d`; leaving `done` clears it. Both transitions also reset `notified_review_at` so the cron's per-day dedupe arms cleanly.
- **`POST /api/v1/bp/{id}/review {isAlive, notes}`** — admin / manager / creator. 422 `not_done` if the BP isn't in `done`. `isAlive=true` reschedules + sets `last_review_at`; `isAlive=false` reverts to `in_progress`. Either way the audit row is written and `notified_review_at` clears so the cron can fire again on the next overdue cycle.
- **Cron `daily.bp_review`** at 09:30 (sits alongside the existing morning batch). DMs the BP creator's linked Telegram chat with the days-overdue count and stamps `notified_review_at` so the row isn't scanned again the same local day. Successful review (or status change away from `done`) clears the stamp.
- **`bp.reverted`** realtime event fires when a "not alive" review drops the BP back into `in_progress` (`bp.updated` is also fired so generic listeners refresh).
- **Dashboard.** `GET /api/v1/dashboard` grew `bpsNeedingReview[]` (top 6, soonest-overdue first). New "BPs awaiting confirmation" section with overdue-by-N-days badges; clicks land on `/bp`.
- **BP detail.** Inline review section appears only when `status === 'done'` — yellow callout once `next_review_at` passes, calm card while on schedule. Notes textarea + two buttons ("Yes, alive" / "No, needs revision").

### Added — Telegram chat-link email verification (Phase J6)

- Linking a Telegram chat to an OpsCore account now requires the user to receive a 6-digit code at the email they typed and paste it back to the bot. Was a real vector before — anyone who knew a colleague's email could claim their chat.
- New `tg_link_codes` collection (one row per chat, keyed by `chat_id`) stores only `sha256(code)` plus `user_id`, `email`, `attempts`, `expires_at` (10-min TTL purged by Mongo's TTL monitor). At most one in-flight code per chat — issuing a new one overwrites the previous attempt. `LinkCodeMaxAttempts = 5` then the row is wiped, forcing a fresh email.
- Wrong-code / expired / locked / no-pending all surface as the same coarse Ukrainian message so attackers can't distinguish them. "Email not found" is replied to identically to "code sent" so the bot can't be used to enumerate accounts.
- New `auth.Repo.UnlinkChat` clears `telegram_chat_id` from any other user that previously claimed this chat before binding the new one — prevents stale double-links from recycled Telegram accounts (would have fanned notifications out twice).
- Falls back to the legacy direct-link flow with a `slog.Warn` if the mailer or codes repo is unavailable.
- New mailer template `tg-verify.{subject,html,txt}.tmpl`.

### Added — Self-service password reset (Phase J3)

- New `password_reset_tokens` collection stores only `sha256(token)` as `_id` plus `user_id`, `email`, `expires_at` (TTL index → Mongo's TTL monitor purges expired rows automatically). Token is 32 random bytes → `base64url`; the secret only ever lives in the email link.
- **`POST /auth/forgot-password { email }`** — public, rate-limited (1 rps / IP, burst 5). Always returns 204; the response shape does not differ between "user exists" and "user does not exist" so attackers can't enumerate accounts. Issues a fresh token (invalidating any prior live token for that user) and emails the `password-reset` template containing `${PUBLIC_URL}/reset-password?token=…`.
- **`POST /auth/reset-password { token, newPassword }`** — public, rate-limited. Atomic single-use via `FindOneAndUpdate`. Writes the new bcrypt hash, clears `must_change_password`, clears the per-email lockout backoff so the user can sign in immediately. 401 `invalid_token` covers not-found / expired / already-used (same code so attackers can't distinguish them); 400 `weak_password` if `< 8` chars.
- New config `app.public_url` (env `OPSCORE_PUBLIC_URL`) drives the absolute reset link in the email. Frontend gets `/forgot-password` and `/reset-password?token=…` routes mirroring the login / change-password visual language; "Forgot password?" link added to the login form. Auth interceptor leaves 401s from the public auth endpoints alone so the components can render the inline error instead of being silently redirected to `/login`.

### Added — Mail service (Phase K1)

- New `api/internal/mailer/` package — provider-agnostic `Client`, `Message`, `Recipient`, `Sender`, `Transport` interface. `BrevoTransport` posts to `https://api.brevo.com/v3/smtp/email` with `api-key` header (no Go SDK exists, REST is a single endpoint).
- **Nil-safe** — `New(Config)` returns `(nil, nil)` when disabled / unconfigured; every method on a nil client is a logged no-op. Mirrors `tg.Bot`'s degradation pattern: features that need mail (J3 password reset, J6 Telegram link verification) just warn and skip rather than crashing the API on missing config.
- **Templates in repo** under `api/internal/mailer/templates/<name>.{subject,html,txt}.tmpl`, embedded via `embed.FS`, parsed at boot. Convention: subject (`text/template`) + html (`html/template`) + plaintext alternative (`text/template`). Initial template `ping` ships for smoke-testing.
- **Config.** `mailer.{enabled, provider, api_key, sender_email, sender_name, reply_to}` with env overrides `OPSCORE_MAILER_ENABLED`, `OPSCORE_BREVO_API_KEY`, `OPSCORE_MAIL_FROM`, `OPSCORE_MAIL_FROM_NAME`, `OPSCORE_MAIL_REPLY_TO`. Production sender: `ops@example.com`. Disabled by default in `config.yml` so dev environments without SMTP keep booting.
- **Operator endpoints.** `GET /health/mailer` (loopback) reports provider, sender, and loaded template names — never the API key. `POST /health/mailer/test {to, name?}` (loopback) renders the `ping` template and ships it so an operator can verify DKIM / SPF / inbox placement after a deploy without writing throwaway code.
- **Deploy.** GitHub Actions `deploy.yml` substitutes the new placeholders into `opscore.yml` and reads `MAILER_ENABLED`, `MAIL_FROM`, `MAIL_FROM_NAME`, `MAIL_REPLY_TO`, `PUBLIC_URL` from repo **vars** and `BREVO_API_KEY` from repo **secrets**. The existing fail-fast guard refuses to ship a half-rendered config.

### Added — Task model gaps closed (Phase F)

- **Checkpoints (F1).** `Task.Checkpoints []Checkpoint{ID, Date, What, DoneAt}`. Unpack accepts a `checkpoints` payload that round-trips IDs (so existing `done_at` history isn't clobbered on edits). Server enforces ≥ 1 checkpoint at unpack when `deadline - createdAt > 7d` AND `len(responsible) > 0` (422 `missing_checkpoints`). Editor on the unpack tab — date + text rows with add/remove, mirroring the same gate client-side.
- **Tags (F2).** `Task.Tags []string`, deduped + trimmed server-side. Accepted on `POST /tasks` and via the new `PATCH /tasks/:id { tags }`. New `GET /tasks?tag=…` filter. Comma-separated input on the create-task form; chip-row tag filter on the Kanban derived live from the loaded tasks signal (no backfill, no admin step).
- **BP↔task link (F3).** `Task.LinkedBpID`. Accepted on create + `PATCH`; queryable via `?linked_bp_id=…` and the alias route `GET /bp/{id}/tasks`. "Used by N tasks" badge on each BP card, reactive to the live tasks store.

### Added — Cron notification suite (Phase B)

- **In-process scheduler.** New `tg.Scheduler` registers named jobs with `Spec{Weekdays, Hour, Minute}`; a single minute-resolution ticker fires each matching job in its own goroutine with panic recovery so one bad job can't kill the loop. Replaces the old standalone `RunDeadlineReminders`.
- **Six TZ §3.3.2 jobs registered:**
  - `daily.deadline_today` (09:00) — DMs owner + creator + responsible when a task's deadline lands today (refactored from the previous loop).
  - `weekly.monday_digest` (Mon 09:00) — per-manager / per-admin digest with in-progress count, overdue count, no-checkin count (>7d), open escalations.
  - `weekly.wednesday_checkin` (Wed 10:00) — bullet-list reminder to every responsible whose tasks are in-progress.
  - `daily.unpack_alert` (09:30) — DMs creator when a `backlog` task has been unopened > 48h. Dedupe via new `notified_unpack_at` task field.
  - `daily.no_checkin_alert` (09:30) — DMs creator when an in-progress task has had no checkin (or `updated_at` activity) for > 7 days. Dedupe via new `notified_no_checkin_at`.
  - `daily.overdue_alert` (09:30) — DMs creator + responsible for past-deadline tasks. Dedupe via new `notified_overdue_at`, at most once per task per local day.
- **`GET /health/jobs`** (loopback-only) lists the registered jobs with their spec, last fire, and next fire — sorted by next run for at-a-glance ops visibility.
- **Task model** picked up `notified_unpack_at`, `notified_no_checkin_at`, `notified_overdue_at` (omitempty JSON, no-op for clients that don't need them).

### Added — Auto-escalation ladder (Phase A)

- **Per-task miss counter.** `Task` carries `missed_deadline_count` + `last_missed_at`. A new `EscalationSweeper` (5-min interval, one-shot pass at startup so restarts pick up misses from downtime) bumps the counter atomically when a task's deadline passes without it reaching `done` / `archived`. The sweeper distinguishes *this* deadline's miss from prior misses by comparing `last_missed_at` against `deadline`, so resolving L1 / L2 with a new deadline arms the next ladder level instead of re-firing immediately.
- **Auto-escalation entries.** Each fresh miss creates an `Escalation` with `level = min(count, 3)`, `initiator = "system"`, `initiator_name = "Auto-escalation"`. Phase G is undecided, so the recipient set treats "manager chain" as "any admin": L1 → creator + responsible, L2 / L3 → creator + responsible + admins.
- **Resolve endpoint.** `POST /tasks/:id/escalations/:escId/resolve { resolution, newDeadline? }`. L1 / L2 require a future `newDeadline` — the server writes it as the task's new `deadline` and clears `last_missed_at`. L3 takes resolution text only. Creator-or-admin only. The counter is *not* reset by resolution; it's a lifetime record of how many times this task has slipped.
- **Realtime + Telegram.** New `task.escalated` realtime event (also fires `task.updated` so generic listeners still refresh). Bot has a new `NotifyAutoEscalation(t, level)` that DMs the right audience per level, deduping per linked chat. The screen-side handler routes the new event into the existing tasks store.
- **Task panel UI.** Each unresolved escalation now renders a per-entry inline resolve form (visible to creator / admin): resolution textarea + `datetime-local` for L1 / L2. Auto-escalations carry an "Auto" chip so the audit log distinguishes ladder-driven entries from human ones. EN + UK i18n keys under `taskPanel.escalation.*`.

### Added — Credential hardening (passwords replace PINs)

- **Per-email login lockout (J4).** Layered on top of the existing IP rate limit. First two failures are free; from the third on the schedule is 30s → 1m → 5m → 15m → 1h, capped. A successful login resets the counter. The lockout is consulted + recorded regardless of whether the email exists, so the response cannot be used to enumerate accounts. In-memory (single-process internal tool) with idle entries GC'd after 24 h. Server returns 429 `account_locked` with `details.retryAfter` (seconds) and a `Retry-After` header; login UI shows a coarse "try again in N min/sec/hour" message.
- **Force password change on first login.** Admin-issued passwords (both `POST /users` and `POST /users/{id}/reset-password`) now set `must_change_password=true` on the user. The flag rides into the JWT as the `mcp` claim, and a new `RequirePasswordChanged` middleware blocks every authenticated endpoint except `/auth/me`, `/auth/logout`, and the new `/auth/change-password` while the flag is set — the server is authoritative, the client guards aren't load-bearing. `POST /auth/change-password` verifies the current password, enforces ≥ 8 chars + difference from the temporary one, writes the new hash, clears the flag, and re-issues a fresh token pair so the cleared claim takes effect without a re-login. Frontend gets a dedicated `/change-password` route + `changePasswordGuard`; the `authGuard` punts users with the flag set onto it before any feature route loads. Login routes straight to it when the response carries `user.mustChangePassword`.
- **Passwords replace 4-digit PINs.** Login now takes a `password` field; the legacy `pin` field is accepted as an alias for one release window so cached browser tabs keep working through the deploy. Server enforces a min length of 8 on every admin-supplied password; bcrypt cost stays at 12 (existing seed hashes verify the legacy team PINs unchanged — no Mongo migration).
- **Auto-generated passwords with one-time reveal.** Admin can create a user with no password — the server generates a 12-char password from an unambiguous alphabet (no `0/O/1/l/I`) and returns it once in the create response. The Users admin page shows a one-time modal with a copy-to-clipboard button; the password is never displayed again.
- **`POST /api/v1/users/{id}/reset-password`** (admin-only) replaces `/reset-pin`. Empty body → server generates and returns the new password once. Old `/reset-pin` route kept as deprecated alias for one release.
- **Login UI** drops the numeric/letter-spaced PIN styling; field is now a regular password input with `autocomplete="current-password"`. Translations updated in EN + UK (`auth.login.passwordLabel`, `users.reveal.*`, `users.resetPassword*`).

### Added — Frontend design system, theming, i18n, PWA

- **Design system primitives** under `web/src/ui/` — `<ds-button>`, `<ds-card>`, `<ds-chip>`, `<ds-icon>`, `<ds-input>`, `<ds-modal>`, `<ds-section>`, `<ds-badge>`, `<ds-skeleton>`, `<ds-toast-host>` + `ToastService`, `t` pipe. Standalone components, no NgModules.
- **Token-driven theming** via CSS custom properties (`web/src/ui/tokens.css`). Refined editorial palette: warm off-white canvas `#FAFAF7`, single burnt-sienna accent `#B8541F`, semantic status/priority palettes, theme-aware shadows. Light + dark variants on `[data-theme]`. Tailwind `theme.colors` aliases (`bg-surface-canvas`, `text-text-primary`, etc.) so utility classes go through tokens.
- **Theme switching** — `ThemeService` with three-state mode (`system | light | dark`) initialised from `prefers-color-scheme`, persisted in `localStorage.opscore.theme`; updates `<html data-theme>` and `<meta name="theme-color">` reactively.
- **i18n (English + Ukrainian)** via `@ngx-translate/core` + `@ngx-translate/http-loader`. Dictionaries at `public/assets/i18n/{en,uk}.json` cover every UI surface. `TranslationService` wraps `TranslateService` with a signal-driven `lang` and persists in `localStorage.opscore.lang`. Updates `<html lang>` reactively.
- **Typography** — self-hosted Fira Sans (body) + Fira Sans Condensed (display/numerics) under `public/assets/fonts/fira-sans/` (latin + cyrillic subsets, ~520KB total). Type scale utilities `.ds-display`, `.ds-h1…h3`, `.ds-body`, `.ds-caption`, `.ds-metric`, `.ds-tabular`. Critical weights pre-loaded.
- **Iconography** — Material Symbols Outlined variable font self-hosted at `public/assets/fonts/material-symbols/`, exposed exclusively through `<ds-icon name>`. Project-wide policy: **no emoji or Unicode block glyphs** anywhere in the UI.
- **PWA** — `@angular/service-worker` registered in production (`provideServiceWorker`). `manifest.webmanifest` with branded icon set (72→512 + maskable + Apple touch); `ngsw-config.json` prefetches app shell + i18n + fonts, `freshness` strategy on `/api/v1/**`. `SwUpdateService` surfaces an "Update available · Reload" toast via `ToastService` when a new version is ready. `index.html` carries proper PWA + Apple meta tags.
- **Full feature reskin** — every feature component (Shell, Login, Dashboard, My Tasks, Kanban + task-card + task-panel + create-task modal, Templates, Recurring, BP + bp-form, Team, Users) migrated to design tokens, primitives, and i18n keys. Emoji nav glyphs replaced with Material Symbols. Theme + language toggles live in the shell footer popover and on the login screen.

### Changed
- `shared/models.ts` — `STATUSES`, `PRIORITIES`, `BP_STATUSES`, `WEEKDAYS`, `ROLE_LABELS` reshaped from inline display strings to translation keys (e.g. `labelKey: 'task.status.in_progress'`) + Material Symbols icon names. Logic tables (`TRANSITIONS`, `BP_TRANSITIONS`) untouched.
- `tailwind.config.js` — drops system font stack; opts into `darkMode: ['class', '[data-theme="dark"]']`; exposes token-backed `colors`, `boxShadow`, `borderRadius`, `transitionDuration` aliases.
- `styles.css` reduced to imports (tokens + typography), Tailwind directives, scrollbar styling, and one legacy `.kanban-col.drag-over` rule (now token-driven).
- `index.html` — drops hardcoded `bg-slate-50`; loads font CSS via `<link rel="stylesheet">` (runtime, kept out of bundler); registers manifest + apple-touch icons + theme-color.
- Initial bundle warning budget loosened to 2 MB / 5 MB (Material Symbols variable font is ~3.9 MB but loads lazily on first icon render).

## [0.4.0] — M4 Realtime + Telegram — 2026-04-24

### Added
- **WebSocket realtime** — new `internal/realtime` package with in-memory hub + per-client send buffer. `GET /api/v1/ws` upgrades, authenticates via `?token=<jwt>`, and pushes `task.*` / `bp.*` / `recurring.*` / `template.*` events. Apache vhost now proxies `ws://` (added `proxy_wstunnel` module; `install.sh` enables it). Angular `RealtimeService` connects on login, reconnects with exponential backoff, and dispatches into the signal stores via `applyCreated/applyUpdated/applyDeleted` helpers — no full-list reloads.
- **Telegram bot (optional, gated on `telegram.bot_token`)** — new `internal/tg` package wraps `go-telegram-bot-api/v5`. Polling loop goroutine in the API process. Commands: `/start`, `/status`. Linking: send an email, bot saves the chat id onto the matching `users` record as `telegram_chat_id`.
- **L3 escalation alerts** — when `POST /tasks/{id}/escalations` receives level 3, the bot DMs every linked admin + the task's creator with the task title, initiator, and reason.
- **Daily deadline reminders** — bot goroutine fires at 09:00 local time, scans tasks with deadline today that are not done/archived, DMs each linked owner/creator/responsible with "🔴 Due today" card.

## [0.3.0] — M3 Production Hardening — 2026-04-24

### Added
- **Nightly Mongo backup** via systemd timer. `deploy/opscore-backup.sh` runs `mongodump` at 03:17 local to `/var/backups/opscore/opscore-<stamp>.archive.gz`. 14-day rotation. `deploy/install.sh` enables the timer automatically.
- **Rate limit on auth endpoints** — token-bucket (`golang.org/x/time/rate`), 1 req/s per IP with burst of 5, applied to `POST /auth/login` + `POST /auth/refresh`. `clientIP()` honours `X-Forwarded-For` so the real browser IP is bucketed, not Apache's loopback. Returns HTTP 429 + `Retry-After: 30` on breach.
- **Prometheus `/metrics`** — request count + latency histograms labelled by chi route template (bounded cardinality) + default Go runtime & process metrics. Exposed at top-level `/metrics` (not under `/api/*`) and gated to loopback so it is not publicly reachable via Apache's vhost.
- **Pagination on `GET /tasks`** — new `limit` (default 500, max 1000) and `offset` query params; response includes `X-Total-Count`, `X-Limit`, `X-Offset` headers. These headers are now exposed through CORS for the Angular client.

## [0.2.0] — M2 Feature Parity — 2026-04-24

Reaches feature parity with the legacy `ops.html` MVP. Everything the legacy
app offered is now available server-side and in the Angular UI.

### Added
- **Task detail panel** — slide-over on kanban card click with Overview, Check-ins, Escalations, Activity (comments + history timeline), Unpack (manager/admin only) tabs.
- **4+4 Unpack** — manager/admin form to set `howTo` / `resources` / `reportTo`; server-gated.
- **Check-ins** — form + list inside task panel.
- **Escalations** — L1/L2/L3 buttons + reason form; colour-coded history.
- **Comments + history** — merged timeline in task panel; append-only comments, read-only history.
- **Bulk actions on kanban** — selection-mode toggle + action bar (move / priority).
- **My Tasks (`/my-tasks`)** — filtered view of tasks where user is creator, owner, or responsible.
- **Dashboard (`/dashboard`)** — server endpoint + Angular page: totals (total/done/overdue/blocked/in-review), completion rate, next 6 upcoming deadlines, per-role workload table.
- **Templates** — `GET/POST/DELETE /templates`; list page; "Save as template" in task panel; "From template" dropdown in create-task modal.
- **Business processes** — 7-point checklist entity with server-enforced `score == 7` gate for `done` transition; Angular tabbed board + slide-over editor with progress bar.
- **Recurring tasks** — `GET/POST/PATCH/DELETE /recurring` + `time.Ticker` goroutine worker running inside the API process; daily/weekdays/weekly schedules; atomic `last_created` claim prevents double-fires; generated tasks link back via `recurring_id`.

### Fixed
- Empty Mongo collections now serialize as `[]` instead of `null` (fixed in tasks/users/team list repos); Angular stores also defend with `Array.isArray` on load.
- Create-task modal surfaces server validation errors prominently; DevTools console receives the full error payload for debugging.

## [0.1.0] — M1 Initial Migration — 2026-04-24

Live at **https://ops.example.com**.

Initial migration from the single-file `ops.html` MVP to a Go + Angular + MongoDB monorepo.

### Added
- Go API (`api/`) with chi router, JWT auth, bcrypt PIN hashing
- Mongo seed: 7 auth users (PINs from legacy MVP preserved), process map, org glossary
- Tasks CRUD with TRANSITIONS enforcement and creator-only Done rule
- Team directory CRUD
- Users admin CRUD (role change, reset PIN)
- Angular 19 frontend (`web/`) with standalone components, plain Signals, Tailwind
- Login flow matching legacy PIN UI
- Kanban board with drag-and-drop (CDK)
- Users and Team admin pages
- cleanenv + YAML config (`api/config.yml` dev, `api/opscore.yml` prod template)
- Ubuntu server deploy: systemd unit, Apache2 vhost, one-shot `deploy/install.sh` bootstrap (TLS via `acme.sh`)
- GitHub Actions CI (`go test`, `go vet`, `ng build`) and deploy pipeline (sed template → scp binary + dist + rendered config → `systemctl restart`)
