package handler

import (
	"log"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
	"golearn/repository"
)

var feeMethodPattern = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

type PaymentFeeHandler struct {
	repo repository.PaymentFeeRepository
}

func NewPaymentFeeHandler(repo repository.PaymentFeeRepository) *PaymentFeeHandler {
	return &PaymentFeeHandler{repo: repo}
}

func (h *PaymentFeeHandler) Get(c *fiber.Ctx) error {
	rules, err := h.repo.Get()
	if err != nil {
		log.Printf("payment fee settings load failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load payment fees",
		})
	}
	if rules.Methods == nil {
		rules.Methods = map[string]model.FeeRule{}
	}
	return c.JSON(rules)
}

// Update validates the schedule. Percentages are in basis points so 0.7% is
// stored as 70 without floating point; flat fees are rupiah.
func (h *PaymentFeeHandler) Update(c *fiber.Ctx) error {
	var rules model.PaymentFeeRules
	if err := c.BodyParser(&rules); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}
	if len(rules.Methods) > 20 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "At most 20 payment methods",
		})
	}
	normalized := make(map[string]model.FeeRule, len(rules.Methods))
	for method, rule := range rules.Methods {
		method = strings.TrimSpace(strings.ToLower(method))
		if method == "*" {
			method = "default"
		}
		if !feeMethodPattern.MatchString(method) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Method keys must be 1-40 lowercase letters, numbers or _",
			})
		}
		if rule.PercentBPS < 0 || rule.PercentBPS > 10000 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "percent_bps must be between 0 and 10000",
			})
		}
		if rule.Flat < 0 || rule.Flat > 1_000_000 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "flat must be between 0 and 1000000",
			})
		}
		if _, ok := normalized[method]; ok {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Duplicate method key",
			})
		}
		normalized[method] = rule
	}
	rules.Methods = normalized

	if err := h.repo.Update(rules); err != nil {
		log.Printf("payment fee settings save failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save payment fees",
		})
	}
	return c.JSON(rules)
}
