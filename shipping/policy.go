package shipping

import "strings"

// Policy is the store's free-shipping rule. It is evaluated on the server for
// both the rates quote and order creation; the browser only displays it.
type Policy struct {
	Enabled       bool     `json:"enabled"`
	Threshold     int      `json:"threshold"`   // minimum cart subtotal, in rupiah
	MaxSubsidy    int      `json:"max_subsidy"` // maximum shipping discount per order, in rupiah
	ZonePrefixes  []string `json:"zone_prefixes"`
	MaxWeightGram int      `json:"max_weight_gram"` // 0 means no weight limit
}

// Applies reports whether the cart qualifies for the shipping subsidy.
func (p Policy) Applies(subtotal, weight int, postalCode string) bool {
	if !p.Enabled || p.Threshold <= 0 || subtotal < p.Threshold {
		return false
	}
	if p.MaxWeightGram > 0 && weight > p.MaxWeightGram {
		return false
	}
	if len(p.ZonePrefixes) == 0 {
		return true
	}
	for _, prefix := range p.ZonePrefixes {
		if strings.HasPrefix(postalCode, strings.TrimSpace(prefix)) {
			return true
		}
	}
	return false
}

// Discount caps a shipping price at the policy's maximum subsidy.
func (p Policy) Discount(price int) int {
	if price <= 0 || p.MaxSubsidy <= 0 {
		return 0
	}
	if price < p.MaxSubsidy {
		return price
	}
	return p.MaxSubsidy
}

// ApplyPolicy marks the cheapest eligible rate as subsidised. Other services
// keep their full price, so a customer can still pay for a faster courier.
func ApplyPolicy(rates []Rate, policy Policy, subtotal, weight int, postalCode string) []Rate {
	out := make([]Rate, len(rates))
	copy(out, rates)
	for i := range out {
		out[i].Discount = 0
		out[i].FinalPrice = out[i].Price
		out[i].FreeShipping = false
	}
	if !policy.Applies(subtotal, weight, postalCode) {
		return out
	}

	cheapest := -1
	for i := range out {
		if out[i].Price <= 0 {
			continue
		}
		if cheapest == -1 || out[i].Price < out[cheapest].Price {
			cheapest = i
		}
	}
	if cheapest == -1 {
		return out
	}

	discount := policy.Discount(out[cheapest].Price)
	out[cheapest].Discount = discount
	out[cheapest].FinalPrice = out[cheapest].Price - discount
	out[cheapest].FreeShipping = out[cheapest].FinalPrice == 0
	return out
}
