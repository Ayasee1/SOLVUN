package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"golearn/model"
)

func TestPostgresAnalyticsSummary(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE analytics_events`); err != nil {
		t.Fatal(err)
	}

	order := model.UserOrder{
		ID:              uuid.New(),
		Username:        "Analytics",
		Status:          model.OrderStatusPaid,
		Total:           12000,
		ShippingCost:    10000,
		ShippingSubsidy: 5000,
		CreatedAt:       time.Now(),
		OrderItem: []model.Item{{
			ID: 1, NameItem: "A", Price: 1000, Qty: 2, TotalPrice: 2000, CostPrice: 500,
		}},
		Shipment: &model.ShipmentInfo{ProviderID: "provider-1", ProviderFee: 4000, FeeDifference: -6000},
		Refund:   &model.RefundInfo{Key: "refund-1", Amount: 2000, RefundedAt: time.Now()},
	}
	if err := orders.Save(order); err != nil {
		t.Fatal(err)
	}

	analytics := NewPostgresAnalyticsRepository(pool)
	now := time.Now().UTC()
	for _, event := range []model.AnalyticsEvent{
		{OccurredAt: now, Event: "product_view", SessionID: "session-aaa"},
		{OccurredAt: now, Event: "add_to_cart", SessionID: "session-aaa"},
		{OccurredAt: now, Event: "checkout_started", SessionID: "session-bbb"},
	} {
		if err := analytics.Record(event); err != nil {
			t.Fatal(err)
		}
	}

	summary, err := analytics.Summary(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if summary.Funnel.Views != 1 || summary.Funnel.AddToCart != 1 || summary.Funnel.CheckoutStarted != 1 {
		t.Errorf("funnel = %+v", summary.Funnel)
	}
	if summary.Funnel.Orders != 1 || summary.Funnel.Paid != 1 || summary.PaidOrders != 1 {
		t.Errorf("order funnel = %+v", summary.Funnel)
	}
	if summary.Revenue != 12000 || summary.COGS != 1000 {
		t.Errorf("revenue/cogs = %d/%d", summary.Revenue, summary.COGS)
	}
	if summary.ProviderFee != 4000 || summary.FeeDifference != -6000 || summary.Subsidy != 5000 {
		t.Errorf("shipping metrics = %+v", summary)
	}
	if summary.Refunds != 2000 {
		t.Errorf("refunds = %d, want 2000", summary.Refunds)
	}
	// 12000 revenue - 1000 COGS - 4000 provider fee - 2000 refund
	if summary.CM != 5000 {
		t.Errorf("CM = %d, want 5000", summary.CM)
	}
	if summary.AOV != 12000 || summary.CMperOrder != 5000 {
		t.Errorf("AOV/CM per order = %d/%d", summary.AOV, summary.CMperOrder)
	}
}
