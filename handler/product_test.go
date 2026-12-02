package handler_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"golearn/model"
)

func fetchProducts(t *testing.T, app *fiber.App, path string) []model.Product {
	t.Helper()

	req, _ := http.NewRequest(http.MethodGet, path, nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
	}

	var products []model.Product
	if err := json.NewDecoder(resp.Body).Decode(&products); err != nil {
		t.Fatal(err)
	}
	return products
}

func TestAdminProductListIncludesHidden(t *testing.T) {
	app, _ := setupApp()

	// hide product 1 through the admin update endpoint
	req, _ := http.NewRequest(http.MethodPatch, "/admin/products/1", bytes.NewReader([]byte(`{"is_available":false}`)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("hide status = %d, want 200", resp.StatusCode)
	}

	if public := fetchProducts(t, app, "/products"); len(public) != 5 {
		t.Errorf("public list has %d products, want 5 (hidden one excluded)", len(public))
	}
	if admin := fetchProducts(t, app, "/admin/products"); len(admin) != 6 {
		t.Errorf("admin list has %d products, want 6 (includes hidden)", len(admin))
	}
}

func TestPublicProductListShowsSoldOutButHidesHidden(t *testing.T) {
	app, _ := setupApp()

	patch := func(id int, body string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPatch, fmt.Sprintf("/admin/products/%d", id), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("patch %d status = %d, want 200", id, resp.StatusCode)
		}
	}

	// A product that sells out stays visible so the shop can label it Sold out.
	patch(6, `{"stock":0}`)

	public := fetchProducts(t, app, "/products")
	if len(public) != 6 {
		t.Fatalf("public list has %d products, want 6 (sold-out product included)", len(public))
	}
	var soldOut *model.Product
	for i := range public {
		if public[i].ID == 6 {
			soldOut = &public[i]
		}
	}
	if soldOut == nil || soldOut.Stock != 0 || soldOut.IsAvailable {
		t.Fatalf("product 6 = %+v, want an unavailable zero-stock entry", soldOut)
	}

	// A product hidden by an admin while it still has stock stays out of the
	// public list, even though sold-out pieces are listed.
	patch(5, `{"is_available":false}`)

	public = fetchProducts(t, app, "/products")
	if len(public) != 5 {
		t.Fatalf("public list has %d products, want 5 (manually hidden product excluded)", len(public))
	}
	for _, product := range public {
		if product.ID == 5 {
			t.Fatal("manually hidden product 5 is still in the public list")
		}
	}

	// The cart uses the full list to drop both kinds of unavailable lines.
	all := fetchProducts(t, app, "/products?include_unavailable=1")
	if len(all) != 6 {
		t.Fatalf("cart list has %d products, want 6", len(all))
	}
}
