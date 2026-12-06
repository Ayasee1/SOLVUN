package handler

import (
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
	"golearn/repository"
)

const (
	maxAnalyticsBatch = 25
	maxAnalyticsProps = 4 << 10
)

// clientEvents are the only events the public endpoint accepts. Canonical
// order/payment/shipment events are written server-side, so a browser cannot
// fake a paid order or a refund.
var clientEvents = map[string]struct{}{
	"product_view":         {},
	"add_to_cart":          {},
	"checkout_started":     {},
	"shipping_rates_shown": {},
	"shipping_selected":    {},
	"order_created":        {},
}

var analyticsDevices = map[string]struct{}{
	"mobile": {}, "tablet": {}, "desktop": {}, "": {},
}

type AnalyticsHandler struct {
	repo repository.AnalyticsRepository
}

func NewAnalyticsHandler(repo repository.AnalyticsRepository) *AnalyticsHandler {
	return &AnalyticsHandler{repo: repo}
}

type analyticsEventRequest struct {
	Event          string         `json:"event"`
	SessionID      string         `json:"session_id"`
	Path           string         `json:"path"`
	Properties     map[string]any `json:"properties"`
	IdempotencyKey string         `json:"idempotency_key"`
	Referrer       string         `json:"referrer"`
	UTMSource      string         `json:"utm_source"`
	UTMMedium      string         `json:"utm_medium"`
	UTMCampaign    string         `json:"utm_campaign"`
	Device         string         `json:"device"`
	ConsentVersion string         `json:"consent_version"`
}

// Record accepts a small batch of browser events. A missing table or database
// error returns 500; the client tracker is best-effort and does not block the
// storefront.
func (h *AnalyticsHandler) Record(c *fiber.Ctx) error {
	var payload struct {
		Events []analyticsEventRequest `json:"events"`
	}
	if err := c.BodyParser(&payload); err != nil || len(payload.Events) == 0 || len(payload.Events) > maxAnalyticsBatch {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid events payload",
		})
	}

	for _, item := range payload.Events {
		if _, ok := clientEvents[item.Event]; !ok {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Unknown event",
			})
		}
		item.SessionID = strings.TrimSpace(item.SessionID)
		if len(item.SessionID) < 8 || len(item.SessionID) > 100 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid session id",
			})
		}
		item.Path = strings.TrimSpace(item.Path)
		if len(item.Path) > 300 {
			item.Path = item.Path[:300]
		}
		properties, err := json.Marshal(item.Properties)
		if err != nil || len(properties) > maxAnalyticsProps {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Event properties are too large",
			})
		}
		item.IdempotencyKey = strings.TrimSpace(item.IdempotencyKey)
		if len(item.IdempotencyKey) > 100 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid idempotency key",
			})
		}
		item.Device = strings.ToLower(strings.TrimSpace(item.Device))
		if _, ok := analyticsDevices[item.Device]; !ok {
			item.Device = ""
		}

		if err := h.repo.Record(model.AnalyticsEvent{
			OccurredAt:     time.Now().UTC(),
			Event:          item.Event,
			SessionID:      item.SessionID,
			Path:           item.Path,
			Properties:     item.Properties,
			IdempotencyKey: item.IdempotencyKey,
			Referrer:       truncate(item.Referrer, 500),
			UTMSource:      truncate(item.UTMSource, 100),
			UTMMedium:      truncate(item.UTMMedium, 100),
			UTMCampaign:    truncate(item.UTMCampaign, 100),
			Device:         item.Device,
			ConsentVersion: truncate(item.ConsentVersion, 20),
			Source:         "client",
		}); err != nil {
			log.Printf("failed to record analytics event %s: %v", item.Event, err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to record event",
			})
		}
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func truncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) > limit {
		return value[:limit]
	}
	return value
}

// Summary is the admin Insights endpoint. The window is in days and is capped
// so a query cannot scan the entire table.
func (h *AnalyticsHandler) Summary(c *fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days", "30"))
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	summary, err := h.repo.Summary(since)
	if err != nil {
		log.Printf("analytics summary failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load analytics",
		})
	}
	summary.Days = days
	return c.JSON(summary)
}

// Shipping exposes paid-order shipping economics per courier and per zone. It
// is a separate endpoint so the Insights page can load it independently.
func (h *AnalyticsHandler) Shipping(c *fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days", "90"))
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	economics, err := h.repo.ShippingEconomics(since)
	if err != nil {
		log.Printf("shipping economics failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load shipping economics",
		})
	}
	economics.Days = days
	return c.JSON(economics)
}

// ShippingCostModel exposes the shadow cost model: observed provider cost by
// zone and weight band, plus a conservative subsidy recommendation. It never
// changes checkout prices by itself.
func (h *AnalyticsHandler) ShippingCostModel(c *fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days", "365"))
	if days < 1 {
		days = 1
	}
	if days > 730 {
		days = 730
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	model, err := h.repo.ShippingCostModel(since)
	if err != nil {
		log.Printf("shipping cost model failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load shipping cost model",
		})
	}
	model.Days = days
	return c.JSON(model)
}

// Products exposes paid sales by product and by size. Gross margin here is
// revenue minus HPP only; order-level shipping and gateway costs are reported
// on the summary instead of being allocated per line.
func (h *AnalyticsHandler) Products(c *fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days", "90"))
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	report, err := h.repo.ProductPerformance(since)
	if err != nil {
		log.Printf("product performance failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load product performance",
		})
	}
	report.Days = days
	return c.JSON(report)
}

// ProductFunnel breaks the browser funnel down by product. Views and adds are
// unique sessions per product; paid numbers come from orders. Checkout started
// stays session-level and is not attributed here.
func (h *AnalyticsHandler) ProductFunnel(c *fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days", "30"))
	if days < 1 {
		days = 1
	}
	if days > 365 {
		days = 365
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	report, err := h.repo.ProductFunnel(since)
	if err != nil {
		log.Printf("product funnel failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load product funnel",
		})
	}
	report.Days = days
	return c.JSON(report)
}
