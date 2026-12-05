package handler_test

import (
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
)

func TestCreateOrderWithVariant(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")

	if err := flow.products.SetProductVariants(1, []model.ProductVariant{
		{Name: "30 ml", Price: 150000, Stock: 3, WeightGram: 200, CostPrice: 50000, IsAvailable: true},
		{Name: "50 ml", Price: 220000, Stock: 2, WeightGram: 300, CostPrice: 70000, IsAvailable: true},
	}); err != nil {
		t.Fatal(err)
	}
	product, err := flow.products.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	variant := product.Variants[0]

	order := validOrder(model.Item{ID: 1, VariantID: variant.ID, Qty: 2})
	resp, created := postOrderModel(t, flow.app, order)
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if created.Total != 300000 {
		t.Errorf("total = %d, want 300000", created.Total)
	}
	if len(created.OrderItem) != 1 {
		t.Fatalf("items = %+v", created.OrderItem)
	}
	item := created.OrderItem[0]
	if item.VariantID != variant.ID || item.VariantName != "30 ml" {
		t.Errorf("variant snapshot = %+v", item)
	}
	if item.Price != 150000 || item.CostPrice != 50000 || item.WeightGram != 200 {
		t.Errorf("item snapshot = %+v", item)
	}
	stored, err := flow.products.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Variants[0].Stock != 1 {
		t.Errorf("variant stock = %d, want 1", stored.Variants[0].Stock)
	}
	if stored.Stock != 3 {
		t.Errorf("aggregate stock = %d, want 3", stored.Stock)
	}
}

func TestCreateOrderRequiresVariantChoice(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	if err := flow.products.SetProductVariants(1, []model.ProductVariant{
		{Name: "30 ml", Price: 150000, Stock: 3, WeightGram: 200, IsAvailable: true},
		{Name: "50 ml", Price: 220000, Stock: 2, WeightGram: 300, IsAvailable: true},
	}); err != nil {
		t.Fatal(err)
	}
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("", "", nil))
	// A line without a size cannot be fulfilled; the browser refreshes the cart.
	if resp.StatusCode != fiber.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	if payload["code"] != "cart_changed" {
		t.Errorf("code = %v", payload["code"])
	}
}
