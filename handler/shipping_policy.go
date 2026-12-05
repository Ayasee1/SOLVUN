package handler

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"golearn/repository"
	"golearn/shipping"
)

// shippingPolicyActor is the audit actor for the single-operator admin. When
// the dashboard grows real users this should come from the session.
const shippingPolicyActor = "admin"

// resolveActivePolicy evaluates the priority-ordered active versions for this
// cart. If the policy service fails it falls back to the last readable policy;
// if that also fails the order still checks out with no subsidy. A matching
// disabled version intentionally stops lower-priority rules (kill switch).
func resolveActivePolicy(repo repository.ShippingSettingsRepository, cart shipping.Cart, now time.Time) shipping.Policy {
	if repo == nil {
		return shipping.Policy{}
	}
	versions, err := repo.Active(now)
	if err != nil {
		log.Printf("shipping policy lookup failed, falling back to last policy: %v", err)
		policy, fallbackErr := repo.Get()
		if fallbackErr != nil {
			log.Printf("shipping policy fallback failed, checkout continues without subsidy: %v", fallbackErr)
			return shipping.Policy{}
		}
		return policy
	}
	version, ok := shipping.Resolve(versions, cart, now)
	if !ok {
		return shipping.Policy{}
	}
	return version.Policy()
}

func (h *ShippingHandler) ListPolicies(c *fiber.Ctx) error {
	versions, err := h.policy.List()
	if err != nil {
		log.Printf("shipping policy list failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load shipping policies"})
	}
	return c.JSON(versions)
}

func (h *ShippingHandler) CreatePolicy(c *fiber.Ctx) error {
	var input shipping.PolicyVersion
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	if err := validatePolicyVersion(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	version, err := h.policy.CreateVersion(input, shippingPolicyActor)
	if err != nil {
		log.Printf("shipping policy create failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create policy version"})
	}
	return c.Status(fiber.StatusCreated).JSON(version)
}

func (h *ShippingHandler) SetPolicyActive(c *fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid policy id"})
	}
	var payload struct {
		Active *bool `json:"active"`
	}
	if err := c.BodyParser(&payload); err != nil || payload.Active == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "active is required"})
	}
	if err := h.policy.SetActive(id, *payload.Active, shippingPolicyActor); err != nil {
		if errors.Is(err, repository.ErrShippingPolicyNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Policy not found"})
		}
		log.Printf("shipping policy activate failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update policy"})
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *ShippingHandler) RollbackPolicy(c *fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid policy id"})
	}
	version, err := h.policy.Rollback(id, shippingPolicyActor)
	if err != nil {
		if errors.Is(err, repository.ErrShippingPolicyNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Policy not found"})
		}
		log.Printf("shipping policy rollback failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to roll back policy"})
	}
	return c.JSON(version)
}

func (h *ShippingHandler) KillSwitch(c *fiber.Ctx) error {
	version, err := h.policy.KillSwitch(shippingPolicyActor)
	if err != nil {
		log.Printf("shipping policy kill switch failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to disable subsidies"})
	}
	return c.JSON(version)
}

func (h *ShippingHandler) PolicyAudit(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 50)
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	entries, err := h.policy.Audit(limit)
	if err != nil {
		log.Printf("shipping policy audit failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load audit log"})
	}
	return c.JSON(entries)
}

func validatePolicyVersion(input *shipping.PolicyVersion) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 120 {
		return errors.New("name is required (max 120 characters)")
	}
	if input.Priority < 0 || input.Priority > 10000 {
		return errors.New("priority must be between 0 and 10000")
	}
	if input.Conditions.MinSubtotal < 0 || input.Conditions.MaxSubtotal < 0 || input.Conditions.MaxWeightGram < 0 {
		return errors.New("conditions must be zero or positive")
	}
	if input.Conditions.MaxSubtotal > 0 && input.Conditions.MaxSubtotal < input.Conditions.MinSubtotal {
		return errors.New("max_subtotal must be greater than min_subtotal")
	}
	zones := input.Conditions.ZonePrefixes[:0]
	for _, zone := range input.Conditions.ZonePrefixes {
		zone = strings.TrimSpace(zone)
		if zone == "" {
			continue
		}
		if len(zone) > 10 {
			return errors.New("zone prefixes must be at most 10 characters")
		}
		zones = append(zones, zone)
	}
	if len(zones) > 20 {
		return errors.New("at most 20 zone prefixes")
	}
	input.Conditions.ZonePrefixes = zones
	categories, err := normalizeCategoryIDs(input.Conditions.CategoryIDs)
	if err != nil {
		return err
	}
	excluded, err := normalizeCategoryIDs(input.Conditions.ExcludeCategoryIDs)
	if err != nil {
		return err
	}
	excludedSet := make(map[int64]struct{}, len(excluded))
	for _, id := range excluded {
		excludedSet[id] = struct{}{}
	}
	for _, id := range categories {
		if _, both := excludedSet[id]; both {
			return fmt.Errorf("category %d cannot be both required and excluded", id)
		}
	}
	input.Conditions.CategoryIDs = categories
	input.Conditions.ExcludeCategoryIDs = excluded
	if input.Actions.MaxSubsidy < 0 {
		return errors.New("max_subsidy must be zero or positive")
	}
	if input.Actions.FreeShipping && input.Actions.MaxSubsidy <= 0 {
		return errors.New("max_subsidy must be greater than 0 when free shipping is enabled")
	}
	if input.StartsAt != nil && input.EndsAt != nil && !input.EndsAt.After(*input.StartsAt) {
		return errors.New("ends_at must be after starts_at")
	}
	input.Actions.CheapestOnly = true
	return nil
}

// normalizeCategoryIDs trims the list to positive, unique ids. A category that
// does not exist still never matches a cart, so a stale id fails closed.
func normalizeCategoryIDs(values []int64) ([]int64, error) {
	if len(values) == 0 {
		return nil, nil
	}
	seen := make(map[int64]struct{}, len(values))
	out := make([]int64, 0, len(values))
	for _, id := range values {
		if id <= 0 {
			return nil, errors.New("category ids must be positive")
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) > 100 {
		return nil, errors.New("at most 100 categories per policy")
	}
	return out, nil
}
