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
		Shipment:   &model.ShipmentInfo{ProviderID: "provider-x", ProviderFee: 4000, Status: "cancelled"},
		Refund:     &model.RefundInfo{Key: "refund-x", Amount: 2000, RefundedAt: time.Now()},
		PaymentFee: 300,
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
		if row.ProviderFeeOrders != 1 || row.PaidLines != 1 || row.PricedLines != 1 {
			t.Errorf("cost coverage = fee %d, lines %d/%d", row.ProviderFeeOrders, row.PricedLines, row.PaidLines)
		}
		if row.CMProvisional {
			t.Error("CM should not be provisional when fee and HPP are complete")
		}
		// 12000 revenue - 1000 COGS - 4000 provider fee - 2000 refund - 300 fee
		if row.CM != 4700 {
			t.Errorf("CM = %d, want 4700", row.CM)
		}
		if row.PaymentFee != 300 {
			t.Errorf("payment fee = %d, want 300", row.PaymentFee)
		}
		if row.CMperVisitor != 4700 {
			t.Errorf("CM per visitor = %d, want 4700", row.CMperVisitor)
		}
	}
	if !found {
		t.Fatalf("variant %q missing from report", variant)
	}
}

func TestRequiredSamplePerVariant(t *testing.T) {
	narrow := requiredSamplePerVariant(0.05, 0.055)
	wide := requiredSamplePerVariant(0.05, 0.06)
	if narrow <= wide {
		t.Fatalf("5%% lift needs %d per arm, 20%% lift needs %d; narrow should need more", narrow, wide)
	}
	if narrow < 30000 || narrow > 33000 {
		t.Errorf("sample size for 5%% -> 5.5%% = %d, want about 31000", narrow)
	}
	if requiredSamplePerVariant(0, 0.1) != 0 || requiredSamplePerVariant(0.5, 0.5) != 0 {
		t.Error("degenerate rates must not produce a sample size")
	}
}

func TestApplyPowerCheck(t *testing.T) {
	report := &model.ExperimentReport{
		Variants: []model.VariantReport{
			{Key: "control", Exposed: 400, Paid: 20},
			{Key: "treatment", Exposed: 380, Paid: 24},
		},
	}
	applyPowerCheck(report)
	if report.BaselineRatePct != 6 {
		t.Errorf("baseline = %d%%, want 6%%", report.BaselineRatePct)
	}
	if report.RequiredPerVariant <= 0 {
		t.Errorf("required per variant = %d", report.RequiredPerVariant)
	}
	if report.MinExposed != 380 {
		t.Errorf("min exposed = %d, want 380", report.MinExposed)
	}
	if report.EnoughData {
		t.Error("400/380 exposed is not enough for a 10% lift; EnoughData must be false")
	}
}

func TestPostgresExperimentPurgeExposures(t *testing.T) {
	pool, _ := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE experiment_exposures, experiment_assignments, experiments CASCADE`); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresExperimentRepository(pool)
	if _, err := repo.Create(model.Experiment{
		Key:    "purge-test",
		Name:   "Purge test",
		Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Expose("purge-test", "session-old-1", "purge-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Expose("purge-test", "session-old-2", "purge-2"); err != nil {
		t.Fatal(err)
	}

	removed, err := repo.PurgeExposuresBefore(time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	report, err := repo.Report("purge-test", time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range report.Variants {
		if row.Exposed != 0 {
			t.Errorf("%s exposed = %d after purge", row.Key, row.Exposed)
		}
	}
}

func TestPostgresExperimentCMInference(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE experiment_exposures, experiment_assignments, experiments CASCADE`); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresExperimentRepository(pool)
	if _, err := repo.Create(model.Experiment{
		Key: "cm-inference", Name: "CM inference", Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50},
		},
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	counts := map[string]int{}
	for i := 0; i < 200 && (counts["control"] < 30 || counts["treatment"] < 30); i++ {
		session := "inf-session-" + string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))
		variant, err := repo.Assign("cm-inference", session)
		if err != nil {
			t.Fatal(err)
		}
		if variant != "control" && variant != "treatment" {
			continue
		}
		if counts[variant] >= 30 {
			continue
		}
		if _, err := repo.Expose("cm-inference", session, "inf-exp-"+session); err != nil {
			t.Fatal(err)
		}
		base := 10000
		if variant == "treatment" {
			base = 11000
		}
		order := model.UserOrder{
			ID:                 uuid.New(),
			Username:           "Inference",
			Status:             model.OrderStatusPaid,
			Total:              base + counts[variant]*100,
			ShippingCost:       1000,
			Courier:            "jne",
			CreatedAt:          now,
			AnalyticsSessionID: session,
			Address:            model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
			OrderItem: []model.Item{{
				ID: 1, NameItem: "A", Price: 1000, Qty: 1, WeightGram: 500, CostPrice: 500,
			}},
			Shipment: &model.ShipmentInfo{
				ProviderID: "provider", ProviderFee: 500, FeeSource: "shipment_fee",
			},
		}
		if err := orders.Save(order); err != nil {
			t.Fatal(err)
		}
		counts[variant]++
	}
	if counts["control"] != 30 || counts["treatment"] != 30 {
		t.Fatalf("sessions = %+v, want 30 each", counts)
	}

	report, err := repo.Report("cm-inference", now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !report.CMInferenceReady {
		t.Fatal("inference should be ready with 30 sessions per arm")
	}
	var control, treatment model.VariantReport
	for _, row := range report.Variants {
		switch row.Key {
		case "control":
			control = row
		case "treatment":
			treatment = row
		}
	}
	// Control CM/visitor = mean(total) - HPP 500 - provider 500.
	if control.CMperVisitor != 10450 {
		t.Errorf("control CM/visitor = %d, want 10450", control.CMperVisitor)
	}
	if treatment.CMperVisitor != 11450 {
		t.Errorf("treatment CM/visitor = %d, want 11450", treatment.CMperVisitor)
	}
	if treatment.CMDiff != 1000 {
		t.Errorf("diff = %d, want 1000", treatment.CMDiff)
	}
	if treatment.CMDiffCI95Low >= treatment.CMDiff || treatment.CMDiffCI95High <= treatment.CMDiff {
		t.Errorf("CI %d..%d does not bracket the diff", treatment.CMDiffCI95Low, treatment.CMDiffCI95High)
	}
	if treatment.CMDiffPValue >= 0.01 || !treatment.CMDiffReliable {
		t.Errorf("p = %.5f reliable=%v, want <0.01 and reliable", treatment.CMDiffPValue, treatment.CMDiffReliable)
	}
	if control.CMCI95Low >= control.CMperVisitor || control.CMCI95High <= control.CMperVisitor {
		t.Errorf("control CI %d..%d does not bracket %d", control.CMCI95Low, control.CMCI95High, control.CMperVisitor)
	}
}

func TestPostgresExperimentCMInferenceWaitsForSample(t *testing.T) {
	pool, orders := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE experiment_exposures, experiment_assignments, experiments CASCADE`); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresExperimentRepository(pool)
	if _, err := repo.Create(model.Experiment{
		Key: "small-sample", Name: "Small sample", Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50},
		},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	counts := map[string]int{}
	for i := 0; i < 200 && (counts["control"] < 5 || counts["treatment"] < 5); i++ {
		session := "small-session-" + string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))
		variant, err := repo.Assign("small-sample", session)
		if err != nil {
			t.Fatal(err)
		}
		if variant != "control" && variant != "treatment" {
			continue
		}
		if counts[variant] >= 5 {
			continue
		}
		if _, err := repo.Expose("small-sample", session, "small-exp-"+session); err != nil {
			t.Fatal(err)
		}
		order := model.UserOrder{
			ID: uuid.New(), Username: "Small", Status: model.OrderStatusPaid,
			Total: 10000, ShippingCost: 1000, Courier: "jne", CreatedAt: now,
			AnalyticsSessionID: session,
			Address:            model.Address{City: "Bandung", State: "Jawa Barat", ZipCode: "40123"},
			OrderItem:          []model.Item{{ID: 1, NameItem: "A", Price: 1000, Qty: 1, WeightGram: 500, CostPrice: 500}},
			Shipment:           &model.ShipmentInfo{ProviderID: "provider", ProviderFee: 0, FeeSource: "shipment_fee"},
		}
		if err := orders.Save(order); err != nil {
			t.Fatal(err)
		}
		counts[variant]++
	}

	report, err := repo.Report("small-sample", now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if report.CMInferenceReady {
		t.Error("inference must wait for at least 30 sessions per arm")
	}
	for _, row := range report.Variants {
		if row.CMCI95Low != 0 || row.CMCI95High != 0 {
			t.Errorf("CI leaked with a small sample: %+v", row)
		}
	}
}
