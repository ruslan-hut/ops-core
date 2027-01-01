# Screen layout

Status: **accepted** (2026-12-29). All five steps (§ 6) are built: every screen stands on the frame but Marketing and the sign-in pages. A new screen starts on it. Tokens, fonts, colours and the other primitives stay as they are: this is about where things stand on a screen.

Out of scope: the Marketing section (`features/influence`, a documented exception) and the sign-in / password pages.

## 1. The problem, measured

A 1920px window, sidebar open, so the work area is 1672px. Demo data, 2026-12-29.

| Screen | Content width | Title starts at |
|---|---|---|
| New task | 656 | 508 |
| Today | 696 | 488 |
| Bot-guide | 848 | 412 |
| Notifications | 856 | 408 |
| My tasks, Payment requests, Team | 1036 | 318 |
| Projects, Wiki, BP, Responsibility | 1136 | 268 |
| Security | 1216 | 228 |
| Dashboard, Analytics, Playbooks | 1336 | 168 |
| Knowledge graph | 1536 | 68 |
| Work | 1608 | 32 |

- The title stands at 16 different horizontal positions: 12 on working screens, 4 more inside Administration.
- Every screen root sets its own `max-width` (656px to 1600px) and padding (1rem or 1.25rem).
- On Library the header is at the left edge while the view under it is centred.
- 18 components style their own `<table>` past `.ds-table`; 42 files carry their own empty state.
- Review and 1C audit were closed in the demo; their caps in code are 1100px and 1200px.

## 2. The frame

1. **One edge.** Gutter 32px from 768px, 16px on a phone. Content starts at the left gutter; a page is never centred.
2. **One header row**, 64px (56px on a phone): title, view switch, spacer, actions. From 768px it is pinned while the page scrolls, so the title, the actions and the running timer stay in reach; what a screen pins under it stands at `top: var(--page-head, 0px)`. On a phone it scrolls away. A record puts a link back to its list before its title (`Projects / Name`).
3. **One toolbar row**, 32px (40px on a phone), always in this order: scope, search, active filter chips, spacer, Filters, View (columns, sort, grouping).
4. **The page has no width cap.** Only a line of text has: a document 48rem, a form 44rem. A side column takes the room that leaves.
5. **Layout inside a page answers to its container, not the viewport** (container queries): a docked record narrows the list without changing the window.

R1–R9 stay in force on a phone.

## 3. Five kinds of screen

A screen picks a kind; it does not change the kind's rules.

| Kind | For | Width | Screens |
|---|---|---|---|
| **List** | find a record and act on it | full; the open record docks beside it | Today, My tasks, Work table, Projects, Materials, Review, Wiki, BP, Playbooks, Library, Payment requests, 1C audit, Security, Notifications; admin: users, access, services, journal, document reads, logs, integrations, AI settings |
| **Canvas** | see an arrangement | full width and window height, scrolls inside itself | Board, Calendar, Timeline, Knowledge graph, Responsibility |
| **Record** | understand one object | content + 340px properties column | Project, payment request, person, service, run, review report, audit object, workstation, document, Bot-guide |
| **Summary** | judge the state of things | stats strip + `auto-fill` grid of blocks, 420px minimum | Dashboard, Me, Team, Analytics, admin status |
| **Form** | enter data | section nav + fields up to 44rem + summary with the actions | New task, payment request, BP, playbook, material and document editors, imports, user |

### Summary and form

- A summary is `.ds-stats` (tiles, 9rem minimum) over `.ds-blocks` (blocks, 420px minimum; `.ds-blocks__wide` takes the whole row).
- A form is `.ds-form` > `.ds-form__main` + `.ds-form__side`, a direct child of the page. Fields stop at 44rem; the side column holds properties and `.ds-form__bar`, the actions, pinned under the header. Cancel comes first, the primary action last.
- On a page narrower than 960px the side column folds under the fields and the bar sticks to the foot of the screen. The route sets `hideFab`, so on a phone the quick-create button does not stand over it.
- A long form lists its sections in `.ds-form__nav`, shown only beside the fields.
- `.ds-form--full` is a form whose table needs the whole page (playbook steps); its bar stays at the foot.
- An import is a form up to its preview: the source card stops at 44rem, the preview takes the page.
- Business process is still a drawer over its list, not a page.

### List with a docked record

- The work area is at least 1400px wide: the record takes a column, `clamp(480px, 36%, 640px)`, with its own scroll. Selecting another row swaps the record and keeps the list's scroll position.
- Narrower: the drawer over the page, as now. On a phone: the full screen.
- The open record is in the URL (`?open=`, already so for tasks). Esc closes it; its previous / next buttons walk the list.
- Docked, it is not a dialog: no scrim, no focus trap.
- The quick-create button moves to the edge of the list so that it never covers the record.
- An unsaved edit in the record asks before another row replaces it.

### Record

- `[back]` names the list and links to it, with the filters it was left with where the screen has them. Where the page is under 960px wide only its arrow shows.
- `.ds-record` is content plus the 340px column; under 960px the column follows the content. Where the column is what the reader needs first (the contents of a review report, a workstation's flags) it goes above.
- Add `.ds-record--reading` for documents and reviews. On wide pages the grid centers the text and reference column together, keeping the 1.5rem gap. The text track defaults to 48rem. The wiki guide sets `--reading-width` to 41rem. The page header stays full width.
- In two columns, keep the properties visible as the main content scrolls. The shared `.ds-record__side` sticks below the measured page header and scrolls internally only when it exceeds the available height. Leave room for quick create at the bottom. In one column, let it flow with the page.
- Check a long record and a short viewport. The last property and its keyboard focus must stay reachable. Use `.ds-record__side--flow` when a child already sticks independently, as in the review report.
- **The payment request is the exception:** beside its fields stands the invoice, which needs more than 340px, so it keeps a grid of its own.
- The Bot-guide is a dialog: a 48rem column on a `[fill]` page, no reference column.

### Table columns

Every column has a priority. 1 is always shown, 2 from a 760px list, 3 from 1180px. Spare width goes to columns, not to a stretched title. What a narrow list hides is in the record. A row with no record says it in a line under the name (`ds-table__folded`), or in the row it expands to. A row action keeps its icon and drops its label below 1180px (`ds-table__p3` on the label), with `[ariaLabel]` and `title` naming it. Below 768px a table is still a card list (R2).

## 4. Where new things go

| Adding | Goes to | Limit | Past the limit |
|---|---|---|---|
| A filter | one entry in the screen's filter description | 6 fields | the panel groups them: Who, What, When, State |
| An active filter | a chip in the toolbar, removed on its own | 3 chips (1 beside a docked record) | `+N`, which opens the panel; on a phone only the count |
| A view of the same data | the switch in the header | 5 views | a section column |
| A subsection | the 208px section column, as in Administration; a strip above the list where the list is narrow (Notifications) | — | another group in that column, not a sidebar entry |
| A table column | a priority | list width | hidden, shown in the record |
| A block of a record | content in the main column, reference in the side one | 5 tabs | rare tabs merge into Details |
| An action | the header's right side: one primary, one secondary | 2 buttons | the More menu |

A sidebar entry is only for a new kind of object.

**A filter is described once.** Key (also its query parameter), label key, group, kind (one, many, person, period, flag) and options. The field, the chip, the count, Reset and the URL come from that. `bindQueryParams` stays underneath and existing parameter names do not change, so saved views and sent links keep working.

## 5. What the design system gains

| Piece | Owns |
|---|---|
| `<ds-page>` | gutters, header row, actions, the timer's place; the open record: docked or drawer, focus. `[fill]` for a canvas; `[back]` and the `.ds-record` grid for a record. `.ds-stats` and `.ds-blocks` for a summary, `.ds-form` for a form |
| `<ds-more-menu>` | the rest of a record's actions, behind one button |
| `<ds-toolbar>` | the toolbar order, chips, the panel built from filter descriptions (on `<ds-filter-sheet>`) |
| `<ds-pane-nav>` | previous / next record of the list |
| `.ds-table` | becomes the only table style; column priorities |
| `<ds-empty>` | empty states — not built yet |

`<op-task-panel>` has a `[docked]` mode for a screen on the frame; every other host still opens the drawer. The host renders the panel anew per task, and its route spreads `taskPaneRoute` (`features/work/task-pane.ts`), a guard that asks before unsaved text is left. Expanded to full screen, a docked panel is a dialog again.

## 6. Order of work

Each step ships on its own; screens not moved yet keep working.

1. The frame and a pilot: Payment requests, My tasks, Today. **Done.**
2. The other lists: Notifications, Review, Security, 1C audit, BP, Projects, Materials, Playbooks, Library, Wiki. **Done.** Their records open as pages of their own.
3. Records and canvases, the Work table with them (it shares a host with the board, calendar and timeline). **Done**, except docking: Projects, Materials, Review, Wiki, Playbooks, Security and 1C audit still open a record as a page of its own.
4. Summaries and forms. **Done.**
5. Administration: caps go, Fira Sans and density stay. **Done**; its section column stays, a person is a form and a company service a record. The task and project short links (`/task/:ref`, `/p/:slug`) moved with it.

A screen is done when:

- its title starts at the gutter; inside a section column, at that column's gutter;
- a list, canvas or summary fills the width between the gutters at 1440 and 1920px;
- at most two rows of controls stand above the content (R6);
- nothing scrolls sideways at 360px, in both themes;
- its root has no `max-width` or `margin-inline: auto`. A CI guard (`ci.yml`, "Design-system lint guards") catches the two on one line, Marketing excepted.

## 7. Decisions (2026-12-29)

1. **No domain eyebrow above page titles.** It repeated the active sidebar item and cost a row. It goes from each screen as the screen moves.
2. **The matrix and graph imports are not in the sidebar.** They are actions of Responsibility and Knowledge graph, which have the button; their addresses stay.
3. **The running timer stands in the header row.** On a phone it stays under the top bar.
