package model

import "time"

// Price is an integer in the smallest currency unit (IDR rupiah).
// Name, Description and Images are content fields (owned by the catalog files);
// Price, Stock and IsAvailable are runtime fields (owned by the database).
type Category struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	SortOrder    int       `json:"sort_order"`
	ProductCount int       `json:"product_count,omitempty"`
	CreatedAt    time.Time `json:"created_at,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

type CategoryInput struct {
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	SortOrder int    `json:"sort_order"`
}

// ProductVariant is one size/volume of a product. Price, stock, weight and HPP
// belong to the variant; the parent product's fields are the fallback for
// products without variants and the derived "from" values when variants exist.
type ProductVariant struct {
	ID          int64     `json:"id"`
	ProductID   int       `json:"product_id,omitempty"`
	Name        string    `json:"name"`
	SKU         string    `json:"sku,omitempty"`
	Price       int       `json:"price"`
	Stock       int       `json:"stock"`
	WeightGram  int       `json:"weight_gram"`
	CostPrice   int       `json:"cost_price,omitempty"`
	IsAvailable bool      `json:"is_available"`
	SortOrder   int       `json:"sort_order"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
}

type Product struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Images      []string `json:"images,omitempty"`
	Price       int      `json:"price"`
	Stock       int      `json:"stock"`
	IsAvailable bool     `json:"is_available"`
	// WeightGram is the item weight in grams, used to calculate shipping. It is
	// a content field, so it lives in the catalog files.
	WeightGram int `json:"weight_gram"`
	// CostPrice is the HPP. It is admin-only and stripped from public responses.
	CostPrice int `json:"cost_price,omitempty"`
	// Categories is the many-to-many classification used by the storefront
	// filter and, later, by category-aware shipping conditions.
	Categories []Category       `json:"categories,omitempty"`
	Variants   []ProductVariant `json:"variants,omitempty"`
	UpdatedAt  time.Time        `json:"updated_at"`
}

// ProductInput is the input for creating a product from the dashboard.
type ProductInput struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Images      []string         `json:"images"`
	Price       int              `json:"price"`
	Stock       int              `json:"stock"`
	IsAvailable *bool            `json:"is_available"`
	WeightGram  int              `json:"weight_gram"`
	CostPrice   int              `json:"cost_price"`
	CategoryIDs []int64          `json:"category_ids,omitempty"`
	Variants    []ProductVariant `json:"variants,omitempty"`
}

// ProductUpdate is the (partial) input for updating a product.
// Pointer fields let us tell "not provided" apart from a zero value.
type ProductUpdate struct {
	Name        *string           `json:"name"`
	Description *string           `json:"description"`
	Images      *[]string         `json:"images"`
	Price       *int              `json:"price"`
	Stock       *int              `json:"stock"`
	IsAvailable *bool             `json:"is_available"`
	WeightGram  *int              `json:"weight_gram"`
	CostPrice   *int              `json:"cost_price"`
	CategoryIDs *[]int64          `json:"category_ids,omitempty"`
	Variants    *[]ProductVariant `json:"variants,omitempty"`
}

type Catalog struct {
	ID    int       `json:"id"`
	Name  string    `json:"name"`
	Items []Product `json:"items"`
}

// fake data for catalog
var Catalogs = []Catalog{
	{
		ID:   1,
		Name: "Electronics",
		Items: []Product{
			{ID: 1, Name: "Laptop", Price: 1000, Stock: 10, IsAvailable: true, WeightGram: 1500},
			{ID: 2, Name: "Smartphone", Price: 500, Stock: 20, IsAvailable: true, WeightGram: 200},
			{ID: 3, Name: "Tablet", Price: 300, Stock: 30, IsAvailable: true, WeightGram: 500},
		},
	},
	{
		ID:   2,
		Name: "Clothing",
		Items: []Product{
			{ID: 4, Name: "T-Shirt", Price: 50, Stock: 20, IsAvailable: true, WeightGram: 150},
			{ID: 5, Name: "Jeans", Price: 100, Stock: 30, IsAvailable: true, WeightGram: 400},
			{ID: 6, Name: "Jacket", Price: 150, Stock: 40, IsAvailable: true, WeightGram: 600},
		},
	},
}
