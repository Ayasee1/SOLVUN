package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"golearn/model"
)

var (
	ErrExperimentNotFound   = errors.New("experiment not found")
	ErrExperimentNotRunning = errors.New("experiment is not running")
)

// ExperimentRepository stores experiments, assignments, exposures, and the
// per-variant report. Assignment is deterministic; exposure is explicit.
type ExperimentRepository interface {
	List() ([]model.Experiment, error)
	Get(key string) (*model.Experiment, error)
	Create(experiment model.Experiment) (*model.Experiment, error)
	UpdateStatus(key, status string) (*model.Experiment, error)
	Assign(key, sessionID string) (string, error)
	Expose(key, sessionID, idempotencyKey string) (string, error)
	// MarkExposed records an exposure for a variant the caller already resolved,
	// avoiding a second assignment lookup on hot paths.
	MarkExposed(key, sessionID, variant, idempotencyKey string) error
	Report(key string, since time.Time) (*model.ExperimentReport, error)
	// PurgeExposuresBefore deletes exposure rows older than cutoff. Assignments
	// are kept because they define the sticky experience for a session.
	PurgeExposuresBefore(cutoff time.Time) (int64, error)
}

// pickVariant hashes the experiment key and session id, then picks by weight.
// The same session always gets the same arm even when the server restarts.
func pickVariant(experimentKey, sessionID string, variants []model.ExperimentVariant) string {
	total := 0
	for _, variant := range variants {
		if variant.Weight > 0 {
			total += variant.Weight
		}
	}
	if total <= 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(experimentKey + ":" + sessionID))
	var value uint64
	for _, b := range sum[:8] {
		value = value<<8 | uint64(b)
	}
	point := int(value % uint64(total))
	for _, variant := range variants {
		if variant.Weight <= 0 {
			continue
		}
		if point < variant.Weight {
			return variant.Key
		}
		point -= variant.Weight
	}
	return ""
}

type MemoryExperimentRepository struct {
	mu          sync.Mutex
	experiments map[string]model.Experiment
	assignments map[string]map[string]string
	exposures   map[string]map[string]map[string]time.Time
	seen        map[string]struct{}
}

func NewMemoryExperimentRepository() *MemoryExperimentRepository {
	return &MemoryExperimentRepository{
		experiments: make(map[string]model.Experiment),
		assignments: make(map[string]map[string]string),
		exposures:   make(map[string]map[string]map[string]time.Time),
		seen:        make(map[string]struct{}),
	}
}

func (r *MemoryExperimentRepository) List() ([]model.Experiment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]model.Experiment, 0, len(r.experiments))
	for _, experiment := range r.experiments {
		out = append(out, experiment)
	}
	return out, nil
}

func (r *MemoryExperimentRepository) Get(key string) (*model.Experiment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	experiment, ok := r.experiments[key]
	if !ok {
		return nil, ErrExperimentNotFound
	}
	return &experiment, nil
}

func (r *MemoryExperimentRepository) Create(experiment model.Experiment) (*model.Experiment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	experiment.CreatedAt = now
	experiment.UpdatedAt = now
	r.experiments[experiment.Key] = experiment
	return &experiment, nil
}

func (r *MemoryExperimentRepository) UpdateStatus(key, status string) (*model.Experiment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	experiment, ok := r.experiments[key]
	if !ok {
		return nil, ErrExperimentNotFound
	}
	experiment.Status = status
	experiment.UpdatedAt = time.Now().UTC()
	r.experiments[key] = experiment
	return &experiment, nil
}

func (r *MemoryExperimentRepository) Assign(key, sessionID string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	experiment, ok := r.experiments[key]
	if !ok {
		return "", ErrExperimentNotFound
	}
	if experiment.Status != "running" {
		return "", ErrExperimentNotRunning
	}
	if bySession, ok := r.assignments[key]; ok {
		if variant, ok := bySession[sessionID]; ok {
			return variant, nil
		}
	} else {
		r.assignments[key] = make(map[string]string)
	}
	variant := pickVariant(key, sessionID, experiment.Variants)
	if variant == "" {
		return "", ErrExperimentNotRunning
	}
	r.assignments[key][sessionID] = variant
	return variant, nil
}

func (r *MemoryExperimentRepository) Expose(key, sessionID, idempotencyKey string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if idempotencyKey != "" {
		if _, ok := r.seen[idempotencyKey]; ok {
			return r.assignments[key][sessionID], nil
		}
		r.seen[idempotencyKey] = struct{}{}
	}
	experiment, ok := r.experiments[key]
	if !ok {
		return "", ErrExperimentNotFound
	}
	if experiment.Status != "running" {
		return "", ErrExperimentNotRunning
	}
	variant := r.assignments[key][sessionID]
	if variant == "" {
		variant = pickVariant(key, sessionID, experiment.Variants)
		if r.assignments[key] == nil {
			r.assignments[key] = make(map[string]string)
		}
		r.assignments[key][sessionID] = variant
	}
	if r.exposures[key] == nil {
		r.exposures[key] = make(map[string]map[string]time.Time)
	}
	if r.exposures[key][variant] == nil {
		r.exposures[key][variant] = make(map[string]time.Time)
	}
	r.exposures[key][variant][sessionID] = time.Now().UTC()
	return variant, nil
}

func (r *MemoryExperimentRepository) PurgeExposuresBefore(cutoff time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var removed int64
	for key, variants := range r.exposures {
		for variant, sessions := range variants {
			for session, at := range sessions {
				if at.Before(cutoff) {
					delete(sessions, session)
					removed++
				}
			}
			if len(sessions) == 0 {
				delete(variants, variant)
			}
		}
		if len(variants) == 0 {
			delete(r.exposures, key)
		}
	}
	return removed, nil
}

func (r *MemoryExperimentRepository) MarkExposed(key, sessionID, variant, idempotencyKey string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.experiments[key]; !ok {
		return ErrExperimentNotFound
	}
	if idempotencyKey != "" {
		if _, ok := r.seen[idempotencyKey]; ok {
			return nil
		}
		r.seen[idempotencyKey] = struct{}{}
	}
	if r.exposures[key] == nil {
		r.exposures[key] = make(map[string]map[string]time.Time)
	}
	if r.exposures[key][variant] == nil {
		r.exposures[key][variant] = make(map[string]time.Time)
	}
	r.exposures[key][variant][sessionID] = time.Now().UTC()
	return nil
}

func (r *MemoryExperimentRepository) Report(key string, since time.Time) (*model.ExperimentReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	experiment, ok := r.experiments[key]
	if !ok {
		return nil, ErrExperimentNotFound
	}
	report := &model.ExperimentReport{Experiment: experiment}
	for _, variant := range experiment.Variants {
		exposed := 0
		for _, at := range r.exposures[key][variant.Key] {
			if !at.Before(since) {
				exposed++
			}
		}
		report.Variants = append(report.Variants, model.VariantReport{
			Key:     variant.Key,
			Exposed: exposed,
		})
	}
	report.ChiSquare, report.SRMSuspect = srm(experiment.Variants, report.Variants)
	applyPowerCheck(report)
	return report, nil
}

type cmStat struct {
	n     int
	sum   float64
	sumsq float64
}

// applyCMInference computes per-exposed-session CM, then a large-sample 95% CI
// and a treatment-vs-control difference. It deliberately waits for 30 exposed
// sessions per arm: below that a normal approximation is too fragile, and the
// report says "collecting" instead of showing a false-precision interval.
func (r *PostgresExperimentRepository) applyCMInference(ctx context.Context, key string, since time.Time, report *model.ExperimentReport) error {
	rows, err := r.pool.Query(ctx, `
		WITH sessions AS (
			SELECT session_id, variant FROM experiment_exposures
			WHERE experiment_key = $1 AND exposed_at >= $2
			GROUP BY session_id, variant
		),
		order_cm AS (
			SELECT
				o.analytics_session_id AS session_id,
				COALESCE(sum(CASE WHEN o.status = 'paid' THEN
					o.total
					- COALESCE((
						SELECT sum(COALESCE((item->>'cost_price')::bigint, 0) * (item->>'qty')::int)
						FROM jsonb_array_elements(o.items) item
					), 0)
					- COALESCE(`+knownProviderFeeSQL+`, o.shipping_cost)
					- COALESCE((o.refund->>'amount')::bigint, 0)
					- o.payment_fee
				END), 0)::bigint AS cm
			FROM orders o
			WHERE o.analytics_session_id IN (SELECT session_id FROM sessions)
			GROUP BY o.analytics_session_id
		)
		SELECT
			s.variant,
			count(*)::int,
			COALESCE(sum(c.cm), 0)::bigint,
			COALESCE(sum(c.cm::double precision * c.cm::double precision), 0)::double precision
		FROM sessions s
		LEFT JOIN order_cm c USING (session_id)
		GROUP BY s.variant`, key, since)
	if err != nil {
		return err
	}
	defer rows.Close()

	stats := make(map[string]cmStat, len(report.Variants))
	for rows.Next() {
		var variant string
		var stat cmStat
		if err := rows.Scan(&variant, &stat.n, &stat.sum, &stat.sumsq); err != nil {
			return err
		}
		stats[variant] = stat
	}
	if err := rows.Err(); err != nil {
		return err
	}

	means := make(map[string]float64, len(report.Variants))
	ses := make(map[string]float64, len(report.Variants))
	minN := -1
	for i := range report.Variants {
		row := &report.Variants[i]
		stat := stats[row.Key]
		if stat.n > 0 {
			row.CMperVisitor = int(math.Round(stat.sum / float64(stat.n)))
		}
		if stat.n < 2 {
			continue
		}
		mean := stat.sum / float64(stat.n)
		variance := (stat.sumsq - float64(stat.n)*mean*mean) / float64(stat.n-1)
		if variance < 0 {
			variance = 0
		}
		means[row.Key] = mean
		ses[row.Key] = math.Sqrt(variance / float64(stat.n))
		if minN == -1 || stat.n < minN {
			minN = stat.n
		}
	}
	report.CMInferenceReady = minN >= 30 && len(report.Variants) > 1
	if !report.CMInferenceReady {
		return nil
	}

	baseline := report.Variants[0].Key
	for _, variant := range report.Variants {
		if variant.Key == "control" {
			baseline = variant.Key
			break
		}
	}

	for i := range report.Variants {
		row := &report.Variants[i]
		mean, ok := means[row.Key]
		if !ok {
			continue
		}
		se := ses[row.Key]
		row.CMStdErr = se
		row.CMCI95Low = int(math.Round(mean - 1.96*se))
		row.CMCI95High = int(math.Round(mean + 1.96*se))
		if row.Key == baseline {
			row.CMDiffPValue = 1
			continue
		}
		baseMean := means[baseline]
		baseSE := ses[baseline]
		diff := mean - baseMean
		seDiff := math.Sqrt(se*se + baseSE*baseSE)
		row.CMDiff = int(math.Round(diff))
		row.CMDiffCI95Low = int(math.Round(diff - 1.96*seDiff))
		row.CMDiffCI95High = int(math.Round(diff + 1.96*seDiff))
		if seDiff > 0 {
			z := diff / seDiff
			row.CMDiffPValue = math.Erfc(math.Abs(z) / math.Sqrt2)
			row.CMDiffSignificant = row.CMDiffPValue < 0.05
			row.CMDiffReliable = row.CMDiffSignificant
		}
	}
	return nil
}

// experimentMdeRelativePct is the smallest paid-conversion lift the test is
// expected to detect. 10% relative is a realistic planning default for a small
// store; a smaller MDE needs far more traffic than it has.
const experimentMdeRelativePct = 10

func applyPowerCheck(report *model.ExperimentReport) {
	report.MdeRelativePct = experimentMdeRelativePct
	exposed, paid, minExposed := 0, 0, -1
	for _, row := range report.Variants {
		exposed += row.Exposed
		paid += row.Paid
		if minExposed == -1 || row.Exposed < minExposed {
			minExposed = row.Exposed
		}
	}
	report.MinExposed = minExposed
	if exposed == 0 {
		return
	}
	baseline := float64(paid) / float64(exposed)
	report.BaselineRatePct = int(math.Round(baseline * 100))
	if baseline <= 0 || baseline >= 1 {
		return
	}
	target := baseline * (1 + float64(experimentMdeRelativePct)/100)
	if target > 0.99 {
		target = 0.99
	}
	report.RequiredPerVariant = requiredSamplePerVariant(baseline, target)
	report.EnoughData = minExposed >= report.RequiredPerVariant
}

// requiredSamplePerVariant is the two-sided two-proportion sample size at
// alpha 0.05 and power 0.80 (z values from the normal distribution).
func requiredSamplePerVariant(p1, p2 float64) int {
	if p1 <= 0 || p2 <= 0 || p1 >= 1 || p2 >= 1 || p1 == p2 {
		return 0
	}
	const zAlpha = 1.959964
	const zBeta = 0.841621
	diff := p2 - p1
	numerator := math.Pow(zAlpha+zBeta, 2) * (p1*(1-p1) + p2*(1-p2))
	return int(math.Ceil(numerator / (diff * diff)))
}

func srm(variants []model.ExperimentVariant, observed []model.VariantReport) (float64, bool) {
	total := 0
	for _, row := range observed {
		total += row.Exposed
	}
	if total == 0 {
		return 0, false
	}
	chi := 0.0
	for _, variant := range variants {
		expected := float64(total) * float64(variant.Weight) / 100
		if expected <= 0 {
			continue
		}
		for _, row := range observed {
			if row.Key == variant.Key {
				diff := float64(row.Exposed) - expected
				chi += diff * diff / expected
			}
		}
	}
	df := len(variants) - 1
	return chi, chi > criticalChiSquare(df)
}

func criticalChiSquare(df int) float64 {
	if df <= 0 {
		return math.Inf(1)
	}
	table := []float64{0, 3.841, 5.991, 7.815, 9.488, 11.070}
	if df < len(table) {
		return table[df]
	}
	return float64(df) + 1.645*math.Sqrt(2*float64(df))
}

type PostgresExperimentRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresExperimentRepository(pool *pgxpool.Pool) *PostgresExperimentRepository {
	return &PostgresExperimentRepository{pool: pool}
}

const experimentColumns = `key, name, status, primary_metric, variants, created_at, updated_at`

func scanExperiment(row pgx.Row) (*model.Experiment, error) {
	var experiment model.Experiment
	var variants []byte
	err := row.Scan(&experiment.Key, &experiment.Name, &experiment.Status,
		&experiment.PrimaryMetric, &variants, &experiment.CreatedAt, &experiment.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrExperimentNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(variants, &experiment.Variants); err != nil {
		return nil, err
	}
	return &experiment, nil
}

func (r *PostgresExperimentRepository) List() ([]model.Experiment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	rows, err := r.pool.Query(ctx, `SELECT `+experimentColumns+` FROM experiments ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Experiment, 0)
	for rows.Next() {
		experiment, err := scanExperiment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *experiment)
	}
	return out, rows.Err()
}

func (r *PostgresExperimentRepository) Get(key string) (*model.Experiment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return scanExperiment(r.pool.QueryRow(ctx, `SELECT `+experimentColumns+` FROM experiments WHERE key = $1`, key))
}

func (r *PostgresExperimentRepository) Create(experiment model.Experiment) (*model.Experiment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	variants, err := json.Marshal(experiment.Variants)
	if err != nil {
		return nil, err
	}
	return scanExperiment(r.pool.QueryRow(ctx, `
		INSERT INTO experiments (key, name, status, primary_metric, variants)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+experimentColumns,
		experiment.Key, experiment.Name, experiment.Status, experiment.PrimaryMetric, variants))
}

func (r *PostgresExperimentRepository) UpdateStatus(key, status string) (*model.Experiment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	return scanExperiment(r.pool.QueryRow(ctx, `
		UPDATE experiments SET status = $2, updated_at = now()
		WHERE key = $1 RETURNING `+experimentColumns, key, status))
}

func (r *PostgresExperimentRepository) Assign(key, sessionID string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	experiment, err := scanExperiment(r.pool.QueryRow(ctx, `SELECT `+experimentColumns+` FROM experiments WHERE key = $1`, key))
	if err != nil {
		return "", err
	}
	if experiment.Status != "running" {
		return "", ErrExperimentNotRunning
	}

	var variant string
	err = r.pool.QueryRow(ctx, `SELECT variant FROM experiment_assignments WHERE experiment_key = $1 AND session_id = $2`, key, sessionID).Scan(&variant)
	if err == nil {
		return variant, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	variant = pickVariant(key, sessionID, experiment.Variants)
	if variant == "" {
		return "", ErrExperimentNotRunning
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO experiment_assignments (experiment_key, session_id, variant)
		VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, key, sessionID, variant)
	if err != nil {
		return "", err
	}
	if err := r.pool.QueryRow(ctx, `SELECT variant FROM experiment_assignments WHERE experiment_key = $1 AND session_id = $2`, key, sessionID).Scan(&variant); err != nil {
		return "", err
	}
	return variant, nil
}

func (r *PostgresExperimentRepository) Expose(key, sessionID, idempotencyKey string) (string, error) {
	variant, err := r.Assign(key, sessionID)
	if err != nil {
		return "", err
	}
	if err := r.MarkExposed(key, sessionID, variant, idempotencyKey); err != nil {
		return "", err
	}
	return variant, nil
}

func (r *PostgresExperimentRepository) PurgeExposuresBefore(cutoff time.Time) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tag, err := r.pool.Exec(ctx, `DELETE FROM experiment_exposures WHERE exposed_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *PostgresExperimentRepository) MarkExposed(key, sessionID, variant, idempotencyKey string) error {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	_, err := r.pool.Exec(ctx, `
		INSERT INTO experiment_exposures (experiment_key, session_id, variant, idempotency_key)
		VALUES ($1, $2, $3, NULLIF($4, ''))
		ON CONFLICT (idempotency_key) DO NOTHING`, key, sessionID, variant, idempotencyKey)
	return err
}

func (r *PostgresExperimentRepository) Report(key string, since time.Time) (*model.ExperimentReport, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	experiment, err := scanExperiment(r.pool.QueryRow(ctx, `SELECT `+experimentColumns+` FROM experiments WHERE key = $1`, key))
	if err != nil {
		return nil, err
	}

	report := &model.ExperimentReport{Experiment: *experiment}
	for _, variant := range experiment.Variants {
		var exposed int
		if err := r.pool.QueryRow(ctx, `
			SELECT count(DISTINCT session_id) FROM experiment_exposures
			WHERE experiment_key = $1 AND variant = $2 AND exposed_at >= $3`,
			key, variant.Key, since).Scan(&exposed); err != nil {
			return nil, err
		}
		row := model.VariantReport{Key: variant.Key, Exposed: exposed}
		var costBasis int
		var paidRefunds int
		if err := r.pool.QueryRow(ctx, `
			SELECT
				count(*),
				count(*) FILTER (WHERE status = 'paid'),
				count(*) FILTER (WHERE status = 'expired'),
				COALESCE(sum(total) FILTER (WHERE status = 'paid'), 0)::bigint,
				COALESCE(sum(shipping_subsidy) FILTER (WHERE status = 'paid'), 0)::bigint,
				count(*) FILTER (WHERE status IN ('refunded', 'needs_refund') OR refund IS NOT NULL),
				COALESCE(sum(COALESCE((refund->>'amount')::bigint, 0)) FILTER (WHERE status IN ('refunded', 'needs_refund') OR refund IS NOT NULL), 0)::bigint,
				COALESCE(sum(payment_fee) FILTER (WHERE status = 'paid'), 0)::bigint,
				count(*) FILTER (WHERE status = 'paid' AND LOWER(COALESCE(shipment->>'status', '')) IN ('cancelled', 'canceled', 'failed', 'rejected', 'returned')),
				count(*) FILTER (WHERE status = 'paid' AND `+knownProviderFeeSQL+` IS NOT NULL),
				COALESCE(sum(COALESCE((refund->>'amount')::bigint, 0)) FILTER (WHERE status = 'paid' AND refund IS NOT NULL), 0)::bigint,
				COALESCE(sum(COALESCE(`+knownProviderFeeSQL+`, shipping_cost)) FILTER (WHERE status = 'paid'), 0)::bigint
			FROM orders
			WHERE created_at >= $1 AND analytics_session_id IN (
				SELECT session_id FROM experiment_exposures
				WHERE experiment_key = $2 AND variant = $3
			)`, since, key, variant.Key).
			Scan(&row.Orders, &row.Paid, &row.Expired, &row.Revenue, &row.Subsidy,
				&row.Refunded, &row.RefundAmount, &row.PaymentFee, &row.ShipFailed,
				&row.ProviderFeeOrders, &paidRefunds, &costBasis); err != nil {
			return nil, err
		}
		if err := r.pool.QueryRow(ctx, `
			SELECT
				COALESCE(sum(COALESCE((item->>'cost_price')::bigint, 0) * (item->>'qty')::int), 0)::bigint,
				count(*),
				count(*) FILTER (WHERE COALESCE((item->>'cost_price')::bigint, 0) > 0)
			FROM orders o CROSS JOIN LATERAL jsonb_array_elements(o.items) item
			WHERE o.status = 'paid' AND o.created_at >= $1 AND o.analytics_session_id IN (
				SELECT session_id FROM experiment_exposures
				WHERE experiment_key = $2 AND variant = $3
			)`, since, key, variant.Key).Scan(&row.COGS, &row.PaidLines, &row.PricedLines); err != nil {
			return nil, err
		}
		row.CMProvisional = row.Paid > 0 &&
			(row.PricedLines < row.PaidLines || row.ProviderFeeOrders < row.Paid)
		// Fully refunded orders leave revenue (status is no longer paid), while a
		// partial refund on a still-paid order must reduce CM here.
		row.CM = row.Revenue - row.COGS - costBasis - paidRefunds - row.PaymentFee
		if row.Paid > 0 {
			row.AOV = row.Revenue / row.Paid
		}
		if row.Exposed > 0 {
			row.CMperVisitor = row.CM / row.Exposed
		}
		report.Variants = append(report.Variants, row)
	}
	if err := r.applyCMInference(ctx, key, since, report); err != nil {
		return nil, err
	}
	if err := r.applyCMInference(ctx, key, since, report); err != nil {
		return nil, err
	}
	report.ChiSquare, report.SRMSuspect = srm(experiment.Variants, report.Variants)
	applyPowerCheck(report)
	return report, nil
}
