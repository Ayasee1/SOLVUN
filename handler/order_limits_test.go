package handler_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"golearn/model"
)

func postCheckout(t *testing.T, app *fiber.App, email string) *http.Response {
	t.Helper()

	order := validOrder(model.Item{ID: 1, Qty: 1})
	order.Email = email
	body, err := json.Marshal(order)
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

// TestCheckoutLimitsUnpaidOrdersPerCustomer covers the common case: one shopper
// cannot keep several unpaid orders (and the stock they reserve) open at once.
func TestCheckoutLimitsUnpaidOrdersPerCustomer(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")

	for i := 0; i < 2; i++ {
		resp := postCheckout(t, flow.app, "hopper@mail.com")
		if resp.StatusCode != fiber.StatusCreated {
			t.Fatalf("checkout %d status = %d, want 201", i+1, resp.StatusCode)
		}
	}

	blocked := postCheckout(t, flow.app, "hopper@mail.com")
	if blocked.StatusCode != fiber.StatusTooManyRequests {
		t.Fatalf("third checkout status = %d, want 429", blocked.StatusCode)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(blocked.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.Error, "unpaid orders") {
		t.Errorf("error = %q, want a message about unpaid orders", body.Error)
	}

	// The rejected checkout ran before stock was reserved, so only the two
	// accepted orders took a unit from the catalogue.
	product, err := flow.products.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if product.Stock != 8 {
		t.Errorf("stock = %d, want 8 (two units reserved)", product.Stock)
	}

	// Another customer is not affected by this email's unpaid orders.
	if resp := postCheckout(t, flow.app, "other@mail.com"); resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("other customer status = %d, want 201", resp.StatusCode)
	}
}

// TestCheckoutCoolsDownRepeatAbandoners covers the expiry side: orders that were
// left unpaid until the sweeper expired them put the customer on a short
// cooldown. Cancelling is free, because it gives the stock back immediately.
func TestCheckoutCoolsDownRepeatAbandoners(t *testing.T) {
	flow := newFlowApp(t, nil, nil, "")

	seed := func(status model.OrderStatus, email, ip string, age time.Duration) {
		t.Helper()
		if err := flow.orders.Save(model.UserOrder{
			ID:        uuid.New(),
			Email:     email,
			ClientIP:  ip,
			Status:    status,
			CreatedAt: time.Now().Add(-age),
		}); err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < 3; i++ {
		seed(model.OrderStatusExpired, "abandoner@mail.com", fmt.Sprintf("192.0.2.%d", i+1), time.Hour)
	}
	if resp := postCheckout(t, flow.app, "abandoner@mail.com"); resp.StatusCode != fiber.StatusTooManyRequests {
		t.Fatalf("abandoner status = %d, want 429", resp.StatusCode)
	}

	for i := 0; i < 4; i++ {
		seed(model.OrderStatusCancelled, "canceller@mail.com", "192.0.2.30", time.Hour)
	}
	if resp := postCheckout(t, flow.app, "canceller@mail.com"); resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("canceller status = %d, want 201", resp.StatusCode)
	}

	// Expired orders older than the window are history, not a cooldown.
	for i := 0; i < 3; i++ {
		seed(model.OrderStatusExpired, "old@mail.com", fmt.Sprintf("192.0.2.4%d", i), 25*time.Hour)
	}
	if resp := postCheckout(t, flow.app, "old@mail.com"); resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("old orders status = %d, want 201", resp.StatusCode)
	}
}
