package model

import "testing"

func TestPaymentFeeRulesFeeFor(t *testing.T) {
	rules := PaymentFeeRules{Methods: map[string]FeeRule{
		"qris":          {PercentBPS: 70},
		"bank_transfer": {Flat: 4000},
		"default":       {PercentBPS: 100, Flat: 1000},
	}}

	cases := []struct {
		name   string
		total  int
		method string
		want   int
	}{
		{"qris percent", 100000, "qris", 700},
		{"qris rounds to nearest rupiah", 27000, "qris", 189},
		{"va flat", 100000, "bank_transfer", 4000},
		{"default percent plus flat", 100000, "gopay", 2000},
		{"unknown falls back to default", 50000, "akulaku", 1500},
		{"zero total", 0, "qris", 0},
	}
	for _, tc := range cases {
		if got := rules.FeeFor(tc.total, tc.method); got != tc.want {
			t.Errorf("%s: FeeFor(%d, %q) = %d, want %d", tc.name, tc.total, tc.method, got, tc.want)
		}
	}

	noDefault := PaymentFeeRules{Methods: map[string]FeeRule{"qris": {PercentBPS: 70}}}
	if got := noDefault.FeeFor(100000, "gopay"); got != 0 {
		t.Errorf("unconfigured method fee = %d, want 0", got)
	}
}
