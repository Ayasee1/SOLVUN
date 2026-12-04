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
	app.Get("/admin/analytics/shipping-model", h.ShippingCostModel)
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

func TestAnalyticsStoresAcquisitionContextAndRejectsServerEvents(t *testing.T) {
	app, repo := analyticsApp()
	body := map[string]any{
		"events": []map[string]any{{
			"event":           "product_view",
			"session_id":      "session-acq-1234",
			"path":            "/product/101",
			"referrer":        "https://example.com/blog/post",
			"utm_source":      "newsletter",
			"utm_medium":      "email",
			"utm_campaign":    "launch",
			"device":          "mobile",
			"consent_version": "v1",
		}},
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, "/events", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}

	events := repo.Events()
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	event := events[0]
	if event.Referrer != "https://example.com/blog/post" ||
		event.UTMSource != "newsletter" || event.UTMMedium != "email" ||
		event.UTMCampaign != "launch" || event.Device != "mobile" ||
		event.ConsentVersion != "v1" {
		t.Errorf("acquisition context = %+v", event)
	}
	if event.Source != "client" {
		t.Errorf("source = %q, want client", event.Source)
	}

	// Canonical order events are server-only.
	raw, _ = json.Marshal(map[string]any{
		"events": []map[string]any{{
			"event": "order_paid", "session_id": "session-acq-1234",
		}},
	})
	req, _ = http.NewRequest(http.MethodPost, "/events", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("server event status = %d, want 400", resp.StatusCode)
	}
}

func TestAnalyticsShippingCostModel(t *testing.T) {
	app, _ := analyticsApp()
	req, _ := http.NewRequest(http.MethodGet, "/admin/analytics/shipping-model?days=365", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var payload struct {
		Days    int              `json:"days"`
		Buckets []map[string]any `json:"buckets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Days != 365 {
		t.Errorf("days = %d, want 365", payload.Days)
	}
	if payload.Buckets == nil {
		t.Errorf("empty buckets must be an array")
	}
}
