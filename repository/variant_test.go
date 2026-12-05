package repository

import (
	"errors"
	"testing"

	"golearn/model"
)

func variantInputs() []model.ProductVariant {
	return []model.ProductVariant{
		{Name: "30 ml", SKU: "P-30", Price: 150000, Stock: 2, WeightGram: 200, CostPrice: 50000, IsAvailable: true, SortOrder: 1},
		{Name: "50 ml", SKU: "P-50", Price: 220000, Stock: 3, WeightGram: 300, CostPrice: 70000, IsAvailable: true, SortOrder: 2},
	}
}

func TestMemoryVariantsAndStock(t *testing.T) {
	repo := NewMemoryProductRepository()
	if err := repo.SetProductVariants(1, variantInputs()); err != nil {
		t.Fatal(err)
	}
	product, err := repo.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Variants) != 2 {
		t.Fatalf("variants = %+v", product.Variants)
	}
	if product.Price != 150000 || product.Stock != 5 || product.CostPrice != 50000 {
		t.Errorf("derived product = price %d stock %d cost %d", product.Price, product.Stock, product.CostPrice)
	}
	first := product.Variants[0]
	if err := repo.DecreaseStockRequest(StockRequest{Variants: map[int64]int{first.ID: 1}}); err != nil {
		t.Fatal(err)
	}
	product, _ = repo.FindByID(1)
	if product.Variants[0].Stock != 1 || product.Stock != 4 {
		t.Errorf("after decrease = variant %d product %d", product.Variants[0].Stock, product.Stock)
	}
	if err := repo.DecreaseStockRequest(StockRequest{Variants: map[int64]int{first.ID: 2}}); !errors.Is(err, ErrNotEnoughStock) {
		t.Errorf("oversell err = %v", err)
	}
	if err := repo.ReleaseStockRequest(StockRequest{Variants: map[int64]int{first.ID: 1}}); err != nil {
		t.Fatal(err)
	}
	product, _ = repo.FindByID(1)
	if product.Variants[0].Stock != 2 || product.Stock != 5 {
		t.Errorf("after release = variant %d product %d", product.Variants[0].Stock, product.Stock)
	}
}

func TestPostgresVariantsAndStock(t *testing.T) {
	pool, _ := postgresSettleRepo(t)
	repo := NewPostgresProductRepository(pool)
	if err := repo.SetProductVariants(1, variantInputs()); err != nil {
		t.Fatal(err)
	}
	product, err := repo.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Variants) != 2 || product.Price != 150000 || product.Stock != 5 {
		t.Fatalf("product = %+v", product)
	}
	first := product.Variants[0]
	if err := repo.DecreaseStockRequest(StockRequest{Variants: map[int64]int{first.ID: 1}}); err != nil {
		t.Fatal(err)
	}
	product, _ = repo.FindByID(1)
	if product.Variants[0].Stock != 1 || product.Stock != 4 {
		t.Errorf("after decrease = variant %d product %d", product.Variants[0].Stock, product.Stock)
	}
	if err := repo.ReleaseStockRequest(StockRequest{Variants: map[int64]int{first.ID: 1}}); err != nil {
		t.Fatal(err)
	}
	product, _ = repo.FindByID(1)
	if product.Variants[0].Stock != 2 || product.Stock != 5 {
		t.Errorf("after release = variant %d product %d", product.Variants[0].Stock, product.Stock)
	}
}
