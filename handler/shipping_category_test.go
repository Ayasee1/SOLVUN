package handler_test

import (
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/model"
	"golearn/repository"
	"golearn/shipping"
)

// categoryPolicyApp wires rates and orders against one product repo so a test
// can assign a category, then check the subsidy follows the cart contents.
func categoryPolicyApp(t *testing.T, products *repository.MemoryProductRepository, categoryID int64) (*fiber.App, *repository.MemoryShippingPolicyRepository) {
	t.Helper()

	orders := repository.NewMemoryOrderRepository()
	orders.SetProducts(products)
	policies := repository.NewMemoryShippingSettingsRepository()
	if _, err := policies.CreateVersion(shipping.PolicyVersion{
		Name:     "Parfum only",
		Priority: 100,
		Active:   true,
		Conditions: shipping.PolicyConditions{
			MinSubtotal: 1,
			CategoryIDs: []int64{categoryID},
		},
		Actions: shipping.PolicyActions{FreeShipping: true, MaxSubsidy: 15000},
	}, "admin"); err != nil {
		t.Fatal(err)
	}

	fake := &fakeShipping{rates: []shipping.Rate{
		{Courier: "jne", Service: "reg", Price: 25000},
	}}
	shippingHandler := handler.NewShippingHandler(fake, products)
	shippingHandler.SetPolicyRepository(policies)

	orderHandler := handler.NewOrderHandler(products, orders, &countingGateway{}, &fakeMailer{}, fake, "http://store.test")
	orderHandler.SetShippingPolicy(policies)

	app := fiber.New()
	app.Post("/shipping/rates", shippingHandler.Rates)
	app.Post("/orders", orderHandler.CreateOrder)
	return app, policies
}

func TestRatesCategoryConditionFollowsCart(t *testing.T) {
	products := repository.NewMemoryProductRepository()
	category, err := products.CreateCategory(model.CategoryInput{Name: "Parfum", Slug: "parfum"})
	if err != nil {
		t.Fatal(err)
	}
	if err := products.SetProductCategories(1, []int64{category.ID}); err != nil {
		t.Fatal(err)
	}
	app, _ := categoryPolicyApp(t, products, category.ID)

	// Product 1 is in the required category: cheapest rate is subsidised.
	_, payload := postRates(t, app, `{"destination_postal_code":"40123","items":[{"product_id":1,"qty":1}]}`)
	rate := payload["rates"].([]any)[0].(map[string]any)
	if rate["discount"].(float64) != 15000 {
		t.Errorf("categorised cart discount = %v, want 15000", rate["discount"])
	}

	// Product 2 is not in the category: the same rule must not apply.
	_, payload = postRates(t, app, `{"destination_postal_code":"40123","items":[{"product_id":2,"qty":1}]}`)
	rate = payload["rates"].([]any)[0].(map[string]any)
	if _, subsidised := rate["discount"]; subsidised {
		t.Errorf("cart outside the category must not be subsidised: %v", rate)
	}
}

func TestRatesExcludedCategoryBlocksMixedCart(t *testing.T) {
	products := repository.NewMemoryProductRepository()
	category, err := products.CreateCategory(model.CategoryInput{Name: "Furniture", Slug: "furniture"})
	if err != nil {
		t.Fatal(err)
	}
	if err := products.SetProductCategories(2, []int64{category.ID}); err != nil {
		t.Fatal(err)
	}

	policies := repository.NewMemoryShippingSettingsRepository()
	if _, err := policies.CreateVersion(shipping.PolicyVersion{
		Name:     "No furniture",
		Priority: 100,
		Active:   true,
		Conditions: shipping.PolicyConditions{
			MinSubtotal:        1,
			ExcludeCategoryIDs: []int64{category.ID},
		},
		Actions: shipping.PolicyActions{FreeShipping: true, MaxSubsidy: 15000},
	}, "admin"); err != nil {
		t.Fatal(err)
	}

	fake := &fakeShipping{rates: []shipping.Rate{{Courier: "jne", Service: "reg", Price: 25000}}}
	shippingHandler := handler.NewShippingHandler(fake, products)
	shippingHandler.SetPolicyRepository(policies)
	app := fiber.New()
	app.Post("/shipping/rates", shippingHandler.Rates)

	// Product 1 alone is fine.
	_, payload := postRates(t, app, `{"destination_postal_code":"40123","items":[{"product_id":1,"qty":1}]}`)
	if rate := payload["rates"].([]any)[0].(map[string]any); rate["discount"].(float64) != 15000 {
		t.Errorf("clean cart discount = %v, want 15000", rate["discount"])
	}

	// Adding an excluded product kills the subsidy for the whole order.
	_, payload = postRates(t, app, `{"destination_postal_code":"40123","items":[{"product_id":1,"qty":1},{"product_id":2,"qty":1}]}`)
	rate := payload["rates"].([]any)[0].(map[string]any)
	if _, subsidised := rate["discount"]; subsidised {
		t.Errorf("mixed cart with an excluded category was subsidised: %v", rate)
	}
}

func TestOrderCreationUsesCategoryCondition(t *testing.T) {
	products := repository.NewMemoryProductRepository()
	category, err := products.CreateCategory(model.CategoryInput{Name: "Parfum", Slug: "parfum"})
	if err != nil {
		t.Fatal(err)
	}
	if err := products.SetProductCategories(1, []int64{category.ID}); err != nil {
		t.Fatal(err)
	}
	app, _ := categoryPolicyApp(t, products, category.ID)

	order := validOrder(model.Item{ID: 1, Qty: 1})
	order.Courier = "jne"
	order.CourierService = "reg"
	resp, created := postOrderModel(t, app, order)
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if created.ShippingSubsidy != 15000 {
		t.Errorf("subsidy = %d, want 15000", created.ShippingSubsidy)
	}
	if created.ShippingCost != 10000 {
		t.Errorf("shipping cost = %d, want 10000", created.ShippingCost)
	}

	order = validOrder(model.Item{ID: 2, Qty: 1})
	order.Email = "other@mail.com"
	order.Phone = "0813"
	order.Courier = "jne"
	order.CourierService = "reg"
	resp, created = postOrderModel(t, app, order)
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if created.ShippingSubsidy != 0 {
		t.Errorf("cart outside the category got a subsidy: %d", created.ShippingSubsidy)
	}
	if created.ShippingCost != 25000 {
		t.Errorf("shipping cost = %d, want 25000", created.ShippingCost)
	}
}
