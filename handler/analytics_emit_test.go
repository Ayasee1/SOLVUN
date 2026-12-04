package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
	"golearn/repository"
	"golearn/shipping"
)

func eventNamed(t *testing.T, repo *repository.MemoryAnalyticsRepository, name string) model.AnalyticsEvent {
	t.Helper()
	for _, event := range repo.Events() {
		if event.Event == name {
			return event
		}
	}
	t.Fatalf("event %q was not recorded", name)
	return model.AnalyticsEvent{}
}

func countNamed(repo *repository.MemoryAnalyticsRepository, name string) int {
	count := 0
	for _, event := range repo.Events() {
		if event.Event == name {
			count++
		}
	}
	return count
}

func TestServerEventsForShippingAndPayment(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	analytics := repository.NewMemoryAnalyticsRepository()
	flow.orderHandler.SetAnalyticsRepository(analytics)

	policy := repository.NewMemoryShippingSettingsRepository()
	if err := policy.Update(shipping.Policy{Enabled: true, Threshold: 1, MaxSubsidy: 5000}); err != nil {
		t.Fatal(err)
	}
	flow.orderHandler.SetShippingPolicy(policy)

	created := postOrderWithSession(t, flow.app, model.Item{ID: 1, Qty: 2}, "session-flow-1234")
	if created.ID.String() == "" {
		t.Fatal("order was not created")
	}

	free := eventNamed(t, analytics, "free_shipping_applied")
	if free.SessionID != "session-flow-1234" || free.Source != "server" {
		t.Errorf("free shipping event = %+v", free)
	}
	if asInt(free.Properties["subsidy"]) != 5000 {
		t.Errorf("subsidy = %v, want 5000", free.Properties["subsidy"])
	}

	// 2 x 1000 items + 25000 shipping - 5000 subsidy.
	flow.gateway.status = settlement("22000.00")
	if resp := notify(t, flow.app, created.ID); resp.StatusCode != fiber.StatusOK {
		t.Fatalf("notification status = %d", resp.StatusCode)
	}
	paid := eventNamed(t, analytics, "order_paid")
	if paid.SessionID != "session-flow-1234" || paid.Source != "server" {
		t.Errorf("paid event = %+v", paid)
	}
	if asInt(paid.Properties["total"]) != 22000 {
		t.Errorf("paid total = %v, want 22000", paid.Properties["total"])
	}

	// A duplicate settlement must not create a second paid event.
	flow.gateway.status = settlement("22000.00")
	if resp := notify(t, flow.app, created.ID); resp.StatusCode != fiber.StatusOK {
		t.Fatalf("duplicate notification status = %d", resp.StatusCode)
	}
	if got := countNamed(analytics, "order_paid"); got != 1 {
		t.Errorf("order_paid events = %d, want 1", got)
	}
}

func TestServerEventsForDeliveryAndRefund(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	analytics := repository.NewMemoryAnalyticsRepository()
	flow.orderHandler.SetAnalyticsRepository(analytics)

	created := postOrderWithSession(t, flow.app, model.Item{ID: 1, Qty: 2}, "session-flow-5678")

	flow.gateway.status = settlement("27000.00")
	if resp := notify(t, flow.app, created.ID); resp.StatusCode != fiber.StatusOK {
		t.Fatalf("notification status = %d", resp.StatusCode)
	}
	stored, err := flow.orders.FindByID(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Shipment == nil || stored.Shipment.ProviderID == "" {
		t.Fatal("shipment was not created")
	}

	flow.shipping.tracking = &shipping.Shipment{
		ID: stored.Shipment.ProviderID, WaybillID: "WYB-123", Status: "delivered",
	}
	resp := postJSON(t, flow.app, "/shipping/notification", map[string]string{
		"order_id": stored.Shipment.ProviderID,
	})
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("shipping webhook status = %d", resp.StatusCode)
	}
	delivered := eventNamed(t, analytics, "delivered")
	if delivered.Properties["shipment_status"] != "delivered" {
		t.Errorf("delivered properties = %+v", delivered.Properties)
	}

	if _, _, err := flow.orders.TransitionStatus(created.ID, model.OrderStatusPaid, model.OrderStatusNeedsRefund); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, "/admin/orders/"+created.ID.String()+"/refund", nil)
	if resp, err := flow.app.Test(req); err != nil || resp.StatusCode != fiber.StatusOK {
		t.Fatalf("refund status = %v, %v", resp, err)
	}
	refund := eventNamed(t, analytics, "refund")
	if asInt(refund.Properties["amount"]) != 27000 {
		t.Errorf("refund amount = %v, want 27000", refund.Properties["amount"])
	}
}

func postOrderWithSession(t *testing.T, app *fiber.App, item model.Item, session string) model.UserOrder {
	t.Helper()
	body := map[string]any{
		"username":             "budi",
		"email":                "b@mail.com",
		"phone":                "0812",
		"address":              model.Address{Street: "Jl Mawar", City: "Bandung", State: "Jabar", ZipCode: "40123", Longitude: 107.6, Latitude: -6.9},
		"order_item":           []model.Item{item},
		"courier":              "jne",
		"courier_service":      "reg",
		"analytics_session_id": session,
	}
	resp := postJSON(t, app, "/orders", body)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("create order status = %d, want 201", resp.StatusCode)
	}
	var created model.UserOrder
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	return created
}

func asInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	}
	return 0
}
