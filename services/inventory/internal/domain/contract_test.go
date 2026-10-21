package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/itsnjstyle27/squirtle/pkg/contracttest"
)

func TestEventContracts(t *testing.T) {
	res, order := uuid.NewString(), uuid.NewString()
	items := []Line{{ProductID: "db-toned-milk", Qty: 2}}
	contracttest.ValidateEvent(t, "StockReserved", 1, StockReserved{
		ReservationID: res, OrderID: order, StoreID: "blr-hsr", Items: items, ExpiresAt: time.Now().Add(DefaultHoldTTL).UTC(),
	})
	contracttest.ValidateEvent(t, "StockReservationFailed", 1, StockReservationFailed{
		OrderID: order, StoreID: "blr-hsr", Shortages: []Shortage{{ProductID: "db-toned-milk", Requested: 3, Available: 1}},
	})
	contracttest.ValidateEvent(t, "StockReleased", 1, StockReleased{
		ReservationID: res, OrderID: order, StoreID: "blr-hsr", Items: items, Reason: ReasonExpired,
	})
}
