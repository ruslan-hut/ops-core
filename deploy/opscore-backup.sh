#!/usr/bin/env bash
#
# Daily mongodump of the opscore database. Run by opscore-backup.timer.
# Keeps RETAIN_DAYS=14 days of archives under BACKUP_DIR.
#
# Reads mongo URI from /etc/conf/opscore.yml so we authenticate as the
# opscore user rather than needing root-level mongo access.

set -euo pipefail
umask 027

BACKUP_DIR=/var/backups/opscore
RETAIN_DAYS=14
CONF=/etc/conf/opscore.yml

mkdir -p "$BACKUP_DIR"

# Pull the mongo uri line out of the YAML — yq not required.
MONGO_URI=$(awk -F'"' '/^  uri:/ {print $2; exit}' "$CONF")
MONGO_DB=$(awk -F': ' '/^  database:/ {print $2; exit}' "$CONF" | tr -d '"')

if [[ -z "$MONGO_URI" || -z "$MONGO_DB" ]]; then
	echo "✗ could not parse mongo.uri or mongo.database from $CONF" >&2
	exit 1
fi

STAMP=$(date -u +%Y-%m-%dT%H%M%SZ)
OUT="$BACKUP_DIR/opscore-$STAMP.archive.gz"

PART="$OUT.part"

# Dump to .part and rename when complete: a pull (the NAS copies
# opscore-*.archive.gz) never takes a half-written archive for a backup.
trap 'rm -f "$PART"' EXIT
echo "→ dumping $MONGO_DB → $OUT"
mongodump --quiet --uri="$MONGO_URI" --db="$MONGO_DB" \
	--archive="$PART" --gzip

# Validate the archive is non-empty and a whole gzip stream.
if [[ ! -s "$PART" ]] || ! gzip -t "$PART"; then
	echo "✗ archive $PART is empty or broken — aborting rotation" >&2
	exit 1
fi
mv "$PART" "$OUT"

# Rotate: remove archives older than RETAIN_DAYS.
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'opscore-*.archive.gz' \
	-mtime "+$RETAIN_DAYS" -print -delete

echo "✓ backup done ($(stat -c%s "$OUT") bytes); retained last $RETAIN_DAYS days"
