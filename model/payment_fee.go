package model

// FeeRule is how a payment method is priced: a percentage of the order total in
// basis points (70 = 0.7%) plus a flat rupiah amount. It is a planning
// estimate, not the gateway invoice, so it is snapshotted on the order at
// settlement and never recalculated later.
type FeeRule struct {
	PercentBPS int `json:"percent_bps"`
	Flat       int `json:"flat"`
}

// PaymentFeeRules maps a Midtrans payment type (bank_transfer, qris, cstore,
// ...) to its fee. "default" is the fallback for unlisted types.
type PaymentFeeRules struct {
	Methods map[string]FeeRule `json:"methods"`
}

// FeeFor returns the fee for an order total and payment type. Unknown types use
// the "default" rule; a missing rule means zero, so nothing is invented.
func (r PaymentFeeRules) FeeFor(total int, method string) int {
	if total <= 0 {
		return 0
	}
	rule, ok := r.Methods[method]
	if !ok {
		rule = r.Methods["default"]
	}
	if rule.PercentBPS <= 0 && rule.Flat <= 0 {
		return 0
	}
	// Round the percentage to the nearest rupiah; IDR has no cents.
	fee := (total*rule.PercentBPS + 5000) / 10000
	if rule.Flat > 0 {
		fee += rule.Flat
	}
	if fee < 0 {
		return 0
	}
	return fee
}
