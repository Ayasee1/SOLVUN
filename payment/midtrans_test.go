package payment

import (
	"net/url"
	"testing"

	"github.com/google/uuid"

	"golearn/model"
)

func testOrder() model.UserOrder {
	return model.UserOrder{
		ID:          uuid.New(),
		AccessToken: "abc+def/ghi=",
		OrderItem:   []model.Item{{ID: 1, NameItem: "Tee", Price: 1000, Qty: 1}},
		Total:       1000,
	}
}

// The order page requires the guest token. Midtrans must send the customer back
// with it, otherwise the page answers 404 right after a successful payment.
func TestChargeRequestFinishURLIncludesGuestToken(t *testing.T) {
	order := testOrder()
	gateway := &MidtransGateway{storeBaseURL: "https://shop.example.com/"}

	request := gateway.chargeRequest(order)
	if request.Callbacks == nil || request.Callbacks.Finish == "" {
		t.Fatal("finish callback is missing")
	}

	want := "https://shop.example.com/order/" + order.ID.String() +
		"?t=" + url.QueryEscape(order.AccessToken)
	if request.Callbacks.Finish != want {
		t.Fatalf("finish = %q, want %q", request.Callbacks.Finish, want)
	}

	parsed, err := url.Parse(request.Callbacks.Finish)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("t") != order.AccessToken {
		t.Errorf("token = %q, want %q", parsed.Query().Get("t"), order.AccessToken)
	}
}

func TestChargeRequestWithoutStoreURLHasNoCallbacks(t *testing.T) {
	gateway := &MidtransGateway{}
	if request := gateway.chargeRequest(testOrder()); request.Callbacks != nil {
		t.Fatalf("callbacks = %+v, want nil", request.Callbacks)
	}
}

func TestChargeRequestWithoutTokenHasNoQuery(t *testing.T) {
	order := testOrder()
	order.AccessToken = ""

	gateway := &MidtransGateway{storeBaseURL: "https://shop.example.com"}
	request := gateway.chargeRequest(order)
	want := "https://shop.example.com/order/" + order.ID.String()
	if request.Callbacks == nil || request.Callbacks.Finish != want {
		t.Fatalf("finish = %+v, want %q", request.Callbacks, want)
	}
}
