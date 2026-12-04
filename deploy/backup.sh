#!/usr/bin/env bash
#
# Backs up the Solvun database and uploaded media.
#
# Runs from solvun-backup.timer, or by hand:
#   bash deploy/backup.sh
#
# Configuration (usually in the service .env):
#   DATABASE_URL              required
#   MEDIA_DIR                 uploaded images; skipped when unset
#   BACKUP_DIR                default ~/backups/solvun
#   BACKUP_RETENTION_DAYS     database dumps to keep locally, default 14
#   BACKUP_MEDIA_RETENTION_DAYS  local media archives, default 3
#   BACKUP_RCLONE_REMOTE      optional rclone target, e.g. b2:solvun-backup
#
# Without BACKUP_RCLONE_REMOTE the media archive stays on the same disk, which
# does not survive a disk failure. Set the remote before calling this a backup.

set -euo pipefail
umask 077

ENV_FILE=${BACKUP_ENV_FILE:-$HOME/developer/golearn-staging/.env}
if [ -f "$ENV_FILE" ]; then
    set -a
    # shellcheck disable=SC1090
    . "$ENV_FILE"
    set +a
fi

DATABASE_URL=${DATABASE_URL:?DATABASE_URL is not set}
BACKUP_DIR=${BACKUP_DIR:-$HOME/backups/solvun}
BACKUP_RETENTION_DAYS=${BACKUP_RETENTION_DAYS:-14}
BACKUP_MEDIA_RETENTION_DAYS=${BACKUP_MEDIA_RETENTION_DAYS:-3}
REMOTE=${BACKUP_RCLONE_REMOTE:-}

log() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"; }
die() { log "error: $*"; exit 1; }

command -v pg_dump >/dev/null || die "pg_dump is not installed (apt install postgresql-client)"
command -v pg_restore >/dev/null || die "pg_restore is not installed"

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

# One backup at a time; a manual run during the timer must not interleave.
exec 9>"$BACKUP_DIR/.backup.lock"
if ! flock -n 9; then
    die "another backup is already running"
fi

timestamp=$(date -u +%Y%m%dT%H%M%SZ)
db_file="$BACKUP_DIR/db-$timestamp.dump"
media_file=""

log "dumping the database"
if ! pg_dump --format=custom --no-owner --no-privileges \
        --file "$db_file" "$DATABASE_URL"; then
    rm -f "$db_file"
    die "pg_dump failed"
fi
if ! pg_restore --list "$db_file" >/dev/null; then
    rm -f "$db_file"
    die "the dump cannot be read by pg_restore"
fi
log "database dump is ready ($(du -h "$db_file" | cut -f1))"

if [ -n "${MEDIA_DIR:-}" ] && [ -d "$MEDIA_DIR" ]; then
    if [ -n "$REMOTE" ]; then
        command -v rclone >/dev/null || die "rclone is required when BACKUP_RCLONE_REMOTE is set"
        log "copying media to $REMOTE/media"
        rclone copy "$MEDIA_DIR" "$REMOTE/media/" --stats-one-line
    else
        media_file="$BACKUP_DIR/media-$timestamp.tar.gz"
        log "archiving media locally; set BACKUP_RCLONE_REMOTE for an offsite copy"
        tar -C "$MEDIA_DIR" -czf "$media_file" .
    fi
else
    log "warning: MEDIA_DIR is not set or does not exist; media was skipped"
fi

if [ -n "$REMOTE" ]; then
    log "copying the database dump to $REMOTE/db"
    rclone copy "$db_file" "$REMOTE/db/"
fi

# Keep the local disk from filling up. Offsite retention belongs to the bucket
# lifecycle policy (or a crypt remote with versioning).
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'db-*.dump' \
    -mtime +"$BACKUP_RETENTION_DAYS" -delete
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'media-*.tar.gz' \
    -mtime +"$BACKUP_MEDIA_RETENTION_DAYS" -delete

log "backup finished"
