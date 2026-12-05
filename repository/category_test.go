package repository

import (
	"errors"
	"testing"

	"golearn/model"
)

func TestMemoryCategoriesAndAssignment(t *testing.T) {
	repo := NewMemoryProductRepository()

	parfum, err := repo.CreateCategory(model.CategoryInput{Name: "Parfum", Slug: "parfum", SortOrder: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProductCategories(1, []int64{parfum.ID}); err != nil {
		t.Fatal(err)
	}
	product, err := repo.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Categories) != 1 || product.Categories[0].Slug != "parfum" {
		t.Errorf("product categories = %+v", product.Categories)
	}

	if err := repo.SetCategoryProducts(parfum.ID, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	categories, err := repo.ListCategories()
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 1 || categories[0].ProductCount != 2 {
		t.Errorf("categories = %+v", categories)
	}

	if err := repo.DeleteCategory(parfum.ID); err != nil {
		t.Fatal(err)
	}
	product, _ = repo.FindByID(1)
	if len(product.Categories) != 0 {
		t.Errorf("categories survived delete: %+v", product.Categories)
	}
	if _, err := repo.CreateCategory(model.CategoryInput{Name: "Parfum", Slug: "parfum"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateCategory(model.CategoryInput{Name: "Parfum again", Slug: "parfum"}); !errors.Is(err, ErrCategorySlugTaken) {
		t.Errorf("duplicate slug err = %v", err)
	}
}

func TestPostgresCategoriesAndAssignment(t *testing.T) {
	pool, _ := postgresSettleRepo(t)
	repo := NewPostgresProductRepository(pool)

	parfum, err := repo.CreateCategory(model.CategoryInput{Name: "Parfum", Slug: "parfum", SortOrder: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProductCategories(1, []int64{parfum.ID}); err != nil {
		t.Fatal(err)
	}
	product, err := repo.FindByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Categories) != 1 || product.Categories[0].Slug != "parfum" {
		t.Errorf("product categories = %+v", product.Categories)
	}

	if err := repo.SetCategoryProducts(parfum.ID, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	categories, err := repo.ListCategories()
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 1 || categories[0].ProductCount != 2 {
		t.Errorf("categories = %+v", categories)
	}

	if _, err := repo.CreateCategory(model.CategoryInput{Name: "Duplicate", Slug: "parfum"}); !errors.Is(err, ErrCategorySlugTaken) {
		t.Errorf("duplicate slug err = %v", err)
	}
	if err := repo.DeleteCategory(parfum.ID); err != nil {
		t.Fatal(err)
	}
	products, err := repo.GetAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range products {
		if len(item.Categories) != 0 {
			t.Errorf("categories survived delete: %+v", item.Categories)
		}
	}
}
