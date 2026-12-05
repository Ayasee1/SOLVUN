package handler_test

import (
	"testing"

	"golearn/model"
)

func TestOrderRejectsAStaleSubtotal(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")

	body := quoteOrderBody("", "", nil)
	body["quoted_subtotal"] = 900 // product 1 costs 1000; the customer saw an older price
	resp, payload := postOrderRaw(t, flow.app, body)
	if resp.StatusCode != 409 {
		t.Fatalf("status = %d, want 409, body = %+v", resp.StatusCode, payload)
	}
	if payload["code"] != "cart_changed" {
		t.Errorf("code = %v", payload["code"])
	}
	if stock := stockOf(t, flow.app, 1); stock != 10 {
		t.Errorf("stock = %d, want 10", stock)
	}
}

func TestOrderAcceptsTheQuotedSubtotal(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	body := quoteOrderBody("", "", nil)
	body["quoted_subtotal"] = 1000
	resp, payload := postOrderRaw(t, flow.app, body)
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, body = %+v", resp.StatusCode, payload)
	}
	if payload["total"] != float64(1000) {
		t.Errorf("total = %v", payload["total"])
	}
}

func TestOrderRejectsADeletedProduct(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	if _, err := flow.products.Delete(1); err != nil {
		t.Fatal(err)
	}
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("", "", nil))
	if resp.StatusCode != 409 {
		t.Fatalf("status = %d, want 409, body = %+v", resp.StatusCode, payload)
	}
	if payload["code"] != "cart_changed" {
		t.Errorf("code = %v", payload["code"])
	}
}

func TestOrderRejectsAHiddenProduct(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	hidden := false
	if _, err := flow.products.UpdateProduct(1, model.ProductUpdate{IsAvailable: &hidden}); err != nil {
		t.Fatal(err)
	}
	resp, payload := postOrderRaw(t, flow.app, quoteOrderBody("", "", nil))
	if resp.StatusCode != 409 {
		t.Fatalf("status = %d, want 409, body = %+v", resp.StatusCode, payload)
	}
	if payload["code"] != "cart_changed" {
		t.Errorf("code = %v", payload["code"])
	}
}

func TestOrderRejectsAVanishedVariant(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	if err := flow.products.SetProductVariants(1, []model.ProductVariant{
		{Name: "30 ml", Price: 150000, Stock: 3, WeightGram: 200, IsAvailable: true},
	}); err != nil {
		t.Fatal(err)
	}
	product, err := flow.products.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	body := quoteOrderBody("", "", nil)
	body["order_item"] = []map[string]any{{"id": 1, "variant_id": product.Variants[0].ID + 999, "qty": 1}}
	resp, payload := postOrderRaw(t, flow.app, body)
	if resp.StatusCode != 409 {
		t.Fatalf("status = %d, want 409, body = %+v", resp.StatusCode, payload)
	}
	if payload["code"] != "cart_changed" {
		t.Errorf("code = %v", payload["code"])
	}
}
