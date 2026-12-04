package shipping

import (
	"testing"
	"time"
)

func policyVersion(id int64, priority int, min int, zones []string, free bool) PolicyVersion {
	return PolicyVersion{
		ID: id, Version: int(id), Priority: priority, Active: true,
		Conditions: PolicyConditions{MinSubtotal: min, ZonePrefixes: zones},
		Actions:    PolicyActions{FreeShipping: free, MaxSubsidy: 10000},
	}
}

func TestResolveUsesPriorityAndConditions(t *testing.T) {
	now := time.Now()
	versions := []PolicyVersion{
		policyVersion(1, 10, 0, nil, true),
		policyVersion(2, 20, 100000, []string{"40"}, true),
	}

	high, ok := Resolve(versions, 150000, 1000, "40123", now)
	if !ok || high.ID != 2 {
		t.Fatalf("high priority match = %+v, ok=%v", high, ok)
	}
	low, ok := Resolve(versions, 150000, 1000, "57123", now)
	if !ok || low.ID != 1 {
		t.Fatalf("fallback match = %+v, ok=%v", low, ok)
	}
	if _, ok := Resolve(versions[1:], 50000, 1000, "40123", now); ok {
		t.Error("subtotal below the only policy's threshold matched")
	}
}

func TestResolveDisabledPolicyBlocksLowerPriority(t *testing.T) {
	now := time.Now()
	versions := []PolicyVersion{
		policyVersion(1, 10, 0, nil, true),
		policyVersion(2, 1000, 0, nil, false), // kill switch
	}
	matched, ok := Resolve(versions, 200000, 1000, "40123", now)
	if !ok || matched.ID != 2 {
		t.Fatalf("kill switch was not selected: %+v ok=%v", matched, ok)
	}
	if matched.Policy().Enabled {
		t.Error("matching disabled policy must not subsidise")
	}
}

func TestResolveRespectsSchedule(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	version := policyVersion(1, 10, 0, nil, true)
	version.StartsAt = &future
	if _, ok := Resolve([]PolicyVersion{version}, 100000, 1000, "40123", now); ok {
		t.Error("future policy matched before its start")
	}
	version.StartsAt = nil
	version.EndsAt = &future
	if _, ok := Resolve([]PolicyVersion{version}, 100000, 1000, "40123", now); !ok {
		t.Error("scheduled policy did not match inside its window")
	}
}

func TestPolicyConvertsZeroMinimumToAnyCart(t *testing.T) {
	version := policyVersion(1, 10, 0, nil, true)
	policy := version.Policy()
	if policy.Threshold != 1 {
		t.Errorf("threshold = %d, want 1 so any cart applies", policy.Threshold)
	}
	if !policy.Enabled || policy.MaxSubsidy != 10000 {
		t.Errorf("policy = %+v", policy)
	}
}
