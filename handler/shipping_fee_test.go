package handler_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"golearn/model"
)

func TestShippingPriceWebhookRecordsFee(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	order := model.UserOrder{
		ID:           uuid.New(),
		Email:        "price@example.com",
		Status:       model.OrderStatusPaid,
		ShippingCost: 18000,
		Courier:      "jne",
		CreatedAt:    time.Now(),
		Shipment:     &model.ShipmentInfo{ProviderID: "provider-1", Status: "confirmed"},
	}
	if err := flow.orders.Save(order); err != nil {
		t.Fatal(err)
	}

	resp := postJSON(t, flow.app, "/shipping/notification", map[string]any{
		"event":        "order.price",
		"order_id":     "provider-1",
		"price":        4000,
		"shipment_fee": 4000,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("price webhook status = %d, want 200", resp.StatusCode)
	}

	stored, err := flow.orders.FindByID(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Shipment == nil {
		t.Fatal("shipment was not stored")
	}
	if stored.Shipment.ProviderFee != 4000 {
		t.Errorf("provider fee = %d, want 4000", stored.Shipment.ProviderFee)
	}
	if stored.Shipment.FeeDifference != -14000 {
		t.Errorf("fee difference = %d, want -14000", stored.Shipment.FeeDifference)
	}
	if stored.Shipment.FeeUpdatedAt == nil {
		t.Error("fee timestamp was not stored")
	}

	// A later status event must keep the fee information.
	resp = postJSON(t, flow.app, "/shipping/notification", map[string]any{
		"event":    "order.status",
		"order_id": "provider-1",
		"status":   "picked",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status webhook = %d, want 200", resp.StatusCode)
	}
	stored, err = flow.orders.FindByID(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Shipment.ProviderFee != 4000 || stored.Shipment.FeeDifference != -14000 {
		t.Errorf("fee was not preserved: %+v", stored.Shipment)
	}
}
