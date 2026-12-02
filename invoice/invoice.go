// Package invoice renders an order as a PDF invoice using Maroto.
package invoice

import (
	"fmt"
	"strings"

	"github.com/johnfercher/maroto/v2"
	"github.com/johnfercher/maroto/v2/pkg/components/col"
	"github.com/johnfercher/maroto/v2/pkg/components/image"
	"github.com/johnfercher/maroto/v2/pkg/components/line"
	"github.com/johnfercher/maroto/v2/pkg/components/text"
	"github.com/johnfercher/maroto/v2/pkg/config"
	"github.com/johnfercher/maroto/v2/pkg/consts/align"
	"github.com/johnfercher/maroto/v2/pkg/consts/extension"
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/consts/linestyle"
	"github.com/johnfercher/maroto/v2/pkg/core"
	"github.com/johnfercher/maroto/v2/pkg/props"

	"golearn/model"
	"golearn/web"
)

// Design tokens shared with the order page, the storefront and the emails.
var (
	inkColor        = &props.Color{Red: 11, Green: 11, Blue: 10}
	paperColor      = &props.Color{Red: 242, Green: 239, Blue: 232}
	paperMutedColor = &props.Color{Red: 158, Green: 154, Blue: 144}
	textColor       = &props.Color{Red: 11, Green: 11, Blue: 10}
	mutedColor      = &props.Color{Red: 114, Green: 109, Blue: 100}
	lineColor       = &props.Color{Red: 229, Green: 225, Blue: 216}
	softColor       = &props.Color{Red: 233, Green: 229, Blue: 220}
	okColor         = &props.Color{Red: 21, Green: 128, Blue: 61}
	okBgColor       = &props.Color{Red: 232, Green: 242, Blue: 233}
	waitColor       = &props.Color{Red: 180, Green: 83, Blue: 9}
	waitBgColor     = &props.Color{Red: 251, Green: 241, Blue: 223}
	badColor        = &props.Color{Red: 185, Green: 28, Blue: 28}
	badBgColor      = &props.Color{Red: 251, Green: 233, Blue: 231}
)

var (
	sectionLabel = props.Text{Size: 8, Style: fontstyle.Bold, Color: mutedColor}
	muted        = props.Text{Size: 9, Color: mutedColor}
	rightBody    = props.Text{Size: 9, Color: textColor, Align: align.Right}
	footer       = props.Text{Size: 8, Color: mutedColor, Align: align.Center}
	footerFine   = props.Text{Size: 7, Color: mutedColor, Align: align.Center}
	hairline     = props.Line{Style: linestyle.Solid, Thickness: 0.15, Color: lineColor}
	divider      = props.Line{Style: linestyle.Solid, Thickness: 0.3, Color: lineColor}
)

// Generate returns the invoice PDF bytes for the given order.
func Generate(order model.UserOrder) ([]byte, error) {
	cfg := config.NewBuilder().
		WithLeftMargin(14).
		WithRightMargin(14).
		WithTopMargin(12).
		WithBottomMargin(16).
		Build()
	doc := maroto.NewMetricsDecorator(maroto.New(cfg))

	addHeader(doc, order)
	addStatusRow(doc, order)
	addItems(doc, order)
	addPaymentAndShipment(doc, order)
	addAddress(doc, order)
	addFooter(doc, order)

	document, err := doc.Generate()
	if err != nil {
		return nil, err
	}
	return document.GetBytes(), nil
}

// addHeader prints the dark brand band with the footer wordmark, mirroring the
// storefront footer, plus the invoice reference and issue date.
func addHeader(doc core.Maroto, order model.UserOrder) {
	doc.AddRow(44, col.New(12).WithStyle(&props.Cell{BackgroundColor: inkColor}).Add(
		image.NewFromBytes(web.SolvunWordmark, extension.Png, props.Rect{
			Percent: 37,
			Left:    10,
			Top:     14,
		}),
		text.New("INVOICE", props.Text{
			Size: 8, Style: fontstyle.Bold, Color: paperMutedColor,
			Align: align.Right, Right: 10, Top: 13,
		}),
		text.New("Order "+shortID(order.ID.String()), props.Text{
			Size: 13, Style: fontstyle.Bold, Color: paperColor,
			Align: align.Right, Right: 10, Top: 19,
		}),
		text.New(order.CreatedAt.Format("02 Jan 2006 · 15:04"), props.Text{
			Size: 8, Color: paperMutedColor,
			Align: align.Right, Right: 10, Top: 28,
		}),
		text.New("After Hours — Vol. 01", props.Text{
			Size: 7, Color: paperMutedColor, Top: 35, Left: 10,
		}),
	))
}

func addStatusRow(doc core.Maroto, order model.UserOrder) {
	bg, fg := statusTone(order.Status)

	doc.AddRow(6, col.New(12))
	doc.AddRow(8,
		col.New(3).WithStyle(&props.Cell{BackgroundColor: bg}).Add(
			text.New(strings.ToUpper(statusLabel(order.Status)), props.Text{
				Size: 8, Style: fontstyle.Bold, Color: fg, Left: 3, Top: 2.3,
			}),
		),
		col.New(8).Add(
			text.New("Proof of purchase", props.Text{
				Size: 8, Color: mutedColor, Align: align.Right, Top: 2.8,
			}),
		),
	)
}

func addItems(doc core.Maroto, order model.UserOrder) {
	doc.AddRow(6)
	doc.AddRow(7, text.NewCol(12, "ITEMS", sectionLabel))

	cellStyle := &props.Cell{BackgroundColor: softColor}
	doc.AddRow(8,
		col.New(6).WithStyle(cellStyle).Add(text.New("PRODUCT", props.Text{Size: 8, Style: fontstyle.Bold, Color: mutedColor, Left: 3, Top: 2.5})),
		col.New(1).WithStyle(cellStyle).Add(text.New("QTY", props.Text{Size: 8, Style: fontstyle.Bold, Color: mutedColor, Align: align.Right, Right: 2, Top: 2.5})),
		col.New(2).WithStyle(cellStyle).Add(text.New("PRICE", props.Text{Size: 8, Style: fontstyle.Bold, Color: mutedColor, Align: align.Right, Right: 3, Top: 2.5})),
		col.New(3).WithStyle(cellStyle).Add(text.New("AMOUNT", props.Text{Size: 8, Style: fontstyle.Bold, Color: mutedColor, Align: align.Right, Right: 3, Top: 2.5})),
	)

	for i, item := range order.OrderItem {
		// Auto rows keep long product names from spilling into the next line.
		doc.AddAutoRow(
			text.NewCol(6, item.NameItem, props.Text{Size: 9, Color: textColor, Left: 3, Top: 2.4, Bottom: 2.4}),
			text.NewCol(1, fmt.Sprintf("%d", item.Qty), props.Text{Size: 9, Color: textColor, Align: align.Right, Right: 2, Top: 2.4, Bottom: 2.4}),
			text.NewCol(2, rupiah(item.Price), props.Text{Size: 9, Color: mutedColor, Align: align.Right, Right: 3, Top: 2.4, Bottom: 2.4}),
			text.NewCol(3, rupiah(item.TotalPrice), props.Text{Size: 9, Color: textColor, Align: align.Right, Right: 3, Top: 2.4, Bottom: 2.4}),
		)
		if i < len(order.OrderItem)-1 {
			doc.AddRow(2, line.NewCol(12, hairline))
		}
	}

	doc.AddRow(3, line.NewCol(12, divider))

	shippingLabel := "Shipping"
	if order.Courier != "" {
		shippingLabel = fmt.Sprintf("Shipping · %s %s", order.Courier, order.CourierService)
	}
	doc.AddRow(6,
		text.NewCol(9, shippingLabel, props.Text{Size: 9, Color: mutedColor, Align: align.Right, Right: 3}),
		text.NewCol(3, rupiah(order.ShippingCost), props.Text{Size: 9, Color: textColor, Align: align.Right, Right: 3}),
	)
	doc.AddRow(3, line.NewCol(12, hairline))
	doc.AddRow(9,
		text.NewCol(9, "TOTAL", props.Text{Size: 10, Style: fontstyle.Bold, Color: textColor, Align: align.Right, Right: 3, Top: 2}),
		text.NewCol(3, rupiah(order.Total), props.Text{Size: 13, Style: fontstyle.Bold, Color: textColor, Align: align.Right, Right: 3, Top: 1}),
	)
}

func addPaymentAndShipment(doc core.Maroto, order model.UserOrder) {
	if order.Payment != nil {
		var rows []kv
		method := order.Payment.MethodLabel()
		if order.Payment.Type != "" {
			rows = append(rows, kv{"Method", method})
		}
		// Bank transfers already name the bank in the method label; listing it
		// again on its own row just repeats "BCA" under "Bank transfer · BCA".
		if order.Payment.Bank != "" &&
			!strings.Contains(strings.ToUpper(method), strings.ToUpper(order.Payment.Bank)) {
			rows = append(rows, kv{"Bank", order.Payment.Bank})
		}
		if order.Payment.VANumber != "" {
			rows = append(rows, kv{"VA number", order.Payment.VANumber})
		}
		if order.Payment.BillerCode != "" {
			rows = append(rows, kv{"Biller code", order.Payment.BillerCode})
		}
		if order.Payment.BillKey != "" {
			rows = append(rows, kv{"VA number", order.Payment.BillKey})
		}
		if order.Payment.PaymentCode != "" {
			rows = append(rows, kv{"Payment code", order.Payment.PaymentCode})
		}
		if order.Payment.TransactionID != "" {
			rows = append(rows, kv{"Midtrans transaction ID", order.Payment.TransactionID})
		}
		// The paid-on line under the address already carries the settlement
		// time, so the payment block does not repeat it here.

		if len(rows) > 0 {
			addSection(doc, "PAYMENT")
			addKV(doc, rows)
		}
	}

	if order.Shipment != nil && order.Shipment.WaybillID != "" {
		addSection(doc, "SHIPMENT")
		addKV(doc, []kv{
			{"Waybill", order.Shipment.WaybillID},
			{"Status", order.Shipment.Status},
		})
	}
}

func addAddress(doc core.Maroto, order model.UserOrder) {
	addSection(doc, "SHIPPING ADDRESS")

	doc.AddRow(6, text.NewCol(12, order.DeliveryName(), props.Text{Size: 9, Style: fontstyle.Bold, Color: textColor}))
	doc.AddRow(5, text.NewCol(12, order.Address.StreetLine(), muted))
	doc.AddRow(5, text.NewCol(12, fmt.Sprintf("%s, %s %s", order.Address.City, order.Address.State, order.Address.ZipCode), muted))
	doc.AddRow(5, text.NewCol(12, order.DeliveryPhone(), muted))

	if order.Status == model.OrderStatusPaid && order.Payment != nil && order.Payment.SettledAt != "" {
		doc.AddRow(8, text.NewCol(12, "PAID ON "+order.Payment.SettledAt, props.Text{Size: 8, Style: fontstyle.Bold, Color: okColor}))
	}
}

func addFooter(doc core.Maroto, order model.UserOrder) {
	doc.AddRow(8, line.NewCol(12, divider))
	doc.AddRow(7, text.NewCol(12, "This document is your proof of purchase.", footer))
	doc.AddRow(5, text.NewCol(12, "Thank you for your purchase.", footer))
	// The full id is what /track accepts; the header only shows the short
	// reference. Printing it keeps the invoice usable for order lookup.
	doc.AddRow(6, text.NewCol(12, "Order ID "+order.ID.String(), footerFine))
	doc.AddRow(5, text.NewCol(12, "© Solvun — Secure payments by Midtrans", footerFine))
}

func addSection(doc core.Maroto, label string) {
	doc.AddRow(6, line.NewCol(12, divider))
	doc.AddRow(7, text.NewCol(12, label, sectionLabel))
}

func addKV(doc core.Maroto, rows []kv) {
	for _, row := range rows {
		doc.AddRow(6,
			text.NewCol(4, row.label, muted),
			text.NewCol(8, row.value, rightBody),
		)
	}
}

type kv struct {
	label string
	value string
}

func statusTone(status model.OrderStatus) (bg, fg *props.Color) {
	switch status {
	case model.OrderStatusPaid:
		return okBgColor, okColor
	case model.OrderStatusPending:
		return waitBgColor, waitColor
	case model.OrderStatusExpired, model.OrderStatusCancelled, model.OrderStatusNeedsRefund:
		return badBgColor, badColor
	}
	return softColor, mutedColor
}

func statusLabel(status model.OrderStatus) string {
	switch status {
	case model.OrderStatusPending:
		return "waiting for payment"
	case model.OrderStatusPaid:
		return "paid"
	case model.OrderStatusExpired:
		return "expired"
	case model.OrderStatusCancelled:
		return "cancelled"
	case model.OrderStatusNeedsRefund:
		return "refund required"
	}
	return string(status)
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func rupiah(amount int) string {
	digits := fmt.Sprintf("%d", amount)
	var parts []string
	for len(digits) > 3 {
		parts = append([]string{digits[len(digits)-3:]}, parts...)
		digits = digits[:len(digits)-3]
	}
	parts = append([]string{digits}, parts...)
	return "Rp" + strings.Join(parts, ".")
}
