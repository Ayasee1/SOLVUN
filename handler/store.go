package handler

import "github.com/gofiber/fiber/v2"

// StoreConfigHandler exposes public storefront configuration. The Midtrans
// client key and the Turnstile site key are public by design; the Turnstile
// secret stays on the server.
type StoreConfigHandler struct {
	midtransClientKey string
	midtransEnv       string
	turnstileSiteKey  string
	turnstileEnabled  bool
}

func NewStoreConfigHandler(clientKey, env, turnstileSiteKey string, turnstileEnabled bool) *StoreConfigHandler {
	return &StoreConfigHandler{
		midtransClientKey: clientKey,
		midtransEnv:       env,
		turnstileSiteKey:  turnstileSiteKey,
		turnstileEnabled:  turnstileEnabled,
	}
}

func (h *StoreConfigHandler) Get(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"midtrans_client_key": h.midtransClientKey,
		"midtrans_env":        h.midtransEnv,
		"turnstile_site_key":  h.turnstileSiteKey,
		"turnstile_enabled":   h.turnstileEnabled,
	})
}
