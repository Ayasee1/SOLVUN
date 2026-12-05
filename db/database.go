package db

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/model"
)

// Pool limits are sized for a single small VPS, not a large server. Postgres
// keeps a backend process per connection, so a 100-connection default wastes
// memory even when the store is idle. Eight is far more than this workload
// needs, while still leaving room for a slow query and the admin dashboard.
const (
	maxPoolConns    = 8
	minIdleConns    = 1
	poolQueryLimit  = 30 * time.Second
	poolLockLimit   = 10 * time.Second
	poolIdleTimeout = 30 * time.Second
)

// poolConfig builds the connection settings before any connection is opened.
// It is separate from NewPool so the limits can be tested without a server.
func poolConfig(dsn string) (*pgxpool.Config, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}

	config.MaxConns = maxPoolConns
	config.MinIdleConns = minIdleConns
	config.MaxConnLifetime = 30 * time.Minute
	config.MaxConnLifetimeJitter = 5 * time.Minute
	config.MaxConnIdleTime = 5 * time.Minute
	config.HealthCheckPeriod = time.Minute
	config.PingTimeout = 5 * time.Second

	// These are enforced by Postgres itself, so a leaked transaction or a
	// query that hangs cannot hold a connection and its memory forever. The
	// repositories also use a 5 second context timeout per query.
	config.ConnConfig.RuntimeParams["application_name"] = "solvun"
	config.ConnConfig.RuntimeParams["statement_timeout"] = poolQueryLimit.String()
	config.ConnConfig.RuntimeParams["lock_timeout"] = poolLockLimit.String()
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = poolIdleTimeout.String()

	return config, nil
}

// NewPool creates a Postgres connection pool and verifies connectivity.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	config, err := poolConfig(dsn)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return pool, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS products (
	id           BIGINT PRIMARY KEY,
	name         TEXT        NOT NULL,
	description  TEXT        NOT NULL DEFAULT '',
	images       JSONB       NOT NULL DEFAULT '[]',
	price        BIGINT      NOT NULL,
	stock        BIGINT      NOT NULL,
	is_available BOOLEAN     NOT NULL DEFAULT true,
	weight_gram  BIGINT      NOT NULL DEFAULT 0,
	updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- migrate older databases that do not have the content columns yet
ALTER TABLE products ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
ALTER TABLE products ADD COLUMN IF NOT EXISTS images JSONB NOT NULL DEFAULT '[]';
ALTER TABLE products ADD COLUMN IF NOT EXISTS weight_gram BIGINT NOT NULL DEFAULT 0;
-- cost_price is the HPP used by the dashboard's contribution-margin reports.
-- It is never returned by the public storefront API.
ALTER TABLE products ADD COLUMN IF NOT EXISTS cost_price BIGINT NOT NULL DEFAULT 0;

-- Many-to-many categories: a product can sit in Parfum, Best Seller and Gift
-- at the same time. The storefront filter and future shipping conditions use
-- the same rows.
CREATE TABLE IF NOT EXISTS categories (
	id         BIGSERIAL PRIMARY KEY,
	name       TEXT NOT NULL,
	slug       TEXT NOT NULL UNIQUE,
	sort_order INT NOT NULL DEFAULT 0,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS product_categories (
	product_id  BIGINT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
	category_id BIGINT NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
	PRIMARY KEY (product_id, category_id)
);
CREATE INDEX IF NOT EXISTS product_categories_category_idx
	ON product_categories (category_id);

-- Size/volume variants. The parent product's price/stock/weight/cost stay as
-- the fallback for products without variants and as derived "from" values when
-- variants exist.
CREATE TABLE IF NOT EXISTS product_variants (
	id           BIGSERIAL PRIMARY KEY,
	product_id   BIGINT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	sku          TEXT NOT NULL DEFAULT '',
	price        BIGINT NOT NULL,
	stock        BIGINT NOT NULL DEFAULT 0,
	weight_gram  BIGINT NOT NULL DEFAULT 0,
	cost_price   BIGINT NOT NULL DEFAULT 0,
	is_available BOOLEAN NOT NULL DEFAULT true,
	sort_order   INT NOT NULL DEFAULT 0,
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	UNIQUE (product_id, name)
);
CREATE INDEX IF NOT EXISTS product_variants_product_idx
	ON product_variants (product_id, sort_order, id);

CREATE TABLE IF NOT EXISTS orders (
	id          UUID PRIMARY KEY,
	username    TEXT        NOT NULL,
	email       TEXT        NOT NULL,
	phone       TEXT        NOT NULL,
	address     JSONB       NOT NULL,
	items       JSONB       NOT NULL,
	total       BIGINT      NOT NULL,
	status      TEXT        NOT NULL,
	shipping_cost   BIGINT  NOT NULL DEFAULT 0,
	courier         TEXT    NOT NULL DEFAULT '',
	courier_service TEXT    NOT NULL DEFAULT '',
	snap_token  TEXT        NOT NULL DEFAULT '',
	payment_url TEXT        NOT NULL DEFAULT '',
	payment     JSONB,
	shipment    JSONB,
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE orders ADD COLUMN IF NOT EXISTS shipping_cost BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS courier TEXT NOT NULL DEFAULT '';
ALTER TABLE orders ADD COLUMN IF NOT EXISTS courier_service TEXT NOT NULL DEFAULT '';
ALTER TABLE orders ADD COLUMN IF NOT EXISTS shipment JSONB;
-- refund issued through the payment gateway
ALTER TABLE orders ADD COLUMN IF NOT EXISTS refund JSONB;
-- guest secret for the order page, invoice and cancel endpoint
ALTER TABLE orders ADD COLUMN IF NOT EXISTS access_token TEXT NOT NULL DEFAULT '';
-- automatic shipment retries: how many provider attempts were made and when
ALTER TABLE orders ADD COLUMN IF NOT EXISTS shipment_attempts INT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS shipment_last_attempt_at TIMESTAMPTZ;
-- Estimated gateway fee captured when the payment settles.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS payment_fee BIGINT NOT NULL DEFAULT 0;
-- The live Biteship payload uses "shipment_fee" (its docs show
-- "shippment_fee"). An earlier migration over-broadly marked every existing
-- provider fee as a price fallback; the real payload did include shipment_fee,
-- so reclassify those rows as trusted historic shipment fees.
UPDATE orders
SET shipment = jsonb_set(shipment, '{fee_source}', '"shipment_fee_legacy"')
WHERE jsonb_typeof(shipment) = 'object'
  AND shipment->>'fee_source' = 'legacy_price_fallback';
-- client_ip backs the unpaid-order limits; it is internal and never serialised.
-- Older rows predate the column, so backfill them before enforcing the shape
-- the Go scanner expects (a non-null string).
ALTER TABLE orders ADD COLUMN IF NOT EXISTS client_ip TEXT;
-- shipping_subsidy records how much of the quoted shipping we paid for the
-- customer; shipping_cost is what the customer actually paid.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS shipping_subsidy BIGINT NOT NULL DEFAULT 0;
-- ties a paid order back to the browser funnel without storing an identity.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS analytics_session_id TEXT NOT NULL DEFAULT '';
UPDATE orders SET client_ip = '' WHERE client_ip IS NULL;
ALTER TABLE orders ALTER COLUMN client_ip SET DEFAULT '';
ALTER TABLE orders ALTER COLUMN client_ip SET NOT NULL;

CREATE INDEX IF NOT EXISTS orders_status_idx ON orders (status);

-- One row holds the active free-shipping rule. Versioning/history can be added
-- later without changing the checkout contract.
CREATE TABLE IF NOT EXISTS shipping_settings (
	id                    SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
	free_shipping_enabled BOOLEAN NOT NULL DEFAULT false,
	free_shipping_threshold BIGINT NOT NULL DEFAULT 0,
	max_subsidy           BIGINT NOT NULL DEFAULT 0,
	zone_prefixes         TEXT NOT NULL DEFAULT '',
	max_weight_gram       BIGINT NOT NULL DEFAULT 0,
	updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO shipping_settings (id) VALUES (1) ON CONFLICT DO NOTHING;

-- Versioned free-shipping policies. Every change is an immutable row; the
-- audit table records who activated, deactivated, or rolled one back.
CREATE TABLE IF NOT EXISTS shipping_policies (
	id          BIGSERIAL PRIMARY KEY,
	name        TEXT NOT NULL,
	version     INT NOT NULL,
	priority    INT NOT NULL DEFAULT 0,
	conditions  JSONB NOT NULL DEFAULT '{}',
	actions     JSONB NOT NULL DEFAULT '{}',
	starts_at   TIMESTAMPTZ,
	ends_at     TIMESTAMPTZ,
	active      BOOLEAN NOT NULL DEFAULT false,
	created_by  TEXT NOT NULL DEFAULT '',
	approved_by TEXT NOT NULL DEFAULT '',
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS shipping_policies_version_idx ON shipping_policies (version);
CREATE INDEX IF NOT EXISTS shipping_policies_active_idx ON shipping_policies (active, priority DESC, version DESC);
CREATE TABLE IF NOT EXISTS shipping_policy_audit (
	id         BIGSERIAL PRIMARY KEY,
	policy_id  BIGINT REFERENCES shipping_policies(id) ON DELETE SET NULL,
	action     TEXT NOT NULL,
	actor      TEXT NOT NULL DEFAULT '',
	snapshot   JSONB,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Seed the first version from the legacy single-row settings, preserving the
-- threshold, subsidy, weight limit, and zones that were live before the upgrade.
INSERT INTO shipping_policies (name, version, priority, conditions, actions, active, created_by, approved_by)
SELECT
	'Default',
	1,
	100,
	jsonb_build_object(
		'min_subtotal', free_shipping_threshold,
		'max_weight_gram', max_weight_gram,
		'zone_prefixes', CASE
			WHEN btrim(zone_prefixes) = '' THEN '[]'::jsonb
			ELSE to_jsonb(string_to_array(replace(zone_prefixes, ' ', ''), ','))
		END
	),
	jsonb_build_object(
		'free_shipping', free_shipping_enabled,
		'max_subsidy', max_subsidy,
		'cheapest_only', true
	),
	true,
	'system',
	'system'
FROM shipping_settings
WHERE id = 1 AND NOT EXISTS (SELECT 1 FROM shipping_policies);

-- Estimated payment-gateway fees. The order keeps a snapshot at settlement, so
-- changing this schedule never rewrites history.
CREATE TABLE IF NOT EXISTS payment_fee_settings (
	id         SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
	rules      JSONB NOT NULL DEFAULT '{}',
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO payment_fee_settings (id) VALUES (1) ON CONFLICT DO NOTHING;

-- Browser behaviour events for the admin funnel. Money always comes from the
-- orders table; properties are untrusted display data.
CREATE TABLE IF NOT EXISTS analytics_events (
	id              BIGSERIAL PRIMARY KEY,
	occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
	event           TEXT NOT NULL,
	session_id      TEXT NOT NULL,
	path            TEXT NOT NULL DEFAULT '',
	properties      JSONB NOT NULL DEFAULT '{}',
	idempotency_key TEXT UNIQUE
);
CREATE INDEX IF NOT EXISTS analytics_events_time_idx ON analytics_events (occurred_at);
CREATE INDEX IF NOT EXISTS analytics_events_event_idx ON analytics_events (event);
CREATE INDEX IF NOT EXISTS analytics_events_session_idx ON analytics_events (session_id);
-- Acquisition context and event provenance. Defaults keep older rows valid.
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS referrer TEXT NOT NULL DEFAULT '';
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS utm_source TEXT NOT NULL DEFAULT '';
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS utm_medium TEXT NOT NULL DEFAULT '';
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS utm_campaign TEXT NOT NULL DEFAULT '';
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS device TEXT NOT NULL DEFAULT '';
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS consent_version TEXT NOT NULL DEFAULT '';
ALTER TABLE analytics_events ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'client';

-- Controlled experiments. Assignment is deterministic by session; exposure is
-- recorded only when a variant is actually shown/used.
CREATE TABLE IF NOT EXISTS experiments (
	key            TEXT PRIMARY KEY,
	name           TEXT NOT NULL,
	status         TEXT NOT NULL DEFAULT 'draft',
	primary_metric TEXT NOT NULL DEFAULT 'cm_per_visitor',
	variants       JSONB NOT NULL DEFAULT '[]',
	created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS experiment_assignments (
	experiment_key TEXT NOT NULL REFERENCES experiments(key) ON DELETE CASCADE,
	session_id     TEXT NOT NULL,
	variant        TEXT NOT NULL,
	assigned_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (experiment_key, session_id)
);
CREATE TABLE IF NOT EXISTS experiment_exposures (
	id              BIGSERIAL PRIMARY KEY,
	experiment_key  TEXT NOT NULL REFERENCES experiments(key) ON DELETE CASCADE,
	session_id      TEXT NOT NULL,
	variant         TEXT NOT NULL,
	exposed_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
	idempotency_key TEXT UNIQUE
);
CREATE INDEX IF NOT EXISTS experiment_exposures_key_time_idx
	ON experiment_exposures (experiment_key, exposed_at);

-- The unpaid-order limits run on every checkout and count pending/expired
-- rows by email or client IP; the sweeper scans pending rows by age. These
-- indexes keep those checks from scanning the whole orders table as it grows.
CREATE INDEX IF NOT EXISTS orders_email_status_idx ON orders (lower(email), status);
CREATE INDEX IF NOT EXISTS orders_client_ip_status_idx ON orders (client_ip, status);
CREATE INDEX IF NOT EXISTS orders_status_created_idx ON orders (status, created_at);

-- products created from the dashboard get their id from this sequence; the
-- catalog seed still uses explicit ids and syncs the sequence afterwards.
CREATE SEQUENCE IF NOT EXISTS products_id_seq;
ALTER TABLE products ALTER COLUMN id SET DEFAULT nextval('products_id_seq');
-- keep the sequence ahead of ids inserted explicitly (catalog seed or old rows)
SELECT setval('products_id_seq', (SELECT COALESCE(MAX(id), 1) FROM products));
`

// Migrate creates the tables if they do not exist yet.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// Seed syncs the catalog content into the products table. Only content fields
// (name, description, images) are updated on conflict; price, stock and
// availability stay owned by the database (orders, sweeper, admin) so a deploy
// never overwrites runtime state.
func Seed(ctx context.Context, pool *pgxpool.Pool, catalogs []model.Catalog) error {
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products`).Scan(&count); err != nil {
		return fmt.Errorf("count products: %w", err)
	}

	// The database owns the catalog once it has rows: seeding again would undo
	// edits and resurrect deleted products made from the dashboard.
	if count == 0 {
		seeded := 0
		for _, catalog := range catalogs {
			for _, product := range catalog.Items {
				images, err := json.Marshal(product.Images)
				if err != nil {
					return fmt.Errorf("marshal images for product %d: %w", product.ID, err)
				}

				_, err = pool.Exec(ctx, `
					INSERT INTO products (id, name, description, images, price, stock, is_available, weight_gram)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
					product.ID, product.Name, product.Description, images,
					product.Price, product.Stock, product.IsAvailable, product.WeightGram)
				if err != nil {
					return fmt.Errorf("seed product %d: %w", product.ID, err)
				}
				seeded++
			}
		}
		log.Printf("seeded %d catalog rows into an empty products table", seeded)
	} else {
		log.Printf("products table already has %d rows, skipping the catalog seed", count)
	}

	// Keep the sequence ahead of the highest explicit (catalog) id.
	if _, err := pool.Exec(ctx, `SELECT setval('products_id_seq', (SELECT COALESCE(MAX(id), 1) FROM products))`); err != nil {
		return fmt.Errorf("sync product id sequence: %w", err)
	}

	return nil
}
