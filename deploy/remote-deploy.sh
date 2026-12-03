#!/usr/bin/env bash
#
# Deploys one CI-built binary on the VPS.
#
#   bash remote-deploy.sh <sha> <project-dir> <binary> [service]
#
# The project directory is a clone of this repository that only exists to run
# the API (and to supply catalog/*.json). Do not build the frontends there and
# do not edit files by hand: `git checkout` must be able to switch commits
# cleanly. The binary is built and tested by CI; this script never compiles.
#
# What it does:
#   1. takes a lock so two deploys cannot race on the working tree,
#   2. verifies the commit is on origin/main and the upload checksum matches,
#   3. copies the running binary aside, checks the commit out, installs the new
#      binary atomically,
#   4. restarts the service and waits for /health to report this exact build
#      and for /products to answer,
#   5. restores the previous commit and binary if the health check fails.
#
# Environment overrides: SERVICE, API_URL, HEALTH_RETRIES.

set -euo pipefail
umask 022

SHA=${1:?usage: remote-deploy.sh <sha> <project-dir> <binary> [service]}
PROJECT_DIR=${2:?usage: remote-deploy.sh <sha> <project-dir> <binary> [service]}
BINARY=${3:?usage: remote-deploy.sh <sha> <project-dir> <binary> [service]}
SERVICE=${4:-golearn-staging}
API_URL=${API_URL:-http://127.0.0.1:3001}
HEALTH_RETRIES=${HEALTH_RETRIES:-30}

if ! printf '%s' "$SHA" | grep -Eq '^[0-9a-f]{40}$'; then
    printf 'invalid commit sha: %s\n' "$SHA" >&2
    exit 2
fi
if ! printf '%s' "$SERVICE" | grep -Eq '^[A-Za-z0-9_.@-]+$'; then
    printf 'invalid service name: %s\n' "$SERVICE" >&2
    exit 2
fi

log() { printf '\n==> %s\n' "$*"; }

cd "$PROJECT_DIR"

# Serialize deploys so a manual run and the workflow cannot share the tree.
exec 9>.git/deploy.lock
flock 9

PREVIOUS=$(git rev-parse HEAD)
PREVIOUS_BINARY=$(dirname "$BINARY")/golearn.previous
HAS_PREVIOUS=0
CHANGED=0
if [ -x golearn ]; then
    cp -f golearn "$PREVIOUS_BINARY"
    HAS_PREVIOUS=1
fi

cleanup() {
    rm -f "$BINARY" "$BINARY.sha256" "$PREVIOUS_BINARY"
}

# systemd --user needs the runtime dir when called over SSH.
export XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}

health() {
    local want=${1:-}
    local attempt body
    for ((attempt = 1; attempt <= HEALTH_RETRIES; attempt++)); do
        if body=$(curl -fsS --max-time 2 "$API_URL/health" 2>/dev/null); then
            if [ -z "$want" ] || \
               printf '%s' "$body" | tr -d '[:space:]' | grep -Fq "\"build\":\"$want\""; then
                if curl -fsS --max-time 3 "$API_URL/products" >/dev/null 2>&1; then
                    return 0
                fi
            fi
        fi
        sleep 1
    done
    return 1
}

rollback() {
    log "rolling back to $PREVIOUS"
    git checkout --detach "$PREVIOUS" >/dev/null 2>&1 || true
    if [ "$HAS_PREVIOUS" = "1" ]; then
        install -m 755 "$PREVIOUS_BINARY" golearn
    fi
    if ! systemctl --user restart "$SERVICE"; then
        log "restart failed during rollback"
        return 1
    fi
    if health; then
        log "rolled back to $PREVIOUS, service is healthy"
        return 0
    fi
    log "rollback is unhealthy too, manual attention required"
    return 1
}

fail() {
    log "$*"
    if [ "$CHANGED" = "1" ]; then
        rollback || true
    fi
    cleanup
    exit 1
}

log "verifying the upload for $SHA"
[ -f "$BINARY" ] || fail "binary $BINARY is missing"
[ -f "$BINARY.sha256" ] || fail "checksum $BINARY.sha256 is missing"
(
    cd "$(dirname "$BINARY")"
    sha256sum -c "$(basename "$BINARY").sha256"
) || fail "binary checksum mismatch"

log "fetching and verifying $SHA"
git fetch --prune origin
git cat-file -e "$SHA^{commit}" 2>/dev/null || fail "commit $SHA is not in this clone"
git merge-base --is-ancestor "$SHA" origin/main || fail "$SHA is not on origin/main"

log "checking out $SHA"
git checkout --detach "$SHA" >/dev/null
CHANGED=1

log "installing the tested binary"
install -m 755 "$BINARY" golearn.next
mv -f golearn.next golearn

log "restarting $SERVICE"
if ! systemctl --user restart "$SERVICE"; then
    fail "could not restart $SERVICE"
fi

if health "$SHA"; then
    log "deployed $SHA (build verified on /health)"
    cleanup
    exit 0
fi

systemctl --user status "$SERVICE" --no-pager || true
fail "health check failed for $SHA"
