package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
)

func TestStoreConfigExposesTurnstile(t *testing.T) {
	app := fiber.New()
	app.Get("/store/config", handler.NewStoreConfigHandler("midtrans-key", "sandbox", "site-key", true).Get)

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/store/config", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var body struct {
		MidtransClientKey string `json:"midtrans_client_key"`
		MidtransEnv       string `json:"midtrans_env"`
		TurnstileSiteKey  string `json:"turnstile_site_key"`
		TurnstileEnabled  bool   `json:"turnstile_enabled"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.MidtransClientKey != "midtrans-key" || body.MidtransEnv != "sandbox" {
		t.Errorf("midtrans config = %+v", body)
	}
	if body.TurnstileSiteKey != "site-key" || !body.TurnstileEnabled {
		t.Errorf("turnstile config = %+v", body)
	}
}
