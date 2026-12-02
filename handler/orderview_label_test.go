package handler

import (
	"strings"
	"testing"

	"golearn/model"
)

// TestDescribeOrderHidesDevelopmentCourier makes sure the synthetic flat-rate
// shipment does not tell the customer their parcel is "ready for pickup by
// FLAT".
func TestDescribeOrderHidesDevelopmentCourier(t *testing.T) {
	order := &model.UserOrder{
		Status:         model.OrderStatusPaid,
		Courier:        "flat",
		CourierService: "reguler",
		Shipment:       &model.ShipmentInfo{Status: "confirmed"},
	}

	_, _, _, _, subline := describeOrder(order)
	if strings.Contains(strings.ToUpper(subline), "FLAT") {
		t.Fatalf("subline = %q, must not mention the development provider", subline)
	}
	if subline != "Your parcel is ready for pickup." {
		t.Errorf("subline = %q, want the neutral pickup note", subline)
	}

	// A real courier is still named.
	order.Courier = "jne"
	_, _, _, _, subline = describeOrder(order)
	if subline != "Your parcel is ready for pickup by JNE." {
		t.Errorf("subline = %q, want the courier name", subline)
	}
}
