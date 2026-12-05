package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"golearn/invoice"
	"golearn/model"
	"golearn/notification"
	"golearn/payment"
	"golearn/repository"
	"golearn/shipping"
)

// Cart bounds. They keep one request from fanning out into thousands of
// catalog lookups, and stop quantity multiplication from overflowing.
const (
	maxOrderLines = 50
	maxItemQty    = 100

	// turnstileCheckoutAction is the widget action sent by the storefront.
	turnstileCheckoutAction = "checkout"
)

// TurnstileVerifier validates the token submitted with checkout. The
// production implementation calls Cloudflare siteverify; tests use a fake.
type TurnstileVerifier interface {
	Verify(ctx context.Context, token, remoteIP, action string) error
}

// Unpaid-order limits. Stock is reserved as soon as checkout succeeds, so an
// abandoned order parks inventory until the sweeper expires it. Without a cap,
// one person can create an order every TTL and keep a low-stock piece
// unavailable indefinitely.
//
// The per-IP limits are deliberately looser than the per-email ones: mobile
// carriers share one address between many customers (CGNAT), so a tight IP cap
// would block innocent shoppers on a busy day.
const (
	maxPendingPerEmail   = 2
	maxPendingPerIP      = 20
	maxAbandonedPerEmail = 3
	maxAbandonedPerIP    = 40
	abandonedWindow      = 24 * time.Hour
)

// errShippingChanged means the customer picked from a quote that no longer
// matches: the service vanished or its price moved, so the checkout must show
// fresh rates instead of charging a number the customer never saw.
var (
	errShippingChanged       = errors.New("shipping quote changed")
	errPaymentAmountMismatch = errors.New("payment amount mismatch")
	errTooManyPendingOrders  = errors.New("You already have unpaid orders. Complete or cancel them before starting a new checkout.")
	errTooManyAbandoned      = errors.New("Too many unpaid orders from this customer. Please try again later or contact support.")
)

type OrderHandler struct {
	productRepo  repository.ProductRepository
	orderRepo    repository.OrderRepository
	gateway      payment.Gateway
	mailer       notification.Sender
	shipping     shipping.Provider
	storeBaseURL string
	storeLat     float64
	storeLon     float64
	storeAddress string
	// paymentServerKey enables Midtrans signature verification on the webhook.
	// Empty disables it, which keeps local sandbox setups working.
	paymentServerKey string
	// shippingWebhookToken, when set, is required on the shipping webhook.
	shippingWebhookToken string
	// shippingPolicy supplies the optional free-shipping rule.
	shippingPolicy repository.ShippingSettingsRepository
	// experiments supplies the optional per-session policy variant.
	experiments repository.ExperimentRepository
	// paymentFees supplies the estimated gateway fee schedule snapshotted at
	// settlement.
	paymentFees repository.PaymentFeeRepository
	// analytics receives canonical order/payment/shipment events.
	analytics repository.AnalyticsRepository
	// shipmentLocks serialize shipment creation per order. The settlement path,
	// the admin button, and the background retrier all go through createShipment;
	// calling the provider twice would create two shipments. Sharded so the map
	// cannot grow with the order history.
	shipmentLocks [64]sync.Mutex
	// turnstile is nil when checkout verification is disabled.
	turnstile TurnstileVerifier
}

func NewOrderHandler(productRepo repository.ProductRepository, orderRepo repository.OrderRepository, gateway payment.Gateway, mailer notification.Sender, shippingProvider shipping.Provider, storeBaseURL string) *OrderHandler {
	return &OrderHandler{
		productRepo:  productRepo,
		orderRepo:    orderRepo,
		gateway:      gateway,
		mailer:       mailer,
		shipping:     shippingProvider,
		storeBaseURL: storeBaseURL,
	}
}

// SetTurnstileVerifier gates checkout on a Turnstile token. Passing nil keeps
// the previous behaviour (useful for local development and existing tests).
func (h *OrderHandler) SetTurnstileVerifier(verifier TurnstileVerifier) {
	h.turnstile = verifier
}

// SetStoreOrigin lets the public order page draw the store-to-customer route.
func (h *OrderHandler) SetStoreOrigin(lat, lon float64, address string) {
	h.storeLat = lat
	h.storeLon = lon
	h.storeAddress = address
}

// SetPaymentServerKey turns on Midtrans webhook signature verification. The key
// is the same Midtrans server key used for API calls.
func (h *OrderHandler) SetPaymentServerKey(key string) {
	h.paymentServerKey = key
}

// SetShippingPolicy enables the store's free-shipping rule at order creation.
func (h *OrderHandler) SetShippingPolicy(policy repository.ShippingSettingsRepository) {
	h.shippingPolicy = policy
}

// SetExperimentRepository keeps the charged shipping price consistent with the
// variant the customer saw at checkout.
func (h *OrderHandler) SetExperimentRepository(experiments repository.ExperimentRepository) {
	h.experiments = experiments
}

// SetPaymentFeeRepository enables the gateway fee snapshot. Missing rules mean
// zero, so CM is understated rather than invented.
func (h *OrderHandler) SetPaymentFeeRepository(fees repository.PaymentFeeRepository) {
	h.paymentFees = fees
}

// SetAnalyticsRepository enables canonical server-side events.
func (h *OrderHandler) SetAnalyticsRepository(analytics repository.AnalyticsRepository) {
	h.analytics = analytics
}

// SetShippingWebhookToken requires the given token on the shipping webhook, via
// ?token= or the X-Webhook-Token header. Empty leaves the endpoint open, which is
// only acceptable in development.
func (h *OrderHandler) SetShippingWebhookToken(token string) {
	h.shippingWebhookToken = token
}

// newAccessToken returns the guest secret used in order links.
func newAccessToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// orderPageURL is the public page the customer can open to follow the order. The
// token is what authorises the page: the order id alone reveals nothing.
func (h *OrderHandler) orderPageURL(order model.UserOrder) string {
	return order.OrderPageLink(h.storeBaseURL)
}

// invoiceURL is the guest download link for the invoice PDF.
func (h *OrderHandler) invoiceURL(order model.UserOrder) string {
	return h.storeBaseURL + "/orders/" + order.ID.String() + "/invoice.pdf?t=" + url.QueryEscape(order.AccessToken)
}

// orderTokenValid reports whether the request carries the order's guest token.
func (h *OrderHandler) orderTokenValid(c *fiber.Ctx, order *model.UserOrder) bool {
	provided := c.Query("t")
	if provided == "" || order.AccessToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(order.AccessToken)) == 1
}

// createOrderRequest is the explicit input accepted from the client. Notably
// there is no shipping_cost, price or total: those are always computed here.
type createOrderRequest struct {
	Username       string        `json:"username"`
	Email          string        `json:"email"`
	Phone          string        `json:"phone"`
	Address        model.Address `json:"address"`
	OrderItem      []model.Item  `json:"order_item"`
	Courier        string        `json:"courier"`
	CourierService string        `json:"courier_service"`
	// TurnstileToken is the cf-turnstile-response value from the widget.
	TurnstileToken     string `json:"cf-turnstile-response"`
	AnalyticsSessionID string `json:"analytics_session_id"`
	// QuotedShipping is the final shipping price the customer saw. The server
	// re-quotes before charging; when the number moved, checkout stops and asks
	// the customer to pick again instead of silently charging more.
	QuotedShipping *int `json:"quoted_shipping"`
	// QuotedSubtotal is the item subtotal the customer saw. Prices and sizes
	// come from the catalog, but if the total moved the checkout must stop and
	// show the new cart before charging.
	QuotedSubtotal *int `json:"quoted_subtotal"`
}

// create order handler
func (h *OrderHandler) CreateOrder(c *fiber.Ctx) error {
	var req createOrderRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Check the bot token before touching the catalog or reserving stock.
	if h.turnstile != nil {
		if err := h.turnstile.Verify(c.UserContext(), req.TurnstileToken, c.IP(), turnstileCheckoutAction); err != nil {
			log.Printf("turnstile rejected checkout from %s: %v", c.IP(), err)
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Verification failed. Please complete the challenge and try again.",
			})
		}
	}

	order := model.UserOrder{
		Username:           req.Username,
		Email:              req.Email,
		Phone:              req.Phone,
		Address:            req.Address,
		OrderItem:          req.OrderItem,
		ClientIP:           c.IP(),
		AnalyticsSessionID: req.AnalyticsSessionID,
	}

	if len(order.OrderItem) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Order item is empty",
		})
	}
	if len(order.OrderItem) > maxOrderLines {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("Too many order lines (max %d)", maxOrderLines),
		})
	}

	if order.Username == "" || order.Email == "" || order.Phone == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Username, email or phone is empty",
		})
	}

	// Reject anything that is not a plain address: the value ends up in a mail
	// header, where a line break would inject extra headers.
	if _, err := mail.ParseAddress(order.Email); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid email address",
		})
	}

	if order.Address.Street == "" || order.Address.City == "" || order.Address.State == "" || order.Address.ZipCode == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Address is empty",
		})
	}

	// Check before reserving stock: a rejected request must not decrement the
	// catalogue and then have to put it back.
	if err := h.enforceUnpaidOrderLimits(order.Email, order.ClientIP); err != nil {
		if errors.Is(err, errTooManyPendingOrders) || errors.Is(err, errTooManyAbandoned) {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"error": err.Error(),
			})
		}
		log.Printf("failed to check unpaid order limits: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to check order limits",
		})
	}

	// coordinates are optional: shipping is quoted from the postal code
	// validate every item and compute prices from the catalog (never trust the frontend)
	requested := repository.StockRequest{
		Products: map[int]int{},
		Variants: map[int64]int{},
	}
	shipmentItems := make([]shipping.ShipmentItem, 0, len(order.OrderItem))
	categorySet := map[int64]struct{}{}
	total := 0
	subtotal := 0
	weight := 0
	for idx := range order.OrderItem {
		item := &order.OrderItem[idx]

		product, err := h.productRepo.FindByID(item.ID)
		if err != nil {
			if errors.Is(err, repository.ErrProductNotFound) {
				// The product was deleted while the cart was open. The browser
				// reconciles on this code and drops the dead line.
				return cartChanged(c, "A product in your cart is no longer available. Please review your cart.")
			}
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to load product",
			})
		}
		if !product.IsAvailable {
			// An admin hid the product while the cart was open. The browser
			// drops it on cart_changed; the server must never sell it.
			return cartChanged(c, "A product in your cart is no longer available. Please review your cart.")
		}
		if item.Qty <= 0 || item.Qty > maxItemQty {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": fmt.Sprintf("Quantity for product %s must be between 1 and %d", product.Name, maxItemQty),
			})
		}

		if len(product.Variants) > 0 {
			if item.VariantID == 0 {
				return cartChanged(c, "A size is missing from your cart. Please review your cart.")
			}
			variant := findProductVariant(product, item.VariantID)
			if variant == nil {
				return cartChanged(c, "A size in your cart is no longer available. Please review your cart.")
			}
			if !variant.IsAvailable || variant.Stock < item.Qty {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("%s is out of stock", variant.Name),
				})
			}
			item.VariantName = variant.Name
			item.NameItem = product.Name + " · " + variant.Name
			item.Price = variant.Price
			item.WeightGram = variant.WeightGram
			item.CostPrice = variant.CostPrice
			requested.Variants[variant.ID] += item.Qty
		} else {
			item.NameItem = product.Name
			item.Price = product.Price
			item.WeightGram = product.WeightGram
			item.CostPrice = product.CostPrice
			requested.Products[item.ID] += item.Qty
		}
		for _, category := range product.Categories {
			categorySet[category.ID] = struct{}{}
		}
		item.TotalPrice = item.Price * item.Qty
		subtotal += item.TotalPrice
		total += item.TotalPrice
		weight += item.WeightGram * item.Qty
		shipmentItems = append(shipmentItems, shipping.ShipmentItem{
			Name:       item.NameItem,
			Value:      item.Price,
			Quantity:   item.Qty,
			WeightGram: item.WeightGram,
		})
	}

	if req.QuotedSubtotal != nil && *req.QuotedSubtotal != subtotal {
		return cartChanged(c, "Prices in your cart changed. Please review the new total.")
	}

	// the courier is the customer's choice, but the cost always comes from the
	// provider (re-fetched here), so a tampered price is impossible.
	if req.Courier != "" {
		cart := shipping.Cart{
			Subtotal:    subtotal,
			WeightGram:  weight,
			PostalCode:  order.Address.ZipCode,
			CategoryIDs: sortedCategoryIDs(categorySet),
		}
		rate, err := h.resolveShipping(order.Address, cart, shipmentItems, req.Courier, req.CourierService, order.AnalyticsSessionID)
		if err != nil {
			if errors.Is(err, errShippingChanged) {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error": "Shipping options changed. Please choose a courier again.",
					"code":  "shipping_changed",
				})
			}
			log.Printf("shipping lookup failed for %s: %v", order.Address.ZipCode, err)
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
				"error": "Failed to calculate shipping",
			})
		}

		if req.QuotedShipping != nil && *req.QuotedShipping != rate.FinalPrice {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error": "Shipping options changed. Please choose a courier again.",
				"code":  "shipping_changed",
			})
		}
		order.Courier = rate.Courier
		order.CourierService = rate.Service
		order.ShippingCost = rate.FinalPrice
		order.ShippingSubsidy = rate.Discount
		total += rate.FinalPrice
	}

	// check and decrement stock atomically in the repository
	if err := h.productRepo.DecreaseStockRequest(requested); err != nil {
		if errors.Is(err, repository.ErrProductNotFound) || errors.Is(err, repository.ErrNotEnoughStock) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": err.Error(),
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to reserve stock",
		})
	}

	order.ID = uuid.New()

	accessToken, err := newAccessToken()
	if err != nil {
		_ = h.productRepo.ReleaseStockRequest(requested)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create order",
		})
	}
	order.AccessToken = accessToken
	order.AccessTokenIssued = accessToken

	order.Total = total
	order.Status = model.OrderStatusPending
	order.CreatedAt = time.Now()

	// start the payment session; the order stays "pending" until the gateway
	// confirms it through the notification webhook.
	charge, err := h.gateway.Charge(order)
	if err != nil {
		log.Printf("payment charge failed for order %s: %v", order.ID, err)
		// payment could not be started -> give the reserved stock back
		_ = h.productRepo.ReleaseStockRequest(requested)
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": "Failed to create payment",
		})
	}
	order.SnapToken = charge.Token
	order.PaymentURL = charge.RedirectURL

	if err := h.orderRepo.Save(order); err != nil {
		log.Printf("failed to save order %s: %v", order.ID, err)
		// the payment session was already created but the order was not stored,
		// so give the reserved stock back instead of leaking it
		_ = h.productRepo.ReleaseStockRequest(requested)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save order",
		})
	}

	if order.ShippingSubsidy > 0 {
		h.trackOrderEvent(order, "free_shipping_applied", map[string]any{
			"subtotal":      subtotal,
			"shipping_cost": order.ShippingCost,
			"subsidy":       order.ShippingSubsidy,
		})
	}

	// email failures must not break the request
	if err := h.mailer.Send(notification.OrderReceivedEmail(order, h.orderPageURL(order))); err != nil {
		log.Printf("failed to send order email for %s: %v", order.ID, err)
	}

	return c.Status(fiber.StatusCreated).JSON(order)
}

// countableIP returns the address to count for the per-IP limits, or "" when
// the address cannot identify a customer. Loopback and private addresses mean
// the request came from local development or from a proxy that is not
// forwarding the real IP; counting those would put every shopper in one bucket
// and eventually block the whole store.
func countableIP(ip string) string {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil || parsed.IsLoopback() || parsed.IsUnspecified() || parsed.IsPrivate() {
		return ""
	}
	return parsed.String()
}

// enforceUnpaidOrderLimits caps how much stock one customer can park with
// unpaid orders. Pending orders are counted without a time filter because they
// are holding stock right now; expired orders are counted over a rolling
// window, so starting checkouts and walking away eventually hits a cooldown.
// A manually cancelled order is not counted: cancelling gives the stock back.
func (h *OrderHandler) enforceUnpaidOrderLimits(email, ip string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	ip = countableIP(ip)

	pending, err := h.orderRepo.CountOrders(repository.OrderCountQuery{
		Email:    email,
		IP:       ip,
		Statuses: []model.OrderStatus{model.OrderStatusPending},
	})
	if err != nil {
		return err
	}
	if pending.ByEmail >= maxPendingPerEmail || pending.ByIP >= maxPendingPerIP {
		return errTooManyPendingOrders
	}

	abandoned, err := h.orderRepo.CountOrders(repository.OrderCountQuery{
		Email:    email,
		IP:       ip,
		Statuses: []model.OrderStatus{model.OrderStatusExpired},
		Since:    time.Now().Add(-abandonedWindow),
	})
	if err != nil {
		return err
	}
	if abandoned.ByEmail >= maxAbandonedPerEmail || abandoned.ByIP >= maxAbandonedPerIP {
		return errTooManyAbandoned
	}
	return nil
}

// cartChanged tells the checkout that the catalog no longer matches what the
// browser showed. The client refetches the cart and asks the customer to review
// it instead of charging an amount they never saw.
func cartChanged(c *fiber.Ctx, message string) error {
	return c.Status(fiber.StatusConflict).JSON(fiber.Map{
		"error": message,
		"code":  "cart_changed",
	})
}

// resolveShipping asks the provider for options and returns the one the
// customer picked, or errShippingChanged when the fresh quote no longer offers
// it. The caller compares the price with what the customer saw.
func (h *OrderHandler) resolveShipping(address model.Address, cart shipping.Cart, items []shipping.ShipmentItem, courier, service, sessionID string) (shipping.Rate, error) {
	rates, err := h.shipping.Rates(shipping.RateRequest{
		DestinationPostalCode: address.ZipCode,
		DestinationLat:        address.Latitude,
		DestinationLon:        address.Longitude,
		WeightGram:            cart.WeightGram,
		Items:                 items,
	})
	if err != nil {
		return shipping.Rate{}, err
	}

	policy := resolveActivePolicy(h.shippingPolicy, cart, time.Now())
	policy, _ = applyShippingExperiment(h.experiments, sessionID, policy)
	rates = shipping.ApplyPolicy(rates, policy, cart)

	for _, rate := range rates {
		if rate.Courier == courier && rate.Service == service {
			return rate, nil
		}
	}

	return shipping.Rate{}, fmt.Errorf("%w: %s/%s", errShippingChanged, courier, service)
}

// Notification is the Midtrans webhook. Midtrans always re-checks the real
// status itself, so we never trust the payload body beyond the order id.
func (h *OrderHandler) Notification(c *fiber.Ctx) error {
	var payload struct {
		OrderID      string `json:"order_id"`
		StatusCode   string `json:"status_code"`
		GrossAmount  string `json:"gross_amount"`
		SignatureKey string `json:"signature_key"`
	}
	if err := c.BodyParser(&payload); err != nil || payload.OrderID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid notification",
		})
	}

	// Midtrans signs order_id + status_code + gross_amount with the server key.
	// Checking it first rejects forged traffic before it can trigger an outbound
	// API call. Without a configured key (local sandbox) the check is skipped.
	if h.paymentServerKey != "" {
		expected := sha512Hex(payload.OrderID + payload.StatusCode + payload.GrossAmount + h.paymentServerKey)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(payload.SignatureKey)) != 1 {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid signature",
			})
		}
	}

	id, err := uuid.Parse(payload.OrderID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	status, err := h.gateway.CheckStatus(payload.OrderID)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": "Failed to verify payment",
		})
	}

	order, err := h.orderRepo.FindByID(id)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Order not found",
		})
	}

	switch status.TransactionStatus {
	case "capture":
		// "accept" means the fraud check passed; "challenge" stays pending
		if status.FraudStatus == "accept" {
			return h.settlePayment(c, order, status)
		}
	case "settlement":
		return h.settlePayment(c, order, status)
	case "cancel", "expire":
		h.expireOrder(id)
	case "deny", "pending":
		// deny may be retried and pending is still waiting; do nothing
	}

	return c.SendString("ok")
}

// settlePayment verifies the paid amount and confirms the order. A payment can
// arrive after the order expired (the sweeper released the stock), so for those
// cases it tries to reserve the stock again, or flags the order for refund.
func (h *OrderHandler) settlePayment(c *fiber.Ctx, order *model.UserOrder, status *payment.StatusResult) error {
	if err := h.settlePaidOrder(order, status); err != nil {
		if errors.Is(err, errPaymentAmountMismatch) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Payment amount mismatch",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update order",
		})
	}

	return c.SendString("ok")
}

func (h *OrderHandler) settlePaidOrder(order *model.UserOrder, status *payment.StatusResult) error {
	// Midtrans reports the amount as a decimal string (e.g. "1000.00"),
	// even though IDR has no cents.
	amount, err := strconv.ParseFloat(status.GrossAmount, 64)
	if err != nil || int64(math.Round(amount)) != int64(order.Total) {
		return errPaymentAmountMismatch
	}

	info := model.PaymentInfo{
		Type:          status.PaymentType,
		Bank:          status.Bank,
		VANumber:      status.VANumber,
		BillerCode:    status.BillerCode,
		BillKey:       status.BillKey,
		MaskedCard:    status.MaskedCard,
		Store:         status.Store,
		PaymentCode:   status.PaymentCode,
		TransactionID: status.TransactionID,
		SettledAt:     status.SettlementTime,
	}

	// A duplicate notification for an order that is already settled.
	if order.Status == model.OrderStatusPaid || order.Status == model.OrderStatusNeedsRefund {
		return nil
	}

	// Claim the order and reserve stock in one unit of work. The claim only
	// succeeds for one of several concurrent notifications, and a crash cannot
	// leave the order paid without its stock (or the reverse).
	from := order.Status
	reserveStock := from == model.OrderStatusExpired || from == model.OrderStatusCancelled

	claimed, outcome, err := h.orderRepo.SettlePaid(order.ID, from, info, requestedItems(order), reserveStock)
	if err != nil {
		return err
	}

	if outcome == repository.SettleNotClaimed {
		// The status changed between our read and the claim: re-read and retry
		// once against whatever won (usually the sweeper expiring the order).
		current, findErr := h.orderRepo.FindByID(order.ID)
		if findErr != nil {
			return findErr
		}

		switch current.Status {
		case model.OrderStatusPaid, model.OrderStatusNeedsRefund:
			return nil
		case model.OrderStatusExpired, model.OrderStatusCancelled:
			claimed, outcome, err = h.orderRepo.SettlePaid(
				order.ID, current.Status, info, requestedItems(current), true)
			if err != nil {
				return err
			}
			if outcome == repository.SettleNotClaimed {
				return nil
			}
		default:
			return nil
		}
	}

	// Snapshot the estimated gateway fee while the payment method is fresh. A
	// failure here must not undo a paid order; analytics exposes fee coverage.
	if h.paymentFees != nil {
		if rules, err := h.paymentFees.Get(); err == nil {
			if fee := rules.FeeFor(claimed.Total, info.Type); fee > 0 {
				if err := h.orderRepo.SetPaymentFee(claimed.ID, fee); err != nil {
					log.Printf("failed to record payment fee for order %s: %v", claimed.ID, err)
				} else {
					claimed.PaymentFee = fee
				}
			}
		} else {
			log.Printf("failed to load payment fee rules: %v", err)
		}
	}

	if outcome == repository.SettleNeedsRefund {
		// The payment is recorded and the order flagged; someone refunds it.
		return nil
	}

	h.trackOrderEvent(*claimed, "order_paid", map[string]any{
		"shipping_cost": claimed.ShippingCost,
		"subsidy":       claimed.ShippingSubsidy,
		"payment_fee":   claimed.PaymentFee,
	})

	if shipment := h.createShipment(*claimed); shipment != nil {
		claimed.Shipment = shipment
	}
	h.sendPaidEmail(*claimed)

	return nil
}

// requestedItems separates variant stock from product stock so legacy
// products and variant products can coexist.
func requestedItems(order *model.UserOrder) repository.StockRequest {
	requested := repository.StockRequest{
		Products: make(map[int]int),
		Variants: make(map[int64]int),
	}
	for _, item := range order.OrderItem {
		if item.VariantID != 0 {
			requested.Variants[item.VariantID] += item.Qty
		} else {
			requested.Products[item.ID] += item.Qty
		}
	}
	return requested
}

func findProductVariant(product *model.Product, variantID int64) *model.ProductVariant {
	for i := range product.Variants {
		if product.Variants[i].ID == variantID {
			return &product.Variants[i]
		}
	}
	return nil
}

// sha512Hex is the format Midtrans uses for signature_key.
func sha512Hex(value string) string {
	sum := sha512.Sum512([]byte(value))
	return hex.EncodeToString(sum[:])
}

// ReconcilePending asks the payment provider for the authoritative state of a
// pending order and applies it. settled reports that the order is no longer
// pending; verified is false when the provider could not be reached, which the
// sweeper uses to keep the stock reserved instead of guessing.
func (h *OrderHandler) ReconcilePending(order model.UserOrder) (settled bool, verified bool) {
	if order.Status != model.OrderStatusPending {
		return true, true
	}

	status, err := h.gateway.CheckStatus(order.ID.String())
	if err != nil {
		log.Printf("order %s: could not verify payment: %v", order.ID, err)
		return false, false
	}

	switch status.TransactionStatus {
	case "capture":
		if status.FraudStatus == "accept" {
			h.settleReconciled(&order, status)
			return true, true
		}
		return false, true
	case "settlement":
		h.settleReconciled(&order, status)
		return true, true
	case "cancel", "expire":
		h.expireOrder(order.ID)
		return true, true
	}

	// pending or deny: the transaction is still open (or retryable), so let the
	// TTL decide.
	return false, true
}

func (h *OrderHandler) settleReconciled(order *model.UserOrder, status *payment.StatusResult) {
	if err := h.settlePaidOrder(order, status); err != nil {
		log.Printf("order %s: payment reconciliation failed: %v", order.ID, err)
	}
}

// createShipment hands the paid order to the shipping provider. It is
// idempotent per order: a concurrent caller (settlement, admin retry, background
// retrier) either sees the shipment that already exists or waits for the one
// being created. Failures are logged and leave the order without a waybill so it
// can be retried later.
func (h *OrderHandler) createShipment(order model.UserOrder) *model.ShipmentInfo {
	if order.Courier == "" {
		return nil
	}

	unlock := h.lockShipment(order.ID)
	defer unlock()

	// Re-read inside the lock: another caller may have created it already.
	if current, err := h.orderRepo.FindByID(order.ID); err == nil {
		if current.Shipment != nil && current.Shipment.ProviderID != "" {
			return current.Shipment
		}
		order = *current
	}
	if order.Courier == "" {
		return nil
	}

	items := make([]shipping.ShipmentItem, 0, len(order.OrderItem))
	for _, item := range order.OrderItem {
		items = append(items, shipping.ShipmentItem{
			Name:       item.NameItem,
			Value:      item.Price,
			Quantity:   item.Qty,
			WeightGram: item.WeightGram,
		})
	}

	shipment, err := h.shipping.CreateShipment(shipping.ShipmentRequest{
		ReferenceID:  order.ID.String(),
		ContactName:  order.DeliveryName(),
		ContactPhone: order.DeliveryPhone(),
		ContactEmail: order.Email,
		Address:      order.Address.StreetLine(),
		PostalCode:   order.Address.ZipCode,
		Lat:          order.Address.Latitude,
		Lon:          order.Address.Longitude,
		Courier:      order.Courier,
		Service:      order.CourierService,
		Items:        items,
		Note:         "Order " + order.ID.String()[:8],
	})
	if err != nil {
		log.Printf("failed to create shipment for order %s: %v", order.ID, err)
		return nil
	}

	info := &model.ShipmentInfo{
		ProviderID: shipment.ID,
		WaybillID:  shipment.WaybillID,
		TrackingID: shipment.TrackingID,
		Status:     shipment.Status,
	}
	if err := h.orderRepo.SetShipment(order.ID, *info); err != nil {
		log.Printf("failed to store shipment for order %s: %v", order.ID, err)
	}

	log.Printf("shipment created for order %s: %s (%s)", order.ID, shipment.ID, shipment.WaybillID)
	return info
}

// RetryShipmentFor creates the provider shipment for a paid order that has none.
// The background retrier calls it; the admin endpoint and the settlement path
// share the same idempotent createShipment.
func (h *OrderHandler) RetryShipmentFor(order model.UserOrder) bool {
	if order.Status != model.OrderStatusPaid || order.Courier == "" {
		return false
	}
	if order.Shipment != nil && order.Shipment.ProviderID != "" {
		return true
	}
	return h.createShipment(order) != nil
}

// lockShipment serializes shipment creation for one order without keeping a map
// that grows with the order history.
func (h *OrderHandler) lockShipment(id uuid.UUID) func() {
	slot := &h.shipmentLocks[int(id[0])%len(h.shipmentLocks)]
	slot.Lock()
	return slot.Unlock
}

// sendPaidEmail sends the payment confirmation with the invoice PDF attached.
func (h *OrderHandler) sendPaidEmail(order model.UserOrder) {
	msg := notification.OrderPaidEmail(order, h.orderPageURL(order))

	if pdf, err := invoice.Generate(order); err != nil {
		log.Printf("failed to build invoice for %s: %v", order.ID, err)
	} else {
		msg.Attachments = append(msg.Attachments, notification.Attachment{
			Filename:    fmt.Sprintf("invoice-%s.pdf", order.ID.String()[:8]),
			ContentType: "application/pdf",
			Data:        pdf,
		})
	}

	if err := h.mailer.Send(msg); err != nil {
		log.Printf("failed to send paid email for %s: %v", order.ID, err)
	}
}

// ShippingNotification is the Biteship webhook for shipment status updates.
// The payload is never trusted: the real state is re-read from the provider,
// the same pattern used for Midtrans.
func (h *OrderHandler) ShippingNotification(c *fiber.Ctx) error {
	// Biteship does not sign its webhooks, so a shared secret is the gate. The
	// token travels in the URL because the dashboard only lets us set the URL.
	if h.shippingWebhookToken != "" {
		provided := c.Query("token")
		if provided == "" {
			provided = c.Get("X-Webhook-Token")
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(h.shippingWebhookToken)) != 1 {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid webhook token",
			})
		}
	}

	// Biteship validates a new webhook by POSTing an empty body and only saves
	// the URL when it receives 2xx. This is not a shipment update; acknowledge
	// it after the token check and leave real payload handling below.
	if len(bytes.TrimSpace(c.Body())) == 0 {
		return c.SendString("ok")
	}

	var payload struct {
		Event     string `json:"event"`
		OrderID   string `json:"order_id"`
		Status    string `json:"status"`
		WaybillID string `json:"courier_waybill_id"`
		// Biteship's documented order.price payload spells the shipping cost
		// "shippment_fee" (two p). The corrected spelling is accepted too, but
		// "price" is the amount charged to the customer and is never used as
		// the provider cost.
		ShipmentFeeDocumented int `json:"shippment_fee"`
		ShipmentFee           int `json:"shipment_fee"`
	}
	if err := c.BodyParser(&payload); err != nil || payload.OrderID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid notification",
		})
	}

	// The id is interpolated into the provider URL, so only accept the shape a
	// provider actually issues.
	if !shipping.ValidProviderID(payload.OrderID) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid shipment id",
		})
	}

	shipment, err := h.shipping.Tracking(payload.OrderID)
	if err != nil {
		if errors.Is(err, shipping.ErrNotConfigured) {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": "Shipping is not configured",
			})
		}
		log.Printf("shipping tracking failed for %s: %v", payload.OrderID, err)
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": "Failed to verify shipment",
		})
	}

	order, err := h.orderRepo.FindByShipmentProviderID(payload.OrderID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Order not found for shipment",
		})
	}

	previousStatus := ""
	if order.Shipment != nil {
		previousStatus = order.Shipment.Status
	}

	info := model.ShipmentInfo{
		ProviderID: payload.OrderID,
		WaybillID:  shipment.WaybillID,
		TrackingID: shipment.TrackingID,
		Status:     shipment.Status,
		History:    toShipmentEvents(shipment.History),
	}
	fee := payload.ShipmentFeeDocumented
	feeSource := "shippment_fee"
	if fee <= 0 {
		fee = payload.ShipmentFee
		feeSource = "shipment_fee"
	}
	applyShippingFee(*order, &info, payload.Event, fee, feeSource, time.Now())
	if payload.Event == "order.price" {
		if info.FeeSource == "" {
			log.Printf("order.price for order %s did not include shippment_fee; provider cost stays unknown", order.ID)
		} else {
			log.Printf("shipping fee for order %s: paid %d, provider %d, difference %d (source %s)",
				order.ID, order.ShippingCost, info.ProviderFee, info.FeeDifference, info.FeeSource)
		}
	}
	if err := h.orderRepo.SetShipment(order.ID, info); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update shipment",
		})
	}

	// notify the customer once, when the parcel is delivered
	if previousStatus != "delivered" && shipment.Status == "delivered" {
		order.Shipment = &info
		h.trackOrderEvent(*order, "delivered", map[string]any{"shipment_status": shipment.Status})
		if err := h.mailer.Send(notification.OrderDeliveredEmail(*order, h.orderPageURL(*order))); err != nil {
			log.Printf("failed to send delivered email for %s: %v", order.ID, err)
		}
	}

	return c.SendString("ok")
}

// applyShippingFee preserves the fee already recorded and updates it when the
// provider reports an order.price event. It never changes what the customer was
// charged; the difference is for the operator to review.
func applyShippingFee(order model.UserOrder, info *model.ShipmentInfo, event string, shipmentFee int, source string, now time.Time) {
	if order.Shipment != nil {
		info.ProviderFee = order.Shipment.ProviderFee
		info.FeeDifference = order.Shipment.FeeDifference
		info.FeeUpdatedAt = order.Shipment.FeeUpdatedAt
		info.FeeSource = order.Shipment.FeeSource
	}
	if event != "order.price" || shipmentFee <= 0 {
		return
	}
	info.ProviderFee = shipmentFee
	info.FeeDifference = shipmentFee - order.ShippingCost
	info.FeeUpdatedAt = &now
	info.FeeSource = source
}

// RetryShipment (admin) creates the provider shipment for a paid order that does
// not have one yet, so a provider outage does not leave the order stuck.
func (h *OrderHandler) RetryShipment(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	order, err := h.orderRepo.FindByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error",
		})
	}

	if order.Status != model.OrderStatusPaid {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": fmt.Sprintf("Only paid orders can be shipped (current status: %s)", order.Status),
		})
	}
	if order.Shipment != nil && order.Shipment.ProviderID != "" {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Order already has a shipment",
		})
	}
	if order.Courier == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Order has no courier",
		})
	}

	info := h.createShipment(*order)
	if info == nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": "Shipping provider rejected the shipment",
		})
	}

	order.Shipment = info
	return c.JSON(order)
}

// RefundOrder (admin) refunds a captured payment for an order that can no longer
// be fulfilled. Only full refunds are supported; the refund key is the order id,
// so a retry cannot refund twice.
func (h *OrderHandler) RefundOrder(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	order, err := h.orderRepo.FindByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error",
		})
	}

	// Already refunded: report the stored result instead of calling the gateway.
	if order.Status == model.OrderStatusRefunded {
		return c.JSON(order)
	}
	if order.Status != model.OrderStatusNeedsRefund {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": fmt.Sprintf("Only orders that need a refund can be refunded (current status: %s)", order.Status),
		})
	}
	if order.Payment == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Order has no recorded payment",
		})
	}

	const reason = "Refunded from the admin dashboard"
	if err := h.gateway.Refund(order.ID.String(), order.Total, reason); err != nil {
		log.Printf("refund failed for order %s: %v", order.ID, err)
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": "Refund failed: " + err.Error(),
		})
	}

	info := model.RefundInfo{
		Key:        order.ID.String(),
		Amount:     order.Total,
		Reason:     reason,
		RefundedAt: time.Now(),
	}
	updated, ok, err := h.orderRepo.TransitionStatusWithRefund(order.ID, model.OrderStatusNeedsRefund, model.OrderStatusRefunded, info)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Refund succeeded but the order could not be updated",
		})
	}
	if !ok {
		// Someone else changed the status while we were refunding; return the
		// current state so the dashboard shows the truth.
		current, ferr := h.orderRepo.FindByID(order.ID)
		if ferr != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Internal server error",
			})
		}
		return c.JSON(current)
	}

	h.trackOrderEvent(*updated, "refund", map[string]any{"amount": info.Amount})
	return c.JSON(updated)
}

func toShipmentEvents(events []shipping.ShipmentEvent) []model.ShipmentEvent {
	out := make([]model.ShipmentEvent, 0, len(events))
	for _, event := range events {
		out = append(out, model.ShipmentEvent{
			Status:    event.Status,
			Note:      event.Note,
			UpdatedAt: event.UpdatedAt,
		})
	}
	return out
}

// DownloadInvoice serves the invoice PDF for the guest link. The order token is
// required, so a leaked order id does not expose the receipt.
func (h *OrderHandler) DownloadInvoice(c *fiber.Ctx) error {
	return h.serveInvoice(c, true)
}

// AdminInvoice serves the same PDF to a signed-in operator.
func (h *OrderHandler) AdminInvoice(c *fiber.Ctx) error {
	return h.serveInvoice(c, false)
}

func (h *OrderHandler) serveInvoice(c *fiber.Ctx, requireToken bool) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	order, err := h.orderRepo.FindByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error",
		})
	}

	if requireToken && !h.orderTokenValid(c, order) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Order not found",
		})
	}

	pdf, err := invoice.Generate(*order)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to build invoice",
		})
	}

	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("inline; filename=\"invoice-%s.pdf\"", id.String()[:8]))
	return c.Send(pdf)
}

func (h *OrderHandler) expireOrder(id uuid.UUID) {
	order, ok, err := h.orderRepo.TransitionStatus(id, model.OrderStatusPending, model.OrderStatusExpired)
	if err != nil || !ok {
		return
	}

	if err := h.productRepo.ReleaseStockRequest(requestedItems(order)); err != nil {
		log.Printf("failed to release stock for expired order %s: %v", id, err)
	}

	// Close the payment window too, otherwise the customer can still pay an
	// order we already expired and the money becomes a refund case.
	h.expirePayment(id)
}

// expirePayment closes the provider payment window. Failures are logged: the
// order is already cancelled/expired, and a late payment still lands in the
// needs_refund safety net.
func (h *OrderHandler) expirePayment(id uuid.UUID) {
	if err := h.gateway.Expire(id.String()); err != nil {
		log.Printf("could not expire payment for order %s: %v", id, err)
	}
}

// ExpirePayment lets the sweeper close the provider payment window for an order
// it just expired.
func (h *OrderHandler) ExpirePayment(id uuid.UUID) {
	h.expirePayment(id)
}

// GetOrders lists orders (admin), optionally filtered by ?status= and paginated
// with ?limit= and ?offset=.
func (h *OrderHandler) GetOrders(c *fiber.Ctx) error {
	status := model.OrderStatus(c.Query("status"))
	if status != "" && !status.Valid() {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid status",
		})
	}

	limit, offset := repository.PageBounds(c.QueryInt("limit", repository.DefaultPageSize), c.QueryInt("offset", 0))

	orders, total, err := h.orderRepo.GetAll(status, limit, offset)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load orders",
		})
	}

	return c.JSON(fiber.Map{
		"items":  orders,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// GetStats returns the dashboard aggregate without loading every order.
func (h *OrderHandler) GetStats(c *fiber.Ctx) error {
	stats, err := h.orderRepo.Stats()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load stats",
		})
	}

	return c.JSON(fiber.Map{
		"orders_total": stats.Total,
		"revenue":      stats.Revenue,
		"by_status":    stats.ByStatus,
	})
}

// publicOrder is the minimal shape a guest may read with the order token. It
// deliberately excludes contact details, address, payment credentials and the
// Snap URLs.
type publicOrder struct {
	ID        uuid.UUID         `json:"id"`
	Status    model.OrderStatus `json:"status"`
	Total     int               `json:"total"`
	CreatedAt time.Time         `json:"created_at"`
}

// GetOrderByID is the guest order status endpoint. The id alone is not enough:
// the request must carry the token issued at checkout.
func (h *OrderHandler) GetOrderByID(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	order, err := h.orderRepo.FindByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error",
		})
	}

	if !h.orderTokenValid(c, order) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Order not found",
		})
	}

	return c.JSON(publicOrder{
		ID:        order.ID,
		Status:    order.Status,
		Total:     order.Total,
		CreatedAt: order.CreatedAt,
	})
}

// AdminGetOrderByID returns the full order for the dashboard.
func (h *OrderHandler) AdminGetOrderByID(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	order, err := h.orderRepo.FindByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error",
		})
	}

	return c.JSON(order)
}

// CancelOrder is the guest cancel endpoint. Only pending orders can be
// cancelled, and the request must carry the order token.
func (h *OrderHandler) CancelOrder(c *fiber.Ctx) error {
	return h.cancelOrder(c, true)
}

// AdminCancelOrder lets a signed-in operator cancel a pending order.
func (h *OrderHandler) AdminCancelOrder(c *fiber.Ctx) error {
	return h.cancelOrder(c, false)
}

func (h *OrderHandler) cancelOrder(c *fiber.Ctx, requireToken bool) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid order id",
		})
	}

	if requireToken {
		current, err := h.orderRepo.FindByID(id)
		if err != nil {
			if errors.Is(err, repository.ErrOrderNotFound) {
				return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
					"error": "Order not found",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Internal server error",
			})
		}
		if !h.orderTokenValid(c, current) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
	}

	// atomic transition acts as the idempotency guard: a second cancel finds the
	// order in "cancelled" state and must not release stock twice.
	order, ok, err := h.orderRepo.TransitionStatus(id, model.OrderStatusPending, model.OrderStatusCancelled)
	if err != nil {
		if errors.Is(err, repository.ErrOrderNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Order not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error",
		})
	}
	if !ok {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": fmt.Sprintf("Order cannot be cancelled (current status: %s)", order.Status),
		})
	}

	requested := requestedItems(order)
	if err := h.productRepo.ReleaseStockRequest(requested); err != nil {
		log.Printf("failed to release stock for cancelled order %s: %v", order.ID, err)
	}

	// Stop the customer from paying an order they just cancelled.
	h.expirePayment(order.ID)

	return c.JSON(order)
}
