package repository

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/shipping"
)

// ShippingSettingsRepository stores the single active free-shipping rule.
type ShippingSettingsRepository interface {
	Get() (shipping.Policy, error)
	Update(shipping.Policy) error
}

// MemoryShippingSettingsRepository is used by development and tests.
type MemoryShippingSettingsRepository struct {
	mu     sync.RWMutex
	policy shipping.Policy
}

func NewMemoryShippingSettingsRepository() *MemoryShippingSettingsRepository {
	return &MemoryShippingSettingsRepository{}
}

func (r *MemoryShippingSettingsRepository) Get() (shipping.Policy, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.policy, nil
}

func (r *MemoryShippingSettingsRepository) Update(policy shipping.Policy) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.policy = policy
	return nil
}

// PostgresShippingSettingsRepository stores the rule in one row.
type PostgresShippingSettingsRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresShippingSettingsRepository(pool *pgxpool.Pool) *PostgresShippingSettingsRepository {
	return &PostgresShippingSettingsRepository{pool: pool}
}

func (r *PostgresShippingSettingsRepository) Get() (shipping.Policy, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	var policy shipping.Policy
	var prefixes string
	err := r.pool.QueryRow(ctx, `
		SELECT free_shipping_enabled, free_shipping_threshold, max_subsidy,
		       zone_prefixes, max_weight_gram
		FROM shipping_settings WHERE id = 1`).
		Scan(&policy.Enabled, &policy.Threshold, &policy.MaxSubsidy, &prefixes, &policy.MaxWeightGram)
	if errors.Is(err, pgx.ErrNoRows) {
		return shipping.Policy{}, nil
	}
	if err != nil {
		return shipping.Policy{}, err
	}
	policy.ZonePrefixes = splitSetting(prefixes)
	return policy, nil
}

func (r *PostgresShippingSettingsRepository) Update(policy shipping.Policy) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	_, err := r.pool.Exec(ctx, `
		INSERT INTO shipping_settings
			(id, free_shipping_enabled, free_shipping_threshold, max_subsidy,
			 zone_prefixes, max_weight_gram, updated_at)
		VALUES (1, $1, $2, $3, $4, $5, now())
		ON CONFLICT (id) DO UPDATE SET
			free_shipping_enabled = EXCLUDED.free_shipping_enabled,
			free_shipping_threshold = EXCLUDED.free_shipping_threshold,
			max_subsidy = EXCLUDED.max_subsidy,
			zone_prefixes = EXCLUDED.zone_prefixes,
			max_weight_gram = EXCLUDED.max_weight_gram,
			updated_at = now()`,
		policy.Enabled, policy.Threshold, policy.MaxSubsidy,
		strings.Join(policy.ZonePrefixes, ","), policy.MaxWeightGram)
	return err
}

func splitSetting(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			out = append(out, item)
		}
	}
	return out
}
