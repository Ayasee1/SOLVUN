package handler

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
	"golearn/repository"
)

var experimentKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,49}$`)

type ExperimentHandler struct {
	repo repository.ExperimentRepository
}

func NewExperimentHandler(repo repository.ExperimentRepository) *ExperimentHandler {
	return &ExperimentHandler{repo: repo}
}

func validSessionID(sessionID string) bool {
	return len(sessionID) >= 8 && len(sessionID) <= 100
}

// Assign returns the deterministic variant for each running experiment. It is
// safe to call on every page load; the repository persists the first choice.
func (h *ExperimentHandler) Assign(c *fiber.Ctx) error {
	var payload struct {
		SessionID string   `json:"session_id"`
		Keys      []string `json:"keys"`
	}
	if err := c.BodyParser(&payload); err != nil || !validSessionID(payload.SessionID) ||
		len(payload.Keys) == 0 || len(payload.Keys) > 10 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid assignment request",
		})
	}

	assignments := make(map[string]string, len(payload.Keys))
	for _, key := range payload.Keys {
		if !experimentKeyPattern.MatchString(key) {
			continue
		}
		variant, err := h.repo.Assign(key, payload.SessionID)
		if err != nil {
			if errors.Is(err, repository.ErrExperimentNotFound) || errors.Is(err, repository.ErrExperimentNotRunning) {
				continue
			}
			log.Printf("experiment assign failed for %s: %v", key, err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to assign experiment",
			})
		}
		assignments[key] = variant
	}
	return c.JSON(fiber.Map{"assignments": assignments})
}

// Expose records that the visitor actually saw/used the assigned variant.
// Assignment alone is not an exposure.
func (h *ExperimentHandler) Expose(c *fiber.Ctx) error {
	var payload struct {
		ExperimentKey  string `json:"experiment_key"`
		SessionID      string `json:"session_id"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := c.BodyParser(&payload); err != nil ||
		!experimentKeyPattern.MatchString(payload.ExperimentKey) ||
		!validSessionID(payload.SessionID) ||
		len(payload.IdempotencyKey) > 100 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid exposure request",
		})
	}
	variant, err := h.repo.Expose(payload.ExperimentKey, payload.SessionID, payload.IdempotencyKey)
	if err != nil {
		if errors.Is(err, repository.ErrExperimentNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Experiment not found"})
		}
		if errors.Is(err, repository.ErrExperimentNotRunning) {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "Experiment is not running"})
		}
		log.Printf("experiment exposure failed for %s: %v", payload.ExperimentKey, err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to record exposure"})
	}
	return c.JSON(fiber.Map{"experiment_key": payload.ExperimentKey, "variant": variant})
}

func (h *ExperimentHandler) List(c *fiber.Ctx) error {
	experiments, err := h.repo.List()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load experiments"})
	}
	return c.JSON(experiments)
}

func (h *ExperimentHandler) Create(c *fiber.Ctx) error {
	var experiment model.Experiment
	if err := c.BodyParser(&experiment); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	experiment.Key = strings.TrimSpace(experiment.Key)
	experiment.Name = strings.TrimSpace(experiment.Name)
	if !experimentKeyPattern.MatchString(experiment.Key) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "key must be 3-50 lowercase letters, numbers, _ or -"})
	}
	if experiment.Name == "" || len(experiment.Name) > 120 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name is required (max 120 characters)"})
	}
	if len(experiment.Variants) < 2 || len(experiment.Variants) > 5 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "use 2-5 variants"})
	}
	if experiment.PrimaryMetric == "" {
		experiment.PrimaryMetric = "cm_per_visitor"
	}
	seen := make(map[string]struct{}, len(experiment.Variants))
	totalWeight := 0
	for i := range experiment.Variants {
		variant := &experiment.Variants[i]
		variant.Key = strings.TrimSpace(variant.Key)
		if variant.Key == "" || len(variant.Key) > 40 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "each variant needs a key (max 40 characters)"})
		}
		if _, ok := seen[variant.Key]; ok {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "variant keys must be unique"})
		}
		seen[variant.Key] = struct{}{}
		if variant.Weight <= 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "variant weights must be positive"})
		}
		if err := validateVariantParams(variant.Params); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		totalWeight += variant.Weight
	}
	if totalWeight != 100 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "variant weights must add up to 100"})
	}
	if experiment.Status == "" {
		experiment.Status = "draft"
	}
	if experiment.Status != "draft" && experiment.Status != "running" && experiment.Status != "stopped" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid status"})
	}

	created, err := h.repo.Create(experiment)
	if err != nil {
		log.Printf("create experiment failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create experiment"})
	}
	return c.Status(fiber.StatusCreated).JSON(created)
}

// validateVariantParams keeps variant config small and flat so it cannot be
// used to store arbitrary blobs. Numbers may be fractional in JSON but the
// shipping policy only reads integer-like values.
func validateVariantParams(params map[string]any) error {
	if len(params) > 10 {
		return errors.New("variant params support at most 10 keys")
	}
	for key, value := range params {
		if len(key) > 40 {
			return errors.New("variant param keys must be at most 40 characters")
		}
		switch typed := value.(type) {
		case string:
			if len(typed) > 200 {
				return errors.New("variant param strings must be at most 200 characters")
			}
		case bool:
		case float64:
			if math.IsNaN(typed) || math.IsInf(typed, 0) {
				return errors.New("variant param numbers must be finite")
			}
		default:
			return errors.New("variant params must be strings, numbers, or booleans")
		}
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return errors.New("variant params are not valid JSON")
	}
	if len(raw) > 1024 {
		return errors.New("variant params must be at most 1 KB")
	}
	return nil
}

func (h *ExperimentHandler) UpdateStatus(c *fiber.Ctx) error {
	var payload struct {
		Status string `json:"status"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	if payload.Status != "draft" && payload.Status != "running" && payload.Status != "stopped" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid status"})
	}
	updated, err := h.repo.UpdateStatus(c.Params("key"), payload.Status)
	if err != nil {
		if errors.Is(err, repository.ErrExperimentNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Experiment not found"})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update experiment"})
	}
	return c.JSON(updated)
}

func (h *ExperimentHandler) Report(c *fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days", "30"))
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	report, err := h.repo.Report(c.Params("key"), time.Now().UTC().AddDate(0, 0, -days))
	if err != nil {
		if errors.Is(err, repository.ErrExperimentNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Experiment not found"})
		}
		log.Printf("experiment report failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load report"})
	}
	report.Days = days
	return c.JSON(report)
}
