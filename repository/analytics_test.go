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
		ID:                 uuid.New(),
		Username:           "Analytics",
		Status:             model.OrderStatusPaid,
		Total:              12000,
		ShippingCost:       10000,
		ShippingSubsidy:    5000,
		CreatedAt:          time.Now(),
		Courier:            "jne",
		AnalyticsSessionID: "session-aaa",
		Address:            model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, NameItem: "A", Price: 1000, Qty: 2, TotalPrice: 2000, CostPrice: 500},
			// A second paid line without HPP lowers coverage without changing COGS.
			{ID: 2, NameItem: "B", Price: 0, Qty: 1, TotalPrice: 0, CostPrice: 0},
		},
		Shipment:   &model.ShipmentInfo{ProviderID: "provider-1", ProviderFee: 4000, FeeDifference: -6000},
		Refund:     &model.RefundInfo{Key: "refund-1", Amount: 2000, RefundedAt: time.Now()},
		PaymentFee: 300,
	}
	if err := orders.Save(order); err != nil {
		t.Fatal(err)
	}

	analytics := NewPostgresAnalyticsRepository(pool)
	now := time.Now().UTC()
	for _, event := range []model.AnalyticsEvent{
		{OccurredAt: now, Event: "product_view", SessionID: "session-aaa"},
		{OccurredAt: now, Event: "add_to_cart", SessionID: "session-aaa"},
		{OccurredAt: now, Event: "checkout_started", SessionID: "session-aaa"},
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
	if summary.Funnel.Views != 1 || summary.Funnel.AddToCart != 1 || summary.Funnel.CheckoutStarted != 2 {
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
	// 12000 revenue - 1000 COGS - 4000 provider fee - 2000 refund - 300 fee
	if summary.ProviderCost != 4000 {
		t.Errorf("provider cost used in CM = %d, want 4000", summary.ProviderCost)
	}
	if summary.CM != 4700 {
		t.Errorf("CM = %d, want 4700", summary.CM)
	}
	if summary.AOV != 12000 || summary.CMperOrder != 4700 {
		t.Errorf("AOV/CM per order = %d/%d", summary.AOV, summary.CMperOrder)
	}
	if summary.PaymentFee != 300 || summary.PaymentFeeOrders != 1 {
		t.Errorf("payment fee = %d across %d orders, want 300/1", summary.PaymentFee, summary.PaymentFeeOrders)
	}
	if summary.PaidLines != 2 || summary.PricedLines != 1 || summary.COGSCoveragePct != 50 {
		t.Errorf("COGS coverage = %d/%d (%d%%), want 1/2 (50%%)",
			summary.PricedLines, summary.PaidLines, summary.COGSCoveragePct)
	}
	if summary.Units != 3 || summary.UnitsPerOrder != 3 {
		t.Errorf("units = %d (%.1f/order), want 3 (3/order)", summary.Units, summary.UnitsPerOrder)
	}
	if summary.PaidSessions != 1 {
		t.Errorf("paid sessions = %d, want 1", summary.PaidSessions)
	}
	if summary.PaidSessionsWithView != 1 || summary.PaidSessionsWithCheckout != 1 {
		t.Errorf("matched paid sessions = %d/%d, want 1/1",
			summary.PaidSessionsWithView, summary.PaidSessionsWithCheckout)
	}
	// One paid session reached checkout out of two sessions that started it, so
	// checkout to paid is 50% and cannot exceed 100% by construction.
	if summary.ViewToPaidPct != 100 || summary.CheckoutToPaidPct != 50 {
		t.Errorf("conversion = %.1f%% / %.1f%%, want 100/50",
			summary.ViewToPaidPct, summary.CheckoutToPaidPct)
	}
	if summary.ProviderFeeOrders != 1 {
		t.Errorf("provider fee orders = %d, want 1", summary.ProviderFeeOrders)
	}
	if !summary.CMProvisional {
		t.Error("CM should be provisional while HPP coverage is 50%")
	}
	// 5000 subsidy on 12000 revenue.
	if summary.SubsidyPct != 41.7 {
		t.Errorf("subsidy pct = %.1f, want 41.7", summary.SubsidyPct)
	}
	if summary.RefundedOrders != 1 {
		t.Errorf("refunded orders = %d, want 1", summary.RefundedOrders)
	}

	economics, err := analytics.ShippingEconomics(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(economics.ByCourier) != 1 || len(economics.ByZone) != 1 {
		t.Fatalf("breakdown rows = %d/%d", len(economics.ByCourier), len(economics.ByZone))
	}
	courier := economics.ByCourier[0]
	if courier.Key != "jne" || courier.Paid != 1 || courier.Orders != 1 {
		t.Errorf("courier row = %+v", courier)
	}
	if courier.ShippingCharged != 10000 || courier.Subsidy != 5000 ||
		courier.ProviderFee != 4000 || courier.FeeOrders != 1 ||
		courier.FeeDifference != -6000 || courier.RefundAmount != 2000 ||
		courier.NetShipping != 6000 {
		t.Errorf("courier economics = %+v", courier)
	}
	if zone := economics.ByZone[0]; zone.Key != "40" || zone.Paid != 1 {
		t.Errorf("zone row = %+v", zone)
	}
	if shippingData := economics.Days; shippingData != 0 {
		t.Errorf("days set by repository = %d, want handler to set it", shippingData)
	}
}

func TestPostgresAnalyticsPurgeBefore(t *testing.T) {
	pool, _ := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE analytics_events`); err != nil {
		t.Fatal(err)
	}

	analytics := NewPostgresAnalyticsRepository(pool)
	now := time.Now().UTC()
	for _, event := range []model.AnalyticsEvent{
		{OccurredAt: now.Add(-48 * time.Hour), Event: "product_view", SessionID: "old-session"},
		{OccurredAt: now, Event: "product_view", SessionID: "new-session"},
	} {
		if err := analytics.Record(event); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := analytics.PurgeBefore(now.Add(-24 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	summary, err := analytics.Summary(now.Add(-72 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if summary.Funnel.Views != 1 {
		t.Errorf("views after purge = %d, want 1", summary.Funnel.Views)
	}
}

func TestPostgresShippingCostModel(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE analytics_events`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < 6; i++ {
		order := model.UserOrder{
			ID:              uuid.New(),
			Username:        "Cost model",
			Status:          model.OrderStatusPaid,
			Total:           50000,
			ShippingCost:    20000,
			ShippingSubsidy: 5000,
			Courier:         "jne",
			CreatedAt:       now,
			Address:         model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
			OrderItem: []model.Item{{
				ID: 1, NameItem: "A", Price: 20000, Qty: 2, WeightGram: 500,
			}},
			Shipment: &model.ShipmentInfo{ProviderID: "provider", ProviderFee: 10000 + i*1000},
		}
		if err := orders.Save(order); err != nil {
			t.Fatal(err)
		}
	}
	// A second zone with a single fee: enough to display, too little to trust.
	low := model.UserOrder{
		ID:           uuid.New(),
		Username:     "Low sample",
		Status:       model.OrderStatusPaid,
		Total:        20000,
		ShippingCost: 15000,
		Courier:      "jne",
		CreatedAt:    now,
		Address:      model.Address{City: "Surabaya", State: "Jawa Timur", ZipCode: "60111"},
		OrderItem:    []model.Item{{ID: 1, NameItem: "B", Price: 20000, Qty: 1, WeightGram: 1500}},
		Shipment:     &model.ShipmentInfo{ProviderID: "provider-2", ProviderFee: 9000},
	}
	if err := orders.Save(low); err != nil {
		t.Fatal(err)
	}

	analytics := NewPostgresAnalyticsRepository(pool)
	modelResult, err := analytics.ShippingCostModel(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(modelResult.Buckets) != 2 {
		t.Fatalf("buckets = %+v", modelResult.Buckets)
	}
	bandung := modelResult.Buckets[0]
	if bandung.Zone != "40" || bandung.WeightBucket != "0-1kg" {
		t.Fatalf("bandung bucket = %+v", bandung)
	}
	if bandung.Orders != 6 || bandung.FeeOrders != 6 || bandung.LowSample {
		t.Errorf("bandung sample = %+v", bandung)
	}
	if bandung.CostP50 != 12500 || bandung.CostP90 != 14500 {
		t.Errorf("bandung cost p50/p90 = %d/%d, want 12500/14500", bandung.CostP50, bandung.CostP90)
	}
	if bandung.ChargedP50 != 25000 || bandung.SubsidyP50 != 5000 || bandung.NetP50 != 7500 {
		t.Errorf("bandung charged/subsidy/net = %d/%d/%d", bandung.ChargedP50, bandung.SubsidyP50, bandung.NetP50)
	}
	if bandung.RecommendedMaxSubsidy != 10500 {
		t.Errorf("recommended cap = %d, want 10500", bandung.RecommendedMaxSubsidy)
	}
	surabaya := modelResult.Buckets[1]
	if surabaya.Zone != "60" || !surabaya.LowSample || surabaya.RecommendedMaxSubsidy != 0 {
		t.Errorf("low sample bucket = %+v", surabaya)
	}

	memory, err := NewMemoryAnalyticsRepository().ShippingCostModel(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(memory.Buckets) != 0 {
		t.Errorf("memory buckets = %+v", memory.Buckets)
	}
}

func TestPostgresAnalyticsIgnoresLegacyProviderFee(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE analytics_events`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	order := model.UserOrder{
		ID:           uuid.New(),
		Username:     "Legacy fee",
		Status:       model.OrderStatusPaid,
		Total:        20000,
		ShippingCost: 10000,
		Courier:      "jne",
		CreatedAt:    now,
		Address:      model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, NameItem: "A", Price: 10000, Qty: 2, WeightGram: 500, CostPrice: 500},
		},
		Shipment: &model.ShipmentInfo{
			ProviderID: "provider", ProviderFee: 4000, FeeDifference: -6000,
			FeeSource: "legacy_price_fallback",
		},
	}
	if err := orders.Save(order); err != nil {
		t.Fatal(err)
	}

	analytics := NewPostgresAnalyticsRepository(pool)
	summary, err := analytics.Summary(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if summary.ProviderFee != 0 || summary.ProviderFeeOrders != 0 || summary.FeeDifference != 0 {
		t.Errorf("legacy fee leaked into summary: %+v", summary)
	}
	// 20000 revenue - 1000 COGS - 10000 neutral shipping cost.
	if summary.ProviderCost != 10000 {
		t.Errorf("provider cost = %d, want the neutral 10000 placeholder", summary.ProviderCost)
	}
	if summary.CM != 9000 {
		t.Errorf("CM = %d, want 9000 (legacy fee must not be subtracted)", summary.CM)
	}
	if !summary.CMProvisional {
		t.Error("CM must be provisional when provider cost is unknown")
	}

	economics, err := analytics.ShippingEconomics(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(economics.ByCourier) != 1 || economics.ByCourier[0].FeeOrders != 0 || economics.ByCourier[0].ProviderFee != 0 {
		t.Errorf("legacy fee leaked into shipping economics: %+v", economics.ByCourier)
	}

	costModel, err := analytics.ShippingCostModel(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(costModel.Buckets) != 1 || costModel.Buckets[0].FeeOrders != 0 || !costModel.Buckets[0].LowSample {
		t.Errorf("legacy fee leaked into cost model: %+v", costModel.Buckets)
	}
}

func TestPostgresAnalyticsTrustsHistoricShipmentFee(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	now := time.Now()
	order := model.UserOrder{
		ID:           uuid.New(),
		Username:     "Historic fee",
		Status:       model.OrderStatusPaid,
		Total:        20000,
		ShippingCost: 10000,
		Courier:      "jne",
		CreatedAt:    now,
		Address:      model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, NameItem: "A", Price: 10000, Qty: 2, WeightGram: 500, CostPrice: 500},
		},
		Shipment: &model.ShipmentInfo{
			ProviderID: "provider", ProviderFee: 4000, FeeDifference: -6000,
			FeeSource: "shipment_fee_legacy",
		},
	}
	if err := orders.Save(order); err != nil {
		t.Fatal(err)
	}

	analytics := NewPostgresAnalyticsRepository(pool)
	summary, err := analytics.Summary(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if summary.ProviderFee != 4000 || summary.ProviderFeeOrders != 1 {
		t.Errorf("historic shipment fee was not trusted: %+v", summary)
	}
	// 20000 revenue - 1000 COGS - 4000 provider fee.
	if summary.ProviderCost != 4000 {
		t.Errorf("provider cost = %d, want 4000", summary.ProviderCost)
	}
	if summary.CM != 15000 {
		t.Errorf("CM = %d, want 15000", summary.CM)
	}
}

func TestPostgresProductPerformanceGroupsVariants(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE analytics_events`); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	first := model.UserOrder{
		ID:        uuid.New(),
		Username:  "Variant",
		Status:    model.OrderStatusPaid,
		CreatedAt: now,
		Address:   model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, VariantID: 11, VariantName: "30 ml", NameItem: "Parfum · 30 ml", Price: 150000, Qty: 2, TotalPrice: 300000, CostPrice: 50000},
			{ID: 1, VariantID: 12, VariantName: "50 ml", NameItem: "Parfum · 50 ml", Price: 220000, Qty: 1, TotalPrice: 220000, CostPrice: 70000},
			{ID: 2, NameItem: "Tote", Price: 119000, Qty: 1, TotalPrice: 119000, CostPrice: 13000},
		},
	}
	second := model.UserOrder{
		ID:        uuid.New(),
		Username:  "Variant",
		Email:     "second@mail.com",
		Status:    model.OrderStatusPaid,
		CreatedAt: now,
		Address:   model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, VariantID: 11, VariantName: "30 ml", NameItem: "Parfum · 30 ml", Price: 150000, Qty: 1, TotalPrice: 150000, CostPrice: 50000},
		},
	}
	draft := model.UserOrder{
		ID:        uuid.New(),
		Username:  "Variant",
		Email:     "draft@mail.com",
		Status:    model.OrderStatusPending,
		CreatedAt: now,
		Address:   model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, VariantID: 11, NameItem: "Parfum · 30 ml", Price: 150000, Qty: 9, TotalPrice: 1350000},
		},
	}
	for _, order := range []model.UserOrder{first, second, draft} {
		if err := orders.Save(order); err != nil {
			t.Fatal(err)
		}
	}

	report, err := NewPostgresAnalyticsRepository(pool).ProductPerformance(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Products) != 2 {
		t.Fatalf("products = %+v", report.Products)
	}

	parfum := report.Products[0]
	if parfum.ProductID != 1 || parfum.Name != "Parfum" {
		t.Errorf("top product = %+v", parfum)
	}
	if parfum.Units != 4 || parfum.Revenue != 670000 || parfum.COGS != 220000 {
		t.Errorf("product rollup = units %d revenue %d cogs %d", parfum.Units, parfum.Revenue, parfum.COGS)
	}
	if parfum.GrossMargin != 450000 {
		t.Errorf("gross margin = %d, want 450000", parfum.GrossMargin)
	}
	if parfum.Orders != 2 {
		t.Errorf("orders = %d, want 2 (one order holds two sizes)", parfum.Orders)
	}
	if len(parfum.Variants) != 2 {
		t.Fatalf("variants = %+v", parfum.Variants)
	}
	if parfum.Variants[0].VariantID != 11 || parfum.Variants[0].VariantName != "30 ml" {
		t.Errorf("top variant = %+v", parfum.Variants[0])
	}
	if parfum.Variants[0].Units != 3 || parfum.Variants[0].Orders != 2 {
		t.Errorf("30 ml = %+v", parfum.Variants[0])
	}
	if parfum.Variants[1].VariantID != 12 || parfum.Variants[1].Units != 1 {
		t.Errorf("50 ml = %+v", parfum.Variants[1])
	}

	tote := report.Products[1]
	if tote.ProductID != 2 || len(tote.Variants) != 1 || tote.Variants[0].VariantID != 0 {
		t.Errorf("product without variants = %+v", tote)
	}
}

func TestPostgresProductFunnel(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE analytics_events`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	analytics := NewPostgresAnalyticsRepository(pool)

	events := []model.AnalyticsEvent{
		{OccurredAt: now, Event: "product_view", SessionID: "s1", Properties: map[string]any{"product_id": 1}},
		{OccurredAt: now, Event: "product_view", SessionID: "s2", Properties: map[string]any{"product_id": 1}},
		{OccurredAt: now, Event: "product_view", SessionID: "s3", Properties: map[string]any{"product_id": 2}},
		{OccurredAt: now, Event: "product_view", SessionID: "s4"},
		{OccurredAt: now, Event: "add_to_cart", SessionID: "s1", Properties: map[string]any{"product_id": 1}},
		{OccurredAt: now, Event: "add_to_cart", SessionID: "s5", Properties: map[string]any{"product_id": 1}},
		{OccurredAt: now, Event: "add_to_cart", SessionID: "s6", Properties: map[string]any{"product_id": 2}},
		{OccurredAt: now, Event: "add_to_cart", SessionID: "s7"},
	}
	for _, event := range events {
		if err := analytics.Record(event); err != nil {
			t.Fatal(err)
		}
	}

	paid := model.UserOrder{
		ID:        uuid.New(),
		Username:  "Funnel",
		Status:    model.OrderStatusPaid,
		CreatedAt: now,
		Address:   model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
		OrderItem: []model.Item{
			{ID: 1, NameItem: "A", Price: 1000, Qty: 2, TotalPrice: 2000, CostPrice: 500},
			{ID: 2, NameItem: "B", Price: 500, Qty: 1, TotalPrice: 500, CostPrice: 0},
			{ID: 3, NameItem: "C", Price: 700, Qty: 1, TotalPrice: 700, CostPrice: 0},
		},
	}
	if err := orders.Save(paid); err != nil {
		t.Fatal(err)
	}

	report, err := analytics.ProductFunnel(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Products) != 3 {
		t.Fatalf("products = %+v", report.Products)
	}
	first := report.Products[0]
	if first.ProductID != 1 || first.Views != 2 || first.Added != 2 {
		t.Errorf("top product = %+v", first)
	}
	if first.PaidOrders != 1 || first.Units != 2 || first.Revenue != 2000 {
		t.Errorf("paid numbers = %+v", first)
	}
	second := report.Products[1]
	if second.ProductID != 2 || second.Views != 1 || second.Added != 1 {
		t.Errorf("second product = %+v", second)
	}
	third := report.Products[2]
	if third.ProductID != 3 || third.Views != 0 || third.PaidOrders != 1 {
		t.Errorf("paid-only product = %+v", third)
	}
	if report.UnattributedViews != 1 || report.UnattributedAdds != 1 {
		t.Errorf("unattributed = %d/%d, want 1/1", report.UnattributedViews, report.UnattributedAdds)
	}
}
