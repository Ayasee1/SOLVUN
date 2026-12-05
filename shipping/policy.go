package shipping

import "strings"

// Cart is the server-computed input a shipping rule is evaluated against.
// Subtotal, weight, and category ids all come from the catalog on the server,
// never from the browser, so a tampered client cannot unlock a subsidy.
type Cart struct {
	Subtotal    int
	WeightGram  int
	PostalCode  string
	CategoryIDs []int64
}

// HasAnyCategory reports whether the cart holds at least one of the ids.
func (c Cart) HasAnyCategory(ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	for _, have := range c.CategoryIDs {
		for _, want := range ids {
			if have == want {
				return true
			}
		}
	}
	return false
}

// Policy is the store's free-shipping rule. It is evaluated on the server for
// both the rates quote and order creation; the browser only displays it.
type Policy struct {
	Enabled       bool     `json:"enabled"`
	Threshold     int      `json:"threshold"`   // minimum cart subtotal, in rupiah
	MaxSubsidy    int      `json:"max_subsidy"` // maximum shipping discount per order, in rupiah
	ZonePrefixes  []string `json:"zone_prefixes"`
	MaxWeightGram int      `json:"max_weight_gram"` // 0 means no weight limit
	// CategoryIDs restricts the rule to carts that hold at least one product in
	// these categories. Empty means any category qualifies.
	CategoryIDs []int64 `json:"category_ids"`
	// ExcludeCategoryIDs rejects carts holding any of these categories, even
	// when CategoryIDs is empty or also matches. An exclude always wins.
	ExcludeCategoryIDs []int64 `json:"exclude_category_ids"`
}

// Applies reports whether the cart qualifies for the shipping subsidy.
func (p Policy) Applies(cart Cart) bool {
	if !p.Enabled || p.Threshold <= 0 || cart.Subtotal < p.Threshold {
		return false
	}
	if p.MaxWeightGram > 0 && cart.WeightGram > p.MaxWeightGram {
		return false
	}
	if len(p.CategoryIDs) > 0 && !cart.HasAnyCategory(p.CategoryIDs) {
		return false
	}
	if cart.HasAnyCategory(p.ExcludeCategoryIDs) {
		return false
	}
	if len(p.ZonePrefixes) == 0 {
		return true
	}
	for _, prefix := range p.ZonePrefixes {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" && strings.HasPrefix(cart.PostalCode, prefix) {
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
func ApplyPolicy(rates []Rate, policy Policy, cart Cart) []Rate {
	out := make([]Rate, len(rates))
	copy(out, rates)
	for i := range out {
		out[i].Discount = 0
		out[i].FinalPrice = out[i].Price
		out[i].FreeShipping = false
	}
	if !policy.Applies(cart) {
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
