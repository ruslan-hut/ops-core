# OpsCore — technical details

This document contains the engineering and deployment details that used to live in `README.md`. The README is intentionally kept product-oriented; use this file when setting up development, deployment, config, CI/CD, or server maintenance.

---

## Architecture

```text
Browser
  |
  | Angular 19 SPA, Signals, Tailwind
  v
Apache2 :80/:443
  |-- static files -> /var/www/opscore
  |-- /api/*      -> 127.0.0.1:8081
  |-- /api/v1/ws  -> WebSocket proxy
  v
Go API
  |
  | chi, JWT, bcrypt, MongoDB driver, realtime hub
  v
MongoDB 7
```

Stack:

| Layer | Tech |
|---|---|
| Frontend | Angular 19, standalone components, Signals, Tailwind (token-driven), Angular CDK, ngx-translate (EN+UK), self-hosted Fira Sans + Material Symbols, `@angular/service-worker` (PWA) |
| Backend | Go 1.23, `net/http`, chi, cleanenv |
| Database | MongoDB 7 |
| Auth | JWT HS256 access/refresh tokens, bcrypt PIN hashing |
| Realtime | WebSocket `/api/v1/ws`, full access token as subprotocols `opscore.jwt, <jwt>` (`?token=` still accepted for cached clients) |
| Proxy | Apache2 |
| Runtime | systemd service |
| Deploy | GitHub Actions over SSH/scp |

Project layout:

```text
opscore/
├── api/                Go backend + YAML config files
│   ├── cmd/api/        main.go
│   ├── internal/       auth, tasks, users, team, bp, recurring, realtime, tg
│   ├── config.yml      local dev values
│   └── opscore.yml     production template
├── web/                Angular frontend
│   ├── src/ui/         design system (tokens, typography, primitives, t pipe)
│   ├── src/app/        core/, state/, features/, shared/ — see CLAUDE.md
│   └── public/         PWA assets (manifest, icons, fonts, i18n dictionaries)
├── deploy/             systemd unit, Apache2 vhost, install scripts, backup timer
├── docs/               system, API, architecture, programmer docs, legacy MVP
├── .github/workflows/  ci.yml + deploy.yml
├── CHANGELOG.md
└── README.md
```

---

## Config

The Go API loads YAML config with `cleanenv`. Environment variables override YAML values.

| File | Purpose |
|---|---|
| `api/config.yml` | Local dev values. Safe to commit. |
| `api/opscore.yml` | Production template with `${VAR}` placeholders rendered by CI. |

API binary flag:

```bash
opscore-api -conf=/etc/conf/opscore.yml
```

Important config values:

| Value | Purpose |
|---|---|
| `OPSCORE_JWT_SECRET` | JWT signing secret, must be strong |
| `OPSCORE_MONGO_URI` | Mongo connection string |
| `OPSCORE_MONGO_DB` | Mongo database name |
| `OPSCORE_CORS_ORIGINS` | Allowed browser origins |
| `OPSCORE_TZ` | Time zone for recurring jobs and Telegram reminders |
| `OPSCORE_TELEGRAM_BOT_TOKEN` | Optional Telegram bot token |
| `OPSCORE_SEED_ON_BOOT` | Run idempotent seed on startup |
| `OPSCORE_ONEC_AUDIT_RESOLVER_URL` / `OPSCORE_ONEC_AUDIT_RESOLVER_KEY` / `OPSCORE_ONEC_AUDIT_RESOLVER_TIMEOUT` | onec-mcp's REST endpoint that names 1C references for the "1C audit" screen, its bearer key (OpsCore's MCP key, scope `mcp:resolve:refs`; URL = the full address of onec-mcp's `refs/resolve` endpoint) and timeout (default 15s). Empty URL — the screen shows UUIDs. CI var `ONEC_AUDIT_RESOLVER_URL`, secret `ONEC_AUDIT_RESOLVER_KEY`. |
| `OPSCORE_INFLUENCE_PAGE_MAIN` / `OPSCORE_INFLUENCE_PAGE_WORLD` | The brand's own Instagram pages, without the `@` (yaml `influence.brand_pages.main` / `.world`): a blogger from Ukraine is expected to tag the first, any other the second. Defaults `brand` / `brand.world`; ads store the page, so set them before the first ad. CI vars `INFLUENCE_PAGE_MAIN`, `INFLUENCE_PAGE_WORLD`. |
| `OPSCORE_GUIDE_PROMPT_PATH` | The bot-guide's instruction file (yaml `guide.prompt_path`), `/etc/conf/brain.md` in production. Not in the repository and not shipped by CI: put it on the server by hand, or set the text in the admin UI. Neither — the guide refuses to answer. |
| `OPSCORE_PUBLIC_URL` | Origin used to build absolute URLs in outbound email (password-reset link). Defaults to `http://localhost:4200` for dev. |
| `OPSCORE_MAILER_ENABLED` | `true`/`false`. Disabled by default in dev so the API boots without SMTP. |
| `OPSCORE_BREVO_API_KEY` | Brevo transactional-only API key. Required when the mailer is enabled. |
| `OPSCORE_MAIL_FROM` | Verified Brevo sender (e.g. `ops@example.com`). |
| `OPSCORE_COMPANY_NAME` | Company name on the sign-in pages, in the sidebar and in mail (`company_name`). Empty = a neutral tagline. CI: `COMPANY_NAME`. |
| `OPSCORE_MAIL_FROM_NAME` | Display name for the From: header. Defaults to `OpsCore`. |
| `OPSCORE_MAIL_REPLY_TO` | Optional Reply-To address. |
| `OPSCORE_MCP_ENABLED` | `true`/`false`. Mounts the MCP endpoint (`/api/v1/mcp`) plus its OAuth authorization server, serving the responsibility graph to external AI agents. Enabled by default everywhere (CI var `MCP_ENABLED` defaults to `true`); set to `false` to unmount both and skip the index. |
| `OPSCORE_MCP_WORK_TASKS` | `true`/`false`, default `false`. Adds `list_work_tasks` / `get_work_task` to the MCP endpoint — live reads of the tasks collection with the caller's `GET /tasks` visibility. CI var `MCP_WORK_TASKS`. |
| `OPSCORE_MCP_WORK_TASKS_WRITE` | `true`/`false`, default `false`; needs `OPSCORE_MCP_WORK_TASKS`. Adds `create_work_task` / `update_work_task` / `move_work_task` / `comment_work_task`, replayed in-process through the tasks REST handlers as the caller. CI var `MCP_WORK_TASKS_WRITE`. |

| `OPSCORE_MCP_MATERIALS` | `true`/`false`, default `false`. Adds `list_materials` / `get_material` — portal documents read through the documents REST handlers as the caller (restricted sections included, as in the UI). Not offered to the bot-guide. CI var `MCP_MATERIALS`. |
| `OPSCORE_MCP_MATERIALS_WRITE` | `true`/`false`, default `false`; needs `OPSCORE_MCP_MATERIALS`. Adds `create_material` / `update_material` / `link_material`, replayed through the same handlers. CI var `MCP_MATERIALS_WRITE`. |

Config schema is in `api/internal/config/config.go`.

### MCP OAuth (claude.ai connectors)

MCP clients without a pre-obtained JWT sign in through the built-in OAuth
2.0 flow (`api/internal/oauth/`): discovery documents at
`/.well-known/oauth-protected-resource`, `/.well-known/oauth-authorization-server`
and `/.well-known/openid-configuration`, endpoints under `/api/v1/oauth/*`.
The login page verifies ordinary OpsCore credentials and the tokens issued
are the ordinary JWT pair.

**No Apache change needed.** The authorization server advertises a
path-carrying issuer (`…/api/v1/oauth`), so its discovery documents resolve
entirely under `/api/*` — already proxied — and the MCP route's 401 points
its `WWW-Authenticate: resource_metadata` at the `/api`-mounted copy.
claude.ai and other modern MCP clients (mcp-remote, the Inspector) follow
the path-carrying issuer to `…/api/v1/oauth/.well-known/…` and connect after
just deploying the new binary. Verify with
`curl https://ops.example.com/api/v1/oauth/.well-known/oauth-authorization-server`
(JSON with `"issuer":"…/api/v1/oauth"`). The domain-root `/.well-known/*`
routes still exist in the binary as a bonus for clients that probe the bare
root, but they resolve only if you also uncomment the optional
`/.well-known/*` proxy lines in `deploy/apache-opscore.conf` — not required
for claude.ai.

Every advertised URL (issuer, endpoints, resource, the `WWW-Authenticate`
challenge) is derived from `OPSCORE_PUBLIC_URL`, which must equal the origin
clients actually reach the API on. In production that's
`https://ops.example.com` (already set). **For local MCP/OAuth testing
you must set `OPSCORE_PUBLIC_URL` to the origin you hit the API on** — e.g.
`OPSCORE_PUBLIC_URL=http://localhost:8081` when pointing an MCP client
straight at the Go API. The committed `config.yml` default
(`http://localhost:4200`, the Angular dev server, which proxies only `/api`)
does not serve `/.well-known/*`, so leaving it unset makes discovery fail
and the RFC 9728 resource-match reject the flow.

**Token confinement:** an access token minted through the OAuth flow carries
`scp: "mcp"` and is accepted only on `/api/v1/mcp` (`httpx.JWTAuthScoped`);
the general API rejects it. So a claude.ai connector a user signs into can
read the responsibility graph but cannot drive the rest of the API, matching
the consent the login page and the advertised `mcp` scope promise. Tokens
from ordinary `/auth/login` (used by the browser app and the bot-guide) are
unscoped and work everywhere as before. Refresh tokens (`jti=refresh`) are
never accepted as bearer credentials on any route.

### Mail service (Brevo)

Email is sent via Brevo's REST API (`POST https://api.brevo.com/v3/smtp/email`). The mailer (`api/internal/mailer/`) is nil-safe: when disabled, every `Send` call becomes a logged no-op — features that depend on email (password reset, Telegram chat-link verification) just degrade with a `slog.Warn` rather than crashing the API.

To enable in production:

1. **Brevo account** — already provisioned. Add `example.com` as a sending domain and complete the SPF + DKIM DNS records Brevo provides; verify `ops@example.com` as the authorised sender.
2. **API key** — generate a transactional-only key (no contact-list scope) in the Brevo dashboard. Treat as a secret.
3. **GitHub Actions** — set repo **vars**: `MAILER_ENABLED=true`, `MAIL_FROM=ops@example.com`, `MAIL_FROM_NAME=OpsCore`, `MAIL_REPLY_TO`, `PUBLIC_URL=https://ops.example.com`. Set repo **secrets**: `BREVO_API_KEY`. The deploy workflow's fail-fast guard refuses to ship if any placeholder remains unsubstituted.
4. **Smoke test** after deploy — on the box, hit `curl http://127.0.0.1:8081/health/mailer` (must report `enabled:true`) and then `curl -X POST -H 'content-type: application/json' -d '{"to":"you@example.com"}' http://127.0.0.1:8081/health/mailer/test`. Verify the email lands in the inbox (not spam) and that "Show original" reports `DKIM: PASS` and `SPF: PASS` for `example.com`.

Templates are versioned in this repo under `api/internal/mailer/templates/<name>.{subject,html,txt}.tmpl` and embedded into the binary at build time. Adding a template means adding three files (subject + HTML body + plaintext alternative) and shipping a deploy. Current templates: `password-reset` (forgot-password flow), `tg-verify` (Telegram chat-link verification), `ping` (smoke-test only).

---

## Local development

Prerequisites:

- Go 1.23+;
- Node 22+;
- MongoDB 7.

Start API:

```bash
cd api
go run ./cmd/api -conf=config.yml
```

Start web:

```bash
cd web
npm install
npm start
```

Open `http://localhost:4200`. Angular dev server proxies `/api` to `http://localhost:8081`.

Demo users (`cd api && go run ./cmd/devseed -conf config.yml`; refuses to run unless `env: local`), password `opscore123`:

| Email | Role |
|---|---|
| `admin@opscore.local` | system admin |
| `chief@opscore.local` | heads Marketing |
| `lead@opscore.local` | team lead of SMM, a subunit of Marketing |
| `user@opscore.local` | marketing specialist |
| `smm@opscore.local` | SMM manager |

---

## Checks

Backend:

```bash
cd api
go test ./...
go vet ./...
```

Frontend:

```bash
cd web
npm ci --no-audit --no-fund
npm run build:prod
```

CI runs:

- `go vet ./...`;
- `go test ./...`;
- `npm ci --no-audit --no-fund`;
- `npx ng build --configuration production`.

---

## Production deployment

Canonical domain: `ops.example.com`.

Target server:

- Ubuntu 22.04 / 24.04;
- Apache2 already installed;
- `acme.sh` used for TLS;
- MongoDB 7 installed by bootstrap script;
- Go API runs as a systemd service;
- Angular build served from disk by Apache.

One-time bootstrap:

```bash
git clone https://github.com/<org>/opscore.git /tmp/opscore
sudo bash /tmp/opscore/deploy/install.sh
```

The install script:

- installs MongoDB 7;
- creates `opscore` system user;
- installs `opscore-api.service`;
- installs Apache vhost;
- enables Apache modules, including `proxy_wstunnel` for WebSocket;
- prepares `/etc/conf`, `/usr/local/bin`, `/var/www/opscore`, `/var/log/opscore`;
- installs and enables the Mongo backup timer.

Optional Mongo user hardening on a shared server:

```bash
sudo bash /tmp/opscore/deploy/create-mongo-user.sh
```

TLS with `acme.sh`:

```bash
acme.sh --issue -d ops.example.com --apache
mkdir -p /etc/apache2/ssl
acme.sh --install-cert -d ops.example.com \
  --cert-file      /etc/apache2/ssl/ops-cert.pem \
  --key-file       /etc/apache2/ssl/ops-key.pem \
  --fullchain-file /etc/apache2/ssl/ops-fullchain.pem \
  --reloadcmd      "systemctl reload apache2"
```

After cert install, enable the HTTPS vhost block in `/etc/apache2/sites-available/opscore.conf` and reload Apache.

---

## CI/CD

`.github/workflows/deploy.yml` runs on push to `master`.

Pipeline:

1. Render `api/opscore.yml` using GitHub secrets/vars.
2. Build Go binary for Linux.
3. Build Angular production bundle.
4. Copy rendered config, binary and web bundle to the server.
5. Restart `opscore-api`.
6. Reload Apache.
7. Check `/health`.

Sensitive GitHub secrets:

| Secret | Example |
|---|---|
| `SERVER_IP` | `203.0.113.42` |
| `SERVER_USER` | `deploy` |
| `SSH_PRIVATE_KEY` | ed25519 private key contents |
| `JWT_SECRET` | output of `openssl rand -base64 48` |
| `MONGO_URI` | `mongodb://127.0.0.1:27017` or authenticated URI |
| `MONGO_DB` | `opscore` |
| `TELEGRAM_BOT_TOKEN` | optional |
| `BREVO_API_KEY` | Brevo transactional-only API key. Required when `MAILER_ENABLED=true`. |
| `ONEC_AUDIT_RESOLVER_KEY` | onec-mcp bearer key for naming 1C references (optional) |

Non-sensitive GitHub variables:

| Variable | Example |
|---|---|
| `TIME_ZONE` | `Europe/Kyiv` |
| `PORT` | `8081` |
| `CORS_ORIGINS` | `https://ops.example.com` |
| `JWT_ACCESS_TTL` | `15m` |
| `JWT_REFRESH_TTL` | `720h` |
| `SEED_ON_BOOT` | `true` for first deploy, then `false` |
| `PUBLIC_URL` | `https://ops.example.com` — origin for outbound email links |
| `ONEC_AUDIT_RESOLVER_URL` | onec-mcp's resolve endpoint (optional; empty — UUIDs on the "1C audit" screen) |
| `INFLUENCE_PAGE_MAIN` / `INFLUENCE_PAGE_WORLD` | `brand` / `brand.world` — the brand's Instagram pages |
| `MAILER_ENABLED` | `true` to flip on Brevo, `false` to keep mail features disabled |
| `MAIL_FROM` | `ops@example.com` — must be a verified Brevo sender |
| `MAIL_FROM_NAME` | `OpsCore` |
| `MAIL_REPLY_TO` | optional |

---

## Server paths

| Path | Owner | Purpose |
|---|---|---|
| `/etc/conf/opscore.yml` | `root:opscore 640` | Rendered production config |
| `/usr/local/bin/opscore-api` | `root:root 755` | Go binary |
| `/var/www/opscore/` | `www-data:www-data` | Angular build |
| `/var/log/opscore/` | `opscore:opscore` | API log directory |
| `/var/log/apache2/opscore-*.log` | `root:adm` | Apache logs |
| `/etc/systemd/system/opscore-api.service` | `root` | systemd unit |
| `/etc/apache2/sites-available/opscore.conf` | `root` | Apache vhost |
| `/etc/apache2/ssl/ops-*.pem` | `root:root 640` | TLS cert/key files |
| `/var/backups/opscore/` | root/system | Nightly Mongo backup archives |

---

## Backups and metrics

Backups:

- `deploy/opscore-backup.sh` runs `mongodump`;
- systemd timer runs at 03:17 local time;
- backup files are stored as `/var/backups/opscore/opscore-<stamp>.archive.gz`;
- retention is 14 days.

Metrics:

- Prometheus endpoint: `/metrics`;
- route is top-level, not under `/api/*`;
- handler is gated to loopback;
- Apache vhost does not publicly expose it.

---

## Related docs

- Product/system description: `docs/SYSTEM_OVERVIEW.md`
- REST API: `docs/API.md`
- Architecture notes: `docs/ARCHITECTURE.md`
- Release history: `CHANGELOG.md`
