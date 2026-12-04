package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/repository"
)

func experimentApp() (*fiber.App, *repository.MemoryExperimentRepository) {
	repo := repository.NewMemoryExperimentRepository()
	h := handler.NewExperimentHandler(repo)
	app := fiber.New()
	app.Post("/experiments/assign", h.Assign)
	app.Post("/experiments/exposure", h.Expose)
	app.Get("/admin/experiments", h.List)
	app.Post("/admin/experiments", h.Create)
	app.Patch("/admin/experiments/:key", h.UpdateStatus)
	app.Get("/admin/experiments/:key/report", h.Report)
	return app, repo
}

func postExperimentJSON(t *testing.T, app *fiber.App, path, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestExperimentCreateValidatesParams(t *testing.T) {
	app, _ := experimentApp()

	valid := `{"key":"shipping-threshold","name":"Shipping threshold","status":"running",
		"variants":[{"key":"control","weight":50,"params":{"threshold":100000}},
		{"key":"treatment","weight":50,"params":{"threshold":75000,"enabled":true}}]}`
	resp := postExperimentJSON(t, app, "/admin/experiments", valid)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("create status = %d, want 201", resp.StatusCode)
	}

	for name, body := range map[string]string{
		"nested param": `{"key":"nested-param","name":"Nested","variants":[
			{"key":"control","weight":50,"params":{"threshold":{"value":1}}},{"key":"treatment","weight":50}]}`,
		"weights": `{"key":"bad-weights","name":"Weights","variants":[
			{"key":"control","weight":50},{"key":"treatment","weight":40}]}`,
		"huge param": `{"key":"huge-param","name":"Huge","variants":[
			{"key":"control","weight":50,"params":{"note":"` + string(bytes.Repeat([]byte("x"), 1100)) + `"}},{"key":"treatment","weight":50}]}`,
	} {
		resp := postExperimentJSON(t, app, "/admin/experiments", body)
		if resp.StatusCode != fiber.StatusBadRequest {
			t.Errorf("%s status = %d, want 400", name, resp.StatusCode)
		}
	}
}

func TestExperimentAssignExposeAndReport(t *testing.T) {
	app, _ := experimentApp()

	resp := postExperimentJSON(t, app, "/admin/experiments",
		`{"key":"checkout-copy","name":"Checkout copy","status":"running","variants":[
			{"key":"control","weight":50},{"key":"treatment","weight":50}]}`)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}

	resp = postExperimentJSON(t, app, "/experiments/assign",
		`{"session_id":"session-1234","keys":["checkout-copy"]}`)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("assign status = %d", resp.StatusCode)
	}
	var assignment struct {
		Assignments map[string]string `json:"assignments"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&assignment); err != nil {
		t.Fatal(err)
	}
	variant := assignment.Assignments["checkout-copy"]
	if variant == "" {
		t.Fatal("no assignment returned")
	}

	resp = postExperimentJSON(t, app, "/experiments/exposure",
		`{"experiment_key":"checkout-copy","session_id":"session-1234","idempotency_key":"exp-1"}`)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("exposure status = %d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, "/admin/experiments/checkout-copy/report?days=30", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Variants []struct {
			Key     string `json:"key"`
			Exposed int    `json:"exposed"`
		} `json:"variants"`
		SRMSuspect bool `json:"srm_suspect"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	for _, row := range report.Variants {
		if row.Key == variant && row.Exposed != 1 {
			t.Errorf("exposed = %d, want 1", row.Exposed)
		}
	}
}
