package handler

import (
	"errors"
	"testing"
	"time"

	"golearn/repository"
	"golearn/shipping"
)

type failingPolicyRepo struct {
	*repository.MemoryShippingPolicyRepository
	activeErr error
	getPolicy shipping.Policy
	getErr    error
}

func (f *failingPolicyRepo) Active(time.Time) ([]shipping.PolicyVersion, error) {
	return nil, f.activeErr
}

func (f *failingPolicyRepo) Get() (shipping.Policy, error) {
	return f.getPolicy, f.getErr
}

func TestResolveActivePolicyFallsBack(t *testing.T) {
	fallback := shipping.Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000}
	repo := &failingPolicyRepo{
		MemoryShippingPolicyRepository: repository.NewMemoryShippingSettingsRepository(),
		activeErr:                      errors.New("policy table timeout"),
		getPolicy:                      fallback,
	}
	resolved := resolveActivePolicy(repo, shipping.Cart{Subtotal: 150000, WeightGram: 1000, PostalCode: "40123"}, time.Now())
	if !resolved.Enabled || resolved.Threshold != 100000 {
		t.Errorf("fallback policy = %+v", resolved)
	}
}

func TestResolveActivePolicyDisablesWhenBothFail(t *testing.T) {
	repo := &failingPolicyRepo{
		MemoryShippingPolicyRepository: repository.NewMemoryShippingSettingsRepository(),
		activeErr:                      errors.New("db down"),
		getErr:                         errors.New("db down"),
	}
	resolved := resolveActivePolicy(repo, shipping.Cart{Subtotal: 150000, WeightGram: 1000, PostalCode: "40123"}, time.Now())
	if resolved.Enabled || resolved.Threshold != 0 {
		t.Errorf("must degrade to no subsidy, got %+v", resolved)
	}
}

func TestResolveActivePolicyNoMatchingRuleMeansNoSubsidy(t *testing.T) {
	repo := repository.NewMemoryShippingSettingsRepository()
	if _, err := repo.CreateVersion(shipping.PolicyVersion{
		Name: "Bandung only", Active: true,
		Conditions: shipping.PolicyConditions{MinSubtotal: 1, ZonePrefixes: []string{"40"}},
		Actions:    shipping.PolicyActions{FreeShipping: true, MaxSubsidy: 10000},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	resolved := resolveActivePolicy(repo, shipping.Cart{Subtotal: 150000, WeightGram: 1000, PostalCode: "57123"}, time.Now())
	if resolved.Enabled {
		t.Errorf("a non-matching rule must not subsidise: %+v", resolved)
	}
	resolved = resolveActivePolicy(repo, shipping.Cart{Subtotal: 150000, WeightGram: 1000, PostalCode: "40123"}, time.Now())
	if !resolved.Enabled {
		t.Errorf("matching rule was not applied: %+v", resolved)
	}
}
