package handler

import (
	"testing"
	"time"

	"golearn/model"
	"golearn/repository"
	"golearn/shipping"
)

func TestApplyShippingExperimentUsesAssignedVariant(t *testing.T) {
	repo := repository.NewMemoryExperimentRepository()
	if _, err := repo.Create(model.Experiment{
		Key:    shippingThresholdExperimentKey,
		Name:   "Shipping threshold",
		Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50, Params: map[string]any{"threshold": float64(100000)}},
			{Key: "treatment", Weight: 50, Params: map[string]any{"threshold": float64(50000)}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	base := shipping.Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000}
	session := findVariantSession(t, repo, "treatment")
	policy, variant := applyShippingExperiment(repo, session, base)
	if variant != "treatment" {
		t.Fatalf("variant = %q, want treatment", variant)
	}
	if policy.Threshold != 50000 {
		t.Errorf("threshold = %d, want 50000", policy.Threshold)
	}
	if policy.MaxSubsidy != 15000 {
		t.Errorf("max subsidy = %d, want inherited 15000", policy.MaxSubsidy)
	}

	// Seeing the threshold twice must not count as two exposures.
	applyShippingExperiment(repo, session, base)
	report, err := repo.Report(shippingThresholdExperimentKey, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, row := range report.Variants {
		total += row.Exposed
	}
	if total != 1 {
		t.Errorf("exposed sessions = %d, want 1", total)
	}
}

func TestApplyShippingExperimentIgnoresStoppedOrMissing(t *testing.T) {
	base := shipping.Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000}

	repo := repository.NewMemoryExperimentRepository()
	if _, err := repo.Create(model.Experiment{
		Key:    shippingThresholdExperimentKey,
		Name:   "Stopped",
		Status: "stopped",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50, Params: map[string]any{"threshold": float64(1)}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	policy, variant := applyShippingExperiment(repo, "session-1234", base)
	if variant != "" || policy.Threshold != base.Threshold {
		t.Errorf("stopped experiment applied: variant=%q threshold=%d", variant, policy.Threshold)
	}

	policy, variant = applyShippingExperiment(repository.NewMemoryExperimentRepository(), "session-1234", base)
	if variant != "" || policy.Threshold != base.Threshold {
		t.Errorf("missing experiment applied: variant=%q threshold=%d", variant, policy.Threshold)
	}
}

func findVariantSession(t *testing.T, repo *repository.MemoryExperimentRepository, want string) string {
	t.Helper()
	for i := 0; i < 200; i++ {
		session := "session-" + string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))
		variant, err := repo.Assign(shippingThresholdExperimentKey, session)
		if err != nil {
			t.Fatal(err)
		}
		if variant == want {
			return session
		}
	}
	t.Fatalf("could not find a session assigned to %q", want)
	return ""
}

func TestApplyShippingExperimentCannotReenableDisabledPolicy(t *testing.T) {
	repo := repository.NewMemoryExperimentRepository()
	if _, err := repo.Create(model.Experiment{
		Key:    shippingThresholdExperimentKey,
		Name:   "Trying to bypass a kill switch",
		Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50},
			{Key: "treatment", Weight: 50, Params: map[string]any{
				"enabled": true, "threshold": float64(1), "max_subsidy": float64(10000),
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	base := shipping.Policy{Enabled: false}
	policy, variant := applyShippingExperiment(repo, "session-1234", base)
	if variant != "" {
		t.Errorf("experiment was exposed on a disabled policy: %q", variant)
	}
	if policy.Enabled {
		t.Error("experiment re-enabled a policy blocked by the kill switch")
	}
}
