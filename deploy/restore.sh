#!/usr/bin/env bash
#
# Restores a database dump made by backup.sh.
#
#   CONFIRM_RESTORE=yes bash deploy/restore.sh <dump> [service]
#
# The target database must already exist (create it with createdb when doing a
# full disaster recovery). Pass an empty service ("") to restore without
# touching systemd. The service is stopped while pg_restore runs and only
# started again after a successful restore.

set -euo pipefail
umask 077

DUMP=${1:?usage: CONFIRM_RESTORE=yes restore.sh <dump> [service]}
SERVICE=${2-golearn-staging}
API_URL=${API_URL:-http://127.0.0.1:3001}

ENV_FILE=${BACKUP_ENV_FILE:-$HOME/developer/golearn-staging/.env}
if [ -f "$ENV_FILE" ]; then
    set -a
    # shellcheck disable=SC1090
    . "$ENV_FILE"
    set +a
fi

DATABASE_URL=${DATABASE_URL:?DATABASE_URL is not set}

if [ "${CONFIRM_RESTORE:-}" != "yes" ]; then
    echo "refusing to overwrite the database: set CONFIRM_RESTORE=yes" >&2
    exit 2
fi
if [ ! -f "$DUMP" ]; then
    echo "no such dump: $DUMP" >&2
    exit 2
fi
command -v pg_restore >/dev/null || {
    echo "pg_restore is not installed (apt install postgresql-client)" >&2
    exit 2
}

export XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}

if [ -n "$SERVICE" ]; then
    echo "stopping $SERVICE"
    systemctl --user stop "$SERVICE"
fi

echo "restoring $DUMP"
if ! pg_restore --clean --if-exists --no-owner --no-privileges \
        --dbname "$DATABASE_URL" "$DUMP"; then
    echo "restore failed; the service is stopped, inspect the database before starting it" >&2
    exit 1
fi

if [ -z "$SERVICE" ]; then
    echo "restore complete (no service restarted)"
    exit 0
fi

echo "starting $SERVICE"
systemctl --user start "$SERVICE"

for _ in $(seq 1 30); do
    if curl -fsS --max-time 2 "$API_URL/health" >/dev/null 2>&1 &&
       curl -fsS --max-time 3 "$API_URL/products" >/dev/null 2>&1; then
        echo "restore complete; $SERVICE is healthy"
        exit 0
    fi
    sleep 1
done

echo "restore applied but $SERVICE is not healthy; check journalctl --user -u $SERVICE" >&2
exit 1
