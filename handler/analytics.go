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

var analyticsEvents = map[string]struct{}{
	"product_view":      {},
	"add_to_cart":       {},
	"checkout_started":  {},
	"shipping_selected": {},
	"order_created":     {},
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
		if _, ok := analyticsEvents[item.Event]; !ok {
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

		if err := h.repo.Record(model.AnalyticsEvent{
			OccurredAt:     time.Now().UTC(),
			Event:          item.Event,
			SessionID:      item.SessionID,
			Path:           item.Path,
			Properties:     item.Properties,
			IdempotencyKey: item.IdempotencyKey,
		}); err != nil {
			log.Printf("failed to record analytics event %s: %v", item.Event, err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to record event",
			})
		}
	}

	return c.SendStatus(fiber.StatusNoContent)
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
