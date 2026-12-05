package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/model"
)

// PostgresOrderRepository stores orders in Postgres (Supabase). Address, items
// and payment are kept as JSONB to keep the model simple.
type PostgresOrderRepository struct {
	pool *pgxpool.Pool
}

var _ OrderRepository = (*PostgresOrderRepository)(nil)

func NewPostgresOrderRepository(pool *pgxpool.Pool) *PostgresOrderRepository {
	return &PostgresOrderRepository{pool: pool}
}

const orderColumns = `id, username, email, phone, address, items, total, status, shipping_cost, shipping_subsidy, courier, courier_service, snap_token, payment_url, payment, shipment, refund, access_token, created_at, shipment_attempts, shipment_last_attempt_at, COALESCE(client_ip, '') AS client_ip, analytics_session_id, payment_fee`

func (r *PostgresOrderRepository) Save(order model.UserOrder) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	address, err := json.Marshal(order.Address)
	if err != nil {
		return err
	}
	shipment, err := marshalShipment(order.Shipment)
	if err != nil {
		return err
	}
	items, err := json.Marshal(order.OrderItem)
	if err != nil {
		return err
	}
	payment, err := marshalPayment(order.Payment)
	if err != nil {
		return err
	}
	refund, err := marshalRefund(order.Refund)
	if err != nil {
		return err
	}

	createdAt := order.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}

	_, err = r.pool.Exec(ctx, `
		INSERT INTO orders (id, username, email, phone, address, items, total, status, shipping_cost, shipping_subsidy, courier, courier_service, snap_token, payment_url, payment, shipment, refund, access_token, created_at, shipment_attempts, shipment_last_attempt_at, client_ip, analytics_session_id, payment_fee)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24)`,
		order.ID, order.Username, order.Email, order.Phone, address, items,
		order.Total, order.Status, order.ShippingCost, order.ShippingSubsidy,
		order.Courier, order.CourierService,
		order.SnapToken, order.PaymentURL, payment, shipment, refund, order.AccessToken, createdAt,
		order.ShipmentAttempts, order.ShipmentLastAttemptAt, order.ClientIP, order.AnalyticsSessionID, order.PaymentFee)
	return err
}

func (r *PostgresOrderRepository) GetAll(status model.OrderStatus, limit, offset int) ([]model.UserOrder, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	limit, offset = PageBounds(limit, offset)

	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM orders WHERE ($1 = '' OR status = $1)`,
		string(status)).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE ($1 = '' OR status = $1)
		 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
		string(status), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	orders := make([]model.UserOrder, 0, limit)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, 0, err
		}
		orders = append(orders, *order)
	}

	return orders, total, rows.Err()
}

// Stats aggregates every order for the dashboard without loading the rows.
func (r *PostgresOrderRepository) Stats() (OrderStats, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx,
		`SELECT status, count(*), COALESCE(sum(total), 0)::bigint FROM orders GROUP BY status`)
	if err != nil {
		return OrderStats{}, err
	}
	defer rows.Close()

	stats := OrderStats{ByStatus: make(map[model.OrderStatus]int)}
	for rows.Next() {
		var (
			status  string
			count   int
			revenue int
		)
		if err := rows.Scan(&status, &count, &revenue); err != nil {
			return OrderStats{}, err
		}
		stats.Total += count
		stats.ByStatus[model.OrderStatus(status)] = count
		if model.OrderStatus(status) == model.OrderStatusPaid {
			stats.Revenue = revenue
		}
	}

	return stats, rows.Err()
}

// CountOrders counts orders by email and client IP for the unpaid-order
// limits. Matching is case-insensitive for the email, an empty email or IP is
// not counted, and a zero Since means no time filter.
func (r *PostgresOrderRepository) CountOrders(query OrderCountQuery) (OrderCounts, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	statuses := make([]string, len(query.Statuses))
	for i, status := range query.Statuses {
		statuses[i] = string(status)
	}

	var since *time.Time
	if !query.Since.IsZero() {
		value := query.Since
		since = &value
	}
	email := strings.ToLower(strings.TrimSpace(query.Email))

	var counts OrderCounts
	err := r.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE $3 <> '' AND lower(email) = $3)::int,
			count(*) FILTER (WHERE $4 <> '' AND client_ip = $4)::int
		FROM orders
		WHERE status = ANY($1::text[])
		  AND ($2::timestamptz IS NULL OR created_at >= $2::timestamptz)`,
		statuses, since, email, query.IP).Scan(&counts.ByEmail, &counts.ByIP)
	if err != nil {
		return OrderCounts{}, err
	}
	return counts, nil
}

// GetStalePending returns pending orders created before the cutoff. The sweeper
// uses it to release stock held by orders whose payment never completed.
func (r *PostgresOrderRepository) GetStalePending(before time.Time) ([]model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE status = $1 AND created_at < $2 ORDER BY created_at`,
		string(model.OrderStatusPending), before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]model.UserOrder, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *order)
	}

	return orders, rows.Err()
}

// GetNeedsRefund returns orders that were paid but can no longer be fulfilled.
func (r *PostgresOrderRepository) GetNeedsRefund() ([]model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE status = $1 ORDER BY created_at`,
		string(model.OrderStatusNeedsRefund))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]model.UserOrder, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *order)
	}

	return orders, rows.Err()
}

// GetPaidWithoutShipment returns paid orders with a courier but no provider
// shipment created before the cutoff.
func (r *PostgresOrderRepository) GetPaidWithoutShipment(before time.Time) ([]model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx,
		`SELECT `+orderColumns+` FROM orders
		 WHERE status = $1
		   AND courier <> ''
		   AND COALESCE(shipment->>'provider_id', '') = ''
		   AND created_at < $2
		 ORDER BY created_at`,
		string(model.OrderStatusPaid), before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]model.UserOrder, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *order)
	}

	return orders, rows.Err()
}

// GetShipmentRetries returns paid orders that still need a provider shipment
// and are due for another automatic attempt.
func (r *PostgresOrderRepository) GetShipmentRetries(attemptedBefore time.Time, maxAttempts int) ([]model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx,
		`SELECT `+orderColumns+` FROM orders
		 WHERE status = $1
		   AND courier <> ''
		   AND COALESCE(shipment->>'provider_id', '') = ''
		   AND shipment_attempts < $2
		   AND (shipment_last_attempt_at IS NULL OR shipment_last_attempt_at < $3)
		 ORDER BY created_at
		 LIMIT 50`,
		string(model.OrderStatusPaid), maxAttempts, attemptedBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]model.UserOrder, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *order)
	}

	return orders, rows.Err()
}

// RecordShipmentAttempt counts one automatic shipment attempt against the order.
func (r *PostgresOrderRepository) RecordShipmentAttempt(id uuid.UUID) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	tag, err := r.pool.Exec(ctx,
		`UPDATE orders SET shipment_attempts = shipment_attempts + 1, shipment_last_attempt_at = now() WHERE id = $1`,
		id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrOrderNotFound
	}
	return nil
}

func (r *PostgresOrderRepository) FindByID(id uuid.UUID) (*model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	return scanOrder(r.pool.QueryRow(ctx, `SELECT `+orderColumns+` FROM orders WHERE id = $1`, id))
}

func (r *PostgresOrderRepository) FindByIDPrefix(prefix string) ([]model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	rows, err := r.pool.Query(ctx,
		`SELECT `+orderColumns+` FROM orders
		 WHERE left(id::text, length($1::text)) = $1
		 ORDER BY created_at DESC LIMIT 2`, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	matches := make([]model.UserOrder, 0, 2)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		matches = append(matches, *order)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, ErrOrderNotFound
	}
	return matches, nil
}

// TransitionStatus only updates the row when the current status matches "from",
// which acts as an atomic idempotency guard.
func (r *PostgresOrderRepository) TransitionStatus(id uuid.UUID, from, to model.OrderStatus) (*model.UserOrder, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	order, err := scanOrder(r.pool.QueryRow(ctx,
		`UPDATE orders SET status = $3 WHERE id = $1 AND status = $2 RETURNING `+orderColumns,
		id, from, to))
	if err == nil {
		return order, true, nil
	}
	if !errors.Is(err, ErrOrderNotFound) {
		return nil, false, err
	}

	// nothing was updated: distinguish "not found" from "wrong status"
	current, ferr := r.FindByID(id)
	if ferr != nil {
		return nil, false, ferr
	}
	return current, false, nil
}

// TransitionStatusWithPayment only updates the row when the current status
// matches "from", storing the payment details at the same time.
func (r *PostgresOrderRepository) TransitionStatusWithPayment(id uuid.UUID, from, to model.OrderStatus, info model.PaymentInfo) (*model.UserOrder, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	payment, err := marshalPayment(&info)
	if err != nil {
		return nil, false, err
	}

	order, err := scanOrder(r.pool.QueryRow(ctx,
		`UPDATE orders SET status = $3, payment = $4 WHERE id = $1 AND status = $2 RETURNING `+orderColumns,
		id, from, to, payment))
	if err == nil {
		return order, true, nil
	}
	if !errors.Is(err, ErrOrderNotFound) {
		return nil, false, err
	}

	current, ferr := r.FindByID(id)
	if ferr != nil {
		return nil, false, ferr
	}
	return current, false, nil
}

// SettlePaid claims the order and reserves stock in one transaction. Either the
// order ends up paid with every item reserved, or needs_refund with no product
// touched; a crash can never leave the two halves out of sync.
// TransitionStatusWithRefund moves an order and records the refund atomically.
func (r *PostgresOrderRepository) TransitionStatusWithRefund(id uuid.UUID, from, to model.OrderStatus, info model.RefundInfo) (*model.UserOrder, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	refund, err := marshalRefund(&info)
	if err != nil {
		return nil, false, err
	}

	order, err := scanOrder(r.pool.QueryRow(ctx,
		`UPDATE orders SET status = $3, refund = $4 WHERE id = $1 AND status = $2 RETURNING `+orderColumns,
		id, from, to, refund))
	if err == nil {
		return order, true, nil
	}
	if !errors.Is(err, ErrOrderNotFound) {
		return nil, false, err
	}

	current, ferr := r.FindByID(id)
	if ferr != nil {
		return nil, false, ferr
	}
	return current, false, nil
}

func (r *PostgresOrderRepository) SettlePaid(id uuid.UUID, from model.OrderStatus, info model.PaymentInfo, stock StockRequest, reserveStock bool) (*model.UserOrder, SettleOutcome, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	payment, err := marshalPayment(&info)
	if err != nil {
		return nil, "", err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, "", err
	}
	// No-op after a successful commit.
	defer func() { _ = tx.Rollback(ctx) }()

	order, err := scanOrder(tx.QueryRow(ctx,
		`UPDATE orders SET status = $3, payment = $4 WHERE id = $1 AND status = $2 RETURNING `+orderColumns,
		id, from, model.OrderStatusPaid, payment))
	if err != nil {
		if !errors.Is(err, ErrOrderNotFound) {
			return nil, "", err
		}
		// Nothing was claimed: report the current state so the caller can retry
		// against the status that actually won.
		_ = tx.Rollback(ctx)
		current, ferr := r.FindByID(id)
		if ferr != nil {
			return nil, "", ferr
		}
		return current, SettleNotClaimed, nil
	}

	if reserveStock {
		// Lock every row in a stable order: products first, then variants. The
		// order path and the product repository therefore cannot deadlock.
		productIDs := make([]int, 0, len(stock.Products))
		for productID := range stock.Products {
			productIDs = append(productIDs, productID)
		}
		sort.Ints(productIDs)
		variantIDs := make([]int64, 0, len(stock.Variants))
		for variantID := range stock.Variants {
			variantIDs = append(variantIDs, variantID)
		}
		sort.Slice(variantIDs, func(i, j int) bool { return variantIDs[i] < variantIDs[j] })

		for _, productID := range productIDs {
			var available int
			err := tx.QueryRow(ctx, `SELECT stock FROM products WHERE id = $1 FOR UPDATE`, productID).Scan(&available)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && available < stock.Products[productID]) {
				return r.needsRefund(ctx, tx, order, id)
			}
			if err != nil {
				return nil, "", err
			}
		}
		variantProducts := make(map[int64]struct{})
		for _, variantID := range variantIDs {
			var productID, available int
			var isAvailable bool
			if err := tx.QueryRow(ctx, `
				SELECT product_id, stock, is_available
				FROM product_variants WHERE id = $1 FOR UPDATE`, variantID).
				Scan(&productID, &available, &isAvailable); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return r.needsRefund(ctx, tx, order, id)
				}
				return nil, "", err
			}
			if !isAvailable || available < stock.Variants[variantID] {
				return r.needsRefund(ctx, tx, order, id)
			}
			variantProducts[int64(productID)] = struct{}{}
		}

		for _, productID := range productIDs {
			if _, err := tx.Exec(ctx,
				`UPDATE products SET stock = stock - $1, is_available = (stock - $1) > 0, updated_at = now() WHERE id = $2`,
				stock.Products[productID], productID); err != nil {
				return nil, "", err
			}
		}
		for _, variantID := range variantIDs {
			if _, err := tx.Exec(ctx,
				`UPDATE product_variants SET stock = stock - $1, is_available = (stock - $1) > 0, updated_at = now() WHERE id = $2`,
				stock.Variants[variantID], variantID); err != nil {
				return nil, "", err
			}
		}
		if err := recomputeProducts(ctx, tx, variantProducts); err != nil {
			return nil, "", err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, "", err
	}

	return order, SettleClaimed, nil
}

func (r *PostgresOrderRepository) needsRefund(ctx context.Context, tx pgx.Tx, order *model.UserOrder, id uuid.UUID) (*model.UserOrder, SettleOutcome, error) {
	if _, err := tx.Exec(ctx,
		`UPDATE orders SET status = $3 WHERE id = $1 AND status = $2`,
		id, model.OrderStatusPaid, model.OrderStatusNeedsRefund); err != nil {
		return nil, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", err
	}
	order.Status = model.OrderStatusNeedsRefund
	return order, SettleNeedsRefund, nil
}

// SetPaymentFee stores the estimated gateway fee snapshot.
func (r *PostgresOrderRepository) SetPaymentFee(id uuid.UUID, fee int) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tag, err := r.pool.Exec(ctx, `UPDATE orders SET payment_fee = $2 WHERE id = $1`, id, fee)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrOrderNotFound
	}
	return nil
}

// SetAccessToken stores the guest access token for an order.
func (r *PostgresOrderRepository) SetAccessToken(id uuid.UUID, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	tag, err := r.pool.Exec(ctx, `UPDATE orders SET access_token = $2 WHERE id = $1`, id, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrOrderNotFound
	}
	return nil
}

func (r *PostgresOrderRepository) SetShipment(id uuid.UUID, info model.ShipmentInfo) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	payload, err := marshalShipment(&info)
	if err != nil {
		return err
	}

	tag, err := r.pool.Exec(ctx, `UPDATE orders SET shipment = $2 WHERE id = $1`, id, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrOrderNotFound
	}
	return nil
}

func (r *PostgresOrderRepository) FindByShipmentProviderID(providerID string) (*model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	return scanOrder(r.pool.QueryRow(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE shipment->>'provider_id' = $1 LIMIT 1`, providerID))
}

func (r *PostgresOrderRepository) Delete(id uuid.UUID) (model.UserOrder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	order, err := scanOrder(r.pool.QueryRow(ctx, `DELETE FROM orders WHERE id = $1 RETURNING `+orderColumns, id))
	if err != nil {
		return model.UserOrder{}, err
	}

	return *order, nil
}

// scanOrder works for both pgx.Row and pgx.Rows.
func scanOrder(row pgx.Row) (*model.UserOrder, error) {
	var (
		order     model.UserOrder
		address   []byte
		items     []byte
		payment   []byte
		shipment  []byte
		refund    []byte
		lastRetry *time.Time
	)

	err := row.Scan(&order.ID, &order.Username, &order.Email, &order.Phone,
		&address, &items, &order.Total, &order.Status,
		&order.ShippingCost, &order.ShippingSubsidy, &order.Courier, &order.CourierService,
		&order.SnapToken, &order.PaymentURL, &payment, &shipment, &refund, &order.AccessToken, &order.CreatedAt,
		&order.ShipmentAttempts, &lastRetry, &order.ClientIP, &order.AnalyticsSessionID, &order.PaymentFee)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}

	if err := json.Unmarshal(address, &order.Address); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(items, &order.OrderItem); err != nil {
		return nil, err
	}
	if len(payment) > 0 {
		var info model.PaymentInfo
		if err := json.Unmarshal(payment, &info); err == nil {
			order.Payment = &info
		}
	}
	if len(shipment) > 0 {
		var info model.ShipmentInfo
		if err := json.Unmarshal(shipment, &info); err == nil {
			order.Shipment = &info
		}
	}
	if len(refund) > 0 {
		var info model.RefundInfo
		if err := json.Unmarshal(refund, &info); err == nil {
			order.Refund = &info
		}
	}
	if lastRetry != nil {
		order.ShipmentLastAttemptAt = lastRetry
	}

	return &order, nil
}

func marshalShipment(info *model.ShipmentInfo) ([]byte, error) {
	if info == nil {
		return nil, nil
	}
	return json.Marshal(info)
}

func marshalPayment(info *model.PaymentInfo) ([]byte, error) {
	if info == nil {
		return nil, nil
	}
	return json.Marshal(info)
}

func marshalRefund(info *model.RefundInfo) ([]byte, error) {
	if info == nil {
		return nil, nil
	}
	return json.Marshal(info)
}
