package handler_test

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func postEmptyWebhook(t *testing.T, app *fiber.App, path string) *http.Response {
	t.Helper()

	req, _ := http.NewRequest(http.MethodPost, path, nil)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// Biteship verifies a new webhook with an empty body before saving the URL.
func TestShippingWebhookVerificationRequest(t *testing.T) {
	t.Run("without token configured", func(t *testing.T) {
		flow := newFlowApp(t, nil, nil, "")
		if resp := postEmptyWebhook(t, flow.app, "/shipping/notification"); resp.StatusCode != fiber.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
	})

	t.Run("token is still required", func(t *testing.T) {
		flow := newFlowApp(t, nil, nil, "")
		flow.orderHandler.SetShippingWebhookToken("s3cret")

		if resp := postEmptyWebhook(t, flow.app, "/shipping/notification"); resp.StatusCode != fiber.StatusUnauthorized {
			t.Fatalf("missing token status = %d, want 401", resp.StatusCode)
		}
		if resp := postEmptyWebhook(t, flow.app, "/shipping/notification?token=s3cret"); resp.StatusCode != fiber.StatusOK {
			t.Fatalf("valid token status = %d, want 200", resp.StatusCode)
		}
	})
}
