# Solvun

A small storefront stack: a Go/Fiber API, a React storefront, and a React admin
dashboard for a single operator.

```
main.go            API entry point (config, routing, graceful shutdown)
cmd/hashpw/        prints the bcrypt hash for ADMIN_PASSWORD_HASH
catalog/           product content seeded into Postgres on startup
handler/           HTTP handlers (products, orders, payments, shipping, admin auth)
middleware/        admin session guard
repository/        in-memory and Postgres repositories
payment/           Midtrans client
shipping/          Biteship / flat-rate providers
notification/      email senders (Resend, SMTP, log)
invoice/           PDF invoice rendering
sweeper/           expires unpaid orders and releases reserved stock
session/           in-memory admin session store
db/                schema migration
routes/            route table
web/               customer storefront (Vite + React + TanStack Router)
admin/             admin dashboard (Vite + React + TanStack Router)
deploy/            nginx config and deployment steps
```

## Requirements

- Go 1.26+
- Bun 1.3+ (pinned in both `package.json` files as `packageManager`)
- Postgres — optional in development. Without `DATABASE_URL` the API uses
  in-memory repositories and all data is lost on restart.

## Setup

```bash
cp .env.example .env
# edit .env: DATABASE_URL, ADMIN_EMAIL, ADMIN_PASSWORD_HASH, Midtrans keys,
# shipping, email
```

Create the admin password hash:

```bash
go run ./cmd/hashpw          # prompts for the password
```

Copy the printed bcrypt hash into `ADMIN_PASSWORD_HASH`. Admin sign-in stays
disabled while `ADMIN_EMAIL` or `ADMIN_PASSWORD_HASH` is empty; the API logs a
warning at startup in that case.

## Run locally

| Service | Command | URL |
| --- | --- | --- |
| API | `go run .` | `http://localhost:3000` |
| Storefront | `cd web && bun install && bun run dev` | `http://localhost:5174` |
| Admin | `cd admin && bun install && bun run dev` | `http://localhost:5173` |

When `DATABASE_URL` is set, the schema is created and the catalog is seeded at
startup. Both dev servers proxy `/api` to the Go API, so the browser sees a
single origin and no CORS is involved. The storefront also proxies
`/order`, `/orders`, and `/track`, which the Go app renders as HTML.

Sign in to the dashboard with the `ADMIN_EMAIL` / password pair configured on
the API. The dashboard stores nothing in the browser: the API sets an HttpOnly
session cookie and the router asks `GET /admin/session` whether it is still
valid.

## Checks

```bash
# Backend
gofmt -l .
go vet ./...
go test ./...
go test -race -count=1 ./...

# Storefront (tsc + vite build)
cd web && bun run build

# Admin
cd admin && bun run lint
cd admin && bun run format:check
cd admin && bun run build
cd admin && bun run test:browser:install   # once, downloads Chromium
cd admin && bun run test

# Nginx (needs docker): syntax, then real routing against a mock upstream
bash deploy/nginx/test.sh
```

If Vitest reports a missing browser, re-run `bun run test:browser:install` in
`admin/`: the Playwright cache is shared with other projects on the machine and
an install elsewhere can remove the revision this project pinned.

`deploy/nginx/test.sh` accepts `NGINX_IMAGE` so you can check the exact version
the VPS runs, for example `NGINX_IMAGE=nginx:1.27-alpine`.

## Continuous integration

`.github/workflows/ci.yml` runs on every push and pull request to `main`, and
can be triggered manually from the Actions tab. A push to a branch cancels the
previous run for that branch.

| Job | What it does |
| --- | --- |
| `backend` | `actionlint`, `shellcheck`, `gofmt -l`, `go vet`, `go test -race -count=1 ./...`, `go build ./...`; on `main` also builds the deployable `linux/amd64` binary with the SHA baked in |
| `storefront` | `bun install --frozen-lockfile`, `bun run build`, uploads `web/dist` |
| `admin` | `bun install --frozen-lockfile`, `bun run lint`, `format:check`, build, uploads `admin/dist` |
| `admin-tests` | installs Playwright Chromium, runs the Vitest browser suite |
| `nginx` | `nginx -t` with dummy certificates, then a routing test against a mock upstream |
| `ci` | aggregate gate: fails if any of the jobs above did not succeed |

- The frontend jobs use Bun `1.3.14` (pinned in `env.BUN_VERSION`) and cache
  `~/.bun/install/cache` keyed on the matching `bun.lock`.
- Runners are pinned to `ubuntu-24.04`. `ubuntu-latest` moved to Ubuntu 26.04,
  which Playwright 1.59.1 does not support; bump the image and Playwright
  together.
- `--frozen-lockfile` fails the build when `package.json` and the lockfile
  disagree, which catches a forgotten `bun install`.
- The Go job uses the version in `go.mod` and enables the module cache.
- The backend job starts a disposable `postgres:16` service and exposes it as
  `TEST_DATABASE_URL`, so the settlement transaction and its concurrency run
  against real Postgres on every PR.
- Artifacts are kept for 7 days; the deploy workflow downloads the backend
  binary plus the storefront and admin builds from the CI run instead of
  rebuilding anything on the server.
- `main` is protected by a repository ruleset (`main: require CI and pull
  requests`): changes must arrive through a pull request and the aggregate `CI`
  check must pass. Only the gate is required, so adding or reordering jobs does
  not break the rule.
- The ruleset has no bypass actors, so even the owner cannot push to `main`
  directly. If Actions is unavailable, disable the ruleset under
  **Settings → Rules**, merge, then re-enable it.

## Continuous deployment

`.github/workflows/deploy.yml` runs after a successful CI run on `main` and ships
that exact commit to the VPS: the binary CI already built is installed
atomically and restarted, and the deploy waits until `/health` reports that SHA
and `/products` answers; on failure the previous commit and binary are restored.
Then the storefront and admin builds from the same CI run are rsynced to nginx.
Deploys queue instead of overlapping, and the job is skipped until `DEPLOY_HOST`
is configured. A manual **Run workflow** with an older SHA is the rollback path.
Setup, secrets, and rollback are in `deploy/README.md`.

## Daily workflow

`main` is protected: every change goes through a pull request and the aggregate
`CI` check has to pass. Direct pushes and force-pushes to `main` are rejected,
so the loop below is the normal way to ship.

### 1. Start from a clean `main`

```bash
git switch main
git pull --ff-only
git switch -c fix/stock-double-release
```

Name branches `fix/…`, `feat/…`, `docs/…`, or `chore/…`. Committing on `main`
locally is harmless but cannot be pushed; branch first.

### 2. Work, then run what CI runs

```bash
# backend
gofmt -l . && go vet ./... && go test ./...

# storefront
cd web && bun run build

# admin
cd admin && bun run lint && bun run format:check && bun run build && bun run test

# only when deploy/nginx changed
bash deploy/nginx/test.sh
```

Admin `lint` and `format:check` are the two checks that fail most often; running
them before pushing saves a two-minute round trip.

### 3. Push and open the pull request

```bash
git add -A
git commit -m "Short summary" -m "Why this change is needed."
git push -u origin HEAD
gh pr create --fill          # title and body come from the commits
gh pr checks --watch         # live status; Ctrl+C stops watching
gh pr view --web             # open it in the browser
```

The PR reports six checks:

| Check | What it covers |
| --- | --- |
| `Backend (Go)` | gofmt, vet, `go test -race`, build |
| `Storefront (web)` | install + production build |
| `Admin (lint + build)` | eslint, Prettier, tsc + build |
| `Admin (browser tests)` | Vitest in Chromium |
| `Nginx config` | `nginx -t` + 16 routing assertions |
| `CI` | the gate; this is the one that blocks the merge |

### 4. If a check fails

```bash
gh pr checks                  # which check is red
gh run view --log-failed      # only the failing steps
```

Fix it locally with the commands from step 2, commit, and push to the same
branch. The old run is cancelled and a new one starts automatically.

### 5. Merge and clean up

```bash
gh pr merge --rebase --delete-branch
git switch main
git pull --ff-only
```

"Rebase and merge" keeps history linear; merge commits and squash are also
allowed by the ruleset, so pick one and stay consistent. `--delete-branch`
removes the branch locally and on the remote; if the local copy survives, drop it
with `git branch -d <branch>`.

### When Actions is unavailable

Nothing can be merged while GitHub is not creating workflow runs, because the
ruleset has no bypass actors. Unblock with **Settings → Rules → `main: require CI
and pull requests` → Disable**, merge, then **Enable** it again. Changes made
while the ruleset is disabled are not verified by CI, so merge something you
already ran locally.

### Rejected operations

| Message | Meaning | Fix |
| --- | --- | --- |
| `push declined due to repository rule violations` | you pushed to `main` | branch, then open a PR |
| `Required status check "CI" is expected` | same cause, no run exists yet | branch, then open a PR |
| `! [rejected] main -> main (non-fast-forward)` | force-push blocked | rebase your branch onto `main` instead |

## Order lifecycle

1. `POST /orders` validates the cart, recomputes prices and shipping from the
   server, reserves stock, and creates a Midtrans Snap transaction. Carts are
   capped at 50 lines with quantities between 1 and 100, so one request cannot
   fan out into thousands of catalog lookups.
2. Midtrans calls `POST /orders/notification`. The API verifies the
   `signature_key` when `MIDTRANS_SERVER_KEY` is set, re-reads the transaction
   from Midtrans, checks the amount, then claims the order and reserves its
   stock in one transaction. Either the order becomes `paid` with every item
   reserved, or `needs_refund` with no stock touched; a crash cannot leave the
   two halves out of sync.
3. A paid order creates a shipment through the configured shipping provider.
   If the provider call fails, a background job retries it with a delay, up to
   `SHIPMENT_RETRY_MAX_ATTEMPTS`; after that the ops digest reports it and the
   order page offers a manual retry.
4. Unpaid orders are expired by the sweeper after `ORDER_PENDING_TTL_MINUTES`
   and their stock is released. Before expiring, the sweeper asks Midtrans for
   the real status: a payment that settled while the webhook was missing is
   confirmed instead of expired. If Midtrans is unreachable the order keeps its
   stock and is retried on the next tick, for at most 24 hours. Expiring or
   cancelling an order also expires the Midtrans transaction, so the payment
   page or virtual account cannot be paid afterwards.

5. Checkout also limits unpaid orders, because every pending order reserves
   stock: two open pending orders per email, and three orders per email that
   expired in the last 24 hours (per-IP limits are looser, since mobile carriers
   share one address between many customers). Cancelling is free because it
   releases the stock immediately. This stops someone from parking a low-stock
   piece with checkouts they never pay for.

Statuses: `pending`, `paid`, `expired`, `cancelled`, `needs_refund`, `refunded`.

## API surface

Public, consumed by the storefront:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/health` | liveness/readiness probe |
| `GET` | `/store/config` | Midtrans client key/environment and Turnstile site key |
| `GET` | `/shipping/policy` | active free-shipping rule for the cart progress bar |
| `POST` | `/events` | pseudonymous behaviour events for the admin funnel |
| `POST` | `/experiments/assign` | deterministic variant assignment by session |
| `POST` | `/experiments/exposure` | record that a variant was actually shown |
| `GET` | `/products`, `/products/:id` | catalog; `?category=slug` filters |
| `GET` | `/categories` | categories with product counts |
| `POST` | `/cart` | price and availability check |
| `POST` | `/shipping/rates` | courier quotes |
| `POST` | `/orders` | create order and Snap transaction |
| `GET` | `/orders/:id` | minimal order status; requires the guest `?t=` token |
| `GET` | `/orders/:id/invoice.pdf` | invoice PDF; requires the guest `?t=` token |
| `POST` | `/orders/:id/cancel` | cancel a pending order; requires the guest `?t=` token |
| `GET`/`POST` | `/order/:id`, `/track` | HTML order page (requires `?t=`) and tracking form |
| `POST` | `/orders/notification` | Midtrans webhook |
| `POST` | `/shipping/notification` | Biteship webhook |

Admin, all requiring a session:

| Method | Path | Purpose |
| --- | --- | --- |
| `POST` | `/admin/session` | sign in |
| `GET` | `/admin/session` | session status |
| `DELETE` | `/admin/session` | sign out |
| `GET` | `/admin/stats` | dashboard aggregate: totals, revenue, counts by status |
| `GET` | `/admin/orders` | paginated list (`status`, `limit`, `offset`; returns `{items,total,limit,offset}`) |
| `GET` | `/admin/orders/:id` | order detail |
| `POST` | `/admin/orders/:id/shipment` | create the shipment for a paid order whose provider call failed |
| `POST` | `/admin/orders/:id/refund` | full refund of a `needs_refund` order through Midtrans |
| `GET`/`PUT` | `/admin/shipping` | read the effective rule / save a new active version |
| `GET`/`POST` | `/admin/shipping/policies` | list and create policy versions |
| `PATCH` | `/admin/shipping/policies/:id` | activate or deactivate a version |
| `POST` | `/admin/shipping/policies/:id/rollback` | restore a version as a new active version |
| `POST` | `/admin/shipping/kill` | disable all free shipping immediately |
| `GET` | `/admin/shipping/audit` | policy audit log |
| `GET`/`PUT` | `/admin/payment-fees` | read/update the estimated gateway fee schedule |
| `GET` | `/admin/analytics` | funnel, revenue, AOV, CM, COGS coverage, and shipping subsidy |
| `GET` | `/admin/analytics/shipping` | shipping economics by courier and zone |
| `GET` | `/admin/analytics/shipping-model` | expected provider cost by zone and weight band |
| `GET` | `/admin/analytics/products` | paid sales by product and by size, with HPP coverage |
| `GET` | `/admin/analytics/funnel` | unique sessions per product, matched to paid orders |
| `GET`/`POST` | `/admin/experiments` | list/create experiments |
| `PATCH` | `/admin/experiments/:key` | start/stop/draft an experiment |
| `GET` | `/admin/experiments/:key/report` | per-variant CM and SRM check |
| `GET` | `/admin/products` | product list, including hidden ones |
| `PATCH` | `/admin/products/:id` | price, stock, visibility |
| `DELETE` | `/admin/products/:id` | remove a product |
| `GET`/`POST` | `/admin/categories` | list/create categories |
| `PATCH`/`DELETE` | `/admin/categories/:id` | update/delete a category |
| `PUT` | `/admin/categories/:id/products` | replace the category's product assignment |

### Rate limits

Public endpoints are limited per client address with a sliding one-minute
window. Exceeding a limit returns `429` with `Retry-After` and
`{"error":"Too many requests, please slow down"}`. Buckets are independent per
route, so exhausting the order budget still lets the storefront load products.

| Endpoint | Requests per minute |
| --- | --- |
| `POST /orders` | 5 |
| `POST /orders/:id/cancel` | 5 |
| `GET /orders/:id/invoice.pdf` | 10 |
| `POST /track` | 10 |
| `POST /shipping/rates` | 20 |
| `GET /orders/:id`, `GET /track` | 30 |
| `GET /order/:id`, `GET /store/config`, `POST /cart` | 60 |
| `GET /products`, `GET /products/:id` | 120 |
| `POST /orders/notification`, `POST /shipping/notification` | 120 |

- The client key is `c.IP()`. Behind nginx that is the real address only when
  `TRUST_PROXY=true`; otherwise every request looks like `127.0.0.1`.
- Buckets live in process memory: they reset on restart and, with more than one
  instance, the limit applies per instance.
- `RATE_LIMIT_ENABLED=false` disables all of them, which is handy for load
  tests. Leave it on in production.
- `GET /health` and the admin session endpoints are not limited; sign-in has its
  own limiter in the handler and a second one in nginx.

## Guest order links

Every order gets its own 256-bit token at checkout. It is stored with the order
and returned once in the create response as `access_token`.

- The order page, invoice PDF and cancel endpoint require it as `?t=`. Without
  it the API answers `404` and the page says the link is invalid, so an order id
  on its own reveals nothing.
- `GET /orders/:id` with a valid token returns only `id`, `status`, `total` and
  `created_at`; contact details, address, VA numbers and Snap URLs are not part
  of the guest API. The dashboard reads the full order from `/admin/orders/:id`
  behind the session.
- Emails link to `/order/:id?t=...`. `/track` (order id + the email on the
  order) verifies ownership and redirects to a working link, issuing a token for
  orders created before tokens existed.
- A leaked email link still opens the page for whoever has it; treat the full
  link like a receipt. The order id alone is useless.

## Products

Products are managed from the dashboard (Orders → Products → **Add product**):

- name, description, price, stock, weight (for shipping quotes), HPP/cost
  (admin-only, never returned to the storefront) and availability;
- images by upload (JPEG/PNG/WebP, up to 5 MB) or by pasting a `/path`/URL;
- delete removes the row for good; old orders keep the item snapshot they were
  created with.

Uploaded files are written to `MEDIA_DIR/products` and served at `/media/...`,
outside the web build, so a deploy never removes them. With `MEDIA_DIR` empty,
uploads are disabled and the button explains why.

The database owns the catalog now: `catalog/*.json` only seeds an empty table.
Edits from the dashboard survive restarts, and deleting a seeded product does
not resurrect it.

**Categories** are many-to-many: a product can sit in `Parfum`, `Best Seller`,
and `Gift` at once. Manage them under **Categories** in the sidebar, assign
products there, or tick categories in the product form. The storefront shows a
category filter on `/shop`, and product pages link back to their categories.

**Variants** are the sizes or volumes of one product, such as `30 ml`, `50 ml`,
and `100 ml`. Each variant has its own price, stock, weight, HPP, SKU, and
availability. The product page shows a size selector, the cart keeps one line
per variant, and an order snapshots the variant name, price, weight, and HPP.
Shipping quotes use the variant weight; stock is reserved and released on the
variant row. Existing products without variants continue to use their product
price, stock, and weight. Add variants in the product form; the product's
price/stock/weight/HPP are derived from them for listings.

### When the catalog changes under a saved cart

The cart is a local snapshot; the catalog is the only authority. Opening the
cart or checkout, or returning to the tab, re-reads the catalog and reconciles
every line:

| Admin change | What the cart does |
|---|---|
| price changed | reprices the line and shows a notice |
| stock reduced | lowers the quantity to what is left |
| stock reaches 0, product hidden, or product deleted | removes the line |
| product gains sizes, or the chosen size disappears | removes that line and asks for a size again |
| size's price or stock changed | reprices or clamps that size only |
| category changed | free-shipping eligibility is recomputed |

The server never trusts the saved line: `POST /orders` recomputes price, weight,
and stock from the catalog. The checkout also sends the subtotal and shipping
price it displayed; if either moved, the order is rejected with `409
cart_changed` or `shipping_changed`, the browser refreshes the cart, and the
customer reviews the new total instead of paying a number they never saw.

## Shipping policy

The dashboard's **Settings → Shipping** page controls versioned free-shipping
policies:

- name, priority, and optional start/end schedule;
- conditions: minimum/maximum subtotal, optional postal-code prefixes (zones),
  optional maximum cart weight, and optional categories: a cart must contain at
  least one product from the **only these categories** list, while any product
  from **never subsidise these categories** removes the subsidy for the whole
  order. Category ids come from the catalog on the server, so a tampered cart
  cannot claim a discount;
- actions: enable free shipping, maximum subsidy per order, cheapest courier;
- activate, deactivate, restore (rollback), and an explicit **kill switch**.

Every save creates an immutable row in `shipping_policies`; `shipping_policy_audit`
records the actor and a snapshot for create, activate, deactivate, rollback, and
kill switch. The legacy single-row settings seed version 1 on upgrade.

The storefront cart mirrors the category rule to avoid promising a discount,
but the server is still the only authority: `/shipping/rates` and order creation
re-resolve the policy against catalog categories, subtotal, and weight.

The highest-priority matching version wins. A matching version with free
shipping disabled intentionally blocks lower-priority rules, which is how the
kill switch is deterministic. The engine evaluates conditions server-side, then
applies the subsidy to the **cheapest eligible courier only**; faster services
remain at full price. `POST /shipping/rates` returns `discount`, `final_price`
and `free_shipping` per rate, and `POST /orders` resolves the same active
version before reserving stock, so the browser cannot invent a discount.

If the policy lookup fails, checkout falls back to the last readable policy; if
that also fails the order continues with **no subsidy** instead of failing. A
matching rule that does not qualify the cart also means no subsidy. The cart
shows a progress bar from `GET /shipping/policy`, and the subsidy is stored on
the order for reporting.

Biteship's later `order.price` webhook is still recorded separately as the
provider fee and its difference from what the customer paid.

## Insights

The dashboard's **Insights** page shows the last 30 days:

- unique sessions at product view, add to cart, and checkout start;
- order and paid counts from the database;
- revenue, AOV, COGS, contribution margin, shipping paid, subsidy, refunds,
  provider fee, and provider-fee difference;
- COGS coverage: how many paid order lines actually have a cost price, so a
  blank HPP cannot silently inflate CM;
- product-level funnel: unique sessions that viewed and added each product,
  matched to paid orders, units, and item revenue (checkout started stays
  session-level and is not attributed per product);
- shipping economics for the last 90 days by courier and by destination zone
  (first two postal-code digits): paid orders, charged shipping, subsidy,
  provider fee, net shipping, and how many orders have a recorded fee;
- estimated payment-gateway fees and how many paid orders actually have one, so
  an unconfigured method cannot silently disappear from CM;
- units sold and units per paid order, paid sessions, view → paid and checkout →
  paid conversion, subsidy as a share of revenue, and refunded orders;
- an expected-cost shadow model by zone and weight band: observed provider cost
  p50/p90, charged shipping, subsidy, net, and a conservative suggested subsidy
  cap. It never changes checkout prices by itself;
- paid sales by product and by size: units, revenue, HPP, gross margin, orders,
  and HPP coverage, grouped from the price/cost snapshot saved on each order. It
  uses the size name recorded at checkout, so renaming or deleting a variant
  does not rewrite history. Shipping and gateway fees stay at order level and
  are never allocated per line.

Browser events are pseudonymous (`session_id` from `sessionStorage`), batched
through `POST /events`, and deduplicated by `idempotency_key`. Names, emails,
phones, and IP addresses are not sent to the analytics table. Money always comes
from the orders table; event properties are never trusted for totals.

Each event may carry first-touch acquisition context: a referrer stripped of its
query string, `utm_source`/`utm_medium`/`utm_campaign`, a coarse
`mobile`/`tablet`/`desktop` device, and an optional `consent_version`. The public
endpoint only accepts browser events; `order_paid`, `free_shipping_applied`,
`refund`, and `delivered` are written by the server with an idempotency key per
order, so a browser cannot fake a paid order.

CM is after the fees that were recorded, but gateway fees are an estimate. If a
provider fee is missing, CM uses the shipping the customer paid as that order's
cost basis. That is a neutral placeholder, **not a conservative one**: when the
real courier cost is higher than what the customer paid, CM is still overstated.
The Insights response therefore includes `provider_fee_orders` and
`cm_provisional`; the dashboard shows a provisional warning until every paid
order has a provider fee and every line has a HPP. Refunds on paid orders are
subtracted.

Biteship's live `order.price` payload uses **`shipment_fee`**; its documentation
currently shows the misspelled `shippment_fee`. The webhook accepts both, but
never treats the `price` field as the courier cost: `price` is what the customer
is charged. The 4.000 fee in the demo came from a Biteship **webhook test**
whose payload reported `shipment_fee: 4000`; it was not a parsing of `price`.
Existing fees without provenance are treated as historic shipment fees
(`shipment_fee_legacy`). Only a row explicitly marked
`legacy_price_fallback` is excluded from CM, the shipping economics table, and
the expected-cost model.

Conversion is defined narrowly: `view → paid` counts paid sessions that also
emitted `product_view` in the window, and `checkout → paid` counts paid sessions
that also emitted `checkout_started`. Numerators are therefore subsets of the
denominators and cannot exceed 100%. A paid session without those events is
reported separately as `paid_sessions`, not silently added to a funnel step.

### Expected shipping cost (shadow)

`GET /admin/analytics/shipping-model` groups paid orders by the first two postal
digits and weight band (0-1kg, 1-2kg, 2-5kg, 5kg+). It uses only orders where
Biteship has reported `order.price`, and reports p50/p90 provider cost, p50
charged shipping before subsidy, p50 subsidy, p50 net, and a suggested maximum
subsidy. The suggestion keeps p50 charged shipping above p90 provider cost,
rounded down to Rp500.

Buckets with fewer than 5 fee-bearing orders are marked **low sample** and get
no recommendation. This is deliberately a batch/shadow model: it is shown in
Insights for sizing a policy, but checkout continues to use the versioned rules
and never blocks on the estimate.

### Payment fees

Settings → **Payment fees** stores an estimate per Midtrans payment type:
`percent_bps` (70 = 0.7%) plus a flat rupiah amount, with a `default` rule for
unlisted types. The fee is snapshotted on the order when the payment settles, so
changing the schedule never rewrites history. A method left at zero has no fee
estimate; the Insights hint `N of M paid orders have a fee` shows the coverage,
so a missing rule is visible instead of quietly inflating CM.

`ANALYTICS_RETENTION_DAYS` (default 365) deletes older `analytics_events` and
`experiment_exposures` once a day. Orders are business records and are never
deleted by retention. The insights window caps at 90 days, so the default keeps
every report reproducible.

## Experiments

The dashboard's **Experiments** page creates server-side A/B/n tests:

- assignment is deterministic by `session_id` and persisted on first use;
- exposure is recorded separately, only when the variant is actually shown or
  used;
- the report shows per-variant exposed sessions, orders, paid orders, AOV, CM,
  and **CM per visitor**;
- guardrails sit next to the primary metric: expired unpaid orders, refunds and
  refund amount, failed shipments, shipping subsidy, and payment fee;
- a chi-square SRM check flags an exposure split that does not match the
  configured weights;
- a sample-size guard shows the paid-conversion baseline, the exposures needed
  per variant for a 10% relative lift (alpha 0.05, power 0.80), and whether the
  smallest arm has enough data. It is a minimum-viable check, not a
  significance test on CM per visitor;
- after 30 exposed sessions per arm, a fixed-horizon large-sample 95% CI for CM
  per session and for treatment minus control, with a two-sided normal p-value.
  The report says “collecting” below that threshold. This is **not** a sequential
  test: repeated daily peeks still need an alpha-spending design, and CUPED is
  deferred until there is a defensible pre-period covariate.

The storefront calls `POST /experiments/assign` with its session id and the
experiment keys, then `POST /experiments/exposure` once the variant is applied.
The cart and the checkout quote also call it through `session_id`.

### Shipping threshold experiment

Create an experiment with key `shipping-threshold` and put the override in the
variant params:

```json
{
  "variants": [
    { "key": "control", "weight": 50, "params": {} },
    { "key": "treatment", "weight": 50, "params": { "threshold": 75000 } }
  ]
}
```

`threshold` and `max_subsidy` are read by the server for the rates quote and
order creation, so the customer is charged the same price they saw. Experiments
may only tune an **enabled** policy: they can never re-enable a rule disabled by
a kill switch or a non-matching condition. The report joins orders to the
pseudonymous session and counts one exposure per session, not one per page view.

The design follows Kohavi, Tang & Xu (2020) on exposure logging, guardrails and
SRM, and Athey & Imbens (2017) on causal policy evaluation; uplift models
(Künzel et al., 2019) come after there is enough treatment/control data.

## Design references

The implementation mixes shipping/pricing, behavioral, and experimentation
literature rather than optimizing a single metric:

- **Shipping fee partitioning and thresholds**: Lewis (2006, *Journal of
  Retailing*), Lewis, Singh & Fay (2006, *Marketing Science*), Gümüş, Li & Oh
  (2013, *Production and Operations Management*). Informs the threshold plus
  subsidy-cap design and the shipping economics report.
- **Zero price and progress framing**: Shampanier, Mazar & Ariely (2007,
  *Marketing Science*), Kivetz, Urminsky & Zheng (2006, *Journal of Marketing
  Research*), Nunes & Drèze (2006, *Journal of Consumer Research*). Informs the
  cart progress bar and why the copy says “up to” instead of promising free
  shipping.
- **Partitioned prices and mental accounting**: Morwitz, Greenleaf & Johnson
  (1998, *Journal of Marketing Research*), Bertini & Wathieu (2008, *Marketing
  Science*), Thaler (1985, *Marketing Science*). Informs showing shipping and
  subsidy separately.
- **Experiments and policy evaluation**: Kohavi, Tang & Xu (2020, *Trustworthy
  Online Controlled Experiments*), Athey & Imbens (2017, *Journal of Economic
  Perspectives*). Informs assignment, exposure, SRM, guardrails, and the
  sample-size check.
- **Dynamic pricing and learning**: den Boer (2015, *Surveys in Operations
  Research and Management Science*), Elmaghraby & Keskinocak (2003, *Management
  Science*). Informs why threshold changes stay versioned and tested rather than
  adaptive per person.
- **Heterogeneous effects and ML debt**: Künzel et al. (2019, *PNAS*), Sculley
  et al. (2015, *NeurIPS*). Reserved for the uplift/shadow phases.
- **Provider payload**: Biteship API Reference, Webhook →
  [Order Price](https://biteship.com/id/docs/api/webhook/overview), which
  documents `shippment_fee` and the `price` field.

## Admin sign-in

The admin is a single-operator dashboard, so credentials come from the
environment instead of a user table.

1. `POST /admin/session` with `{email, password}` verifies the bcrypt hash and
   sets `solvun_admin_session`: `HttpOnly`, `SameSite=Lax`, `Secure` by default.
2. `GET /admin/session` tells the dashboard whether the cookie is still valid.
3. `DELETE /admin/session` revokes the token and clears the cookie.
4. Every `/admin/*` route requires a live session. The token is never readable
   from JavaScript, and no API key is compiled into the frontend bundle.

Sessions are stored in memory, so restarting the API signs the operator out.
Failed sign-ins are limited to 5 per client per 15 minutes; nginx adds a second
limit on `POST /api/admin/session` in production.

Because the cookie is `SameSite=Lax`, the dashboard and the API must be served
from the same site. Serving both subdomains behind one nginx host (as `deploy/`
does) satisfies this.

## Operations alerts

Set `OPS_EMAIL` and the API emails a digest of orders that need a human:

- `needs_refund`: the payment was captured but the stock was gone.
- paid orders that have a courier but no shipment, older than
  `OPS_ALERT_GRACE_MINUTES` (the settlement path normally creates it right away).

The digest goes out one minute after startup and then every
`OPS_ALERT_INTERVAL_HOURS`, and only when at least one order is flagged. An empty
inbox therefore means nothing is waiting. It uses the same sender as customer
mail, so with no provider configured it is only logged.

Shipment creation is also retried automatically before an order reaches the
digest: the retrier looks at paid orders without a shipment every
`SHIPMENT_RETRY_INTERVAL_MINUTES`, counts the attempt before calling the provider,
and stops after `SHIPMENT_RETRY_MAX_ATTEMPTS`. All three paths (settlement, the
admin button, and the retrier) share one idempotent create, so a recovering
provider never gets two shipments for the same order.

## Configuration

All variables are documented in `.env.example`. The most important ones:

| Variable | Purpose |
| --- | --- |
| `DATABASE_URL` | Postgres DSN; empty uses in-memory repositories |
| `ADMIN_EMAIL` | operator email for `/admin`; empty disables sign-in |
| `ADMIN_PASSWORD_HASH` | bcrypt hash from `go run ./cmd/hashpw` |
| `ADMIN_SESSION_TTL_MINUTES` | admin session lifetime (default 720) |
| `ADMIN_COOKIE_SECURE` | mark the session cookie `Secure` (default `true`) |
| `MIDTRANS_*` | Snap client/server keys and environment |
| `TURNSTILE_SITE_KEY` | public widget key returned by `/store/config` |
| `TURNSTILE_SECRET` | server-side siteverify secret; empty disables checkout verification |
| `TURNSTILE_HOSTNAMES` | exact frontend hostnames accepted by siteverify (no localhost in production) |
| `ORDER_PENDING_TTL_MINUTES` | how long unpaid orders keep stock reserved (default 20; keep at or above `MIDTRANS_EXPIRY_MINUTES`, a mismatch is logged at startup) |
| `ORDER_SWEEP_INTERVAL_SECONDS` | sweeper interval (default 60) |
| `SHIPPING_PROVIDER` | `biteship`, `flat`, or `disabled` |
| `STORE_BASE_URL` | public store URL used in payment redirects and emails |
| `CORS_ORIGINS` | comma-separated allowed browser origins |
| `TRUST_PROXY` | read client IP from `X-Forwarded-For` (nginx on host) |
| `RATE_LIMIT_ENABLED` | per-client limits on public endpoints (default `true`) |
| `MEDIA_DIR` | where uploaded product images live (served at `/media`); empty disables uploads |
| `ANALYTICS_RETENTION_DAYS` | delete behaviour events and exposures older than this (default 365; 0 keeps them) |
| `OPS_EMAIL` | recipient for the refund/shipment digest; empty disables it |
| `OPS_ALERT_INTERVAL_HOURS` | digest interval (default 24) |
| `OPS_ALERT_GRACE_MINUTES` | ignore paid orders younger than this (default 10) |
| `SHIPMENT_RETRY_ENABLED` | retry failed shipment creation in the background (default `true`) |
| `SHIPMENT_RETRY_MAX_ATTEMPTS` | attempts per order before giving up (default 5) |
| `SHIPMENT_RETRY_INTERVAL_MINUTES` | delay between attempts and the job interval (default 10) |
| `BITESHIP_WEBHOOK_TOKEN` | shared secret required on the shipping webhook |

## Deployment

A ready-to-use nginx setup lives in `deploy/`: one host, `shop.` and `admin.`
subdomains, `/api` proxied to the Go service on `127.0.0.1:3001`. See
`deploy/README.md` for DNS, certificates, upload commands, and verification.
Once the repository is configured, every green push to `main` deploys the exact
binary and frontend builds CI tested, and `/health` reports the deployed SHA
(see Continuous deployment). A manual **Run workflow** with an older commit SHA
is the rollback path. Uploaded product images live under
`/var/www/solvun/media` and are not part of a deploy; back that directory up.
For the first deployment, follow the **Go-live checklist** below.

- The proxy strips `/api` and forwards `/order`, `/orders`, and `/track`
  untouched, because the Go app renders those pages.
- Set `CORS_ORIGINS` to the real store/admin origins; the default is `*`.
- Set `TRUST_PROXY=true` when nginx runs on the same host, so logs and the
  sign-in limiter see the real client IP.
- Point Midtrans and Biteship webhooks at the public API:
  `/orders/notification` and
  `/shipping/notification?token=<BITESHIP_WEBHOOK_TOKEN>`.
- Back up the database before deploying: migrations run at startup and are not
  rolled back automatically.
- The deployment recipe in `.monocode/` is gitignored, so it lives only on the
  machine that deploys.

## Go-live checklist

Execution order for the first day. `deploy/README.md` has the long version; this
is the short list, including the things that are easy to forget.

### 1. Server

Debian 13 or Ubuntu 24.04 on **amd64** (CI builds the API for `linux/amd64`;
change `GOARCH` in `ci.yml` for ARM). Debian 13 ships PostgreSQL 17 and nginx
1.26; Ubuntu 24.04 ships PostgreSQL 16. Go and Bun are not needed on the VPS.

On the VPS:

```bash
sudo apt-get update
sudo apt-get install -y git rsync curl rclone
sudo apt-get install -y postgresql postgresql-client nginx certbot
git clone https://github.com/Ayasee1/SOLVUN.git ~/developer/golearn-staging

# local Postgres; skip if DATABASE_URL is a managed database
sudo -u postgres createuser --pwprompt solvun
sudo -u postgres createdb --owner=solvun solvun

sudo mkdir -p /var/www/solvun/web /var/www/solvun/admin /var/www/solvun/media
sudo chown -R "$USER": /var/www/solvun

# enable the API now; the first deploy installs the binary and starts it
mkdir -p ~/.config/systemd/user
cp ~/developer/golearn-staging/deploy/golearn-staging.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable golearn-staging
loginctl enable-linger "$USER"
```

On your workstation:

```bash
ssh-keygen -t ed25519 -C github-actions-deploy -f ~/.ssh/solvun_deploy -N ""
ssh-keyscan -t ed25519 <host> | ssh-keygen -lf -   # compare with the VPS console
cat ~/.ssh/solvun_deploy.pub | ssh <user>@<host> \
  'mkdir -p ~/.ssh && chmod 700 ~/.ssh && sed "s|^|restrict |" >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys'
```

Compare the fingerprint above with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`
run on the VPS console before trusting it.

- [ ] `$DEPLOY_PATH/.env` exists (`DEPLOY_PATH` is the clone path from
      section 3; start from `.env.example`, mode `0600`) and the unit's
      `WorkingDirectory`, `EnvironmentFile`, and `ExecStart` point at that clone.
- [ ] DNS `shop.` and `admin.` point at the server.
- [ ] nginx config installed and certificates issued (deploy/README steps 3–4).
- [ ] The final config includes `location /media/` on **both** hosts.
- [ ] `ssh -i ~/.ssh/solvun_deploy <user>@<host> true` succeeds.

### 2. Service environment

Put this in `$DEPLOY_PATH/.env` and keep it `0600`:

```env
DATABASE_URL=postgres://solvun:<password>@127.0.0.1:5432/solvun?sslmode=disable
ADMIN_EMAIL=owner@example.com
ADMIN_PASSWORD_HASH=<run locally: go run ./cmd/hashpw>

MEDIA_DIR=/var/www/solvun/media
STORE_BASE_URL=https://shop.example.com
CORS_ORIGINS=https://shop.example.com,https://admin.example.com
TRUST_PROXY=true
RATE_LIMIT_ENABLED=true

BITESHIP_WEBHOOK_TOKEN=<random>
OPS_EMAIL=owner@example.com

MIDTRANS_* + SHIPPING_* (sandbox first)
```

- [ ] `ORDER_PENDING_TTL_MINUTES` is at or above `MIDTRANS_EXPIRY_MINUTES`.
- [ ] `MEDIA_DIR/products` is writable by the service user (uploads return `503`
      when `MEDIA_DIR` is empty, and nginx returns `403` if the files are `0600`).
- [ ] `TRUST_PROXY=true` only because nginx is the sole client of `:3001`.
- [ ] `TURNSTILE_SECRET` + `TURNSTILE_SITE_KEY` set; `TURNSTILE_HOSTNAMES` is
      the real storefront host (never `localhost`), and the widget's domain
      list includes that host.
- [ ] HPP filled for every product; free-shipping threshold/subsidy/zone set in
      Settings → Shipping (or left disabled).
- [ ] Firewall allows only 22, 80 and 443; Postgres and the API stay on
      localhost.
- [ ] Postgres tuned for the VPS size (`deploy/README` 5b) and 2 GB swap added
      on a 512 MB–1 GB host.
- [ ] `GOMEMLIMIT` matches the VPS (256MiB on 1 GB, 160MiB on 512 MB).

### 3. GitHub (CD)

The `production` environment already exists with deployment branches limited
to `main`. With `gh` (run from the repository):

```bash
gh variable set DEPLOY_HOST       --body "vps.example.com"
gh variable set DEPLOY_USER       --body "ubuntu"
gh variable set DEPLOY_PATH       --body "/home/ubuntu/developer/golearn-staging"
gh variable set DEPLOY_WEB_ROOT   --body "/var/www/solvun/web"
gh variable set DEPLOY_ADMIN_ROOT --body "/var/www/solvun/admin"
# optional but recommended once DNS/TLS work
gh variable set DEPLOY_SMOKE_URL  --body "https://shop.example.com"
gh variable set DEPLOY_ADMIN_URL  --body "https://admin.example.com"

gh secret set DEPLOY_SSH_KEY     --env production < ~/.ssh/solvun_deploy
gh secret set DEPLOY_KNOWN_HOSTS --env production < <(ssh-keyscan -t ed25519 <host>)
```

- [ ] Repository variables set (the job's `if` reads `DEPLOY_HOST` before the
      environment exists, so it must be a repository variable).
- [ ] **Environment** secrets in `production`: `DEPLOY_SSH_KEY`,
      `DEPLOY_KNOWN_HOSTS` (not repository secrets).
- [ ] Environment `production` deployment branches = `main` (add reviewers only
      if you want a manual gate).
- [ ] First deploy: merge/push to `main`, or run it manually:
      `gh workflow run deploy.yml --ref main`. Watch **CI** then **Deploy** in
      Actions. If Deploy is skipped, `DEPLOY_HOST` is still empty.
- [ ] `curl -fsS https://shop.example.com/api/health` shows the same commit SHA
      that was deployed.
- [ ] The VPS has no Go toolchain requirement: it only receives the CI binary,
      the frontends, and `catalog/`.

### 4. Smoke test after the first deploy

- [ ] `curl -fsS https://shop.example.com/api/products | head -c 100`
- [ ] `curl -sI https://shop.example.com/ | grep -iE 'strict-transport|content-security'`
- [ ] `curl -o /dev/null -w '%{http_code}\n' https://admin.example.com/api/admin/orders` → `401`
- [ ] Sign in to the dashboard, add a **test product with an uploaded image**,
      open `/media/products/...` on both hosts, then delete the product.
- [ ] Sandbox order: pay → webhook marks it paid → shipment is created → email
      arrives; then cancel a pending order and refund a `needs_refund` one.
- [ ] `/track` with the order id and the customer email redirects to the order page.
- [ ] `journalctl --user -u golearn-staging -n 50 --no-pager` is clean.

### 5. Easy to forget

- [ ] `MEDIA_DIR` set **and** the directory owned by the service user.
- [ ] Midtrans **Notification URL** is `https://shop.example.com/api/orders/notification`
      (Payment → Settings → Notification URL) and production mode is active.
- [ ] Biteship webhook URL ends with `?token=<BITESHIP_WEBHOOK_TOKEN>`, the
      order API is **Aktif**, retries are enabled, and `43.218.194.247` is
      allowed through the firewall/WAF if one is used.
- [ ] Admin sign-in is disabled while `ADMIN_EMAIL`/`ADMIN_PASSWORD_HASH` are empty.
- [ ] `STORE_BASE_URL` and `CORS_ORIGINS` use the real HTTPS origins, not `*`.
- [ ] `solvun-backup.timer` is enabled; the first `journalctl --user -u solvun-backup` run succeeded.
- [ ] `BACKUP_RCLONE_REMOTE` points offsite (encrypted remote), and a restore
      drill into a throwaway database succeeded.
- [ ] The `.env` copy is in a password manager, not in the backup bucket.
- [ ] Branch protection still requires the `CI` check.

## Known gaps

- Admin sessions live in memory: a restart signs the operator out, and running
  more than one API instance would need a shared session store.
- Biteship does not sign its webhooks. With `BITESHIP_WEBHOOK_TOKEN` set, the
  URL carries a shared secret and the payload is still re-read from the provider:
  anyone who learns the URL can trigger a status refresh, but cannot forge a
  state.
- Settlement claims the order and reserves stock in one Postgres transaction.
  The in-memory repository used for dev runs the two steps in sequence, so it is
  not crash-atomic; production uses the transactional path.
- Refunds are issued from the order page and only cover the full amount; partial
  refunds and automatic refund reconciliation are not implemented.
- Shipment creation is retried automatically a bounded number of times; after
  that the digest lists the order and the order page offers a manual retry.
  The retry delay is fixed, not exponential.
- Admin orders are paginated server-side (`limit`, `offset`, `total`). The
  product list still loads in full and filters in the browser; a small catalog
  makes that fine for now.
- Removing an image from a product only drops the URL; the uploaded file stays on
  disk. There is no garbage collection for orphaned media yet.
- A leaked guest link (with its `?t=` token) still shows the order to whoever
  holds it. The id alone does not, and the guest JSON no longer contains contact
  details.
- Deployment targets a single VPS. There is no staging environment and no
  automated frontend rollback: reverting the commit and letting CI deploy again
  is the rollback path.
