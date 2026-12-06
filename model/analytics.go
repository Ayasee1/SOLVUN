package model

import "time"

// AnalyticsEvent is one browser behaviour event. Money and order state are
// never taken from here; they come from the orders table.
type AnalyticsEvent struct {
	ID             int64          `json:"id,omitempty"`
	OccurredAt     time.Time      `json:"occurred_at"`
	Event          string         `json:"event"`
	SessionID      string         `json:"session_id"`
	Path           string         `json:"path,omitempty"`
	Properties     map[string]any `json:"properties,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	// Acquisition context is coarse on purpose: no IP, email, phone, or full
	// referrer query string is stored here.
	Referrer       string `json:"referrer,omitempty"`
	UTMSource      string `json:"utm_source,omitempty"`
	UTMMedium      string `json:"utm_medium,omitempty"`
	UTMCampaign    string `json:"utm_campaign,omitempty"`
	Device         string `json:"device,omitempty"`
	ConsentVersion string `json:"consent_version,omitempty"`
	// Source is "client" for browser events and "server" for canonical order,
	// payment, and shipment events.
	Source string `json:"source,omitempty"`
}

// Funnel is the number of unique sessions that reached each behaviour step in
// the window, plus order/paid counts from the orders table.
type Funnel struct {
	Views           int `json:"views"`
	AddToCart       int `json:"add_to_cart"`
	CheckoutStarted int `json:"checkout_started"`
	Orders          int `json:"orders"`
	Paid            int `json:"paid"`
}

// AnalyticsSummary is the admin Insights payload. CM is calculated before
// payment-gateway fees, which are not stored yet, but after refunds.
type AnalyticsSummary struct {
	Days          int    `json:"days"`
	Funnel        Funnel `json:"funnel"`
	PaidOrders    int    `json:"paid_orders"`
	Revenue       int    `json:"revenue"`
	COGS          int    `json:"cogs"`
	ShippingCost  int    `json:"shipping_cost"`
	ProviderFee   int    `json:"provider_fee"`
	FeeDifference int    `json:"fee_difference"`
	Subsidy       int    `json:"subsidy"`
	// ProviderCost is the shipping cost actually used in CM: the known provider
	// fee where available, otherwise the customer-paid shipping as a neutral
	// placeholder. It lets the dashboard reconcile revenue down to CM.
	ProviderCost int `json:"provider_cost"`
	Refunds      int `json:"refunds"`
	// Estimated gateway fees snapshotted at settlement, and how many paid
	// orders have a non-zero fee. CM subtracts the fee that was recorded.
	PaymentFee       int `json:"payment_fee"`
	PaymentFeeOrders int `json:"payment_fee_orders"`
	// ProviderFeeOrders counts paid orders whose courier cost is actually known.
	// CM is provisional until every paid order has one and every line has a HPP.
	ProviderFeeOrders int  `json:"provider_fee_orders"`
	CMProvisional     bool `json:"cm_provisional"`
	GrossMargin       int  `json:"gross_margin"`
	CM                int  `json:"cm"`
	// Paid line items and how many of them have a cost price. CM is only
	// trustworthy when every paid line is priced; the admin shows a warning
	// otherwise.
	PaidLines       int `json:"paid_lines"`
	PricedLines     int `json:"priced_lines"`
	COGSCoveragePct int `json:"cogs_coverage_pct"`
	// Units sold and per paid order, plus conversion from the funnel.
	Units                    int     `json:"units"`
	UnitsPerOrder            float64 `json:"units_per_order"`
	PaidSessions             int     `json:"paid_sessions"`
	PaidSessionsWithView     int     `json:"paid_sessions_with_view"`
	PaidSessionsWithCheckout int     `json:"paid_sessions_with_checkout"`
	ViewToPaidPct            float64 `json:"view_to_paid_pct"`
	CheckoutToPaidPct        float64 `json:"checkout_to_paid_pct"`
	SubsidyPct               float64 `json:"subsidy_pct"`
	RefundedOrders           int     `json:"refunded_orders"`
	AOV                      int     `json:"aov"`
	CMperOrder               int     `json:"cm_per_order"`
}

// ShippingBreakdown is one row of paid-order shipping economics, grouped by
// courier or destination zone. NetShipping is what the customer paid minus the
// provider cost, so a negative value means the store lost money on delivery.
type ShippingBreakdown struct {
	Key             string `json:"key"`
	Orders          int    `json:"orders"`
	Paid            int    `json:"paid"`
	ShippingCharged int    `json:"shipping_charged"`
	Subsidy         int    `json:"subsidy"`
	ProviderFee     int    `json:"provider_fee"`
	FeeOrders       int    `json:"fee_orders"`
	FeeDifference   int    `json:"fee_difference"`
	RefundAmount    int    `json:"refund_amount"`
	NetShipping     int    `json:"net_shipping"`
}

// ShippingEconomics is the admin read model for deciding which couriers and
// zones are actually profitable.
type ShippingEconomics struct {
	Days      int                 `json:"days"`
	ByCourier []ShippingBreakdown `json:"by_courier"`
	ByZone    []ShippingBreakdown `json:"by_zone"`
}

// ShippingCostBucket is an observed provider cost for one destination zone and
// weight band. It is descriptive, not a promise: LowSample means there are too
// few recorded provider fees to recommend a subsidy cap.
type ShippingCostBucket struct {
	Zone                  string `json:"zone"`
	WeightBucket          string `json:"weight_bucket"`
	Orders                int    `json:"orders"`
	FeeOrders             int    `json:"fee_orders"`
	CostP50               int    `json:"cost_p50"`
	CostP90               int    `json:"cost_p90"`
	ChargedP50            int    `json:"charged_p50"`
	SubsidyP50            int    `json:"subsidy_p50"`
	NetP50                int    `json:"net_p50"`
	RecommendedMaxSubsidy int    `json:"recommended_max_subsidy"`
	LowSample             bool   `json:"low_sample"`
}

// ShippingCostModel is the shadow cost model used by the admin to size subsidy
// caps. It never changes checkout prices on its own.
type ShippingCostModel struct {
	Days    int                  `json:"days"`
	Buckets []ShippingCostBucket `json:"buckets"`
}

// VariantPerformance is one size/volume of a product across paid orders. The
// variant id and name are the snapshot taken at checkout, so a variant that was
// renamed or deleted still reports its historical sales.
type VariantPerformance struct {
	VariantID   int64  `json:"variant_id"`
	VariantName string `json:"variant_name"`
	Units       int    `json:"units"`
	Revenue     int    `json:"revenue"`
	COGS        int    `json:"cogs"`
	GrossMargin int    `json:"gross_margin"`
	Orders      int    `json:"orders"`
	PaidLines   int    `json:"paid_lines"`
	PricedLines int    `json:"priced_lines"`
}

// ProductPerformance rolls a product's paid lines up by size. GrossMargin is
// revenue minus HPP only: shipping and gateway fees are order-level costs and
// are not allocated per line, so this must not be presented as CM.
type ProductPerformance struct {
	ProductID   int                  `json:"product_id"`
	Name        string               `json:"name"`
	Units       int                  `json:"units"`
	Revenue     int                  `json:"revenue"`
	COGS        int                  `json:"cogs"`
	GrossMargin int                  `json:"gross_margin"`
	Orders      int                  `json:"orders"`
	PaidLines   int                  `json:"paid_lines"`
	PricedLines int                  `json:"priced_lines"`
	Variants    []VariantPerformance `json:"variants"`
}

// ProductPerformanceReport is the admin read model for "which size sells".
// Products are ordered by revenue; variants inside each product likewise.
type ProductPerformanceReport struct {
	Days     int                  `json:"days"`
	Products []ProductPerformance `json:"products"`
}

// ProductFunnel is one product's slice of the store funnel. Views and Added
// count unique browser sessions that carried a product id; PaidOrders, Units,
// and Revenue come from paid orders. Checkout started is session-level and is
// intentionally not attributed to a product.
type ProductFunnel struct {
	ProductID  int    `json:"product_id"`
	Name       string `json:"name"`
	Views      int    `json:"views"`
	Added      int    `json:"added"`
	PaidOrders int    `json:"paid_orders"`
	Units      int    `json:"units"`
	Revenue    int    `json:"revenue"`
}

// ProductFunnelReport is the admin read model for "which product?".
// UnattributedViews and UnattributedAdds count sessions whose events had no
// product id, so the table never silently loses traffic.
type ProductFunnelReport struct {
	Days              int             `json:"days"`
	Products          []ProductFunnel `json:"products"`
	UnattributedViews int             `json:"unattributed_views"`
	UnattributedAdds  int             `json:"unattributed_adds"`
}
