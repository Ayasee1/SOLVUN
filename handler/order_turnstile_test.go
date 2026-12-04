package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/model"
)

type fakeTurnstile struct {
	tokens  []string
	actions []string
}

func (f *fakeTurnstile) Verify(_ context.Context, token, _, action string) error {
	f.tokens = append(f.tokens, token)
	f.actions = append(f.actions, action)
	if token != "ok" {
		return errors.New("rejected")
	}
	return nil
}

func postOrderWithToken(t *testing.T, app *fiber.App, order model.UserOrder, token string) *http.Response {
	t.Helper()

	body, err := json.Marshal(map[string]any{
		"username":              order.Username,
		"email":                 order.Email,
		"phone":                 order.Phone,
		"address":               order.Address,
		"order_item":            order.OrderItem,
		"cf-turnstile-response": token,
	})
	if err != nil {
		t.Fatal(err)
	}

	req, _ := http.NewRequest(http.MethodPost, "/orders", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestCheckoutRequiresTurnstile(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")
	verifier := &fakeTurnstile{}
	flow.orderHandler.SetTurnstileVerifier(verifier)

	order := validOrder(model.Item{ID: 1, Qty: 1})

	missing := postOrderWithToken(t, flow.app, order, "")
	if missing.StatusCode != fiber.StatusForbidden {
		t.Fatalf("missing token status = %d, want 403", missing.StatusCode)
	}
	if stock := mustStock(t, flow); stock != 10 {
		t.Errorf("stock after rejected order = %d, want 10", stock)
	}

	accepted := postOrderWithToken(t, flow.app, order, "ok")
	if accepted.StatusCode != fiber.StatusCreated {
		t.Fatalf("valid token status = %d, want 201", accepted.StatusCode)
	}
	if stock := mustStock(t, flow); stock != 9 {
		t.Errorf("stock after accepted order = %d, want 9", stock)
	}

	rejected := postOrderWithToken(t, flow.app, order, "rejected")
	if rejected.StatusCode != fiber.StatusForbidden {
		t.Fatalf("rejected token status = %d, want 403", rejected.StatusCode)
	}
	if stock := mustStock(t, flow); stock != 9 {
		t.Errorf("stock after second rejection = %d, want 9", stock)
	}

	if len(verifier.actions) != 3 {
		t.Fatalf("verifier calls = %d, want 3", len(verifier.actions))
	}
	for _, action := range verifier.actions {
		if action != "checkout" {
			t.Errorf("action = %q, want checkout", action)
		}
	}
}

func mustStock(t *testing.T, flow *flowApp) int {
	t.Helper()
	product, err := flow.products.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	return product.Stock
}

var _ handler.TurnstileVerifier = (*fakeTurnstile)(nil)
