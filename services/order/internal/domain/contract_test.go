package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/itsnjstyle27/squirtle/pkg/contracttest"
)

// TestEventContracts: every event order publishes must match its schema in
// /contracts/events.
func TestEventContracts(t *testing.T) {
	order, user := uuid.NewString(), uuid.NewString()
	addr := Address{Label: "Home", Line: "100 Feet Rd", Lat: 12.97, Lng: 77.64, House: "Flat 4B", Landmark: "Near the park", ReceiverPhone: "9845012345"}
	from := PaymentPending

	contracttest.ValidateEvent(t, "OrderCreated", 1, OrderCreated{
		OrderID: order, UserID: user, StoreID: "blr-indiranagar",
		Items:         []CreatedLine{{ProductID: "db-toned-milk", Name: "Toned Milk", Qty: 2, UnitPricePaise: 2700}},
		SubtotalPaise: 5400, DeliveryFeePaise: 2500, TotalPaise: 7900, Address: addr,
	})
	contracttest.ValidateEvent(t, "OrderStatusChanged", 1, OrderStatusChanged{
		OrderID: order, UserID: user, StoreID: "blr-indiranagar", To: Created, Reason: ReasonOrderPlaced,
	})
	contracttest.ValidateEvent(t, "OrderStatusChanged", 1, OrderStatusChanged{
		OrderID: order, UserID: user, StoreID: "blr-indiranagar", From: &from, To: Paid, Reason: ReasonPaymentSucceeded,
	})
	contracttest.ValidateEvent(t, "OrderConfirmed", 1, OrderConfirmed{
		OrderID: order, UserID: user, StoreID: "blr-indiranagar",
		Store:   StoreRef{ID: "blr-indiranagar", Name: "Indiranagar", Lat: 12.97, Lng: 77.64},
		Address: addr, Items: []ConfirmedLine{{ProductID: "db-toned-milk", Name: "Toned Milk", Unit: "500 ml", Emoji: "🥛", Qty: 2, UnitPricePaise: 2700}},
		PlacedAt: time.Now().UTC(), PaymentMethod: PayCOD, TotalPaise: 5800, TipPaise: 2000, Instructions: []string{"no_bell"}, DeliveryNote: "Gate 2",
		ETAMinutes: 9,
	})
	contracttest.ValidateEvent(t, "OrderCancelled", 1, OrderCancelled{
		OrderID: order, UserID: user, StoreID: "blr-indiranagar", Reason: ReasonPaymentTimeout,
		PreviousStatus: PaymentPending, FinalStatus: PaymentFailed,
	})
}
