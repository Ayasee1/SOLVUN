package repository

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/model"
)

// knownProviderFeeSQL returns the recorded courier cost only when the row came
// from a real fee field. Older rows marked legacy_price_fallback used the order
// price by mistake and must not enter CM or the cost model.
const knownProviderFeeSQL = `(CASE WHEN shipment ? 'provider_fee' AND COALESCE(shipment->>'fee_source', '') <> 'legacy_price_fallback' THEN (shipment->>'provider_fee')::bigint END)`

// AnalyticsRepository stores browser events and computes the admin Insights
// summary. Order revenue/CM always comes from the orders table, never from
// browser-supplied properties.
type AnalyticsRepository interface {
	Record(event model.AnalyticsEvent) error
	Summary(since time.Time) (model.AnalyticsSummary, error)
	ShippingEconomics(since time.Time) (model.ShippingEconomics, error)
	ShippingCostModel(since time.Time) (model.ShippingCostModel, error)
	ProductPerformance(since time.Time) (model.ProductPerformanceReport, error)
	ProductFunnel(since time.Time) (model.ProductFunnelReport, error)
	// PurgeBefore deletes events older than cutoff and reports how many rows
	// were removed. The retention window is configuration, not user input.
	PurgeBefore(cutoff time.Time) (int64, error)
}

type MemoryAnalyticsRepository struct {
	mu     sync.RWMutex
	events []model.AnalyticsEvent
	seen   map[string]struct{}
}

func NewMemoryAnalyticsRepository() *MemoryAnalyticsRepository {
	return &MemoryAnalyticsRepository{seen: make(map[string]struct{})}
}

func (r *MemoryAnalyticsRepository) Record(event model.AnalyticsEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if event.IdempotencyKey != "" {
		if _, ok := r.seen[event.IdempotencyKey]; ok {
			return nil
		}
		r.seen[event.IdempotencyKey] = struct{}{}
	}
	r.events = append(r.events, event)
	return nil
}

// Events returns a copy of the stored events. It is used by tests and local
// development; production reads go through Summary/ShippingEconomics.
func (r *MemoryAnalyticsRepository) Events() []model.AnalyticsEvent {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.AnalyticsEvent, len(r.events))
	copy(out, r.events)
	return out
}

func (r *MemoryAnalyticsRepository) Summary(since time.Time) (model.AnalyticsSummary, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	sessions := map[string]map[string]struct{}{
		"product_view":     {},
		"add_to_cart":      {},
		"checkout_started": {},
	}
	for _, event := range r.events {
		if event.OccurredAt.Before(since) {
			continue
		}
		if set, ok := sessions[event.Event]; ok {
			set[event.SessionID] = struct{}{}
		}
	}
	return model.AnalyticsSummary{
		Funnel: model.Funnel{
			Views:           len(sessions["product_view"]),
			AddToCart:       len(sessions["add_to_cart"]),
			CheckoutStarted: len(sessions["checkout_started"]),
		},
	}, nil
}

func (r *MemoryAnalyticsRepository) ShippingEconomics(time.Time) (model.ShippingEconomics, error) {
	// The memory repository is for development/tests and has no orders.
	return model.ShippingEconomics{
		ByCourier: []model.ShippingBreakdown{},
		ByZone:    []model.ShippingBreakdown{},
	}, nil
}

func (r *MemoryAnalyticsRepository) ShippingCostModel(time.Time) (model.ShippingCostModel, error) {
	return model.ShippingCostModel{Buckets: []model.ShippingCostBucket{}}, nil
}

func (r *MemoryAnalyticsRepository) ProductPerformance(time.Time) (model.ProductPerformanceReport, error) {
	// The memory repository is for development/tests and holds no orders.
	return model.ProductPerformanceReport{Products: []model.ProductPerformance{}}, nil
}

func (r *MemoryAnalyticsRepository) ProductFunnel(time.Time) (model.ProductFunnelReport, error) {
	return model.ProductFunnelReport{Products: []model.ProductFunnel{}}, nil
}

func (r *MemoryAnalyticsRepository) PurgeBefore(cutoff time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	kept := r.events[:0]
	var removed int64
	for _, event := range r.events {
		if event.OccurredAt.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, event)
	}
	r.events = kept
	return removed, nil
}

type PostgresAnalyticsRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresAnalyticsRepository(pool *pgxpool.Pool) *PostgresAnalyticsRepository {
	return &PostgresAnalyticsRepository{pool: pool}
}

func (r *PostgresAnalyticsRepository) Record(event model.AnalyticsEvent) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	properties, err := json.Marshal(event.Properties)
	if err != nil {
		return err
	}
	if len(properties) == 0 {
		properties = []byte(`{}`)
	}

	_, err = r.pool.Exec(ctx, `
		INSERT INTO analytics_events
			(occurred_at, event, session_id, path, properties, idempotency_key,
			 referrer, utm_source, utm_medium, utm_campaign, device, consent_version, source)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (idempotency_key) DO NOTHING`,
		event.OccurredAt, event.Event, event.SessionID, event.Path, properties, event.IdempotencyKey,
		event.Referrer, event.UTMSource, event.UTMMedium, event.UTMCampaign,
		event.Device, event.ConsentVersion, event.Source)
	return err
}

func (r *PostgresAnalyticsRepository) Summary(since time.Time) (model.AnalyticsSummary, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	var summary model.AnalyticsSummary
	if err := r.pool.QueryRow(ctx, `
		SELECT
			count(DISTINCT session_id) FILTER (WHERE event = 'product_view'),
			count(DISTINCT session_id) FILTER (WHERE event = 'add_to_cart'),
			count(DISTINCT session_id) FILTER (WHERE event = 'checkout_started')
		FROM analytics_events
		WHERE occurred_at >= $1`, since).
		Scan(&summary.Funnel.Views, &summary.Funnel.AddToCart, &summary.Funnel.CheckoutStarted); err != nil {
		return model.AnalyticsSummary{}, err
	}

	var providerCost int
	if err := r.pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE status = 'paid'),
			COALESCE(sum(total) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(shipping_cost) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(shipping_subsidy) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(`+knownProviderFeeSQL+`) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(CASE WHEN COALESCE(shipment->>'fee_source', '') <> 'legacy_price_fallback'
				THEN (shipment->>'fee_difference')::bigint END) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(COALESCE((refund->>'amount')::bigint, 0)) FILTER (WHERE status = 'paid' AND refund IS NOT NULL), 0)::bigint,
			COALESCE(sum(payment_fee) FILTER (WHERE status = 'paid'), 0)::bigint,
			count(*) FILTER (WHERE status = 'paid' AND payment_fee > 0),
			count(*) FILTER (WHERE status = 'paid' AND `+knownProviderFeeSQL+` IS NOT NULL),
			count(*) FILTER (WHERE status IN ('refunded', 'needs_refund') OR refund IS NOT NULL),
			COALESCE(sum(COALESCE(`+knownProviderFeeSQL+`, shipping_cost)) FILTER (WHERE status = 'paid'), 0)::bigint
		FROM orders
		WHERE created_at >= $1`, since).
		Scan(&summary.Funnel.Orders, &summary.PaidOrders, &summary.Revenue,
			&summary.ShippingCost, &summary.Subsidy, &summary.ProviderFee,
			&summary.FeeDifference, &summary.Refunds, &summary.PaymentFee,
			&summary.PaymentFeeOrders, &summary.ProviderFeeOrders,
			&summary.RefundedOrders, &providerCost); err != nil {
		return model.AnalyticsSummary{}, err
	}
	summary.Funnel.Paid = summary.PaidOrders

	if err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(sum(COALESCE((item->>'cost_price')::bigint, 0) * (item->>'qty')::int), 0)::bigint,
			COALESCE(sum((item->>'qty')::int), 0)::bigint
		FROM orders o
		CROSS JOIN LATERAL jsonb_array_elements(o.items) item
		WHERE o.status = 'paid' AND o.created_at >= $1`, since).
		Scan(&summary.COGS, &summary.Units); err != nil {
		return model.AnalyticsSummary{}, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT count(DISTINCT analytics_session_id)
		FROM orders
		WHERE status = 'paid' AND created_at >= $1 AND analytics_session_id <> ''`, since).
		Scan(&summary.PaidSessions); err != nil {
		return model.AnalyticsSummary{}, err
	}

	// Conversion numerators must be a subset of the funnel denominators. Join
	// paid sessions to the events that put them in each step, so a session that
	// paid without a product view cannot push conversion above 100%.
	if err := r.pool.QueryRow(ctx, `
		SELECT
			count(DISTINCT o.analytics_session_id) FILTER (WHERE e.event = 'product_view'),
			count(DISTINCT o.analytics_session_id) FILTER (WHERE e.event = 'checkout_started')
		FROM orders o
		JOIN analytics_events e ON e.session_id = o.analytics_session_id
		WHERE o.status = 'paid' AND o.created_at >= $1
			AND o.analytics_session_id <> '' AND e.occurred_at >= $1`, since).
		Scan(&summary.PaidSessionsWithView, &summary.PaidSessionsWithCheckout); err != nil {
		return model.AnalyticsSummary{}, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE COALESCE((item->>'cost_price')::bigint, 0) > 0)
		FROM orders o
		CROSS JOIN LATERAL jsonb_array_elements(o.items) item
		WHERE o.status = 'paid' AND o.created_at >= $1`, since).
		Scan(&summary.PaidLines, &summary.PricedLines); err != nil {
		return model.AnalyticsSummary{}, err
	}
	if summary.PaidLines > 0 {
		summary.COGSCoveragePct = summary.PricedLines * 100 / summary.PaidLines
	} else {
		summary.COGSCoveragePct = 100
	}

	summary.ProviderCost = providerCost
	summary.GrossMargin = summary.Revenue - summary.COGS
	summary.CM = summary.GrossMargin - providerCost - summary.Refunds - summary.PaymentFee
	if summary.PaidOrders > 0 {
		summary.AOV = summary.Revenue / summary.PaidOrders
		summary.CMperOrder = summary.CM / summary.PaidOrders
		summary.UnitsPerOrder = round1(float64(summary.Units) / float64(summary.PaidOrders))
	}
	summary.CMProvisional = summary.PaidOrders > 0 &&
		(summary.COGSCoveragePct < 100 || summary.ProviderFeeOrders < summary.PaidOrders)
	if summary.Funnel.Views > 0 {
		summary.ViewToPaidPct = round1(float64(summary.PaidSessionsWithView) * 100 / float64(summary.Funnel.Views))
	}
	if summary.Funnel.CheckoutStarted > 0 {
		summary.CheckoutToPaidPct = round1(float64(summary.PaidSessionsWithCheckout) * 100 / float64(summary.Funnel.CheckoutStarted))
	}
	if summary.Revenue > 0 {
		summary.SubsidyPct = round1(float64(summary.Subsidy) * 100 / float64(summary.Revenue))
	}
	return summary, nil
}

func round1(value float64) float64 {
	return float64(int(value*10+0.5)) / 10
}

// ShippingEconomics groups paid orders by courier and by destination zone. The
// zone is the first two digits of the postal code, which is coarse enough to be
// useful without exposing a street address. Provider cost falls back to what the
// customer paid when Biteship has not reported a fee yet, so NetShipping is
// neutral rather than optimistic.
func (r *PostgresAnalyticsRepository) ShippingEconomics(since time.Time) (model.ShippingEconomics, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	byCourier, err := r.shippingBreakdown(ctx, since, `LOWER(COALESCE(NULLIF(courier, ''), 'unknown'))`)
	if err != nil {
		return model.ShippingEconomics{}, err
	}
	byZone, err := r.shippingBreakdown(ctx, since, `COALESCE(NULLIF(LEFT(COALESCE(address->>'zip_code', ''), 2), ''), 'unknown')`)
	if err != nil {
		return model.ShippingEconomics{}, err
	}
	return model.ShippingEconomics{ByCourier: byCourier, ByZone: byZone}, nil
}

func (r *PostgresAnalyticsRepository) shippingBreakdown(ctx context.Context, since time.Time, groupExpr string) ([]model.ShippingBreakdown, error) {
	// groupExpr is a package constant, never user input.
	rows, err := r.pool.Query(ctx, `
		SELECT
			`+groupExpr+` AS key,
			count(*),
			count(*) FILTER (WHERE status = 'paid'),
			COALESCE(sum(shipping_cost) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(shipping_subsidy) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(`+knownProviderFeeSQL+`) FILTER (WHERE status = 'paid'), 0)::bigint,
			count(*) FILTER (WHERE status = 'paid' AND `+knownProviderFeeSQL+` IS NOT NULL),
			COALESCE(sum(CASE WHEN COALESCE(shipment->>'fee_source', '') <> 'legacy_price_fallback'
				THEN (shipment->>'fee_difference')::bigint END) FILTER (WHERE status = 'paid'), 0)::bigint,
			COALESCE(sum(COALESCE((refund->>'amount')::bigint, 0)) FILTER (WHERE status = 'paid' AND refund IS NOT NULL), 0)::bigint,
			COALESCE(sum(shipping_cost - COALESCE(`+knownProviderFeeSQL+`, shipping_cost)) FILTER (WHERE status = 'paid'), 0)::bigint
		FROM orders
		WHERE created_at >= $1
		GROUP BY 1
		ORDER BY 10 ASC, 3 DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.ShippingBreakdown, 0)
	for rows.Next() {
		var row model.ShippingBreakdown
		if err := rows.Scan(&row.Key, &row.Orders, &row.Paid, &row.ShippingCharged,
			&row.Subsidy, &row.ProviderFee, &row.FeeOrders, &row.FeeDifference,
			&row.RefundAmount, &row.NetShipping); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *PostgresAnalyticsRepository) PurgeBefore(cutoff time.Time) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tag, err := r.pool.Exec(ctx, `DELETE FROM analytics_events WHERE occurred_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// minCostModelSample is the number of orders with a recorded provider fee
// needed before recommending a subsidy cap. Below this the bucket is shown but
// marked LowSample.
const minCostModelSample = 5

// ShippingCostModel groups paid orders by zone and weight band and uses robust
// quantiles (p50/p90) instead of a mean, so one bad shipment cannot set the
// recommendation. Provider cost is only known when Biteship has reported
// order.price; those orders are counted separately.
func (r *PostgresAnalyticsRepository) ShippingCostModel(since time.Time) (model.ShippingCostModel, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx, `
		WITH paid AS (
			SELECT
				COALESCE(NULLIF(LEFT(COALESCE(address->>'zip_code', ''), 2), ''), 'unknown') AS zone,
				COALESCE((
					SELECT sum((item->>'weight_gram')::int * (item->>'qty')::int)
					FROM jsonb_array_elements(items) item
				), 0) AS weight_gram,
				`+knownProviderFeeSQL+` AS provider_fee,
				shipping_cost,
				shipping_subsidy
			FROM orders
			WHERE status = 'paid' AND created_at >= $1
		)
		SELECT
			zone,
			CASE
				WHEN weight_gram <= 0 THEN 'unknown'
				WHEN weight_gram <= 1000 THEN '0-1kg'
				WHEN weight_gram <= 2000 THEN '1-2kg'
				WHEN weight_gram <= 5000 THEN '2-5kg'
				ELSE '5kg+'
			END AS weight_bucket,
			count(*)::int,
			count(provider_fee)::int,
			COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY provider_fee)
				FILTER (WHERE provider_fee IS NOT NULL))::bigint, 0),
			COALESCE(round(percentile_cont(0.9) WITHIN GROUP (ORDER BY provider_fee)
				FILTER (WHERE provider_fee IS NOT NULL))::bigint, 0),
			COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY shipping_cost + shipping_subsidy))::bigint, 0),
			COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY shipping_subsidy))::bigint, 0),
			COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY shipping_cost - provider_fee)
				FILTER (WHERE provider_fee IS NOT NULL))::bigint, 0)
		FROM paid
		GROUP BY 1, 2
		ORDER BY 1, 2`, since)
	if err != nil {
		return model.ShippingCostModel{}, err
	}
	defer rows.Close()

	buckets := make([]model.ShippingCostBucket, 0)
	for rows.Next() {
		var bucket model.ShippingCostBucket
		if err := rows.Scan(&bucket.Zone, &bucket.WeightBucket, &bucket.Orders,
			&bucket.FeeOrders, &bucket.CostP50, &bucket.CostP90,
			&bucket.ChargedP50, &bucket.SubsidyP50, &bucket.NetP50); err != nil {
			return model.ShippingCostModel{}, err
		}
		if bucket.FeeOrders < minCostModelSample {
			bucket.LowSample = true
		} else {
			recommended := bucket.ChargedP50 - bucket.CostP90
			if recommended < 0 {
				recommended = 0
			}
			// Round down to Rp500; a conservative cap is easier to explain.
			bucket.RecommendedMaxSubsidy = (recommended / 500) * 500
		}
		buckets = append(buckets, bucket)
	}
	return model.ShippingCostModel{Buckets: buckets}, rows.Err()
}

// ProductPerformance groups paid lines by product and variant snapshot. HPP is
// the cost recorded on the order, never the current catalog price, and lines
// with no HPP still count as unpaid cost so coverage stays visible.
func (r *PostgresAnalyticsRepository) ProductPerformance(since time.Time) (model.ProductPerformanceReport, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(item->>'id', '')::int, 0) AS product_id,
			split_part(COALESCE(item->>'name', ''), ' · ', 1) AS product_name,
			COALESCE(NULLIF(item->>'variant_id', '')::bigint, 0) AS variant_id,
			COALESCE(item->>'variant_name', '') AS variant_name,
			COALESCE(sum((item->>'qty')::int), 0)::bigint AS units,
			COALESCE(sum((item->>'price')::bigint * (item->>'qty')::int), 0)::bigint AS revenue,
			COALESCE(sum(COALESCE((item->>'cost_price')::bigint, 0) * (item->>'qty')::int), 0)::bigint AS cogs,
			count(DISTINCT o.id)::bigint AS orders,
			count(*)::bigint AS paid_lines,
			count(*) FILTER (WHERE COALESCE((item->>'cost_price')::bigint, 0) > 0)::bigint AS priced_lines
		FROM orders o
		CROSS JOIN LATERAL jsonb_array_elements(o.items) item
		WHERE o.status = 'paid' AND o.created_at >= $1
		GROUP BY 1, 2, 3, 4
		ORDER BY revenue DESC, product_id, variant_id`, since)
	if err != nil {
		return model.ProductPerformanceReport{}, err
	}
	defer rows.Close()

	report := model.ProductPerformanceReport{Products: []model.ProductPerformance{}}
	index := map[int]int{}
	for rows.Next() {
		var productID int
		var productName, variantName string
		var variant model.VariantPerformance
		if err := rows.Scan(&productID, &productName, &variant.VariantID, &variantName,
			&variant.Units, &variant.Revenue, &variant.COGS, &variant.Orders,
			&variant.PaidLines, &variant.PricedLines); err != nil {
			return model.ProductPerformanceReport{}, err
		}
		variant.VariantName = variantName
		variant.GrossMargin = variant.Revenue - variant.COGS

		position, ok := index[productID]
		if !ok {
			position = len(report.Products)
			index[productID] = position
			report.Products = append(report.Products, model.ProductPerformance{
				ProductID: productID,
				Name:      productName,
				Variants:  []model.VariantPerformance{},
			})
		}
		product := &report.Products[position]
		if product.Name == "" && productName != "" {
			product.Name = productName
		}
		product.Units += variant.Units
		product.Revenue += variant.Revenue
		product.COGS += variant.COGS
		product.PaidLines += variant.PaidLines
		product.PricedLines += variant.PricedLines
		product.GrossMargin = product.Revenue - product.COGS
		product.Variants = append(product.Variants, variant)
	}
	if err := rows.Err(); err != nil {
		return model.ProductPerformanceReport{}, err
	}
	// Orders cannot be summed per variant because one order can hold several
	// sizes. No product in the report is paginated, so take the distinct count
	// from the database instead of double counting.
	if len(report.Products) > 0 {
		orderRows, err := r.pool.Query(ctx, `
			SELECT
				COALESCE(NULLIF(item->>'id', '')::int, 0) AS product_id,
				count(DISTINCT o.id)::bigint
			FROM orders o
			CROSS JOIN LATERAL jsonb_array_elements(o.items) item
			WHERE o.status = 'paid' AND o.created_at >= $1
			GROUP BY 1`, since)
		if err != nil {
			return model.ProductPerformanceReport{}, err
		}
		defer orderRows.Close()
		for orderRows.Next() {
			var productID int
			var distinctOrders int
			if err := orderRows.Scan(&productID, &distinctOrders); err != nil {
				return model.ProductPerformanceReport{}, err
			}
			if position, ok := index[productID]; ok {
				report.Products[position].Orders = distinctOrders
			}
		}
		if err := orderRows.Err(); err != nil {
			return model.ProductPerformanceReport{}, err
		}
	}
	return report, nil
}

// ProductFunnel groups the browser funnel by the product id recorded on the
// event, then merges paid orders by the same id. Events without a numeric
// product id are counted separately instead of being dropped.
func (r *PostgresAnalyticsRepository) ProductFunnel(since time.Time) (model.ProductFunnelReport, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	report := model.ProductFunnelReport{Products: []model.ProductFunnel{}}
	rows, err := r.pool.Query(ctx, `
		WITH views AS (
			SELECT (properties->>'product_id')::int AS product_id,
			       count(DISTINCT session_id)::bigint AS sessions
			FROM analytics_events
			WHERE event = 'product_view' AND occurred_at >= $1
				AND properties->>'product_id' ~ '^[0-9]+$'
			GROUP BY 1
		), adds AS (
			SELECT (properties->>'product_id')::int AS product_id,
			       count(DISTINCT session_id)::bigint AS sessions
			FROM analytics_events
			WHERE event = 'add_to_cart' AND occurred_at >= $1
				AND properties->>'product_id' ~ '^[0-9]+$'
			GROUP BY 1
		), paid AS (
			SELECT (item->>'id')::int AS product_id,
			       count(DISTINCT o.id)::bigint AS orders,
			       COALESCE(sum((item->>'qty')::int), 0)::bigint AS units,
			       COALESCE(sum((item->>'price')::bigint * (item->>'qty')::int), 0)::bigint AS revenue
			FROM orders o
			CROSS JOIN LATERAL jsonb_array_elements(o.items) item
			WHERE o.status = 'paid' AND o.created_at >= $1
				AND item->>'id' ~ '^[0-9]+$'
			GROUP BY 1
		), ids AS (
			SELECT product_id FROM views
			UNION SELECT product_id FROM adds
			UNION SELECT product_id FROM paid
		)
		SELECT i.product_id,
		       COALESCE(p.name, '') AS name,
		       COALESCE(v.sessions, 0)::bigint,
		       COALESCE(a.sessions, 0)::bigint,
		       COALESCE(pd.orders, 0)::bigint,
		       COALESCE(pd.units, 0)::bigint,
		       COALESCE(pd.revenue, 0)::bigint
		FROM ids i
		LEFT JOIN views v ON v.product_id = i.product_id
		LEFT JOIN adds a ON a.product_id = i.product_id
		LEFT JOIN paid pd ON pd.product_id = i.product_id
		LEFT JOIN products p ON p.id = i.product_id
		ORDER BY COALESCE(v.sessions, 0) DESC, COALESCE(pd.revenue, 0) DESC, i.product_id`, since)
	if err != nil {
		return model.ProductFunnelReport{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var row model.ProductFunnel
		if err := rows.Scan(&row.ProductID, &row.Name, &row.Views, &row.Added,
			&row.PaidOrders, &row.Units, &row.Revenue); err != nil {
			return model.ProductFunnelReport{}, err
		}
		report.Products = append(report.Products, row)
	}
	if err := rows.Err(); err != nil {
		return model.ProductFunnelReport{}, err
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(DISTINCT session_id) FROM analytics_events
			 WHERE event = 'product_view' AND occurred_at >= $1
			   AND NOT (properties ? 'product_id')),
			(SELECT count(DISTINCT session_id) FROM analytics_events
			 WHERE event = 'add_to_cart' AND occurred_at >= $1
			   AND NOT (properties ? 'product_id'))`, since).
		Scan(&report.UnattributedViews, &report.UnattributedAdds); err != nil {
		return model.ProductFunnelReport{}, err
	}
	return report, nil
}
