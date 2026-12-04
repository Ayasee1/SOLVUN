package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/model"
	"golearn/repository"
)

func paymentFeeApp() (*fiber.App, *repository.MemoryPaymentFeeRepository) {
	repo := repository.NewMemoryPaymentFeeRepository()
	h := handler.NewPaymentFeeHandler(repo)
	app := fiber.New()
	app.Get("/admin/payment-fees", h.Get)
	app.Put("/admin/payment-fees", h.Update)
	return app, repo
}

func TestPaymentFeeSettingsValidation(t *testing.T) {
	app, _ := paymentFeeApp()

	req, _ := http.NewRequest(http.MethodGet, "/admin/payment-fees", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("get status = %d, want 200", resp.StatusCode)
	}

	valid := map[string]any{"methods": map[string]any{
		"qris":    map[string]any{"percent_bps": 70, "flat": 0},
		"cstore":  map[string]any{"percent_bps": 0, "flat": 5000},
		"default": map[string]any{"percent_bps": 100, "flat": 1000},
	}}
	raw, _ := json.Marshal(valid)
	req, _ = http.NewRequest(http.MethodPut, "/admin/payment-fees", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("put status = %d, want 200", resp.StatusCode)
	}

	for name, body := range map[string]string{
		"percent too high": `{"methods":{"qris":{"percent_bps":20000}}}`,
		"negative flat":    `{"methods":{"qris":{"flat":-1}}}`,
		"bad key":          `{"methods":{"QRIS Fee":{"flat":1}}}`,
	} {
		req, _ := http.NewRequest(http.MethodPut, "/admin/payment-fees", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusBadRequest {
			t.Errorf("%s status = %d, want 400", name, resp.StatusCode)
		}
	}
}

func TestSettlementRecordsPaymentFee(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	fees := repository.NewMemoryPaymentFeeRepository()
	if err := fees.Update(model.PaymentFeeRules{Methods: map[string]model.FeeRule{
		"qris": {PercentBPS: 70},
	}}); err != nil {
		t.Fatal(err)
	}
	flow.orderHandler.SetPaymentFeeRepository(fees)

	_, created := postOrderModel(t, flow.app, validOrder(model.Item{ID: 1, Qty: 2}))
	flow.gateway.status = settlement("2000.00")

	if resp := notify(t, flow.app, created.ID); resp.StatusCode != fiber.StatusOK {
		t.Fatalf("notification status = %d, want 200", resp.StatusCode)
	}
	stored, err := flow.orders.FindByID(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 0.7% of 2000 is 14.
	if stored.PaymentFee != 14 {
		t.Errorf("payment fee = %d, want 14", stored.PaymentFee)
	}

	// A duplicate notification must not record the fee twice or change it.
	flow.gateway.status = settlement("2000.00")
	if resp := notify(t, flow.app, created.ID); resp.StatusCode != fiber.StatusOK {
		t.Fatalf("duplicate notification status = %d", resp.StatusCode)
	}
	stored, err = flow.orders.FindByID(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PaymentFee != 14 {
		t.Errorf("payment fee after duplicate = %d, want 14", stored.PaymentFee)
	}
}
