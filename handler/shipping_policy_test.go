package handler_test

import (
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
	"golearn/repository"
	"golearn/shipping"
)

func TestCreateOrderAppliesShippingSubsidy(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	policyRepo := repository.NewMemoryShippingSettingsRepository()
	if err := policyRepo.Update(shipping.Policy{
		Enabled:    true,
		Threshold:  1000,
		MaxSubsidy: 10000,
	}); err != nil {
		t.Fatal(err)
	}
	flow.orderHandler.SetShippingPolicy(policyRepo)

	order := validOrder(model.Item{ID: 1, Qty: 1})
	order.Courier = "jne"
	order.CourierService = "reg"
	resp, created := postOrderModel(t, flow.app, order)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if created.ShippingCost != 15000 {
		t.Errorf("shipping cost = %d, want 15000", created.ShippingCost)
	}
	if created.ShippingSubsidy != 10000 {
		t.Errorf("shipping subsidy = %d, want 10000", created.ShippingSubsidy)
	}
	if created.Total != 16000 {
		t.Errorf("total = %d, want 16000", created.Total)
	}
}

func TestCreateOrderWithoutSubsidyBelowThreshold(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	policyRepo := repository.NewMemoryShippingSettingsRepository()
	if err := policyRepo.Update(shipping.Policy{
		Enabled:    true,
		Threshold:  5000,
		MaxSubsidy: 10000,
	}); err != nil {
		t.Fatal(err)
	}
	flow.orderHandler.SetShippingPolicy(policyRepo)

	order := validOrder(model.Item{ID: 1, Qty: 1})
	order.Courier = "jne"
	order.CourierService = "reg"
	resp, created := postOrderModel(t, flow.app, order)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if created.ShippingCost != 25000 || created.ShippingSubsidy != 0 {
		t.Errorf("shipping = %d/%d, want 25000/0", created.ShippingCost, created.ShippingSubsidy)
	}
}
