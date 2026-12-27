#!/usr/bin/env bash
#
# One-time bootstrap for a fresh-or-shared Ubuntu (22.04 or 24.04) server.
# Run as root (or via sudo):
#
#   sudo bash deploy/install.sh
#
# Assumptions (this server already has them, per project convention):
#   - Apache2 is installed and running other vhosts
#   - acme.sh is installed and used to issue TLS certs (NOT certbot)
#
# Installs/configures for OpsCore only:
#   - MongoDB 7 (upstream apt repo)
#   - opscore system user + /etc/conf, /var/www/opscore, /var/log/opscore
#   - systemd unit /etc/systemd/system/opscore-api.service
#   - Apache2 vhost /etc/apache2/sites-available/opscore.conf (enabled)
#   - Required apache mods: proxy, proxy_http, rewrite, headers, expires, deflate
#   - ufw rule for "Apache Full" if ufw is active
#
# Idempotent — safe to re-run.

set -euo pipefail

die()  { echo "✗ $*" >&2; exit 1; }
info() { echo "→ $*"; }
ok()   { echo "✓ $*"; }

[[ $EUID -eq 0 ]] || die "run as root: sudo bash $0"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# ---------- apt packages ----------
info "installing baseline apt deps"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y --no-install-recommends \
	curl ca-certificates gnupg lsb-release

# Sanity-check that apache2 and acme.sh are actually there (server precondition).
command -v apache2 >/dev/null 2>&1 \
	|| die "apache2 not installed on this server — project convention assumes it's already present"
ok "apache2 detected at $(command -v apache2)"

if [[ ! -x /root/.acme.sh/acme.sh ]] && ! command -v acme.sh >/dev/null 2>&1; then
	echo "⚠ acme.sh not found at /root/.acme.sh/acme.sh or on PATH — TLS setup is manual." >&2
else
	ok "acme.sh detected"
fi

# ---------- MongoDB ----------
if ! command -v mongod >/dev/null 2>&1; then
	info "installing MongoDB 7"
	curl -fsSL https://www.mongodb.org/static/pgp/server-7.0.asc \
		| gpg --dearmor -o /usr/share/keyrings/mongodb-server-7.0.gpg
	echo "deb [signed-by=/usr/share/keyrings/mongodb-server-7.0.gpg] \
		https://repo.mongodb.org/apt/ubuntu $(lsb_release -cs)/mongodb-org/7.0 multiverse" \
		> /etc/apt/sources.list.d/mongodb-org-7.0.list
	apt-get update -qq
	apt-get install -y mongodb-org
	systemctl enable --now mongod
	ok "MongoDB installed and running"
else
	ok "MongoDB already installed"
fi

# ---------- opscore system user ----------
if ! id -u opscore >/dev/null 2>&1; then
	info "creating opscore system user"
	useradd --system --no-create-home --shell /usr/sbin/nologin opscore
fi
ok "user opscore present"

# ---------- directories ----------
install -d -o root     -g root     -m 755 /etc/conf
install -d -o root     -g root     -m 755 /usr/local/bin
install -d -o www-data -g www-data -m 755 /var/www/opscore
install -d -o opscore  -g opscore  -m 750 /var/log/opscore
install -d -o root     -g root     -m 750 /var/backups/opscore
ok "directories ready"

# ---------- systemd unit ----------
info "installing systemd unit"
install -m 644 "$SCRIPT_DIR/opscore-api.service" /etc/systemd/system/opscore-api.service
systemctl daemon-reload
systemctl enable opscore-api.service
ok "systemd unit enabled (start with: systemctl start opscore-api)"

# ---------- nightly mongo backup ----------
info "installing backup script + timer"
install -m 755 "$SCRIPT_DIR/opscore-backup.sh"      /usr/local/bin/opscore-backup.sh
install -m 644 "$SCRIPT_DIR/opscore-backup.service" /etc/systemd/system/opscore-backup.service
install -m 644 "$SCRIPT_DIR/opscore-backup.timer"   /etc/systemd/system/opscore-backup.timer
systemctl daemon-reload
systemctl enable --now opscore-backup.timer
ok "backup timer enabled (daily 03:17, archives under /var/backups/opscore)"

# ---------- Apache2 modules + vhost ----------
info "enabling required apache2 modules"
a2enmod -q proxy proxy_http proxy_wstunnel rewrite headers expires deflate >/dev/null

info "installing Apache2 vhost"
install -m 644 "$SCRIPT_DIR/apache-opscore.conf" /etc/apache2/sites-available/opscore.conf
a2ensite -q opscore >/dev/null
apache2ctl configtest
systemctl reload apache2
ok "apache2 configured (vhost ops.example.com, other sites untouched)"

# ---------- firewall (best-effort) ----------
if command -v ufw >/dev/null 2>&1 && ufw status | grep -q "Status: active"; then
	info "adjusting ufw to allow Apache Full"
	ufw allow 'Apache Full' >/dev/null || true
	ok "ufw updated"
else
	ok "ufw inactive or absent — skipping"
fi

cat <<'EOF'

────────────────────────────────────────────────────────────────
 OpsCore server bootstrap complete.

 Canonical domain: ops.example.com

 Next steps:
   1. Point DNS A/AAAA record for ops.example.com at this server.
   2. Issue TLS cert with acme.sh:
        acme.sh --issue -d ops.example.com --apache
        mkdir -p /etc/apache2/ssl
        acme.sh --install-cert -d ops.example.com \
          --cert-file      /etc/apache2/ssl/ops-cert.pem \
          --key-file       /etc/apache2/ssl/ops-key.pem \
          --fullchain-file /etc/apache2/ssl/ops-fullchain.pem \
          --reloadcmd      "systemctl reload apache2"
      Then uncomment the <VirtualHost *:443> block in
      /etc/apache2/sites-available/opscore.conf and
      `systemctl reload apache2`.
   3. CI (GitHub Actions) will deploy:
        - /etc/conf/opscore.yml       ← substituted config
        - /usr/local/bin/opscore-api  ← Go binary
        - /var/www/opscore/           ← Angular dist
      and restart opscore-api.service.

 Required GitHub repo secrets:
   SERVER_IP, SERVER_USER, SSH_PRIVATE_KEY,
   JWT_SECRET, MONGO_URI, MONGO_DB, TELEGRAM_BOT_TOKEN

 Required GitHub repo variables (suggested values):
   TIME_ZONE         = Europe/Kyiv
   PORT              = 8081
   CORS_ORIGINS      = https://ops.example.com
   JWT_ACCESS_TTL    = 15m
   JWT_REFRESH_TTL   = 720h
   SEED_ON_BOOT      = true   (flip to false after first successful login)
────────────────────────────────────────────────────────────────
EOF
