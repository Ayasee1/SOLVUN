package handler

import (
	"errors"
	"log"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
	"golearn/repository"
)

var categorySlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func normalizeCategoryInput(input *model.CategoryInput) {
	input.Name = strings.TrimSpace(input.Name)
	input.Slug = strings.TrimSpace(strings.ToLower(input.Slug))
	if input.Slug == "" {
		input.Slug = slugify(input.Name)
	}
}

func validateCategoryInput(input model.CategoryInput) error {
	if input.Name == "" || len(input.Name) > 80 {
		return errors.New("name is required (max 80 characters)")
	}
	if len(input.Slug) < 2 || len(input.Slug) > 60 || !categorySlugPattern.MatchString(input.Slug) {
		return errors.New("slug must be 2-60 lowercase letters, numbers or dashes")
	}
	if input.SortOrder < 0 || input.SortOrder > 10000 {
		return errors.New("sort_order must be between 0 and 10000")
	}
	return nil
}

func (h *ProductHandler) GetCategories(c *fiber.Ctx) error {
	categories, err := h.repo.ListCategories()
	if err != nil {
		log.Printf("category list failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load categories",
		})
	}
	return c.JSON(categories)
}

func (h *ProductHandler) CreateCategory(c *fiber.Ctx) error {
	var input model.CategoryInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	normalizeCategoryInput(&input)
	if err := validateCategoryInput(input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	category, err := h.repo.CreateCategory(input)
	if err != nil {
		if errors.Is(err, repository.ErrCategorySlugTaken) {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "Slug already exists"})
		}
		log.Printf("category create failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create category"})
	}
	return c.Status(fiber.StatusCreated).JSON(category)
}

func (h *ProductHandler) UpdateCategory(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid category id"})
	}
	var input model.CategoryInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	normalizeCategoryInput(&input)
	if err := validateCategoryInput(input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	category, err := h.repo.UpdateCategory(int64(id), input)
	if err != nil {
		if errors.Is(err, repository.ErrCategoryNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Category not found"})
		}
		if errors.Is(err, repository.ErrCategorySlugTaken) {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "Slug already exists"})
		}
		log.Printf("category update failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update category"})
	}
	return c.JSON(category)
}

func (h *ProductHandler) DeleteCategory(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid category id"})
	}
	if err := h.repo.DeleteCategory(int64(id)); err != nil {
		if errors.Is(err, repository.ErrCategoryNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Category not found"})
		}
		log.Printf("category delete failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete category"})
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *ProductHandler) SetCategoryProducts(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid category id"})
	}
	var payload struct {
		ProductIDs []int `json:"product_ids"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	if len(payload.ProductIDs) > 1000 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Too many products"})
	}
	if err := h.repo.SetCategoryProducts(int64(id), payload.ProductIDs); err != nil {
		if errors.Is(err, repository.ErrCategoryNotFound) || errors.Is(err, repository.ErrProductNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
		}
		log.Printf("category product assignment failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to assign products"})
	}
	return c.SendStatus(fiber.StatusNoContent)
}
