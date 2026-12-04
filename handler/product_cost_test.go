package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/model"
	"golearn/repository"
)

func TestPublicProductHidesCostPrice(t *testing.T) {
	repo := repository.NewMemoryProductRepository()
	cost := 65000
	if _, err := repo.UpdateProduct(1, model.ProductUpdate{CostPrice: &cost}); err != nil {
		t.Fatal(err)
	}

	h := handler.NewProductHandler(repo)
	app := fiber.New()
	app.Get("/products/:id", h.GetProductByID)
	app.Get("/admin/products", h.GetAllProducts)

	public, err := app.Test(httptest.NewRequest(http.MethodGet, "/products/1", nil))
	if err != nil {
		t.Fatal(err)
	}
	var publicBody map[string]any
	if err := json.NewDecoder(public.Body).Decode(&publicBody); err != nil {
		t.Fatal(err)
	}
	if _, ok := publicBody["cost_price"]; ok {
		t.Fatal("public product response leaked cost_price")
	}

	admin, err := app.Test(httptest.NewRequest(http.MethodGet, "/admin/products", nil))
	if err != nil {
		t.Fatal(err)
	}
	var adminBody []map[string]any
	if err := json.NewDecoder(admin.Body).Decode(&adminBody); err != nil {
		t.Fatal(err)
	}
	if got, _ := adminBody[0]["cost_price"].(float64); int(got) != cost {
		t.Errorf("admin cost_price = %v, want %d", adminBody[0]["cost_price"], cost)
	}
}
