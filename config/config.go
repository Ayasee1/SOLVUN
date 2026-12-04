package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port              string
	DatabaseURL       string
	CatalogDir        string
	MidtransServerKey string
	MidtransClientKey string
	MidtransEnv       string
	// Turnstile gates checkout. Secret is server-only; SiteKey is public and
	// returned by /store/config. Hostnames are the exact frontend hostnames
	// siteverify must report (no localhost in production).
	TurnstileSecret    string
	TurnstileSiteKey   string
	TurnstileHostnames []string
	// email. Resend wins when set, then SMTP, otherwise emails are only logged.
	ResendAPIKey string
	SMTPHost     string
	SMTPPort     string
	SMTPUser     string
	SMTPPass     string
	MailFrom     string
	// shipping: provider is "biteship", "flat" or "disabled".
	ShippingProvider      string
	ShippingFlatRates     string
	BiteshipAPIKey        string
	BiteshipBaseURL       string
	StoreOriginPostalCode string
	StoreOriginLat        float64
	StoreOriginLon        float64
	StoreOriginContact    string
	StoreOriginPhone      string
	StoreOriginAddress    string
	StoreCollectionMethod string
	// StoreBaseURL is the public base URL of the store, used for payment
	// redirects and links inside emails.
	StoreBaseURL string
	// CORSOrigins is a comma-separated list of allowed browser origins.
	// Empty means "*" (development only).
	CORSOrigins string
	// MidtransExpiryMinutes shortens the Snap payment window. 0 keeps the
	// Midtrans default (24 hours); a small value is handy to test expiry.
	MidtransExpiryMinutes int
	// OrderPendingTTLMinutes is how long an unpaid order keeps its stock
	// reserved before the sweeper expires it.
	OrderPendingTTLMinutes int
	// OrderSweepIntervalSeconds is how often the sweeper looks for stale orders.
	OrderSweepIntervalSeconds int
	// AdminEmail and AdminPasswordHash are the single operator credentials for
	// /admin. AdminPasswordHash must be a bcrypt hash; see cmd/hashpw.
	AdminEmail        string
	AdminPasswordHash string
	// AdminSessionTTLMinutes is how long an admin session cookie stays valid.
	AdminSessionTTLMinutes int
	// AdminCookieSecure marks the session cookie Secure. Keep it true in
	// production; browsers still accept Secure cookies on http://localhost.
	AdminCookieSecure bool
	// TrustProxy makes the API read the client IP from X-Forwarded-For, but
	// only when the request comes from 127.0.0.1 or ::1. Enable it when nginx
	// runs on the same host; leave it off when the API is directly reachable.
	TrustProxy bool
	// RateLimitEnabled blocks a client that floods a public endpoint. Limits
	// are per client and per route; see routes.SetupRoutes.
	RateLimitEnabled bool
	// OpsEmail receives the periodic digest of orders that need a human
	// (refunds to issue, paid orders without a shipment). Empty disables it.
	OpsEmail string
	// OpsAlertIntervalHours is how often the digest is sent (default 24).
	OpsAlertIntervalHours int
	// OpsAlertGraceMinutes keeps brand-new paid orders out of the digest while
	// the normal settlement path is still creating their shipment (default 10).
	OpsAlertGraceMinutes int
	// ShipmentRetry* control the background job that retries shipment creation
	// for paid orders whose provider call failed.
	ShipmentRetryEnabled         bool
	ShipmentRetryMaxAttempts     int
	ShipmentRetryIntervalMinutes int
	// AnalyticsRetentionDays deletes behaviour events and experiment exposures
	// older than this. 0 keeps them forever. Orders are never deleted here.
	AnalyticsRetentionDays int
	// MediaDir stores uploaded product images. It is served at /media and left
	// empty to disable uploads.
	MediaDir string
	// BiteshipWebhookToken, when set, is required on the shipping webhook via
	// ?token= or the X-Webhook-Token header. Biteship does not sign payloads, so
	// this shared secret is the gate that keeps random callers out.
	BiteshipWebhookToken string
}

// Load reads configuration from the environment, falling back to safe defaults.
func Load() Config {
	return Config{
		Port:                  getEnv("PORT", "3000"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		CatalogDir:            getEnv("CATALOG_DIR", "catalog"),
		MidtransServerKey:     os.Getenv("MIDTRANS_SERVER_KEY"),
		MidtransClientKey:     os.Getenv("MIDTRANS_CLIENT_KEY"),
		MidtransEnv:           getEnv("MIDTRANS_ENV", "sandbox"),
		MidtransExpiryMinutes: getEnvInt("MIDTRANS_EXPIRY_MINUTES", 0),
		TurnstileSecret:       strings.TrimSpace(os.Getenv("TURNSTILE_SECRET")),
		TurnstileSiteKey:      strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileHostnames:    splitCSV(os.Getenv("TURNSTILE_HOSTNAMES")),

		OrderPendingTTLMinutes:    getEnvInt("ORDER_PENDING_TTL_MINUTES", 20),
		OrderSweepIntervalSeconds: getEnvInt("ORDER_SWEEP_INTERVAL_SECONDS", 60),

		AdminEmail:             strings.TrimSpace(os.Getenv("ADMIN_EMAIL")),
		AdminPasswordHash:      strings.TrimSpace(os.Getenv("ADMIN_PASSWORD_HASH")),
		AdminSessionTTLMinutes: getEnvInt("ADMIN_SESSION_TTL_MINUTES", 720),
		AdminCookieSecure:      getEnvBool("ADMIN_COOKIE_SECURE", true),
		TrustProxy:             getEnvBool("TRUST_PROXY", false),
		RateLimitEnabled:       getEnvBool("RATE_LIMIT_ENABLED", true),

		AnalyticsRetentionDays: getEnvInt("ANALYTICS_RETENTION_DAYS", 180),

		OpsEmail:              strings.TrimSpace(os.Getenv("OPS_EMAIL")),
		OpsAlertIntervalHours: getEnvInt("OPS_ALERT_INTERVAL_HOURS", 24),
		OpsAlertGraceMinutes:  getEnvInt("OPS_ALERT_GRACE_MINUTES", 10),

		ShipmentRetryEnabled:         getEnvBool("SHIPMENT_RETRY_ENABLED", true),
		ShipmentRetryMaxAttempts:     getEnvInt("SHIPMENT_RETRY_MAX_ATTEMPTS", 5),
		ShipmentRetryIntervalMinutes: getEnvInt("SHIPMENT_RETRY_INTERVAL_MINUTES", 10),

		MediaDir:             strings.TrimSpace(os.Getenv("MEDIA_DIR")),
		BiteshipWebhookToken: strings.TrimSpace(os.Getenv("BITESHIP_WEBHOOK_TOKEN")),

		ResendAPIKey: os.Getenv("RESEND_API_KEY"),
		SMTPHost:     os.Getenv("SMTP_HOST"),
		SMTPPort:     getEnv("SMTP_PORT", "587"),
		SMTPUser:     os.Getenv("SMTP_USER"),
		SMTPPass:     os.Getenv("SMTP_PASS"),
		MailFrom:     getEnv("MAIL_FROM", "Solvun <no-reply@solvun.local>"),

		ShippingProvider:      os.Getenv("SHIPPING_PROVIDER"),
		ShippingFlatRates:     os.Getenv("SHIPPING_FLAT_RATES"),
		BiteshipAPIKey:        os.Getenv("BITESHIP_API_KEY"),
		BiteshipBaseURL:       getEnv("BITESHIP_BASE_URL", "https://api.biteship.com"),
		StoreOriginPostalCode: os.Getenv("STORE_ORIGIN_POSTAL_CODE"),
		StoreOriginLat:        getEnvFloat("STORE_ORIGIN_LAT", 0),
		StoreOriginLon:        getEnvFloat("STORE_ORIGIN_LON", 0),
		StoreOriginContact:    getEnv("STORE_ORIGIN_CONTACT", "Solvun"),
		StoreOriginPhone:      getEnv("STORE_ORIGIN_PHONE", ""),
		StoreOriginAddress:    getEnv("STORE_ORIGIN_ADDRESS", ""),
		StoreCollectionMethod: getEnv("STORE_COLLECTION_METHOD", "pickup"),
		StoreBaseURL:          getEnv("STORE_BASE_URL", "http://localhost:3000"),
		CORSOrigins:           os.Getenv("CORS_ORIGINS"),
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	if value := os.Getenv(key); value != "" {
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			return f
		}
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if value := os.Getenv(key); value != "" {
		if n, err := strconv.Atoi(value); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	switch strings.ToLower(value) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

// PaymentWindowExceedsOrderTTL reports whether the Midtrans payment window is
// longer than the order reservation TTL. When it is, a customer can pay after
// the sweeper released the stock, which only ends in a refund.
func (c Config) PaymentWindowExceedsOrderTTL() bool {
	expiry := c.MidtransExpiryMinutes
	if expiry <= 0 {
		// Midtrans defaults to a 24 hour Snap window.
		expiry = 24 * 60
	}
	return expiry > c.OrderPendingTTLMinutes
}

// splitCSV trims and drops empty values from a comma-separated setting.
func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// AllowedOrigins returns the configured CORS origins, or ["*"] when unset.
func (c Config) AllowedOrigins() []string {
	if strings.TrimSpace(c.CORSOrigins) == "" {
		return []string{"*"}
	}
	return splitCSV(c.CORSOrigins)
}
