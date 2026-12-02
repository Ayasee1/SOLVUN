package model

import "testing"

func TestCourierLabels(t *testing.T) {
	cases := []struct {
		name         string
		order        UserOrder
		wantCourier  string
		wantService  string
		wantDisplay  string
		wantShipping string
	}{
		{
			name:         "real courier",
			order:        UserOrder{Courier: "jne", CourierService: "reg"},
			wantCourier:  "JNE",
			wantService:  "REG",
			wantDisplay:  "JNE REG",
			wantShipping: "Shipping · JNE REG",
		},
		{
			name:         "development flat rate",
			order:        UserOrder{Courier: "flat", CourierService: "reguler"},
			wantCourier:  "",
			wantService:  "Reguler",
			wantDisplay:  "Reguler",
			wantShipping: "Shipping · Reguler",
		},
		{
			name:         "courier without service",
			order:        UserOrder{Courier: "sicepat"},
			wantCourier:  "SICEPAT",
			wantService:  "",
			wantDisplay:  "SICEPAT",
			wantShipping: "Shipping · SICEPAT",
		},
		{
			name:         "no shipping",
			order:        UserOrder{},
			wantCourier:  "",
			wantService:  "",
			wantDisplay:  "",
			wantShipping: "Shipping",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.order.CourierLabel(); got != tc.wantCourier {
				t.Errorf("CourierLabel = %q, want %q", got, tc.wantCourier)
			}
			if got := tc.order.CourierServiceLabel(); got != tc.wantService {
				t.Errorf("CourierServiceLabel = %q, want %q", got, tc.wantService)
			}
			if got := tc.order.CourierDisplay(); got != tc.wantDisplay {
				t.Errorf("CourierDisplay = %q, want %q", got, tc.wantDisplay)
			}
			if got := tc.order.ShippingLabel(); got != tc.wantShipping {
				t.Errorf("ShippingLabel = %q, want %q", got, tc.wantShipping)
			}
		})
	}
}
