package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/shipping"
)

// ShippingSettingsRepository stores versioned free-shipping policies. The old
// single-row settings are still readable through Get/Update so the existing
// admin form keeps working; Update creates a new active version.
type ShippingSettingsRepository interface {
	Get() (shipping.Policy, error)
	Update(shipping.Policy) error
	Active(now time.Time) ([]shipping.PolicyVersion, error)
	List() ([]shipping.PolicyVersion, error)
	CreateVersion(input shipping.PolicyVersion, actor string) (*shipping.PolicyVersion, error)
	SetActive(id int64, active bool, actor string) error
	Rollback(id int64, actor string) (*shipping.PolicyVersion, error)
	KillSwitch(actor string) (*shipping.PolicyVersion, error)
	Audit(limit int) ([]shipping.PolicyAudit, error)
}

// MemoryShippingPolicyRepository is used by development and tests.
type MemoryShippingPolicyRepository struct {
	mu        sync.RWMutex
	versions  []shipping.PolicyVersion
	audit     []shipping.PolicyAudit
	nextID    int64
	nextAudit int64
}

func NewMemoryShippingSettingsRepository() *MemoryShippingPolicyRepository {
	return &MemoryShippingPolicyRepository{}
}

func (r *MemoryShippingPolicyRepository) Get() (shipping.Policy, error) {
	versions, err := r.Active(time.Now())
	if err != nil {
		return shipping.Policy{}, err
	}
	if len(versions) == 0 {
		return shipping.Policy{}, nil
	}
	top := versions[0]
	for _, version := range versions[1:] {
		if version.Priority > top.Priority || (version.Priority == top.Priority && version.Version > top.Version) {
			top = version
		}
	}
	return top.Policy(), nil
}

func (r *MemoryShippingPolicyRepository) Update(policy shipping.Policy) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.versions {
		r.versions[i].Active = false
	}
	_, err := r.createLocked(shipping.PolicyVersion{
		Name:     "Admin update",
		Priority: 100,
		Conditions: shipping.PolicyConditions{
			MinSubtotal:        policy.Threshold,
			MaxWeightGram:      policy.MaxWeightGram,
			ZonePrefixes:       append([]string(nil), policy.ZonePrefixes...),
			CategoryIDs:        append([]int64(nil), policy.CategoryIDs...),
			ExcludeCategoryIDs: append([]int64(nil), policy.ExcludeCategoryIDs...),
		},
		Actions: shipping.PolicyActions{
			FreeShipping: policy.Enabled,
			MaxSubsidy:   policy.MaxSubsidy,
			CheapestOnly: true,
		},
		Active: true,
	}, "admin", "update")
	return err
}

func (r *MemoryShippingPolicyRepository) Active(now time.Time) ([]shipping.PolicyVersion, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]shipping.PolicyVersion, 0, len(r.versions))
	for _, version := range r.versions {
		if version.Active && version.EnabledAt(now) {
			out = append(out, version)
		}
	}
	sortVersions(out)
	return out, nil
}

func (r *MemoryShippingPolicyRepository) List() ([]shipping.PolicyVersion, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]shipping.PolicyVersion, len(r.versions))
	copy(out, r.versions)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

func (r *MemoryShippingPolicyRepository) CreateVersion(input shipping.PolicyVersion, actor string) (*shipping.PolicyVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.createLocked(input, actor, "create")
}

func (r *MemoryShippingPolicyRepository) createLocked(input shipping.PolicyVersion, actor, action string) (*shipping.PolicyVersion, error) {
	r.nextID++
	r.nextAudit++
	nextVersion := 1
	for _, version := range r.versions {
		if version.Version >= nextVersion {
			nextVersion = version.Version + 1
		}
	}
	input.ID = r.nextID
	input.Version = nextVersion
	input.CreatedAt = time.Now().UTC()
	input.CreatedBy = actor
	input.ApprovedBy = actor
	if input.Name == "" {
		input.Name = "Policy"
	}
	r.versions = append(r.versions, input)
	r.audit = append(r.audit, shipping.PolicyAudit{
		ID: r.nextAudit, PolicyID: input.ID, Action: action, Actor: actor,
		Snapshot: cloneVersion(input), CreatedAt: input.CreatedAt,
	})
	out := input
	return &out, nil
}

func (r *MemoryShippingPolicyRepository) SetActive(id int64, active bool, actor string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.versions {
		if r.versions[i].ID != id {
			continue
		}
		r.versions[i].Active = active
		action := "deactivate"
		if active {
			action = "activate"
		}
		r.nextAudit++
		r.audit = append(r.audit, shipping.PolicyAudit{
			ID: r.nextAudit, PolicyID: id, Action: action, Actor: actor,
			Snapshot: cloneVersion(r.versions[i]), CreatedAt: time.Now().UTC(),
		})
		return nil
	}
	return ErrShippingPolicyNotFound
}

func (r *MemoryShippingPolicyRepository) Rollback(id int64, actor string) (*shipping.PolicyVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var target *shipping.PolicyVersion
	for i := range r.versions {
		if r.versions[i].ID == id {
			copy := r.versions[i]
			target = &copy
			break
		}
	}
	if target == nil {
		return nil, ErrShippingPolicyNotFound
	}
	for i := range r.versions {
		r.versions[i].Active = false
	}
	target.ID = 0
	target.Active = true
	return r.createLocked(*target, actor, "rollback")
}

func (r *MemoryShippingPolicyRepository) KillSwitch(actor string) (*shipping.PolicyVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.versions {
		r.versions[i].Active = false
	}
	return r.createLocked(shipping.PolicyVersion{
		Name:     "Kill switch",
		Priority: 1000,
		Actions:  shipping.PolicyActions{FreeShipping: false},
		Active:   true,
	}, actor, "kill_switch")
}

func (r *MemoryShippingPolicyRepository) Audit(limit int) ([]shipping.PolicyAudit, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]shipping.PolicyAudit, 0, len(r.audit))
	for i := len(r.audit) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, r.audit[i])
	}
	return out, nil
}

var ErrShippingPolicyNotFound = errors.New("shipping policy not found")

func sortVersions(versions []shipping.PolicyVersion) {
	sort.SliceStable(versions, func(i, j int) bool {
		if versions[i].Priority != versions[j].Priority {
			return versions[i].Priority > versions[j].Priority
		}
		return versions[i].Version > versions[j].Version
	})
}

func cloneVersion(version shipping.PolicyVersion) *shipping.PolicyVersion {
	copy := version
	copy.Conditions.ZonePrefixes = append([]string(nil), version.Conditions.ZonePrefixes...)
	return &copy
}

type PostgresShippingSettingsRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresShippingSettingsRepository(pool *pgxpool.Pool) *PostgresShippingSettingsRepository {
	return &PostgresShippingSettingsRepository{pool: pool}
}

const shippingPolicyColumns = `id, name, version, priority, conditions, actions,
	starts_at, ends_at, active, created_by, approved_by, created_at`

func scanPolicyVersion(row pgx.Row) (*shipping.PolicyVersion, error) {
	var version shipping.PolicyVersion
	var conditions, actions []byte
	if err := row.Scan(&version.ID, &version.Name, &version.Version, &version.Priority,
		&conditions, &actions, &version.StartsAt, &version.EndsAt, &version.Active,
		&version.CreatedBy, &version.ApprovedBy, &version.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrShippingPolicyNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal(conditions, &version.Conditions); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(actions, &version.Actions); err != nil {
		return nil, err
	}
	return &version, nil
}

func (r *PostgresShippingSettingsRepository) Get() (shipping.Policy, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	version, err := scanPolicyVersion(r.pool.QueryRow(ctx, `
		SELECT `+shippingPolicyColumns+` FROM shipping_policies
		WHERE active = true
		  AND (starts_at IS NULL OR starts_at <= now())
		  AND (ends_at IS NULL OR ends_at > now())
		ORDER BY priority DESC, version DESC, id DESC
		LIMIT 1`))
	if errors.Is(err, ErrShippingPolicyNotFound) {
		return shipping.Policy{}, nil
	}
	if err != nil {
		return shipping.Policy{}, err
	}
	return version.Policy(), nil
}

func (r *PostgresShippingSettingsRepository) Update(policy shipping.Policy) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `UPDATE shipping_policies SET active = false WHERE active = true`); err != nil {
		return err
	}
	if _, err := insertPolicyVersion(ctx, tx, shipping.PolicyVersion{
		Name:     "Admin update",
		Priority: 100,
		Conditions: shipping.PolicyConditions{
			MinSubtotal:        policy.Threshold,
			MaxWeightGram:      policy.MaxWeightGram,
			ZonePrefixes:       append([]string(nil), policy.ZonePrefixes...),
			CategoryIDs:        append([]int64(nil), policy.CategoryIDs...),
			ExcludeCategoryIDs: append([]int64(nil), policy.ExcludeCategoryIDs...),
		},
		Actions: shipping.PolicyActions{
			FreeShipping: policy.Enabled,
			MaxSubsidy:   policy.MaxSubsidy,
			CheapestOnly: true,
		},
		Active: true,
	}, "admin", "update"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PostgresShippingSettingsRepository) Active(now time.Time) ([]shipping.PolicyVersion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	rows, err := r.pool.Query(ctx, `
		SELECT `+shippingPolicyColumns+` FROM shipping_policies
		WHERE active = true
		  AND (starts_at IS NULL OR starts_at <= $1)
		  AND (ends_at IS NULL OR ends_at > $1)
		ORDER BY priority DESC, version DESC, id DESC`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]shipping.PolicyVersion, 0)
	for rows.Next() {
		version, err := scanPolicyVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *version)
	}
	return out, rows.Err()
}

func (r *PostgresShippingSettingsRepository) List() ([]shipping.PolicyVersion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	rows, err := r.pool.Query(ctx, `SELECT `+shippingPolicyColumns+` FROM shipping_policies ORDER BY version DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]shipping.PolicyVersion, 0)
	for rows.Next() {
		version, err := scanPolicyVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *version)
	}
	return out, rows.Err()
}

func (r *PostgresShippingSettingsRepository) CreateVersion(input shipping.PolicyVersion, actor string) (*shipping.PolicyVersion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	version, err := insertPolicyVersion(ctx, tx, input, actor, "create")
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return version, nil
}

func insertPolicyVersion(ctx context.Context, tx pgx.Tx, input shipping.PolicyVersion, actor, action string) (*shipping.PolicyVersion, error) {
	conditions, err := json.Marshal(input.Conditions)
	if err != nil {
		return nil, err
	}
	actions, err := json.Marshal(input.Actions)
	if err != nil {
		return nil, err
	}
	if input.Name == "" {
		input.Name = "Policy"
	}
	version, err := scanPolicyVersion(tx.QueryRow(ctx, `
		INSERT INTO shipping_policies
			(name, version, priority, conditions, actions, starts_at, ends_at, active, created_by, approved_by)
		VALUES ($1, (SELECT COALESCE(MAX(version), 0) + 1 FROM shipping_policies), $2, $3, $4, $5, $6, $7, $8, $8)
		RETURNING `+shippingPolicyColumns,
		input.Name, input.Priority, conditions, actions, input.StartsAt, input.EndsAt,
		input.Active, actor))
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO shipping_policy_audit (policy_id, action, actor, snapshot)
		VALUES ($1, $2, $3, $4)`, version.ID, action, actor, mustJSON(version)); err != nil {
		return nil, err
	}
	return version, nil
}

func (r *PostgresShippingSettingsRepository) SetActive(id int64, active bool, actor string) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE shipping_policies SET active = $2 WHERE id = $1`, id, active)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrShippingPolicyNotFound
	}
	action := "deactivate"
	if active {
		action = "activate"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO shipping_policy_audit (policy_id, action, actor, snapshot)
		SELECT $1, $2, $3, to_jsonb(shipping_policies) FROM shipping_policies WHERE id = $1`,
		id, action, actor); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PostgresShippingSettingsRepository) Rollback(id int64, actor string) (*shipping.PolicyVersion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	target, err := scanPolicyVersion(tx.QueryRow(ctx,
		`SELECT `+shippingPolicyColumns+` FROM shipping_policies WHERE id = $1`, id))
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shipping_policies SET active = false WHERE active = true`); err != nil {
		return nil, err
	}
	target.Active = true
	version, err := insertPolicyVersion(ctx, tx, *target, actor, "rollback")
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return version, nil
}

func (r *PostgresShippingSettingsRepository) KillSwitch(actor string) (*shipping.PolicyVersion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE shipping_policies SET active = false WHERE active = true`); err != nil {
		return nil, err
	}
	version, err := insertPolicyVersion(ctx, tx, shipping.PolicyVersion{
		Name:     "Kill switch",
		Priority: 1000,
		Active:   true,
		Actions:  shipping.PolicyActions{FreeShipping: false},
	}, actor, "kill_switch")
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return version, nil
}

func (r *PostgresShippingSettingsRepository) Audit(limit int) ([]shipping.PolicyAudit, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	rows, err := r.pool.Query(ctx, `
		SELECT id, policy_id, action, actor, snapshot, created_at
		FROM shipping_policy_audit ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]shipping.PolicyAudit, 0)
	for rows.Next() {
		var entry shipping.PolicyAudit
		var snapshot []byte
		if err := rows.Scan(&entry.ID, &entry.PolicyID, &entry.Action, &entry.Actor, &snapshot, &entry.CreatedAt); err != nil {
			return nil, err
		}
		if len(snapshot) > 0 {
			var version shipping.PolicyVersion
			if err := json.Unmarshal(snapshot, &version); err == nil {
				entry.Snapshot = &version
			}
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func mustJSON(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}
