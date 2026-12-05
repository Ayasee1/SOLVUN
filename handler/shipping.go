package handler

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"golearn/repository"
	"golearn/shipping"
)

type ShippingHandler struct {
	provider    shipping.Provider
	repo        repository.ProductRepository
	policy      repository.ShippingSettingsRepository
	experiments repository.ExperimentRepository
}

func NewShippingHandler(provider shipping.Provider, repo repository.ProductRepository) *ShippingHandler {
	return &ShippingHandler{provider: provider, repo: repo}
}

// SetPolicyRepository enables the store's free-shipping rule.
func (h *ShippingHandler) SetPolicyRepository(policy repository.ShippingSettingsRepository) {
	h.policy = policy
}

// SetExperimentRepository enables per-session shipping policy variants.
func (h *ShippingHandler) SetExperimentRepository(experiments repository.ExperimentRepository) {
	h.experiments = experiments
}

type ratesRequest struct {
	DestinationPostalCode string  `json:"destination_postal_code"`
	SessionID             string  `json:"session_id"`
	DestinationLat        float64 `json:"destination_lat"`
	DestinationLon        float64 `json:"destination_lon"`
	Items                 []struct {
		ProductID int   `json:"product_id"`
		VariantID int64 `json:"variant_id"`
		Qty       int   `json:"qty"`
	} `json:"items"`
}

// Rates returns courier options for the given destination and cart.
// The weight is computed server-side from the product catalog, never trusted
// from the client.
func (h *ShippingHandler) Rates(c *fiber.Ctx) error {
	var req ratesRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if len(req.Items) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Items are required",
		})
	}
	if len(req.Items) > maxOrderLines {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("Too many cart lines (max %d)", maxOrderLines),
		})
	}
	if req.DestinationPostalCode == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Destination postal code is required",
		})
	}

	weight := 0
	subtotal := 0
	items := make([]shipping.ShipmentItem, 0, len(req.Items))
	categorySet := map[int64]struct{}{}
	for _, item := range req.Items {
		if item.Qty <= 0 || item.Qty > maxItemQty {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": fmt.Sprintf("Item quantity must be between 1 and %d", maxItemQty),
			})
		}

		product, err := h.repo.FindByID(item.ProductID)
		if err != nil {
			if errors.Is(err, repository.ErrProductNotFound) {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": "Unknown product in cart",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to load product",
			})
		}

		unitPrice := product.Price
		unitWeight := product.WeightGram
		itemName := product.Name
		if len(product.Variants) > 0 {
			if item.VariantID == 0 {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("Choose a size for %s", product.Name),
				})
			}
			variant := findProductVariant(product, item.VariantID)
			if variant == nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("Unknown size for %s", product.Name),
				})
			}
			if !variant.IsAvailable || variant.Stock < item.Qty {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("%s is out of stock", variant.Name),
				})
			}
			unitPrice = variant.Price
			unitWeight = variant.WeightGram
			itemName = product.Name + " · " + variant.Name
		}
		for _, category := range product.Categories {
			categorySet[category.ID] = struct{}{}
		}
		weight += unitWeight * item.Qty
		subtotal += unitPrice * item.Qty
		items = append(items, shipping.ShipmentItem{
			Name:       itemName,
			Value:      unitPrice,
			Quantity:   item.Qty,
			WeightGram: unitWeight,
		})
	}

	if weight == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Product weight is not configured",
		})
	}

	rates, err := h.provider.Rates(shipping.RateRequest{
		DestinationPostalCode: req.DestinationPostalCode,
		DestinationLat:        req.DestinationLat,
		DestinationLon:        req.DestinationLon,
		WeightGram:            weight,
		Items:                 items,
	})
	if err != nil {
		if errors.Is(err, shipping.ErrNotConfigured) {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": "Shipping is not configured",
			})
		}
		log.Printf("shipping rates failed for %s: %v", req.DestinationPostalCode, err)
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": "Failed to load shipping rates",
		})
	}

	cart := shipping.Cart{
		Subtotal:    subtotal,
		WeightGram:  weight,
		PostalCode:  req.DestinationPostalCode,
		CategoryIDs: sortedCategoryIDs(categorySet),
	}
	policy := resolveActivePolicy(h.policy, cart, time.Now())
	policy, variant := applyShippingExperiment(h.experiments, req.SessionID, policy)
	applied := shipping.ApplyPolicy(rates, policy, cart)

	response := fiber.Map{
		"weight_gram": weight,
		"subtotal":    subtotal,
		"rates":       applied,
		"free_shipping": fiber.Map{
			"enabled":     policy.Enabled,
			"threshold":   policy.Threshold,
			"max_subsidy": policy.MaxSubsidy,
			"eligible":    policy.Applies(cart),
		},
	}
	if variant != "" {
		response["experiment"] = fiber.Map{
			"key":     shippingThresholdExperimentKey,
			"variant": variant,
		}
	}
	return c.JSON(response)
}

// GetPolicy exposes the active free-shipping rule to the storefront (for the
// cart progress bar). It contains no secrets.
func (h *ShippingHandler) GetPolicy(c *fiber.Ctx) error {
	policy := shipping.Policy{}
	if h.policy != nil {
		var err error
		policy, err = h.policy.Get()
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to load shipping policy",
			})
		}
	}
	policy, _ = applyShippingExperiment(h.experiments, c.Query("session_id"), policy)
	return c.JSON(fiber.Map{
		"enabled":              policy.Enabled,
		"threshold":            policy.Threshold,
		"max_subsidy":          policy.MaxSubsidy,
		"zone_prefixes":        policy.ZonePrefixes,
		"max_weight_gram":      policy.MaxWeightGram,
		"category_ids":         policy.CategoryIDs,
		"exclude_category_ids": policy.ExcludeCategoryIDs,
	})
}

// GetSettings and UpdateSettings are the legacy admin endpoints. Reads return
// the effective top-priority policy; writes create a new active version through
// the versioned policy repository.
func (h *ShippingHandler) GetSettings(c *fiber.Ctx) error {
	return h.GetPolicy(c)
}

func (h *ShippingHandler) UpdateSettings(c *fiber.Ctx) error {
	var policy shipping.Policy
	if err := c.BodyParser(&policy); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}
	if policy.Threshold < 0 || policy.MaxSubsidy < 0 || policy.MaxWeightGram < 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "threshold, max_subsidy and max_weight_gram must be >= 0",
		})
	}
	if policy.Enabled && (policy.Threshold == 0 || policy.MaxSubsidy == 0) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "threshold and max_subsidy must be greater than 0 when free shipping is enabled",
		})
	}
	for i := range policy.ZonePrefixes {
		policy.ZonePrefixes[i] = strings.TrimSpace(policy.ZonePrefixes[i])
	}
	if h.policy == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Shipping policy storage is not configured",
		})
	}
	if err := h.policy.Update(policy); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save shipping policy",
		})
	}
	return h.GetPolicy(c)
}

// sortedCategoryIDs turns the set collected from the cart into a stable slice,
// so responses and tests do not depend on map iteration order.
func sortedCategoryIDs(set map[int64]struct{}) []int64 {
	if len(set) == 0 {
		return nil
	}
	out := make([]int64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
