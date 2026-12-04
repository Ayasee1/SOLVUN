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

func analyticsApp() (*fiber.App, *repository.MemoryAnalyticsRepository) {
	repo := repository.NewMemoryAnalyticsRepository()
	app := fiber.New()
	h := handler.NewAnalyticsHandler(repo)
	app.Post("/events", h.Record)
	app.Get("/admin/analytics", h.Summary)
	app.Get("/admin/analytics/shipping", h.Shipping)
	return app, repo
}

func TestAnalyticsRecordsEventsAndSummary(t *testing.T) {
	app, _ := analyticsApp()
	body := map[string]any{
		"events": []map[string]any{
			{"event": "product_view", "session_id": "session-1234", "path": "/product/101"},
			{"event": "add_to_cart", "session_id": "session-1234"},
			{"event": "checkout_started", "session_id": "session-5678"},
		},
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, "/events", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusNoContent {
		t.Fatalf("record status = %d, want 204", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, "/admin/analytics?days=1", nil)
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var summary struct {
		Funnel struct {
			Views     int `json:"views"`
			AddToCart int `json:"add_to_cart"`
			Checkout  int `json:"checkout_started"`
		} `json:"funnel"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
		t.Fatal(err)
	}
	if summary.Funnel.Views != 1 || summary.Funnel.AddToCart != 1 || summary.Funnel.Checkout != 1 {
		t.Errorf("funnel = %+v", summary.Funnel)
	}
}

func TestAnalyticsRejectsUnknownEvent(t *testing.T) {
	app, _ := analyticsApp()
	raw, _ := json.Marshal(map[string]any{
		"events": []map[string]any{{"event": "purchase_everything", "session_id": "session-1234"}},
	})
	req, _ := http.NewRequest(http.MethodPost, "/events", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestAnalyticsShippingEconomics(t *testing.T) {
	app, _ := analyticsApp()
	req, _ := http.NewRequest(http.MethodGet, "/admin/analytics/shipping?days=90", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var payload struct {
		Days      int              `json:"days"`
		ByCourier []map[string]any `json:"by_courier"`
		ByZone    []map[string]any `json:"by_zone"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Days != 90 {
		t.Errorf("days = %d, want 90", payload.Days)
	}
	if payload.ByCourier == nil || payload.ByZone == nil {
		t.Errorf("empty breakdown must be an array, got %+v", payload)
	}
}
