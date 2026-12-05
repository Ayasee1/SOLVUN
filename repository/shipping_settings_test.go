package repository

import (
	"context"
	"testing"
	"time"

	"golearn/shipping"
)

func TestMemoryShippingPolicyVersioning(t *testing.T) {
	repo := NewMemoryShippingSettingsRepository()

	if err := repo.Update(shipping.Policy{
		Enabled: true, Threshold: 100000, MaxSubsidy: 15000,
		CategoryIDs: []int64{3, 4}, ExcludeCategoryIDs: []int64{9},
	}); err != nil {
		t.Fatal(err)
	}
	versions, err := repo.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].Version != 1 || !versions[0].Active {
		t.Fatalf("versions = %+v", versions)
	}
	policy, err := repo.Get()
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Enabled || policy.Threshold != 100000 || policy.MaxSubsidy != 15000 {
		t.Errorf("policy = %+v", policy)
	}
	if len(policy.CategoryIDs) != 2 || policy.CategoryIDs[1] != 4 || len(policy.ExcludeCategoryIDs) != 1 {
		t.Errorf("category conditions were not kept: %+v", policy)
	}

	// A second save creates a new version and deactivates the first.
	if err := repo.Update(shipping.Policy{Enabled: true, Threshold: 75000, MaxSubsidy: 10000}); err != nil {
		t.Fatal(err)
	}
	versions, _ = repo.List()
	if len(versions) != 2 || versions[0].Version != 2 || !versions[0].Active {
		t.Fatalf("versions after update = %+v", versions)
	}

	// Rollback creates version 3 from version 1 and makes it the only active one.
	rolled, err := repo.Rollback(versions[1].ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if rolled.Version != 3 || !rolled.Active || rolled.Conditions.MinSubtotal != 100000 {
		t.Errorf("rolled back = %+v", rolled)
	}
	active, _ := repo.Active(time.Now())
	if len(active) != 1 || active[0].Version != 3 {
		t.Errorf("active after rollback = %+v", active)
	}

	// Kill switch deactivates everything and blocks lower priorities.
	kill, err := repo.KillSwitch("admin")
	if err != nil {
		t.Fatal(err)
	}
	if kill.Actions.FreeShipping || kill.Version != 4 {
		t.Errorf("kill switch = %+v", kill)
	}
	active, _ = repo.Active(time.Now())
	if len(active) != 1 || active[0].Actions.FreeShipping {
		t.Errorf("active after kill = %+v", active)
	}

	audit, err := repo.Audit(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) < 4 || audit[0].Action != "kill_switch" {
		t.Errorf("audit = %+v", audit)
	}
}

func TestMemoryShippingPolicyScheduleAndDeactivate(t *testing.T) {
	repo := NewMemoryShippingSettingsRepository()
	future := time.Now().Add(time.Hour)
	version, err := repo.CreateVersion(shipping.PolicyVersion{
		Name: "Future", Priority: 50, Active: true, StartsAt: &future,
		Conditions: shipping.PolicyConditions{MinSubtotal: 1},
		Actions:    shipping.PolicyActions{FreeShipping: true, MaxSubsidy: 5000},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	active, _ := repo.Active(time.Now())
	if len(active) != 0 {
		t.Errorf("future policy is active now: %+v", active)
	}
	if err := repo.SetActive(version.ID, false, "admin"); err != nil {
		t.Fatal(err)
	}
	audit, _ := repo.Audit(5)
	if len(audit) < 2 || audit[0].Action != "deactivate" {
		t.Errorf("audit = %+v", audit)
	}
}

func TestPostgresShippingPolicyVersioning(t *testing.T) {
	pool, _ := postgresSettleRepo(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE shipping_policy_audit, shipping_policies RESTART IDENTITY`); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresShippingSettingsRepository(pool)

	if err := repo.Update(shipping.Policy{
		Enabled: true, Threshold: 100000, MaxSubsidy: 15000, ZonePrefixes: []string{"40"}, MaxWeightGram: 5000,
	}); err != nil {
		t.Fatal(err)
	}
	active, err := repo.Active(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || !active[0].Active || active[0].Version != 1 {
		t.Fatalf("active = %+v", active)
	}
	if active[0].Conditions.MinSubtotal != 100000 || active[0].Actions.MaxSubsidy != 15000 {
		t.Errorf("conditions/actions = %+v / %+v", active[0].Conditions, active[0].Actions)
	}

	// A targeted higher-priority rule wins for its zone; the default still wins
	// elsewhere.
	targeted, err := repo.CreateVersion(shipping.PolicyVersion{
		Name: "Bandung promo", Priority: 200, Active: true,
		Conditions: shipping.PolicyConditions{
			MinSubtotal:        50000,
			ZonePrefixes:       []string{"40"},
			CategoryIDs:        []int64{3, 4},
			ExcludeCategoryIDs: []int64{9},
		},
		Actions: shipping.PolicyActions{FreeShipping: true, MaxSubsidy: 20000},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	active, _ = repo.Active(time.Now())
	if len(active) != 2 {
		t.Fatalf("active = %+v", active)
	}
	if active[0].ID != targeted.ID {
		t.Errorf("highest priority = %d, want %d", active[0].ID, targeted.ID)
	}
	if len(active[0].Conditions.CategoryIDs) != 2 || len(active[0].Conditions.ExcludeCategoryIDs) != 1 {
		t.Errorf("category conditions did not survive the round trip: %+v", active[0].Conditions)
	}

	rolled, err := repo.Rollback(active[0].ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if rolled.Version != targeted.Version+1 || !rolled.Active {
		t.Errorf("rollback = %+v", rolled)
	}
	active, _ = repo.Active(time.Now())
	if len(active) != 1 || active[0].ID != rolled.ID {
		t.Errorf("active after rollback = %+v", active)
	}

	kill, err := repo.KillSwitch("admin")
	if err != nil {
		t.Fatal(err)
	}
	if kill.Actions.FreeShipping {
		t.Error("kill switch must disable free shipping")
	}
	audit, err := repo.Audit(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) < 4 || audit[0].Action != "kill_switch" {
		t.Errorf("audit = %+v", audit)
	}

	if _, err := pool.Exec(ctx, `TRUNCATE shipping_policy_audit, shipping_policies RESTART IDENTITY`); err != nil {
		t.Fatal(err)
	}
}
