package handler

import (
	"log"
	"time"

	"golearn/model"
)

// trackOrderEvent writes a canonical server-side event. The session id links it
// to the pseudonymous browser funnel; older orders without one fall back to a
// per-order id so the event is still counted once. Callers must not depend on
// this succeeding: a paid order is more important than telemetry.
func (h *OrderHandler) trackOrderEvent(order model.UserOrder, event string, properties map[string]any) {
	if h.analytics == nil {
		return
	}
	sessionID := order.AnalyticsSessionID
	if sessionID == "" {
		sessionID = "order:" + order.ID.String()
	}
	if properties == nil {
		properties = map[string]any{}
	}
	properties["order_id"] = order.ID.String()
	properties["total"] = order.Total
	if order.Courier != "" {
		properties["courier"] = order.Courier
	}
	if len(order.Address.ZipCode) >= 2 {
		properties["zone"] = order.Address.ZipCode[:2]
	}

	err := h.analytics.Record(model.AnalyticsEvent{
		OccurredAt:     time.Now().UTC(),
		Event:          event,
		SessionID:      sessionID,
		Properties:     properties,
		IdempotencyKey: event + ":" + order.ID.String(),
		Source:         "server",
	})
	if err != nil {
		log.Printf("failed to record %s for order %s: %v", event, order.ID, err)
	}
}
