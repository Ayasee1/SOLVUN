package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"golearn/model"
)

func TestMemoryExperimentAssignmentAndExposure(t *testing.T) {
	repo := NewMemoryExperimentRepository()
	experiment, err := repo.Create(model.Experiment{
		Key:    "shipping-copy",
		Name:   "Shipping copy",
		Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if experiment.Key != "shipping-copy" {
		t.Fatalf("key = %q", experiment.Key)
	}

	first, err := repo.Assign("shipping-copy", "session-1234")
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.Assign("shipping-copy", "session-1234")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("assignment changed from %q to %q", first, second)
	}

	exposed, err := repo.Expose("shipping-copy", "session-1234", "exp-1")
	if err != nil {
		t.Fatal(err)
	}
	if exposed != first {
		t.Fatalf("exposure variant = %q, want %q", exposed, first)
	}
	report, err := repo.Report("shipping-copy", time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, variant := range report.Variants {
		total += variant.Exposed
	}
	if total != 1 {
		t.Fatalf("exposed = %d, want 1", total)
	}
}

func TestPostgresExperimentReport(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE experiment_exposures, experiment_assignments, experiments CASCADE`); err != nil {
		t.Fatal(err)
	}

	repo := NewPostgresExperimentRepository(pool)
	if _, err := repo.Create(model.Experiment{
		Key:    "checkout-test",
		Name:   "Checkout test",
		Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Find one session for each arm, then expose it.
	variantBySession := map[string]string{}
	for i := 0; i < 40 && len(variantBySession) < 2; i++ {
		session := "session-" + string(rune('a'+i))
		variant, err := repo.Assign("checkout-test", session)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := variantBySession[variant]; !ok {
			variantBySession[variant] = session
		}
	}
	var session string
	var variant string
	for v, s := range variantBySession {
		session, variant = s, v
		break
	}
	if session == "" {
		t.Fatal("could not find a variant session")
	}
	if _, err := repo.Expose("checkout-test", session, "exp-postgres-1"); err != nil {
		t.Fatal(err)
	}

	order := model.UserOrder{
		ID:                 uuid.New(),
		Username:           "Experiment",
		Status:             model.OrderStatusPaid,
		Total:              12000,
		ShippingCost:       10000,
		CreatedAt:          time.Now(),
		AnalyticsSessionID: session,
		OrderItem: []model.Item{{
			ID: 1, NameItem: "A", Price: 1000, Qty: 2, TotalPrice: 2000, CostPrice: 500,
		}},
		Shipment: &model.ShipmentInfo{ProviderID: "provider-x", ProviderFee: 4000, Status: "cancelled"},
		Refund:   &model.RefundInfo{Key: "refund-x", Amount: 2000, RefundedAt: time.Now()},
	}
	if err := orders.Save(order); err != nil {
		t.Fatal(err)
	}

	report, err := repo.Report("checkout-test", time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range report.Variants {
		if row.Key != variant {
			continue
		}
		found = true
		if row.Exposed != 1 || row.Paid != 1 {
			t.Errorf("variant row = %+v", row)
		}
		if row.Refunded != 1 || row.RefundAmount != 2000 || row.ShipFailed != 1 {
			t.Errorf("guardrails = refunded %d/%d, failed %d", row.Refunded, row.RefundAmount, row.ShipFailed)
		}
		// 12000 revenue - 1000 COGS - 4000 provider fee - 2000 refund
		if row.CM != 5000 {
			t.Errorf("CM = %d, want 5000", row.CM)
		}
		if row.CMperVisitor != 5000 {
			t.Errorf("CM per visitor = %d, want 5000", row.CMperVisitor)
		}
	}
	if !found {
		t.Fatalf("variant %q missing from report", variant)
	}
}
