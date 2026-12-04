package repository

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/model"
)

// PaymentFeeRepository stores the single active fee schedule. The schedule is
// an estimate configured by the operator; the order keeps the snapshot that was
// in force when it was paid.
type PaymentFeeRepository interface {
	Get() (model.PaymentFeeRules, error)
	Update(model.PaymentFeeRules) error
}

type MemoryPaymentFeeRepository struct {
	mu    sync.RWMutex
	rules model.PaymentFeeRules
}

func NewMemoryPaymentFeeRepository() *MemoryPaymentFeeRepository {
	return &MemoryPaymentFeeRepository{rules: model.PaymentFeeRules{Methods: map[string]model.FeeRule{}}}
}

func (r *MemoryPaymentFeeRepository) Get() (model.PaymentFeeRules, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rules, nil
}

func (r *MemoryPaymentFeeRepository) Update(rules model.PaymentFeeRules) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rules = rules
	return nil
}

type PostgresPaymentFeeRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresPaymentFeeRepository(pool *pgxpool.Pool) *PostgresPaymentFeeRepository {
	return &PostgresPaymentFeeRepository{pool: pool}
}

func (r *PostgresPaymentFeeRepository) Get() (model.PaymentFeeRules, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	var raw []byte
	if err := r.pool.QueryRow(ctx, `SELECT rules FROM payment_fee_settings WHERE id = 1`).Scan(&raw); err != nil {
		return model.PaymentFeeRules{}, err
	}
	rules := model.PaymentFeeRules{Methods: map[string]model.FeeRule{}}
	if err := json.Unmarshal(raw, &rules); err != nil {
		return model.PaymentFeeRules{}, err
	}
	if rules.Methods == nil {
		rules.Methods = map[string]model.FeeRule{}
	}
	return rules, nil
}

func (r *PostgresPaymentFeeRepository) Update(rules model.PaymentFeeRules) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	if rules.Methods == nil {
		rules.Methods = map[string]model.FeeRule{}
	}
	raw, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO payment_fee_settings (id, rules, updated_at)
		VALUES (1, $1, now())
		ON CONFLICT (id) DO UPDATE SET rules = EXCLUDED.rules, updated_at = now()`, raw)
	return err
}
