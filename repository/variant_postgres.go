package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"golearn/model"
)

const variantColumns = `id, product_id, name, sku, price, stock, weight_gram, cost_price, is_available, sort_order`

func (r *PostgresProductRepository) loadVariants(ctx context.Context, productIDs []int64) (map[int64][]model.ProductVariant, error) {
	out := make(map[int64][]model.ProductVariant, len(productIDs))
	if len(productIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, product_id, name, sku, price, stock, weight_gram, cost_price, is_available, sort_order
		FROM product_variants
		WHERE product_id = ANY($1)
		ORDER BY sort_order, name, id`, productIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		variant, err := scanVariant(rows)
		if err != nil {
			return nil, err
		}
		key := int64(variant.ProductID)
		out[key] = append(out[key], *variant)
	}
	return out, rows.Err()
}

func scanVariant(row pgx.Row) (*model.ProductVariant, error) {
	var variant model.ProductVariant
	if err := row.Scan(&variant.ID, &variant.ProductID, &variant.Name, &variant.SKU,
		&variant.Price, &variant.Stock, &variant.WeightGram, &variant.CostPrice,
		&variant.IsAvailable, &variant.SortOrder); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrVariantNotFound
		}
		return nil, err
	}
	return &variant, nil
}

func (r *PostgresProductRepository) SetProductVariants(productID int, variants []model.ProductVariant) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id = $1)`, productID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrProductNotFound
	}

	seenNames := make(map[string]struct{}, len(variants))
	keptIDs := make([]int64, 0, len(variants))
	for _, variant := range variants {
		variant.Name = strings.TrimSpace(variant.Name)
		if variant.Name == "" {
			return errors.New("variant name is required")
		}
		if _, ok := seenNames[variant.Name]; ok {
			return fmt.Errorf("duplicate variant name %q", variant.Name)
		}
		seenNames[variant.Name] = struct{}{}
		if variant.ID > 0 {
			tag, err := tx.Exec(ctx, `
				UPDATE product_variants SET
					name = $3, sku = $4, price = $5, stock = $6, weight_gram = $7,
					cost_price = $8, is_available = $9, sort_order = $10, updated_at = now()
				WHERE id = $1 AND product_id = $2`,
				variant.ID, productID, variant.Name, variant.SKU, variant.Price,
				variant.Stock, variant.WeightGram, variant.CostPrice, variant.IsAvailable,
				variant.SortOrder)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrVariantNotFound
			}
			keptIDs = append(keptIDs, variant.ID)
			continue
		}
		var id int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO product_variants
				(product_id, name, sku, price, stock, weight_gram, cost_price, is_available, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (product_id, name) DO UPDATE SET
				sku = EXCLUDED.sku, price = EXCLUDED.price, stock = EXCLUDED.stock,
				weight_gram = EXCLUDED.weight_gram, cost_price = EXCLUDED.cost_price,
				is_available = EXCLUDED.is_available, sort_order = EXCLUDED.sort_order,
				updated_at = now()
			RETURNING id`,
			productID, variant.Name, variant.SKU, variant.Price, variant.Stock,
			variant.WeightGram, variant.CostPrice, variant.IsAvailable, variant.SortOrder).Scan(&id); err != nil {
			return err
		}
		keptIDs = append(keptIDs, id)
	}

	if len(keptIDs) == 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM product_variants WHERE product_id = $1`, productID); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(ctx, `
			DELETE FROM product_variants
			WHERE product_id = $1 AND NOT (id = ANY($2))`, productID, keptIDs); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE products p SET
			price = (SELECT min(price) FROM product_variants WHERE product_id = p.id),
			stock = (SELECT COALESCE(sum(stock), 0) FROM product_variants WHERE product_id = p.id),
			weight_gram = (SELECT max(weight_gram) FROM product_variants WHERE product_id = p.id),
			cost_price = (SELECT min(cost_price) FROM product_variants WHERE product_id = p.id),
			is_available = EXISTS(
				SELECT 1 FROM product_variants
				WHERE product_id = p.id AND is_available AND stock > 0
			),
			updated_at = now()
		WHERE p.id = $1
			AND EXISTS (SELECT 1 FROM product_variants WHERE product_id = p.id)`, productID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PostgresProductRepository) DecreaseStock(requested map[int]int) error {
	return r.DecreaseStockRequest(StockRequest{Products: requested})
}

func (r *PostgresProductRepository) DecreaseStockRequest(requested StockRequest) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for id, qty := range requested.Products {
		tag, err := tx.Exec(ctx, `
			UPDATE products
			SET stock = stock - $1, is_available = (stock - $1) > 0, updated_at = now()
			WHERE id = $2 AND stock >= $1`, qty, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var name string
			err := tx.QueryRow(ctx, `SELECT name FROM products WHERE id = $1`, id).Scan(&name)
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w for id %d", ErrProductNotFound, id)
			}
			if err != nil {
				return err
			}
			return fmt.Errorf("%w for product %s", ErrNotEnoughStock, name)
		}
	}

	variantIDs := make([]int64, 0, len(requested.Variants))
	for id := range requested.Variants {
		variantIDs = append(variantIDs, id)
	}
	sort.Slice(variantIDs, func(i, j int) bool { return variantIDs[i] < variantIDs[j] })
	affectedProducts := make(map[int64]struct{})
	for _, id := range variantIDs {
		qty := requested.Variants[id]
		var productID int
		var name string
		var stock int
		var available bool
		if err := tx.QueryRow(ctx, `
			SELECT product_id, name, stock, is_available
			FROM product_variants WHERE id = $1 FOR UPDATE`, id).
			Scan(&productID, &name, &stock, &available); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w for id %d", ErrVariantNotFound, id)
			}
			return err
		}
		if !available || stock < qty {
			return fmt.Errorf("%w for variant %s", ErrNotEnoughStock, name)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE product_variants
			SET stock = stock - $2, is_available = (stock - $2) > 0, updated_at = now()
			WHERE id = $1`, id, qty); err != nil {
			return err
		}
		affectedProducts[int64(productID)] = struct{}{}
	}
	if err := recomputeProducts(ctx, tx, affectedProducts); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PostgresProductRepository) ReleaseStock(requested map[int]int) error {
	return r.ReleaseStockRequest(StockRequest{Products: requested})
}

func (r *PostgresProductRepository) ReleaseStockRequest(requested StockRequest) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for id, qty := range requested.Products {
		if _, err := tx.Exec(ctx, `
			UPDATE products
			SET stock = stock + $1, is_available = true, updated_at = now()
			WHERE id = $2`, qty, id); err != nil {
			return err
		}
	}
	affectedProducts := make(map[int64]struct{})
	for id, qty := range requested.Variants {
		var productID int
		if err := tx.QueryRow(ctx, `
			UPDATE product_variants
			SET stock = stock + $2, is_available = true, updated_at = now()
			WHERE id = $1
			RETURNING product_id`, id, qty).Scan(&productID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		affectedProducts[int64(productID)] = struct{}{}
	}
	if err := recomputeProducts(ctx, tx, affectedProducts); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func recomputeProducts(ctx context.Context, tx pgx.Tx, productIDs map[int64]struct{}) error {
	if len(productIDs) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(productIDs))
	for id := range productIDs {
		ids = append(ids, id)
	}
	_, err := tx.Exec(ctx, `
		UPDATE products p SET
			stock = (SELECT COALESCE(sum(stock), 0) FROM product_variants WHERE product_id = p.id),
			is_available = EXISTS(
				SELECT 1 FROM product_variants
				WHERE product_id = p.id AND is_available AND stock > 0
			),
			updated_at = now()
		WHERE p.id = ANY($1)`, ids)
	return err
}
