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
	Refunds       int    `json:"refunds"`
	GrossMargin   int    `json:"gross_margin"`
	CM            int    `json:"cm"`
	AOV           int    `json:"aov"`
	CMperOrder    int    `json:"cm_per_order"`
}
