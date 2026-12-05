package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func postOrderRaw(t *testing.T, app *fiber.App, body map[string]any) (*http.Response, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, "/orders", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	json.NewDecoder(resp.Body).Decode(&payload)
	return resp, payload
}

func quoteOrderBody(courier, service string, quoted *int) map[string]any {
	body := map[string]any{
		"username": "quote",
		"email":    "quote@mail.com",
		"phone":    "0812",
		"address": map[string]any{
			"street": "Jl Mawar", "city": "Bandung", "state": "Jabar", "zip_code": "40123",
		},
		"courier":         courier,
		"courier_service": service,
		"order_item":      []map[string]any{{"id": 1, "qty": 1}},
	}
	if quoted != nil {
		body["quoted_shipping"] = *quoted
	}
	return body
}

func TestOrderAcceptsTheQuotedShippingPrice(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	quoted := 25000 // the fake provider's jne/reg price
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("jne", "reg", &quoted))
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, body = %+v", resp.StatusCode, payload)
	}
	if payload["shipping_cost"] != float64(25000) {
		t.Errorf("shipping cost = %v, want 25000", payload["shipping_cost"])
	}
}

func TestOrderRejectsAChangedShippingPrice(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	quoted := 18000 // stale quote: the provider now charges 25000
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("jne", "reg", &quoted))
	if resp.StatusCode != 409 {
		t.Fatalf("status = %d, want 409, body = %+v", resp.StatusCode, payload)
	}
	if payload["code"] != "shipping_changed" {
		t.Errorf("code = %v", payload["code"])
	}
	// No reservation may happen when checkout stops.
	if stock := stockOf(t, flow.app, 1); stock != 10 {
		t.Errorf("stock = %d, want 10", stock)
	}
}

func TestOrderRejectsAVanishedShippingOption(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("jne", "same-day", nil))
	if resp.StatusCode != 409 {
		t.Fatalf("status = %d, want 409, body = %+v", resp.StatusCode, payload)
	}
	if payload["code"] != "shipping_changed" {
		t.Errorf("code = %v", payload["code"])
	}
}

func TestOrderWithoutQuoteStillWorksForOlderClients(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("jne", "reg", nil))
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, body = %+v", resp.StatusCode, payload)
	}
}
