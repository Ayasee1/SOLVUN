package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/model"
	"golearn/repository"
)

func categoryApp() *fiber.App {
	repo := repository.NewMemoryProductRepository()
	ph := handler.NewProductHandler(repo)
	app := fiber.New()
	app.Get("/categories", ph.GetCategories)
	app.Get("/products", ph.GetProducts)
	app.Get("/products/:id", ph.GetProductByID)
	app.Post("/admin/products", ph.CreateProduct)
	app.Get("/admin/categories", ph.GetCategories)
	app.Post("/admin/categories", ph.CreateCategory)
	app.Patch("/admin/categories/:id", ph.UpdateCategory)
	app.Delete("/admin/categories/:id", ph.DeleteCategory)
	app.Put("/admin/categories/:id/products", ph.SetCategoryProducts)
	return app
}

func categoryJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCategoriesAdminAndPublicFilter(t *testing.T) {
	app := categoryApp()

	req, _ := http.NewRequest(http.MethodPost, "/admin/categories",
		bytes.NewReader(categoryJSON(t, map[string]any{"name": "Parfum", "sort_order": 1})))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("create category status = %d", resp.StatusCode)
	}
	var category model.Category
	if err := json.NewDecoder(resp.Body).Decode(&category); err != nil {
		t.Fatal(err)
	}
	if category.Slug != "parfum" {
		t.Errorf("slug = %q, want parfum", category.Slug)
	}

	req, _ = http.NewRequest(http.MethodPost, "/admin/categories",
		bytes.NewReader(categoryJSON(t, map[string]any{"name": "Parfum again", "slug": "parfum"})))
	req.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(req); resp.StatusCode != fiber.StatusConflict {
		t.Errorf("duplicate slug status = %d, want 409", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, "/admin/products", bytes.NewReader(categoryJSON(t, map[string]any{
		"name": "Rose 30ml", "price": 150000, "stock": 5, "weight_gram": 200,
		"category_ids": []int64{category.ID},
	})))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("create product status = %d", resp.StatusCode)
	}
	var product model.Product
	if err := json.NewDecoder(resp.Body).Decode(&product); err != nil {
		t.Fatal(err)
	}
	if len(product.Categories) != 1 || product.Categories[0].Slug != "parfum" {
		t.Errorf("product categories = %+v", product.Categories)
	}

	req, _ = http.NewRequest(http.MethodGet, "/products?category=parfum", nil)
	resp, _ = app.Test(req)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("filtered products status = %d", resp.StatusCode)
	}
	var products []model.Product
	if err := json.NewDecoder(resp.Body).Decode(&products); err != nil {
		t.Fatal(err)
	}
	if len(products) != 1 || products[0].Name != "Rose 30ml" {
		t.Errorf("filtered products = %+v", products)
	}

	req, _ = http.NewRequest(http.MethodPut, "/admin/categories/"+itoa(category.ID)+"/products",
		bytes.NewReader(categoryJSON(t, map[string]any{"product_ids": []int{2}})))
	req.Header.Set("Content-Type", "application/json")
	if resp, _ := app.Test(req); resp.StatusCode != fiber.StatusNoContent {
		t.Fatalf("assignment status = %d", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, "/products?category=parfum", nil)
	resp, _ = app.Test(req)
	_ = json.NewDecoder(resp.Body).Decode(&products)
	if len(products) != 1 || products[0].ID != 2 {
		t.Errorf("products after assignment = %+v", products)
	}
}

func itoa(value int64) string {
	if value == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	return string(buf[i:])
}
