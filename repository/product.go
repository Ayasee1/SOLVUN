package repository

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"golearn/model"
)

var (
	ErrProductNotFound   = errors.New("product not found")
	ErrNotEnoughStock    = errors.New("not enough stock")
	ErrOrderNotFound     = errors.New("order not found")
	ErrCategoryNotFound  = errors.New("category not found")
	ErrCategorySlugTaken = errors.New("category slug already exists")
	ErrVariantNotFound   = errors.New("product variant not found")
)

// StockRequest separates product-level stock (products without variants) from
// variant-level stock. The order path fills one or the other per line.
type StockRequest struct {
	Products map[int]int
	Variants map[int64]int
}

// ProductRepository is the data access contract for products.
type ProductRepository interface {
	GetAll() ([]model.Product, error)
	FindByID(id int) (*model.Product, error)
	Create(input model.ProductInput) (*model.Product, error)
	Delete(id int) (model.Product, error)
	DecreaseStock(requested map[int]int) error
	ReleaseStock(requested map[int]int) error
	DecreaseStockRequest(requested StockRequest) error
	ReleaseStockRequest(requested StockRequest) error
	SetProductVariants(productID int, variants []model.ProductVariant) error
	UpdateProduct(id int, update model.ProductUpdate) (*model.Product, error)
	ListCategories() ([]model.Category, error)
	CreateCategory(input model.CategoryInput) (*model.Category, error)
	UpdateCategory(id int64, input model.CategoryInput) (*model.Category, error)
	DeleteCategory(id int64) error
	SetProductCategories(productID int, categoryIDs []int64) error
	SetCategoryProducts(categoryID int64, productIDs []int) error
}

// MemoryProductRepository is the in-memory implementation used for dev and tests.
type MemoryProductRepository struct {
	mu                sync.RWMutex
	products          []model.Product
	categories        []model.Category
	productCategories map[int]map[int64]struct{}
	categoryProducts  map[int64]map[int]struct{}
	variants          map[int][]model.ProductVariant
	nextVariantID     int64
	nextCategoryID    int64
}

var _ ProductRepository = (*MemoryProductRepository)(nil)

func NewMemoryProductRepository() *MemoryProductRepository {
	var products []model.Product
	for _, catalog := range model.Catalogs {
		products = append(products, catalog.Items...)
	}

	return &MemoryProductRepository{
		products:          products,
		productCategories: make(map[int]map[int64]struct{}),
		categoryProducts:  make(map[int64]map[int]struct{}),
		variants:          make(map[int][]model.ProductVariant),
	}
}

func (r *MemoryProductRepository) GetAll() ([]model.Product, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]model.Product, len(r.products))
	copy(out, r.products)
	for i := range out {
		r.attachCategoriesLocked(&out[i])
		r.attachVariantsLocked(&out[i])
	}
	return out, nil
}

func (r *MemoryProductRepository) FindByID(id int) (*model.Product, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for i := range r.products {
		if r.products[i].ID == id {
			product := r.products[i]
			r.attachCategoriesLocked(&product)
			r.attachVariantsLocked(&product)
			return &product, nil
		}
	}

	return nil, ErrProductNotFound
}

// Create appends a product and assigns the next id.
func (r *MemoryProductRepository) Create(input model.ProductInput) (*model.Product, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	maxID := 0
	for _, product := range r.products {
		if product.ID > maxID {
			maxID = product.ID
		}
	}

	available := true
	if input.IsAvailable != nil {
		available = *input.IsAvailable
	}

	product := model.Product{
		ID:          maxID + 1,
		Name:        input.Name,
		Description: input.Description,
		Images:      input.Images,
		Price:       input.Price,
		Stock:       input.Stock,
		IsAvailable: available,
		WeightGram:  input.WeightGram,
		CostPrice:   input.CostPrice,
		UpdatedAt:   time.Now(),
	}
	r.products = append(r.products, product)
	if input.CategoryIDs != nil {
		if err := r.setProductCategoriesLocked(product.ID, input.CategoryIDs); err != nil {
			r.products = r.products[:len(r.products)-1]
			return nil, err
		}
	}

	result := product
	r.attachCategoriesLocked(&result)
	return &result, nil
}

func (r *MemoryProductRepository) Delete(id int) (model.Product, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// hard delete: remove the product from the slice
	for i := range r.products {
		if r.products[i].ID == id {
			product := r.products[i]
			r.products = append(r.products[:i], r.products[i+1:]...)
			delete(r.productCategories, id)
			delete(r.variants, id)
			for _, set := range r.categoryProducts {
				delete(set, id)
			}
			r.attachCategoriesLocked(&product)
			return product, nil
		}
	}

	return model.Product{}, ErrProductNotFound
}

// DecreaseStock is the legacy product-only entry point.
func (r *MemoryProductRepository) DecreaseStock(requested map[int]int) error {
	return r.DecreaseStockRequest(StockRequest{Products: requested})
}

func (r *MemoryProductRepository) DecreaseStockRequest(requested StockRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for id, qty := range requested.Products {
		product := r.findByIDLocked(id)
		if product == nil {
			return fmt.Errorf("%w for id %d", ErrProductNotFound, id)
		}
		if product.Stock < qty {
			return fmt.Errorf("%w for product %s", ErrNotEnoughStock, product.Name)
		}
	}
	for id, qty := range requested.Variants {
		variant := r.findVariantLocked(id)
		if variant == nil {
			return fmt.Errorf("%w for id %d", ErrVariantNotFound, id)
		}
		if !variant.IsAvailable || variant.Stock < qty {
			return fmt.Errorf("%w for variant %s", ErrNotEnoughStock, variant.Name)
		}
	}

	for id, qty := range requested.Products {
		product := r.findByIDLocked(id)
		product.Stock -= qty
		product.IsAvailable = product.Stock > 0
		product.UpdatedAt = time.Now()
	}
	affected := make(map[int]struct{})
	for id, qty := range requested.Variants {
		variant := r.findVariantLocked(id)
		variant.Stock -= qty
		variant.IsAvailable = variant.Stock > 0
		affected[variant.ProductID] = struct{}{}
	}
	for productID := range affected {
		r.recomputeProductLocked(productID)
	}
	return nil
}

// ReleaseStock is the legacy product-only entry point.
func (r *MemoryProductRepository) ReleaseStock(requested map[int]int) error {
	return r.ReleaseStockRequest(StockRequest{Products: requested})
}

func (r *MemoryProductRepository) ReleaseStockRequest(requested StockRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for id, qty := range requested.Products {
		product := r.findByIDLocked(id)
		if product == nil {
			continue
		}
		product.Stock += qty
		product.IsAvailable = product.Stock > 0
		product.UpdatedAt = time.Now()
	}
	affected := make(map[int]struct{})
	for id, qty := range requested.Variants {
		variant := r.findVariantLocked(id)
		if variant == nil {
			continue
		}
		variant.Stock += qty
		variant.IsAvailable = true
		affected[variant.ProductID] = struct{}{}
	}
	for productID := range affected {
		r.recomputeProductLocked(productID)
	}
	return nil
}

// UpdateProduct applies a partial update (only the provided fields) for admins.
func (r *MemoryProductRepository) UpdateProduct(id int, update model.ProductUpdate) (*model.Product, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	product := r.findByIDLocked(id)
	if product == nil {
		return nil, fmt.Errorf("%w for id %d", ErrProductNotFound, id)
	}

	if update.Name != nil {
		product.Name = *update.Name
	}
	if update.Description != nil {
		product.Description = *update.Description
	}
	if update.Images != nil {
		product.Images = *update.Images
	}
	if update.Price != nil {
		product.Price = *update.Price
	}
	if update.WeightGram != nil {
		product.WeightGram = *update.WeightGram
	}
	if update.CostPrice != nil {
		product.CostPrice = *update.CostPrice
	}
	if update.Stock != nil {
		product.Stock = *update.Stock
		product.IsAvailable = *update.Stock > 0
	}
	if update.IsAvailable != nil {
		product.IsAvailable = *update.IsAvailable
	}
	if update.CategoryIDs != nil {
		if err := r.setProductCategoriesLocked(id, *update.CategoryIDs); err != nil {
			return nil, err
		}
	}
	if update.Variants != nil {
		if err := r.setProductVariantsLocked(id, *update.Variants); err != nil {
			return nil, err
		}
	}
	product.UpdatedAt = time.Now()

	result := *product
	r.attachCategoriesLocked(&result)
	r.attachVariantsLocked(&result)
	return &result, nil
}

func (r *MemoryProductRepository) SetProductVariants(productID int, variants []model.ProductVariant) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.setProductVariantsLocked(productID, variants)
}

func (r *MemoryProductRepository) setProductVariantsLocked(productID int, variants []model.ProductVariant) error {
	product := r.findByIDLocked(productID)
	if product == nil {
		return fmt.Errorf("%w for id %d", ErrProductNotFound, productID)
	}
	seenNames := make(map[string]struct{}, len(variants))
	normalized := make([]model.ProductVariant, 0, len(variants))
	for _, variant := range variants {
		variant.Name = strings.TrimSpace(variant.Name)
		if variant.Name == "" {
			return errors.New("variant name is required")
		}
		if _, ok := seenNames[variant.Name]; ok {
			return fmt.Errorf("duplicate variant name %q", variant.Name)
		}
		seenNames[variant.Name] = struct{}{}
		if variant.ID == 0 {
			r.nextVariantID++
			variant.ID = r.nextVariantID
		}
		variant.ProductID = productID
		variant.UpdatedAt = time.Now()
		if variant.CreatedAt.IsZero() {
			variant.CreatedAt = variant.UpdatedAt
		}
		normalized = append(normalized, variant)
	}
	sort.SliceStable(normalized, func(i, j int) bool {
		if normalized[i].SortOrder != normalized[j].SortOrder {
			return normalized[i].SortOrder < normalized[j].SortOrder
		}
		return normalized[i].Name < normalized[j].Name
	})
	r.variants[productID] = normalized
	r.recomputeProductLocked(productID)
	return nil
}

func (r *MemoryProductRepository) recomputeProductLocked(productID int) {
	product := r.findByIDLocked(productID)
	if product == nil {
		return
	}
	variants := r.variants[productID]
	if len(variants) == 0 {
		r.attachVariantsLocked(product)
		return
	}
	minPrice, minCost, maxWeight, stock := variants[0].Price, variants[0].CostPrice, variants[0].WeightGram, 0
	available := false
	for _, variant := range variants {
		if variant.Price < minPrice {
			minPrice = variant.Price
		}
		if variant.CostPrice < minCost {
			minCost = variant.CostPrice
		}
		if variant.WeightGram > maxWeight {
			maxWeight = variant.WeightGram
		}
		stock += variant.Stock
		if variant.IsAvailable && variant.Stock > 0 {
			available = true
		}
	}
	product.Price = minPrice
	product.CostPrice = minCost
	product.WeightGram = maxWeight
	product.Stock = stock
	product.IsAvailable = available
	product.UpdatedAt = time.Now()
	r.attachVariantsLocked(product)
}

func (r *MemoryProductRepository) attachVariantsLocked(product *model.Product) {
	variants := r.variants[product.ID]
	if len(variants) == 0 {
		product.Variants = nil
		return
	}
	out := make([]model.ProductVariant, len(variants))
	copy(out, variants)
	product.Variants = out
}

func (r *MemoryProductRepository) findVariantLocked(id int64) *model.ProductVariant {
	for productID := range r.variants {
		for i := range r.variants[productID] {
			if r.variants[productID][i].ID == id {
				return &r.variants[productID][i]
			}
		}
	}
	return nil
}

func (r *MemoryProductRepository) ListCategories() ([]model.Category, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.Category, len(r.categories))
	copy(out, r.categories)
	for i := range out {
		out[i].ProductCount = len(r.categoryProducts[out[i].ID])
	}
	sortCategories(out)
	return out, nil
}

func (r *MemoryProductRepository) CreateCategory(input model.CategoryInput) (*model.Category, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, category := range r.categories {
		if category.Slug == input.Slug {
			return nil, ErrCategorySlugTaken
		}
	}
	r.nextCategoryID++
	now := time.Now().UTC()
	category := model.Category{
		ID: r.nextCategoryID, Name: input.Name, Slug: input.Slug,
		SortOrder: input.SortOrder, CreatedAt: now, UpdatedAt: now,
	}
	r.categories = append(r.categories, category)
	return &category, nil
}

func (r *MemoryProductRepository) UpdateCategory(id int64, input model.CategoryInput) (*model.Category, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.categories {
		if r.categories[i].ID != id {
			continue
		}
		for _, category := range r.categories {
			if category.ID != id && category.Slug == input.Slug {
				return nil, ErrCategorySlugTaken
			}
		}
		r.categories[i].Name = input.Name
		r.categories[i].Slug = input.Slug
		r.categories[i].SortOrder = input.SortOrder
		r.categories[i].UpdatedAt = time.Now().UTC()
		result := r.categories[i]
		result.ProductCount = len(r.categoryProducts[id])
		return &result, nil
	}
	return nil, ErrCategoryNotFound
}

func (r *MemoryProductRepository) DeleteCategory(id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.categories {
		if r.categories[i].ID != id {
			continue
		}
		r.categories = append(r.categories[:i], r.categories[i+1:]...)
		for _, set := range r.productCategories {
			delete(set, id)
		}
		delete(r.categoryProducts, id)
		return nil
	}
	return ErrCategoryNotFound
}

func (r *MemoryProductRepository) SetProductCategories(productID int, categoryIDs []int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.setProductCategoriesLocked(productID, categoryIDs)
}

func (r *MemoryProductRepository) SetCategoryProducts(categoryID int64, productIDs []int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.hasCategoryLocked(categoryID) {
		return ErrCategoryNotFound
	}
	seen := make(map[int]struct{}, len(productIDs))
	for _, productID := range productIDs {
		if r.findByIDLocked(productID) == nil {
			return fmt.Errorf("%w for id %d", ErrProductNotFound, productID)
		}
		seen[productID] = struct{}{}
	}
	for productID, set := range r.productCategories {
		delete(set, categoryID)
		if len(set) == 0 {
			delete(r.productCategories, productID)
		}
	}
	r.categoryProducts[categoryID] = make(map[int]struct{}, len(seen))
	for productID := range seen {
		if r.productCategories[productID] == nil {
			r.productCategories[productID] = make(map[int64]struct{})
		}
		r.productCategories[productID][categoryID] = struct{}{}
		r.categoryProducts[categoryID][productID] = struct{}{}
	}
	return nil
}

func (r *MemoryProductRepository) setProductCategoriesLocked(productID int, categoryIDs []int64) error {
	if r.findByIDLocked(productID) == nil {
		return fmt.Errorf("%w for id %d", ErrProductNotFound, productID)
	}
	seen := make(map[int64]struct{}, len(categoryIDs))
	for _, categoryID := range categoryIDs {
		if !r.hasCategoryLocked(categoryID) {
			return fmt.Errorf("%w for id %d", ErrCategoryNotFound, categoryID)
		}
		seen[categoryID] = struct{}{}
	}
	// Remove the product from every category first, then rebuild both indexes.
	for _, set := range r.categoryProducts {
		delete(set, productID)
	}
	if len(seen) == 0 {
		delete(r.productCategories, productID)
		return nil
	}
	r.productCategories[productID] = seen
	for categoryID := range seen {
		if r.categoryProducts[categoryID] == nil {
			r.categoryProducts[categoryID] = make(map[int]struct{})
		}
		r.categoryProducts[categoryID][productID] = struct{}{}
	}
	return nil
}

func (r *MemoryProductRepository) hasCategoryLocked(id int64) bool {
	for _, category := range r.categories {
		if category.ID == id {
			return true
		}
	}
	return false
}

func (r *MemoryProductRepository) attachCategoriesLocked(product *model.Product) {
	set := r.productCategories[product.ID]
	if len(set) == 0 {
		product.Categories = nil
		return
	}
	byID := make(map[int64]model.Category, len(r.categories))
	for _, category := range r.categories {
		byID[category.ID] = category
	}
	categories := make([]model.Category, 0, len(set))
	for categoryID := range set {
		if category, ok := byID[categoryID]; ok {
			categories = append(categories, category)
		}
	}
	sortCategories(categories)
	product.Categories = categories
}

func sortCategories(categories []model.Category) {
	sort.SliceStable(categories, func(i, j int) bool {
		if categories[i].SortOrder != categories[j].SortOrder {
			return categories[i].SortOrder < categories[j].SortOrder
		}
		return categories[i].Name < categories[j].Name
	})
}

// findByIDLocked must only be called while holding r.mu.
func (r *MemoryProductRepository) findByIDLocked(id int) *model.Product {
	for i := range r.products {
		if r.products[i].ID == id {
			return &r.products[i]
		}
	}
	return nil
}
