package invoice

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"

	"golearn/model"
)

func TestGenerateReturnsPDF(t *testing.T) {
	order := model.UserOrder{
		ID:        uuid.New(),
		Username:  "Budi",
		Email:     "budi@example.com",
		Phone:     "081234567890",
		OrderItem: []model.Item{{ID: 1, NameItem: "Laptop", Price: 1000, Qty: 2, TotalPrice: 2000}},
		Address:   model.Address{Street: "Jl Mawar", City: "Bandung", State: "Jabar", ZipCode: "40123"},
		Total:     2000,
		Status:    model.OrderStatusPaid,
		CreatedAt: time.Now(),
		Payment:   &model.PaymentInfo{Type: "qris", TransactionID: "tx-1", SettledAt: "2026-10-12 09:00:00"},
	}

	pdf, err := Generate(order)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pdf) == 0 {
		t.Fatal("generated an empty PDF")
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Errorf("missing PDF magic bytes, got %q", pdf[:min(4, len(pdf))])
	}
}

func TestGenerateWithoutPayment(t *testing.T) {
	order := model.UserOrder{
		ID:        uuid.New(),
		Username:  "Budi",
		OrderItem: []model.Item{{ID: 1, NameItem: "Laptop", Price: 1000, Qty: 1, TotalPrice: 1000}},
		Total:     1000,
		Status:    model.OrderStatusPending,
		CreatedAt: time.Now(),
	}

	if _, err := Generate(order); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestGenerateKeepsSmallOrdersOnOnePage guards the layout: a paid order with a
// couple of items, payment, shipment and a full address must not spill a single
// footer line onto a second page.
func TestGenerateKeepsSmallOrdersOnOnePage(t *testing.T) {
	order := model.UserOrder{
		ID:       uuid.New(),
		Username: "Ayu Lestari",
		Email:    "ayu@example.com",
		Phone:    "081234567890",
		OrderItem: []model.Item{
			{ID: 1, NameItem: "Denim Jacket Type 01", Price: 1250000, Qty: 1, TotalPrice: 1250000},
			{ID: 2, NameItem: "Campaign Tote", Price: 350000, Qty: 1, TotalPrice: 350000},
		},
		Address: model.Address{
			RecipientName:  "Ayu Lestari",
			RecipientPhone: "081234567890",
			Street:         "Jl. Asia Afrika No. 112",
			Line2:          "Apartment 9B",
			City:           "Bandung",
			State:          "Jawa Barat",
			ZipCode:        "40111",
		},
		Total:          1615000,
		ShippingCost:   15000,
		Courier:        "JNE",
		CourierService: "REG",
		Status:         model.OrderStatusPaid,
		CreatedAt:      time.Now(),
		Payment: &model.PaymentInfo{
			Type:          "bank_transfer",
			Bank:          "bca",
			VANumber:      "1234500000000001",
			TransactionID: "tx-1",
			SettledAt:     "2026-11-30 14:42",
		},
		Shipment: &model.ShipmentInfo{
			WaybillID: "JNE1234567890",
			Status:    "dropping_off",
		},
	}

	pdf, err := Generate(order)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := countPDFPages(pdf); got != 1 {
		t.Fatalf("pages = %d, want 1", got)
	}
}

// countPDFPages counts the page objects in a maroto PDF (gofpdf writes
// "/Type /Page" for a page and "/Type /Pages" for the tree root).
func countPDFPages(pdf []byte) int {
	return bytes.Count(pdf, []byte("/Type /Page")) - bytes.Count(pdf, []byte("/Type /Pages"))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
