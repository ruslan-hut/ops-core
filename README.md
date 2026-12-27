# OpsCore

OpsCore is an internal operations system for a company: a task tracker, a wiki,
projects, business processes and the org structure in one web application. It
covers the path from "who is responsible for this" to "it is done and accepted",
and works alongside the company's 1C accounting system rather than replacing it.

It is a self-hosted web app: a Go API, an Angular client that installs as a PWA on
a phone or desktop, and MongoDB. The interface is in English and Ukrainian, with
light and dark themes, and updates in real time over a WebSocket.

## What it does

### Task tracker

- The same tasks as a **board**, a **table**, a **calendar** and a **timeline**,
  with shared filters. The **Today** screen collects what needs a person's
  attention now; chiefs also get a team view.
- A task needs a title, a deadline and an assignee. It can also carry the reason
  it exists, success criteria, a checklist, checkpoints, dependencies, subtasks,
  attachments and comments.
- A task given to someone else is **handed over**: the assignee accepts it or
  sends it back with a reason. A task with a **reviewer** is closed only by the
  reviewer (or an administrator).
- Check-ins record progress. A missed deadline raises an **escalation** by itself,
  with three levels that reach progressively more people.
- **Time tracking** with a timer or manual entries, and time reports for a person
  or a team, exportable to Excel.
- Every status, deadline and assignee change is kept in the task's history.

### Projects

A project is either a *product* (long-lived, no end date) or an *initiative* (a
goal, dates and progress), and an initiative may belong to a product. Projects
group tasks and **materials**: briefs, specs and plans written in Markdown or
imported. A project can be closed to everyone but its members.

### Wiki and document portal

Documents are written in a Markdown editor, uploaded, or imported from Notion,
Google Docs and Miro, then filed in sections and subsections with full-text
search. Each document has its own access: the whole company, chiefs, a department,
named people or a project. Reads of closed documents are journaled.

### Business processes, playbooks and routines

- **Business processes** are described on seven points (trigger, steps, owner,
  control method and so on). A process cannot be marked done until all seven are
  filled in.
- **Playbooks** are multi-step scenarios; launching one creates its tasks with
  deadlines counted from the start date.
- **Templates** prefill a task, and **routines** create one on a schedule: daily,
  on weekdays or weekly.

### Responsibility map

A process catalog (macro process, process, subprocess) and a matrix that says which
position is responsible for which duty. Both are imported from spreadsheets with a
preview and can be edited by hand. The people holding a position come from the org
structure, so the map follows staff changes.

### Team, org structure and analytics

Departments, positions, heads and team leads are pushed from 1C and are read-only
in OpsCore. On top of them are the team directory, personal pages, vacations and
sick leave, and management analytics: workload, overdue work, moved deadlines,
blockers.

### Notifications and Telegram bot

Changes appear in an in-app inbox and, for people who link a chat, in Telegram. The
bot sends a morning digest, escalations and acceptance requests, and lets a person
open a task and move it on without leaving the chat. Email is used for things like
password resets.

### Knowledge graph, AI guide and MCP

- The **knowledge graph** links processes, duties, positions, documents and
  concepts, and shows what is connected to what and where the gaps are.
- The **bot-guide** answers questions such as "who is responsible for this" or
  "where is the procedure for that", on the web and in Telegram. It answers from
  the graph as the person asking, refuses questions about closed data, and says so
  when the index is unavailable instead of guessing.
- An **MCP endpoint** with OAuth gives external AI agents the graph and, when
  enabled, work tasks and project materials, always with the rights of the
  signed-in user.
- **AI drafts**, such as a suggested breakdown of a task, are never saved until a
  person submits them.

AI features use the Anthropic API and are off until an administrator adds a key.

### Payment requests and marketing

- **Payment requests** are prepared in OpsCore and approved in 1C. Attached
  invoices are read automatically and compared with the request, and an approved
  request can be handed over to the bank gateway.
- The **marketing** module runs work with influencers: a blogger directory,
  product parcels, ads with their cost and results, promo-code sales, budgets and
  plans by country.

### Integrations

| System | What is exchanged |
|---|---|
| 1C | Org structure and employees, payment requests, products and stock, parcels and sales for marketing, notifications |
| Telegram | Notifications, task menu, bot-guide |
| Google, Notion, Miro | Document import; knowledge graph files from Google Drive |
| Anthropic API | Bot-guide, drafts, reading of invoices |
| Brevo | Outgoing mail |
| Company services | Sign-in with an OpsCore account through OpenID Connect, with a role per service |

## How access works

Authority comes from the 1C org tree, not from hand-assigned roles. A person sees
the open work of their department; whoever heads or leads a unit manages its tasks;
the people named on a task or project have rights on it. A separate system role
marks administrators and AI-agent accounts, and a few rights (such as editing the
graph or the responsibility matrix) are granted by name. Restricted tasks, projects
and documents are visible only to the people on them and to administrators. All of
this is checked on the server.

Services connected through OpenID Connect hold no passwords of their own. An account
deactivated in 1C loses access to them at the next token refresh, within 15 minutes
by default.

## Stack

| Layer | Technology |
|---|---|
| Backend | Go 1.26, chi, MongoDB driver v2, JWT, WebSocket |
| Frontend | Angular 19 (standalone components, signals), TypeScript 5.6, Tailwind CSS 3, own design system |
| Database | MongoDB 7 |
| Production | Apache2 as reverse proxy, systemd, GitHub Actions |

## Repository layout

```text
api/                 Go backend
  cmd/api/           the server
  cmd/devseed/       demo data for local work
  cmd/migrate/       one-off data migrations
  internal/          one package per domain (tasks, projects, documents, ...)
  config.yml         local development config
  opscore.yml        production config template, rendered by CI
web/                 Angular frontend
  src/ui/            design system: tokens, typography, primitives
  src/app/           core, state, shared, features
  public/            translations, icons, PWA assets
deploy/              server bootstrap, systemd units, Apache vhost, backups
docs/                documentation
.github/workflows/   CI and deployment
```

## Quick start

You need Go 1.26+, Node.js 22+ and MongoDB 7 on `localhost:27017`.

```bash
# API on :8081
cd api
go run ./cmd/devseed -conf config.yml    # demo department, users and tasks
go run ./cmd/api -conf=config.yml
```

```bash
# Web on :4200, proxies /api to :8081
cd web
npm install
npm start
```

Open `http://localhost:4200` and sign in with a demo account; the password for all
of them is `opscore123`:

| Account | Who it is |
|---|---|
| `chief@opscore.local` | Head of the Marketing department |
| `lead@opscore.local` | Team lead of a unit in that department |
| `user@opscore.local`, `smm@opscore.local` | Employees |
| `admin@opscore.local` | System administrator |

`devseed` refuses to run unless the config says `env: local`. Telegram, mail, AI and
the 1C exchange are optional and stay off until configured. The bot-guide also needs
an instruction text, which is not part of this repository: put a file on the server
and point `guide.prompt_path` at it, or write the text in the administration screen.

## Tests

```bash
cd api && go vet ./... && go test ./...
cd web && npm run test:ci && npm run build:prod
```

Integration tests need a disposable MongoDB in `OPSCORE_TEST_MONGO_URI` and are
skipped without it. `test:ci` runs in headless Chrome.

## Deployment

A push to `master` runs CI and then the deploy workflow: it renders the config from
GitHub secrets and variables, builds the Go binary and the Angular bundle, copies
them to the server over SSH and restarts the service. If the health check fails, the
previous binary and config are restored. `deploy/install.sh` prepares a new server.
See [Technical details](docs/TECHNICAL_DETAILS.md).

## Documentation

| Document | Contents |
|---|---|
| [System overview](docs/SYSTEM_OVERVIEW.md) | User handbook: screens, rules, typical scenarios |
| [Architecture](docs/ARCHITECTURE.md) | How the system is built and why |
| [API](docs/API.md) | REST endpoints, payloads, error codes |
| [Technical details](docs/TECHNICAL_DETAILS.md) | Configuration, deployment, server maintenance |
| [Integrations](docs/INTEGRATIONS.md) | External systems and their setup |
| [1C integration](docs/1C_INTEGRATION_SPEC.md) | Org structure exchange with 1C |
| [1C marketing exchange](docs/1C_INFLUENCE_SPEC.md) | Products, stock, parcels and sales for the marketing module |
| [Sign-in for services](docs/OIDC_SERVICES.md) | OpenID Connect: registering a service, claims, key rotation |
| [Design policy](docs/DESIGN_POLICY.md) | Rules of the design system |
| [Marketing module design](docs/INFLUENCE_PULT_DESIGN.md) | The marketing section's own visual rules |
| [Diagrams](docs/DIAGRAMS.md) | Machine-readable diagrams in the document portal |
| [Changelog](CHANGELOG.md) | Release history |

## License

The source is open to read. Copying or using it requires notifying the author first:
see [LICENSE](LICENSE).
