package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/model"
)

const queryTimeout = 5 * time.Second

// PostgresProductRepository stores products in Postgres (Supabase).
type PostgresProductRepository struct {
	pool *pgxpool.Pool
}

var _ ProductRepository = (*PostgresProductRepository)(nil)

func NewPostgresProductRepository(pool *pgxpool.Pool) *PostgresProductRepository {
	return &PostgresProductRepository{pool: pool}
}

const productColumns = `id, name, description, images, price, stock, is_available, weight_gram, cost_price, updated_at`

func (r *PostgresProductRepository) GetAll() ([]model.Product, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx, `SELECT `+productColumns+` FROM products ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := make([]model.Product, 0)
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		products = append(products, *product)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ids := make([]int64, len(products))
	for i := range products {
		ids[i] = int64(products[i].ID)
	}
	byProduct, err := r.loadCategories(ctx, ids)
	if err != nil {
		return nil, err
	}
	variants, err := r.loadVariants(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range products {
		id := int64(products[i].ID)
		products[i].Categories = byProduct[id]
		products[i].Variants = variants[id]
	}
	return products, nil
}

func (r *PostgresProductRepository) FindByID(id int) (*model.Product, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	product, err := scanProduct(r.pool.QueryRow(ctx,
		`SELECT `+productColumns+` FROM products WHERE id = $1`, id))
	if err != nil {
		return nil, err
	}
	byProduct, err := r.loadCategories(ctx, []int64{int64(id)})
	if err != nil {
		return nil, err
	}
	product.Categories = byProduct[int64(id)]
	variants, err := r.loadVariants(ctx, []int64{int64(id)})
	if err != nil {
		return nil, err
	}
	product.Variants = variants[int64(id)]
	return product, nil
}

// Create inserts a product and lets the database assign the id.
func (r *PostgresProductRepository) Create(input model.ProductInput) (*model.Product, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	images, err := json.Marshal(input.Images)
	if err != nil {
		return nil, err
	}

	available := true
	if input.IsAvailable != nil {
		available = *input.IsAvailable
	}

	product, err := scanProduct(r.pool.QueryRow(ctx, `
		INSERT INTO products (name, description, images, price, stock, is_available, weight_gram, cost_price)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING `+productColumns,
		input.Name, input.Description, images, input.Price, input.Stock, available, input.WeightGram, input.CostPrice))
	if err != nil {
		return nil, err
	}
	if input.CategoryIDs != nil {
		if err := r.SetProductCategories(product.ID, input.CategoryIDs); err != nil {
			return nil, err
		}
	}
	if input.Variants != nil {
		if err := r.SetProductVariants(product.ID, input.Variants); err != nil {
			return nil, err
		}
	}
	if input.CategoryIDs != nil || input.Variants != nil {
		return r.FindByID(product.ID)
	}
	return product, nil
}

func (r *PostgresProductRepository) Delete(id int) (model.Product, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	product, err := scanProduct(r.pool.QueryRow(ctx,
		`DELETE FROM products WHERE id = $1 RETURNING `+productColumns, id))
	if err != nil {
		return model.Product{}, err
	}

	return *product, nil
}

func (r *PostgresProductRepository) UpdateProduct(id int, update model.ProductUpdate) (*model.Product, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	var images []byte
	if update.Images != nil {
		encoded, err := json.Marshal(*update.Images)
		if err != nil {
			return nil, err
		}
		images = encoded
	}

	product, err := scanProduct(r.pool.QueryRow(ctx, `
		UPDATE products SET
			name = COALESCE($2, name),
			description = COALESCE($3, description),
			images = COALESCE($4, images),
			price = COALESCE($5, price),
			stock = COALESCE($6, stock),
			is_available = COALESCE($7, CASE WHEN $6 IS NOT NULL THEN $6 > 0 ELSE is_available END),
			weight_gram = COALESCE($8, weight_gram),
			cost_price = COALESCE($9, cost_price),
			updated_at = now()
		WHERE id = $1
		RETURNING `+productColumns,
		id, update.Name, update.Description, images, update.Price, update.Stock, update.IsAvailable, update.WeightGram, update.CostPrice))
	if err != nil {
		return nil, err
	}
	if update.CategoryIDs != nil {
		if err := r.SetProductCategories(id, *update.CategoryIDs); err != nil {
			return nil, err
		}
	}
	if update.Variants != nil {
		if err := r.SetProductVariants(id, *update.Variants); err != nil {
			return nil, err
		}
	}
	if update.CategoryIDs != nil || update.Variants != nil {
		return r.FindByID(id)
	}
	return product, nil
}

// scanProduct works for both pgx.Row and pgx.Rows.
func scanProduct(row pgx.Row) (*model.Product, error) {
	var (
		product model.Product
		images  []byte
	)

	if err := row.Scan(&product.ID, &product.Name, &product.Description, &images,
		&product.Price, &product.Stock, &product.IsAvailable, &product.WeightGram, &product.CostPrice, &product.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrProductNotFound
		}
		return nil, err
	}

	if len(images) > 0 {
		if err := json.Unmarshal(images, &product.Images); err != nil {
			return nil, err
		}
	}

	return &product, nil
}
