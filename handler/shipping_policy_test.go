package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/repository"
	"golearn/shipping"
)

func policyApp() (*fiber.App, *repository.MemoryShippingPolicyRepository) {
	repo := repository.NewMemoryShippingSettingsRepository()
	h := handler.NewShippingHandler(nil, repository.NewMemoryProductRepository())
	h.SetPolicyRepository(repo)
	app := fiber.New()
	app.Get("/admin/shipping/policies", h.ListPolicies)
	app.Post("/admin/shipping/policies", h.CreatePolicy)
	app.Patch("/admin/shipping/policies/:id", h.SetPolicyActive)
	app.Post("/admin/shipping/policies/:id/rollback", h.RollbackPolicy)
	app.Get("/admin/shipping/audit", h.PolicyAudit)
	app.Post("/admin/shipping/kill", h.KillSwitch)
	return app, repo
}

func policyJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestShippingPolicyVersionEndpoints(t *testing.T) {
	app, repo := policyApp()

	create := map[string]any{
		"name":     "Bandung promo",
		"priority": 200,
		"active":   true,
		"conditions": map[string]any{
			"min_subtotal":    50000,
			"zone_prefixes":   []string{"40"},
			"max_weight_gram": 5000,
		},
		"actions": map[string]any{
			"free_shipping": true,
			"max_subsidy":   15000,
		},
	}
	req, _ := http.NewRequest(http.MethodPost, "/admin/shipping/policies", bytes.NewReader(policyJSON(t, create)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("create status = %d, want 201", resp.StatusCode)
	}
	var version shipping.PolicyVersion
	if err := json.NewDecoder(resp.Body).Decode(&version); err != nil {
		t.Fatal(err)
	}
	if version.Version != 1 || version.CreatedBy != "admin" || !version.Actions.CheapestOnly {
		t.Errorf("version = %+v", version)
	}

	req, _ = http.NewRequest(http.MethodGet, "/admin/shipping/policies", nil)
	resp, _ = app.Test(req)
	var versions []shipping.PolicyVersion
	if err := json.NewDecoder(resp.Body).Decode(&versions); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 {
		t.Fatalf("versions = %+v", versions)
	}

	// Deactivate, then roll back to the same version.
	req, _ = http.NewRequest(http.MethodPatch, "/admin/shipping/policies/1", bytes.NewReader([]byte(`{"active":false}`)))
	req.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(req); resp.StatusCode != fiber.StatusNoContent {
		t.Fatalf("deactivate status = %d", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPost, "/admin/shipping/policies/1/rollback", nil)
	resp, _ = app.Test(req)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("rollback status = %d", resp.StatusCode)
	}
	var rolled shipping.PolicyVersion
	if err := json.NewDecoder(resp.Body).Decode(&rolled); err != nil {
		t.Fatal(err)
	}
	if rolled.Version != 2 || !rolled.Active {
		t.Errorf("rolled = %+v", rolled)
	}

	// Kill switch wins over everything.
	req, _ = http.NewRequest(http.MethodPost, "/admin/shipping/kill", nil)
	resp, _ = app.Test(req)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("kill status = %d", resp.StatusCode)
	}
	policy, err := repo.Get()
	if err != nil {
		t.Fatal(err)
	}
	if policy.Enabled {
		t.Error("kill switch left free shipping enabled")
	}

	req, _ = http.NewRequest(http.MethodGet, "/admin/shipping/audit?limit=10", nil)
	resp, _ = app.Test(req)
	var audit []shipping.PolicyAudit
	if err := json.NewDecoder(resp.Body).Decode(&audit); err != nil {
		t.Fatal(err)
	}
	if len(audit) < 4 || audit[0].Action != "kill_switch" {
		t.Errorf("audit = %+v", audit)
	}
}

func TestShippingPolicyValidation(t *testing.T) {
	app, _ := policyApp()
	cases := map[string]map[string]any{
		"missing name": {"actions": map[string]any{"free_shipping": true, "max_subsidy": 1000}},
		"zero subsidy with free shipping": {
			"name": "Bad", "actions": map[string]any{"free_shipping": true, "max_subsidy": 0},
		},
		"end before start": {
			"name": "Bad", "priority": 1,
			"starts_at": "2026-12-10T00:00:00Z", "ends_at": "2026-12-01T00:00:00Z",
			"actions": map[string]any{"free_shipping": true, "max_subsidy": 1000},
		},
		"priority too high": {
			"name": "Bad", "priority": 20000,
			"actions": map[string]any{"free_shipping": true, "max_subsidy": 1000},
		},
	}
	for name, body := range cases {
		req, _ := http.NewRequest(http.MethodPost, "/admin/shipping/policies", bytes.NewReader(policyJSON(t, body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusBadRequest {
			t.Errorf("%s status = %d, want 400", name, resp.StatusCode)
		}
	}
}

func TestShippingPolicyCategoryConditionsValidate(t *testing.T) {
	app, _ := policyApp()

	create := map[string]any{
		"name":     "Contradiction",
		"priority": 100,
		"active":   true,
		"conditions": map[string]any{
			"min_subtotal":         1,
			"category_ids":         []int64{3},
			"exclude_category_ids": []int64{3},
		},
		"actions": map[string]any{
			"free_shipping": true,
			"max_subsidy":   15000,
		},
	}
	req, _ := http.NewRequest(http.MethodPost, "/admin/shipping/policies", bytes.NewReader(policyJSON(t, create)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}

	create["name"] = "Normalised"
	create["conditions"] = map[string]any{
		"min_subtotal":         1,
		"category_ids":         []int64{3, 3, 4},
		"exclude_category_ids": []int64{9},
	}
	req, _ = http.NewRequest(http.MethodPost, "/admin/shipping/policies", bytes.NewReader(policyJSON(t, create)))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var created shipping.PolicyVersion
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if len(created.Conditions.CategoryIDs) != 2 {
		t.Errorf("duplicate category ids were not removed: %+v", created.Conditions.CategoryIDs)
	}
}
