package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestHealthReportsInjectedBuild(t *testing.T) {
	previous := BuildVersion
	BuildVersion = "test-sha"
	t.Cleanup(func() { BuildVersion = previous })

	app := fiber.New()
	// Route registration only needs method values; the handlers are not called
	// for /health, so nil is fine here.
	SetupRoutes(app, nil, nil, nil, nil, nil, nil, nil, nil, nil, false)

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/health", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var body struct {
		Status  string `json:"status"`
		Service string `json:"service"`
		Build   string `json:"build"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "ok" || body.Service != "golearn" {
		t.Errorf("body = %+v", body)
	}
	if body.Build != "test-sha" {
		t.Errorf("build = %q, want the injected version", body.Build)
	}
}
