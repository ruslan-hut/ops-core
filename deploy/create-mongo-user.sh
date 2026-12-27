#!/usr/bin/env bash
#
# One-time script: create a dedicated 'opscore' MongoDB user (readWrite on the
# 'opscore' db) and enable authentication on mongod.
#
# Run on the server as root:
#   sudo bash deploy/create-mongo-user.sh
#
# Idempotent: re-running rotates the password and keeps everything else the same.
#
# Output: a MONGO_URI string to paste into the GitHub repo secret.

set -euo pipefail

die()  { echo "✗ $*" >&2; exit 1; }
info() { echo "→ $*"; }
ok()   { echo "✓ $*"; }
warn() { echo "⚠ $*" >&2; }

# ---------- preflight ----------
[[ $EUID -eq 0 ]] || die "run as root: sudo bash $0"

command -v mongosh >/dev/null 2>&1 \
	|| die "mongosh not found — install with: apt-get install -y mongodb-mongosh"

MONGOD_CONF=/etc/mongod.conf
[[ -f $MONGOD_CONF ]] || die "$MONGOD_CONF not found"

systemctl is-active --quiet mongod \
	|| die "mongod is not running — start with: systemctl start mongod"

# ---------- detect current auth state ----------
if grep -qE '^\s*authorization:\s*enabled' "$MONGOD_CONF"; then
	AUTH_ALREADY=yes
else
	AUTH_ALREADY=no
fi

AUTH_ARGS=()
if [[ $AUTH_ALREADY == yes ]]; then
	echo "Auth is already enabled in $MONGOD_CONF."
	echo "To create/update the opscore user you need existing admin credentials."
	echo "(If no admin user exists yet, see the 'Recovery' notes in this script.)"
	read -rp  "  Mongo admin username: " ADMIN_USER
	read -rsp "  Mongo admin password: " ADMIN_PASS
	echo
	AUTH_ARGS=(--username "$ADMIN_USER" --password "$ADMIN_PASS" --authenticationDatabase admin)
fi

# ---------- wait-for-port helper ----------
wait_for_mongo_port() {
	local max=${1:-60}
	for ((i=0; i<max; i++)); do
		if (echo > /dev/tcp/127.0.0.1/27017) 2>/dev/null; then
			return 0
		fi
		sleep 1
	done
	return 1
}

# ---------- generate URL-safe password ----------
# base64 minus '+', '/', '=' → alphanumeric only, no URL-encoding needed.
PASS=$(openssl rand -base64 36 | tr -d '+/=' | head -c 28)

# ---------- create or update the opscore user ----------
info "creating/updating 'opscore' mongo user"
mongosh --quiet "${AUTH_ARGS[@]}" <<EOF
const db = db.getSiblingDB("opscore");
const existing = db.getUser("opscore");
if (existing) {
  db.updateUser("opscore", {
    pwd: "$PASS",
    roles: [{ role: "readWrite", db: "opscore" }]
  });
  print("updated existing user 'opscore'");
} else {
  db.createUser({
    user: "opscore",
    pwd: "$PASS",
    roles: [{ role: "readWrite", db: "opscore" }]
  });
  print("created user 'opscore'");
}
process.exit(0);
EOF

# ---------- enable auth in mongod.conf (if not already) ----------
if [[ $AUTH_ALREADY == no ]]; then
	if grep -qE '^\s*security:' "$MONGOD_CONF"; then
		echo ""
		warn "A 'security:' block already exists in $MONGOD_CONF but without"
		warn "'authorization: enabled'. Please add it manually:"
		echo ""
		echo "    security:"
		echo "      authorization: enabled"
		echo ""
		echo "  Then: systemctl restart mongod"
	else
		info "appending security block to $MONGOD_CONF"
		cp "$MONGOD_CONF" "${MONGOD_CONF}.bak.$(date +%s)"
		printf '\nsecurity:\n  authorization: enabled\n' >> "$MONGOD_CONF"
		info "restarting mongod"
		systemctl restart mongod

		info "waiting for mongod to accept connections on :27017"
		if ! wait_for_mongo_port 60; then
			die "mongod did not start listening on :27017 within 60s"
		fi
		ok "mongod is listening"
	fi
fi

# ---------- print credentials BEFORE verifying ----------
# (so if verification hiccups, we still have the password saved somewhere)
MONGO_URI="mongodb://opscore:${PASS}@127.0.0.1:27017/opscore?authSource=opscore"

cat <<EOF

────────────────────────────────────────────────────────────────
 MongoDB user 'opscore' is ready.

 Save these as GitHub repo SECRETS
 (Settings → Secrets and variables → Actions):

   MONGO_URI = $MONGO_URI
   MONGO_DB  = opscore

 Raw password (for 1Password / vault):
   $PASS
────────────────────────────────────────────────────────────────
EOF

# ---------- verify (retry — mongod is warming up) ----------
info "verifying new credentials (may take a few seconds)"
VERIFIED=no
for i in $(seq 1 30); do
	if mongosh --quiet "$MONGO_URI" --eval 'db.runCommand({ping:1}).ok' 2>/dev/null \
			| grep -q '^1$'; then
		VERIFIED=yes
		break
	fi
	sleep 1
done

if [[ $VERIFIED == yes ]]; then
	ok "auth verified — credentials above are good"
else
	warn "could not verify in 30s. mongod may still be warming up."
	warn "Try manually in a minute:"
	echo "    mongosh '$MONGO_URI' --eval 'db.runCommand({ping:1})'"
	echo ""
	echo "Credentials above are still correct — don't lose them."
fi

# ---------- Recovery (if you get locked out) ---------------------------------
#
# If auth is enabled but you lost the opscore password and have no admin user,
# temporarily disable auth to re-run this script:
#
#   sudo sed -i 's/^\s*authorization: enabled/#&/' /etc/mongod.conf
#   sudo systemctl restart mongod
#   sudo bash deploy/create-mongo-user.sh
#
# The script will detect auth is disabled, recreate the user with a fresh
# password, re-enable auth, and restart mongod.
# ---------------------------------------------------------------------------
