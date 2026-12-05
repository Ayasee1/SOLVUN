package shipping

import "testing"

func TestPolicyApplies(t *testing.T) {
	policy := Policy{
		Enabled:       true,
		Threshold:     160000,
		MaxSubsidy:    15000,
		ZonePrefixes:  []string{"4", "5"},
		MaxWeightGram: 5000,
	}

	tests := []struct {
		name   string
		sub    int
		weight int
		postal string
		want   bool
	}{
		{"below threshold", 159999, 1000, "40123", false},
		{"qualifies", 160000, 1000, "40123", true},
		{"outside zone", 200000, 1000, "90123", false},
		{"too heavy", 200000, 5001, "40123", false},
		{"disabled", 0, 0, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := policy
			if tc.name == "disabled" {
				p.Enabled = false
			}
			cart := Cart{Subtotal: tc.sub, WeightGram: tc.weight, PostalCode: tc.postal}
			if got := p.Applies(cart); got != tc.want {
				t.Errorf("Applies(%d, %d, %q) = %v, want %v", tc.sub, tc.weight, tc.postal, got, tc.want)
			}
		})
	}
}

func TestApplyPolicySubsidisesCheapestOnly(t *testing.T) {
	rates := []Rate{
		{Courier: "jne", Service: "reg", Price: 18000},
		{Courier: "jne", Service: "yes", Price: 42000},
		{Courier: "sicepat", Service: "reg", Price: 20000},
	}
	policy := Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000}

	got := ApplyPolicy(rates, policy, Cart{Subtotal: 150000, WeightGram: 900, PostalCode: "40123"})
	if got[0].Discount != 15000 || got[0].FinalPrice != 3000 {
		t.Errorf("cheapest = %+v, want discount 15000 final 3000", got[0])
	}
	if got[1].Discount != 0 || got[1].FinalPrice != 42000 {
		t.Errorf("express = %+v, want full price", got[1])
	}
	if got[2].Discount != 0 || got[2].FinalPrice != 20000 {
		t.Errorf("other = %+v, want full price", got[2])
	}
}

func TestPolicyCategoryConditions(t *testing.T) {
	policy := Policy{
		Enabled:            true,
		Threshold:          100000,
		MaxSubsidy:         15000,
		CategoryIDs:        []int64{1, 2},
		ExcludeCategoryIDs: []int64{9},
	}
	cases := []struct {
		name string
		ids  []int64
		want bool
	}{
		{"required category present", []int64{2, 5}, true},
		{"no required category", []int64{5, 6}, false},
		{"empty cart categories", nil, false},
		{"excluded category wins", []int64{1, 9}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cart := Cart{Subtotal: 150000, WeightGram: 1000, PostalCode: "40123", CategoryIDs: tc.ids}
			if got := policy.Applies(cart); got != tc.want {
				t.Errorf("Applies(categories %v) = %v, want %v", tc.ids, got, tc.want)
			}
		})
	}
}

func TestPolicyExclusionAloneMatchesEveryOtherCategory(t *testing.T) {
	policy := Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000, ExcludeCategoryIDs: []int64{9}}
	if !policy.Applies(Cart{Subtotal: 150000, CategoryIDs: []int64{4}}) {
		t.Error("cart without the excluded category must qualify")
	}
	if policy.Applies(Cart{Subtotal: 150000, CategoryIDs: []int64{4, 9}}) {
		t.Error("cart holding the excluded category must not qualify")
	}
}

func TestApplyPolicyFullyFree(t *testing.T) {
	rates := []Rate{{Price: 12000}}
	policy := Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000}
	got := ApplyPolicy(rates, policy, Cart{Subtotal: 150000, WeightGram: 1000, PostalCode: "40123"})
	if !got[0].FreeShipping || got[0].FinalPrice != 0 || got[0].Discount != 12000 {
		t.Errorf("rate = %+v, want fully free", got[0])
	}
}

func TestApplyPolicyNoDiscountWhenIneligible(t *testing.T) {
	rates := []Rate{{Price: 18000}}
	policy := Policy{Enabled: true, Threshold: 100000, MaxSubsidy: 15000}
	got := ApplyPolicy(rates, policy, Cart{Subtotal: 50000, WeightGram: 1000, PostalCode: "40123"})
	if got[0].Discount != 0 || got[0].FinalPrice != 18000 {
		t.Errorf("rate = %+v, want unchanged", got[0])
	}
}
