package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"golearn/model"
)

const categoryColumns = `id, name, slug, sort_order, created_at, updated_at`

func (r *PostgresProductRepository) loadCategories(ctx context.Context, productIDs []int64) (map[int64][]model.Category, error) {
	out := make(map[int64][]model.Category, len(productIDs))
	if len(productIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT pc.product_id, c.id, c.name, c.slug, c.sort_order, c.created_at, c.updated_at
		FROM product_categories pc
		JOIN categories c ON c.id = pc.category_id
		WHERE pc.product_id = ANY($1)
		ORDER BY c.sort_order, c.name`, productIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var productID int64
		var category model.Category
		if err := rows.Scan(&productID, &category.ID, &category.Name, &category.Slug,
			&category.SortOrder, &category.CreatedAt, &category.UpdatedAt); err != nil {
			return nil, err
		}
		out[productID] = append(out[productID], category)
	}
	return out, rows.Err()
}

func (r *PostgresProductRepository) ListCategories() ([]model.Category, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	rows, err := r.pool.Query(ctx, `
		SELECT c.id, c.name, c.slug, c.sort_order, c.created_at, c.updated_at,
			count(pc.product_id)::int
		FROM categories c
		LEFT JOIN product_categories pc ON pc.category_id = c.id
		GROUP BY c.id
		ORDER BY c.sort_order, c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Category, 0)
	for rows.Next() {
		var category model.Category
		if err := rows.Scan(&category.ID, &category.Name, &category.Slug,
			&category.SortOrder, &category.CreatedAt, &category.UpdatedAt,
			&category.ProductCount); err != nil {
			return nil, err
		}
		out = append(out, category)
	}
	return out, rows.Err()
}

func (r *PostgresProductRepository) CreateCategory(input model.CategoryInput) (*model.Category, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	category, err := scanCategory(r.pool.QueryRow(ctx, `
		INSERT INTO categories (name, slug, sort_order)
		VALUES ($1, $2, $3)
		RETURNING `+categoryColumns, input.Name, input.Slug, input.SortOrder))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrCategorySlugTaken
		}
		return nil, err
	}
	return category, nil
}

func (r *PostgresProductRepository) UpdateCategory(id int64, input model.CategoryInput) (*model.Category, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	category, err := scanCategory(r.pool.QueryRow(ctx, `
		UPDATE categories
		SET name = $2, slug = $3, sort_order = $4, updated_at = now()
		WHERE id = $1
		RETURNING `+categoryColumns, id, input.Name, input.Slug, input.SortOrder))
	if err != nil {
		if errors.Is(err, ErrCategoryNotFound) {
			return nil, err
		}
		if isUniqueViolation(err) {
			return nil, ErrCategorySlugTaken
		}
		return nil, err
	}
	return category, nil
}

func (r *PostgresProductRepository) DeleteCategory(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tag, err := r.pool.Exec(ctx, `DELETE FROM categories WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrCategoryNotFound
	}
	return nil
}

func (r *PostgresProductRepository) SetProductCategories(productID int, categoryIDs []int64) error {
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
	seen := uniqueIDs(categoryIDs)
	if len(seen) > 0 {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM categories WHERE id = ANY($1)`, seen).Scan(&count); err != nil {
			return err
		}
		if count != len(seen) {
			return ErrCategoryNotFound
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_categories WHERE product_id = $1`, productID); err != nil {
		return err
	}
	for _, categoryID := range seen {
		if _, err := tx.Exec(ctx, `
			INSERT INTO product_categories (product_id, category_id)
			VALUES ($1, $2) ON CONFLICT DO NOTHING`, productID, categoryID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *PostgresProductRepository) SetCategoryProducts(categoryID int64, productIDs []int) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM categories WHERE id = $1)`, categoryID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrCategoryNotFound
	}
	seen := uniqueInts(productIDs)
	if len(seen) > 0 {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM products WHERE id = ANY($1)`, seen).Scan(&count); err != nil {
			return err
		}
		if count != len(seen) {
			return ErrProductNotFound
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_categories WHERE category_id = $1`, categoryID); err != nil {
		return err
	}
	for _, productID := range seen {
		if _, err := tx.Exec(ctx, `
			INSERT INTO product_categories (product_id, category_id)
			VALUES ($1, $2) ON CONFLICT DO NOTHING`, productID, categoryID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func scanCategory(row pgx.Row) (*model.Category, error) {
	var category model.Category
	if err := row.Scan(&category.ID, &category.Name, &category.Slug,
		&category.SortOrder, &category.CreatedAt, &category.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrCategoryNotFound
		}
		return nil, err
	}
	return &category, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func uniqueIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func uniqueInts(ids []int) []int {
	seen := make(map[int]struct{}, len(ids))
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
