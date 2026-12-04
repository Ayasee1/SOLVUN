# Deploy notes

Shape of the deployment:

- **API**: Go binary as a `systemd --user` service on `127.0.0.1:3001`,
  built and tested by CI and uploaded to the VPS (the server never compiles).
  The clone only supplies `catalog/*.json` and a clean `git checkout` target.
- **Storefront**: static build in `/var/www/solvun/web`.
- **Admin**: static build in `/var/www/solvun/admin`.
- **nginx**: one host, two subdomains, `/api` proxied to the Go service.

Two subdomains are used instead of one domain with paths because the admin
bundle is built with `base: '/'`. Both hosts proxy `/api`, so the browser sees a
single origin per host and the `HttpOnly` admin session cookie is always sent.

## Files

```
deploy/nginx/solvun.conf                      # the site config
deploy/nginx/snippets/proxy-api.conf          # shared proxy headers/timeouts
deploy/nginx/snippets/security-shop.conf      # headers + CSP for the storefront
deploy/nginx/snippets/security-admin.conf     # headers + CSP for the dashboard
```

`add_header` does not merge: a location that sets its own `add_header` must
include the security snippet again. The config already does this for
`/index.html`; keep that in mind when adding locations.

## Validate before deploying

```bash
bash deploy/nginx/test.sh
```

The script needs docker and does two things:

1. `nginx -t` on the untouched config with dummy certificates, so TLS
   directives and every `include` are checked.
2. Starts a plain-HTTP copy with a mock upstream and asserts the routing: `/api`
   prefix stripping, `/order` `/orders` `/track` passthrough, the SPA fallback,
   cache headers, and that the storefront cannot reach `/api/admin/*`.

CI runs the same script, so a config change cannot land untested. To check the
version the VPS actually runs:

```bash
NGINX_IMAGE=nginx:1.27-alpine bash deploy/nginx/test.sh
```

## 1. DNS

Point both names at the server before requesting certificates:

```
shop.example.com    A/AAAA  <server ip>
admin.example.com   A/AAAA  <server ip>
```

## 2. Server packages, clone, and service

Debian 13 (Trixie, PostgreSQL 17, nginx 1.26) or Ubuntu 24.04 (PostgreSQL 16)
on **amd64** are supported. CI builds the API for `linux/amd64`; for an ARM VPS
change `GOARCH` in the deployable-binary step of `.github/workflows/ci.yml`.
The VPS does not need Go or Bun. Debian's minimal image may not include
`sudo`; run these as root or install it first.

```bash
sudo apt-get update
sudo apt-get install -y git rsync curl rclone
sudo apt-get install -y postgresql postgresql-client nginx certbot

git clone https://github.com/Ayasee1/SOLVUN.git ~/developer/golearn-staging

# nginx roots; media survives deploys
sudo mkdir -p /var/www/solvun/web /var/www/solvun/admin /var/www/solvun/media
sudo chown -R "$USER": /var/www/solvun

# local Postgres; skip this if DATABASE_URL points at a managed database
sudo -u postgres createuser --pwprompt solvun
sudo -u postgres createdb --owner=solvun solvun

# user service: enabled now, started by the first deploy once a binary exists
mkdir -p ~/.config/systemd/user
cp ~/developer/golearn-staging/deploy/golearn-staging.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable golearn-staging
loginctl enable-linger "$USER"
```

Expose only SSH, HTTP and HTTPS at the firewall. nginx is the only public
listener; the API stays on `127.0.0.1:3001` and Postgres on localhost.

If the clone lives elsewhere, edit `WorkingDirectory`, `EnvironmentFile` and
`ExecStart` in the unit. The service runs as the user that owns the clone and
the `/var/www/solvun` directories; keep `catalog/` in the clone because the API
reads it relative to its working directory on first boot.

Create the clone's `.env` (`~/developer/golearn-staging/.env` by default;
the same path as `DEPLOY_PATH`) from `.env.example` and keep it `0600`.
The service is enabled but not started until the first deploy installs the
binary.

The CD workflow uploads the frontends. For a manual fallback:

```bash
cd web && bun install --frozen-lockfile && bun run build
cd ../admin && bun install --frozen-lockfile && bun run build
rsync -a --delete web/dist/   user@host:/var/www/solvun/web/
rsync -a --delete admin/dist/ user@host:/var/www/solvun/admin/
```

## 3. Certificates (first run only)

nginx will not start with the final config until the certificate files exist.
Bootstrap with an HTTP-only block, then request the certificates:

```nginx
# /etc/nginx/sites-available/solvun-bootstrap.conf
server {
    listen 80;
    server_name shop.example.com admin.example.com;
    location /.well-known/acme-challenge/ { root /var/www/certbot; }
    location / { return 404; }
}
```

```bash
sudo mkdir -p /var/www/certbot
sudo ln -sf /etc/nginx/sites-available/solvun-bootstrap.conf /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx

sudo certbot certonly --webroot -w /var/www/certbot \
  -d shop.example.com -d admin.example.com
```

Remove the bootstrap symlink afterwards. Renewal keeps working because the final
config still serves `/.well-known/acme-challenge/` over HTTP.

## 4. Install the nginx config

```bash
sudo cp deploy/nginx/solvun.conf /etc/nginx/sites-available/solvun.conf
sudo mkdir -p /etc/nginx/snippets
sudo cp deploy/nginx/snippets/*.conf /etc/nginx/snippets/

sudo ln -sf /etc/nginx/sites-available/solvun.conf /etc/nginx/sites-enabled/
sudo rm -f /etc/nginx/sites-enabled/default

sudo nginx -t && sudo systemctl reload nginx
```

Replace `shop.example.com`, `admin.example.com`, and the `/var/www/solvun/*`
paths first.

`http2 on;` needs nginx 1.25.1 or newer. On older builds use
`listen 443 ssl http2;` instead.

## 5. Backend environment

Put these in the clone's `.env` (`~/developer/golearn-staging/.env` by
default), the `EnvironmentFile` from the unit. Start from `.env.example` and
keep the file `0600`:

```env
# Debian 13 installs PostgreSQL 17; the DSN is the same on Ubuntu 24.04.
DATABASE_URL=postgres://solvun:<password>@127.0.0.1:5432/solvun?sslmode=disable

# nginx runs on the same host, so trust its X-Forwarded-For header.
TRUST_PROXY=true

# Public URL used in payment redirects, emails, and order links.
STORE_BASE_URL=https://shop.example.com

# Browsers now call the API through nginx on these origins.
CORS_ORIGINS=https://shop.example.com,https://admin.example.com

ADMIN_EMAIL=owner@example.com
ADMIN_PASSWORD_HASH=<run: go run ./cmd/hashpw on your workstation>
ADMIN_COOKIE_SECURE=true

# Checkout bot protection (optional). The hostname must be the real storefront,
# never localhost; add the same host to the widget's domain list in Cloudflare.
TURNSTILE_SITE_KEY=<site key>
TURNSTILE_SECRET=<secret>
TURNSTILE_HOSTNAMES=shop.solvun.asia

# Uploaded product images: served at /media by nginx, outside the web build.
MEDIA_DIR=/var/www/solvun/media

# Shared secret for the Biteship webhook (see step 6).
BITESHIP_WEBHOOK_TOKEN=<random string>

# Retry failed shipments and email a digest of orders that need a human.
SHIPMENT_RETRY_ENABLED=true
OPS_EMAIL=owner@example.com
```

`TRUST_PROXY=true` is safe only because the API listens on `127.0.0.1` and
nginx is the sole client. If the API is ever exposed directly, set it back to
`false`; otherwise callers can spoof `X-Forwarded-For` and dodge the sign-in
rate limit.

## 5b. Postgres on a small VPS

The API already limits itself: the pool opens at most 8 connections, every
connection sets `statement_timeout`, `lock_timeout`, and
`idle_in_transaction_session_timeout`, and the service unit sets
`GOMEMLIMIT=256MiB`. Match Postgres to the VPS size as well.

```bash
# use postgres-512mb.conf instead on a 512 MB VPS
version=$(ls /etc/postgresql | sort -n | tail -1)
sudo install -m 644 deploy/postgres-1gb.conf \
  "/etc/postgresql/$version/main/conf.d/zz-solvun.conf"
sudo systemctl restart postgresql

sudo -u postgres psql -c "show shared_buffers; show work_mem; show max_connections;"
```

The version in the path is the cluster major: **17 on Debian 13**, **16 on
Ubuntu 24.04** (`pg_lsclusters` shows it). If `conf.d` is not included by the
distro's `postgresql.conf`, append the same values to that file instead.

On a 512 MB–1 GB VPS add swap so a backup or invoice spike cannot trigger the
OOM killer:

```bash
sudo fallocate -l 2G /swapfile
sudo chmod 600 /swapfile
sudo mkswap /swapfile
sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
sudo sysctl vm.swappiness=10
```

Expected idle use is roughly **80–150 MB for Postgres** and **30–60 MB for the
API**. Do not run Docker, a control panel, or a second database on the same
512 MB–1 GB host. Check the actual numbers with:

```bash
free -m
ps -u postgres -o pid,rss,cmd --sort=-rss | head
systemctl --user show golearn-staging -p MainPID
```

## 6. Webhooks

Point the providers at the public host, not at the internal port:

| Provider | URL |
| --- | --- |
| Midtrans | `https://shop.example.com/api/orders/notification` |
| Biteship | `https://shop.example.com/api/shipping/notification?token=<BITESHIP_WEBHOOK_TOKEN>` |

### Biteship specifics

- **Live keys need an activation request.** A `biteship_live.` key alone is not
  enough: in the dashboard choose the key, installed couriers, a test order id,
  and submit the activation form; wait until the order API shows **Aktif**.
  Sandbox (`biteship_test.`) order API is active by default.
- **Check the plan before launch.** As of the current docs, Starter includes
  100 orders/month but zero rates/tracking/maps quota (those are charged from
  the Bitepoints wallet), and allows 3 installed couriers. Grow includes 10k
  rates, 2k tracking and 2k orders. Orders have no overage; they are rejected
  when the quota is exhausted.
- **The webhook installation probe is an empty POST.** Biteship only saves the
  URL after it answers `2xx` to a bodyless request. The handler now acknowledges
  that probe after checking the token; do not put the webhook behind a rule
  that rejects empty JSON bodies.
- The webhook URL is
  `https://shop.example.com/api/shipping/notification?token=<BITESHIP_WEBHOOK_TOKEN>`.
  Biteship sends from **43.218.194.247**; allow it through the firewall/WAF.
- **Retries are off by default.** Enable 1–3 retries in the webhook settings;
  otherwise a missed `order.status` leaves the order page stale.
- **`order.price` is recorded, not charged.** Biteship can change the shipment
  price when the measured weight differs. The webhook stores the provider fee
  and the difference from what the customer paid, and the admin order page shows
  both. The customer has already paid, so the business still decides whether to
  absorb the difference or follow it up with them.

## 7. Verify

```bash
# HSTS and CSP present
curl -sI https://shop.example.com/ | grep -iE 'strict-transport|content-security'

# API reachable through the proxy
curl -s https://shop.example.com/api/products | head -c 120; echo

# Order pages still come from the Go app
curl -sI https://shop.example.com/track | head -1

# Admin API is closed without a session
curl -s -o /dev/null -w '%{http_code}\n' https://admin.example.com/api/admin/orders   # 401

# Sign-in sets the cookie
curl -s -D - -o /dev/null -X POST https://admin.example.com/api/admin/session \
  -H 'Content-Type: application/json' \
  -d '{"email":"owner@example.com","password":"<password>"}' | grep -i set-cookie

# The storefront must not expose admin endpoints
curl -s -o /dev/null -w '%{http_code}\n' https://shop.example.com/api/admin/orders   # 404
```

## 8. Backups and restore

`deploy/backup.sh` writes a custom-format `pg_dump`, copies or archives
`MEDIA_DIR`, and optionally sends both to an offsite rclone remote. It keeps
14 daily database dumps and 3 media archives locally by default; adjust
`BACKUP_RETENTION_DAYS` and `BACKUP_MEDIA_RETENTION_DAYS`.

```bash
sudo apt-get install -y postgresql-client rclone

# Recommended: an encrypted remote (rclone crypt wrapping B2/S3/R2).
# Configure it with `rclone config`, then put the remote in .env:
#   BACKUP_RCLONE_REMOTE=solvun-crypt:solvun-backup

mkdir -p ~/.config/systemd/user
cp deploy/solvun-backup.service deploy/solvun-backup.timer ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now solvun-backup.timer
```

If the clone or its `.env` is not in `~/developer/golearn-staging`, update
`EnvironmentFile` and `ExecStart` in `solvun-backup.service` the same way as the
API unit.

Check the first run and the schedule:

```bash
bash deploy/backup.sh                 # manual run
systemctl --user list-timers solvun-backup.timer
journalctl --user -u solvun-backup -n 50 --no-pager
ls -lh ~/backups/solvun
```

Without `BACKUP_RCLONE_REMOTE` the media archive is on the same disk as the
site: that is not a real backup. A remote is what makes a disk failure
recoverable. The script copies media additively (deleted products stay in the
remote), so use bucket lifecycle rules if you need to prune old media.

### Restore drill

Restore into a throwaway database first; never test on production:

```bash
createdb solvun_restore_check
pg_restore --clean --if-exists --no-owner --no-privileges \
  -d "postgres://.../solvun_restore_check" ~/backups/solvun/db-<timestamp>.dump
psql "postgres://.../solvun_restore_check" -c "select count(*) from orders;"
dropdb solvun_restore_check
```

The real restore stops the API, replaces the objects, starts the service, and
waits for `/health` and `/products`:

```bash
CONFIRM_RESTORE=yes bash deploy/restore.sh ~/backups/solvun/db-<timestamp>.dump golearn-staging
```

Media is restored separately from the remote or the local archive:

```bash
rclone copy solvun-crypt:solvun-backup/media/ /var/www/solvun/media/
# or: tar -C /var/www/solvun/media -xzf ~/backups/solvun/media-<timestamp>.tar.gz
```

The dumps contain customer names, addresses, emails and phone numbers. Keep the
backup directory `0700`, use an encrypted rclone remote, and store the `.env`
copy in a password manager rather than in the backup bucket. Run a restore
drill once before launch and after any schema change.

## Optional: lock the dashboard to known networks

The admin is a single-operator dashboard. If its hostname is public, add an
address allowlist to the admin `server` block; everyone else is rejected by
nginx before the app is reached:

```nginx
allow 203.0.113.10;
allow 10.0.0.0/8;
deny all;
```

Keep the app-level session auth regardless: the allowlist is a second layer,
not a replacement.

## Continuous deployment

`.github/workflows/deploy.yml` deploys every commit that passes CI on `main`.
It also has a manual **Run workflow** entry point: pass a commit SHA that is
already on `main` (for example the previous release) to deploy or roll back
without a dummy commit.

1. CI finishes successfully on a push to `main`. The backend job builds the
   `linux/amd64` binary with the commit SHA baked in
   (`-X golearn/routes.BuildVersion=<sha>`) and uploads it as
   `backend-binary`, next to the storefront and admin builds.
2. The deploy workflow resolves the target SHA, rejects anything that is not an
   ancestor of `main`, and finds the successful CI run for that SHA. A manual
   deploy of a commit whose tests never passed is refused.
3. It checks that SHA out, downloads all three artifacts from that CI run,
   verifies the backend checksum, adds `catalog/`, and writes a `SHA256SUMS`
   manifest for the whole release.
4. It uploads the binary to `<DEPLOY_PATH>/.deploy/` and runs
   `deploy/remote-deploy.sh <sha> <path> <binary> <service>` over SSH.
5. The script takes a server-side lock, re-checks the SHA is on `origin/main`,
   verifies the upload checksum, installs the binary atomically, restarts the
   user service, and waits until `/health` reports **this exact SHA** and
   `/products` answers. If either check fails it restores the previous commit
   and binary, restarts and exits non-zero.
6. Only after a healthy API does it rsync the storefront and admin builds to
   the nginx roots. A failed frontend upload leaves the API on the new version;
   re-run the deploy to finish it.
7. Deploys are serialized (`concurrency: deploy-production`,
   `cancel-in-progress: false`): a new push queues behind a running deploy
   instead of interrupting it.

The job only runs when `DEPLOY_HOST` is set, so it stays skipped (green) until
the repository is configured. The VPS does **not** need Go: it receives the
binary CI already built and tested.

Check what is actually running at any time:

```bash
curl -fsS https://shop.example.com/api/health
# {"build":"<commit sha>","service":"golearn","status":"ok"}
```

### One-time setup for CD

Follow sections 1–5 first: the server needs `git`, `rsync`, `curl`, the clone,
the unit, the media directories, and the environment file. The CD-specific part
is the deploy key:

```bash
# on your workstation, not on the VPS
ssh-keygen -t ed25519 -C github-actions-deploy -f ~/.ssh/solvun_deploy -N ""

# 'restrict' disables pty and port forwarding; the deploy only needs ssh/rsync
cat ~/.ssh/solvun_deploy.pub | ssh <user>@<host> \
  'mkdir -p ~/.ssh && chmod 700 ~/.ssh && sed "s|^|restrict |" >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys'
ssh -i ~/.ssh/solvun_deploy <user>@<host> true

# compare these two fingerprints before trusting the host key
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub     # on the VPS console
ssh-keyscan -t ed25519 <host> | ssh-keygen -lf -     # on your workstation
```

Once the fingerprints match, store the private key and the host key in the
environment:

```bash
gh secret set DEPLOY_SSH_KEY --env production < ~/.ssh/solvun_deploy
gh secret set DEPLOY_KNOWN_HOSTS --env production < <(ssh-keyscan -t ed25519 <host>)
```

### GitHub settings

The environment **production** must exist (this repository already has it;
check under Settings → Environments) and its deployment branches must be
limited to `main`. Add reviewers only if you want a manual
approval gate; without reviewers a green CI run on `main` deploys immediately.

Set the **repository** variables (Settings → Secrets and variables → Actions →
Variables). The workflow's `if` reads `DEPLOY_HOST` before the environment is
resolved, so that one must not live only in the environment. With `gh`:

```bash
gh variable set DEPLOY_HOST       --body "vps.example.com"
gh variable set DEPLOY_USER       --body "ubuntu"
gh variable set DEPLOY_PATH       --body "/home/ubuntu/developer/golearn-staging"
gh variable set DEPLOY_WEB_ROOT   --body "/var/www/solvun/web"
gh variable set DEPLOY_ADMIN_ROOT --body "/var/www/solvun/admin"
# optional but recommended once DNS/TLS work
gh variable set DEPLOY_SMOKE_URL  --body "https://shop.example.com"
gh variable set DEPLOY_ADMIN_URL  --body "https://admin.example.com"
```

| Variable | Example | Required |
| --- | --- | --- |
| `DEPLOY_HOST` | `vps.example.com` | yes |
| `DEPLOY_USER` | `deploy` | yes |
| `DEPLOY_PATH` | `/home/deploy/developer/golearn-staging` | yes |
| `DEPLOY_WEB_ROOT` | `/var/www/solvun/web` | yes |
| `DEPLOY_ADMIN_ROOT` | `/var/www/solvun/admin` | yes |
| `DEPLOY_SERVICE` | `golearn-staging` | no (default) |
| `DEPLOY_SMOKE_URL` | `https://shop.example.com` | recommended |
| `DEPLOY_ADMIN_URL` | `https://admin.example.com` | with the smoke URL |

Put the secrets in the **production environment** (Environment secrets), not at
repository level, so only a job that passed the environment rules can read
them:

| Secret | Contents |
| --- | --- |
| `DEPLOY_SSH_KEY` | the private key from `~/.ssh/solvun_deploy` |
| `DEPLOY_KNOWN_HOSTS` | output of `ssh-keyscan -t ed25519 <server-host>` |

A deploy fails early with a clear `::error::` if a variable or secret is
missing, or if a path contains `..`.

## Rollback

- **API during a deploy**: automatic. The script restores the previous commit
  and binary when `/health` or `/products` fails, or when `/health` reports a
  build other than the SHA just installed.
- **Any time**: **Actions → Deploy → Run workflow**, enter the previous commit
  SHA. The workflow reuses that commit's CI artifacts, so a rollback does not
  need a revert or a new build. The target must have been built after this
  workflow landed (older commits have no `backend-binary` artifact). CI
  artifacts are kept for 7 days, so that is the automatic rollback window; to go
  further back, revert the commit on `main` and let CI build it again.
- **Frontends**: redeploy the previous commit the same way (the workflow
  uploads both frontends from that CI run).
- **Database**: migrations run at startup and are not rolled back
  automatically, so take a backup before deploying. Keep that backup off the
  VPS as well.
- **Uploaded images**: `/var/www/solvun/media` is not in git and not part of a
  deploy. Back it up with the database; a lost directory means broken image
  URLs on existing products.
- **Uploaded images**: `/var/www/solvun/media` is not in git and not part of a
  deploy. Back it up with the database; a lost directory means broken image
  URLs on existing products.

## Troubleshooting deploys

- **Deploy is skipped**: `DEPLOY_HOST` is empty. The `if` on the job reads the
  repository variable before the environment exists.
- **`Permission denied (publickey)`**: the public half of `DEPLOY_SSH_KEY` is
  not in the deploy user's `authorized_keys`, or `DEPLOY_USER` is wrong. Test
  the exact key: `ssh -i ~/.ssh/solvun_deploy <user>@<host> true`.
- **`Host key verification failed`**: the fingerprint in
  `DEPLOY_KNOWN_HOSTS` does not match the VPS. Re-check it on the console; do
  not paste a new key without confirming the server was rebuilt.
- **Health check loops, then rolls back**: the service did not start or
  `/products` cannot reach Postgres. Read
  `journalctl --user -u golearn-staging -n 100 --no-pager` on the VPS.
- **Health reports the wrong build**: the running process is still the old
  binary. The deploy rolls back by itself; check that the service's `ExecStart`
  points at the clone the script updates.
- **`Failed to connect to bus`** when running `systemctl --user` over SSH:
  export the runtime dir first (`export XDG_RUNTIME_DIR=/run/user/$(id -u)`)
  and make sure `loginctl enable-linger "$USER"` was run.
- **`rsync: command not found`**: `sudo apt-get install -y rsync` on the VPS.
- **Uploads return 503**: `MEDIA_DIR` is empty or not writable by the service
  user. **nginx returns 403**: the file mode is too strict; the API writes 0644.
