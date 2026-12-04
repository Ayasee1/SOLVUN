package model

import "time"

// ExperimentVariant is one arm of a controlled experiment. Weights are
// percentages of traffic and must add up to 100. Params is optional feature
// configuration (for example a shipping threshold) applied by the code that
// consumes the experiment; reports only use Key and Weight.
type ExperimentVariant struct {
	Key    string         `json:"key"`
	Weight int            `json:"weight"`
	Params map[string]any `json:"params,omitempty"`
}

// Experiment is a server-side A/B/n test. Assignment is deterministic by
// session id; exposure is recorded only when the variant is actually shown or
// used, following the standard online-experiment split.
type Experiment struct {
	Key           string              `json:"key"`
	Name          string              `json:"name"`
	Status        string              `json:"status"` // draft, running, stopped
	PrimaryMetric string              `json:"primary_metric"`
	Variants      []ExperimentVariant `json:"variants"`
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`
}

// VariantReport contains per-arm outcomes. CM is before payment fees and uses
// the recorded provider fee when present.
//
// The guardrail columns exist to catch a treatment that lifts the primary
// metric while quietly hurting the business: unpaid orders, refunds, and
// failed shipments.
type VariantReport struct {
	Key     string `json:"key"`
	Exposed int    `json:"exposed"`
	Orders  int    `json:"orders"`
	Paid    int    `json:"paid"`
	Expired int    `json:"expired"`
	// Cost coverage: CM is provisional when provider fees or HPP are missing.
	ProviderFeeOrders int  `json:"provider_fee_orders"`
	PaidLines         int  `json:"paid_lines"`
	PricedLines       int  `json:"priced_lines"`
	CMProvisional     bool `json:"cm_provisional"`
	Revenue           int  `json:"revenue"`
	COGS              int  `json:"cogs"`
	Subsidy           int  `json:"subsidy"`
	PaymentFee        int  `json:"payment_fee"`
	Refunded          int  `json:"refunded"`
	RefundAmount      int  `json:"refund_amount"`
	ShipFailed        int  `json:"shipment_failed"`
	CM                int  `json:"cm"`
	AOV               int  `json:"aov"`
	CMperVisitor      int  `json:"cm_per_visitor"`
	// Large-sample, fixed-horizon inference on CM per exposed session. Values
	// are only shown when every arm has at least 30 exposed sessions; this is
	// not a sequential test and must not be read as one.
	CMStdErr          float64 `json:"cm_stderr"`
	CMCI95Low         int     `json:"cm_ci95_low"`
	CMCI95High        int     `json:"cm_ci95_high"`
	CMDiff            int     `json:"cm_diff"`
	CMDiffCI95Low     int     `json:"cm_diff_ci95_low"`
	CMDiffCI95High    int     `json:"cm_diff_ci95_high"`
	CMDiffPValue      float64 `json:"cm_diff_p_value"`
	CMDiffSignificant bool    `json:"cm_diff_significant"`
	CMDiffReliable    bool    `json:"cm_diff_reliable"`
}

// ExperimentReport is the admin read model. SRMSuspect is true when the
// observed exposure split is unlikely under the configured weights (chi-square
// p < 0.05), which usually means broken assignment or logging.
type ExperimentReport struct {
	Experiment Experiment      `json:"experiment"`
	Days       int             `json:"days"`
	Variants   []VariantReport `json:"variants"`
	ChiSquare  float64         `json:"chi_square"`
	SRMSuspect bool            `json:"srm_suspect"`
	// Power check for the paid-conversion guardrail. CM per visitor is the
	// decision metric; this is the minimum sample needed before reading either
	// number, not a significance test on CM.
	BaselineRatePct    int  `json:"baseline_rate_pct"`
	MdeRelativePct     int  `json:"mde_relative_pct"`
	RequiredPerVariant int  `json:"required_per_variant"`
	MinExposed         int  `json:"min_exposed"`
	EnoughData         bool `json:"enough_data"`
	// CMInferenceReady is true when every arm has at least 30 exposed sessions
	// and per-arm variance can be estimated.
	CMInferenceReady bool `json:"cm_inference_ready"`
}
