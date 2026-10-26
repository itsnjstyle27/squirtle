package domain

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/itsnjstyle27/squirtle/pkg/contracttest"
)

func TestRankRidersNearestFirst(t *testing.T) {
	store := [2]float64{12.9719, 77.6412}
	riders := []Rider{
		{ID: "far", Lat: 12.99, Lng: 77.66},
		{ID: "near", Lat: 12.9720, Lng: 77.6413},
		{ID: "mid", Lat: 12.975, Lng: 77.645},
	}
	got := RankRiders(riders, store[0], store[1])
	if got[0].ID != "near" || got[1].ID != "mid" || got[2].ID != "far" {
		t.Fatalf("order: %s %s %s", got[0].ID, got[1].ID, got[2].ID)
	}
	if riders[0].ID != "far" {
		t.Fatal("RankRiders must not reorder its input")
	}
}

func TestPositionInterpolates(t *testing.T) {
	start := time.Unix(1000, 0)
	d := Delivery{FromLat: 0, FromLng: 0, ToLat: 1, ToLng: 2, DurationS: 100, StartedAt: &start}
	lat, lng, p, eta := Position(d, start.Add(25*time.Second))
	if math.Abs(lat-0.25) > 1e-9 || math.Abs(lng-0.5) > 1e-9 || p != 0.25 || eta != 75 {
		t.Fatalf("quarter way: %v %v %v %v", lat, lng, p, eta)
	}
	lat, lng, p, eta = Position(d, start.Add(time.Hour))
	if lat != 1 || lng != 2 || p != 1 || eta != 0 {
		t.Fatalf("past the end must clamp at the destination: %v %v %v %v", lat, lng, p, eta)
	}
}

func TestRideDurationHasAFloor(t *testing.T) {
	if d := RideDuration(12.97, 77.64, 12.97, 77.64, 30); d != 20*time.Second {
		t.Fatalf("zero distance: %v", d)
	}
	if d := RideDuration(12.9719, 77.6412, 12.9784, 77.6408, 30); d < 80*time.Second || d > 95*time.Second {
		t.Fatalf("~720 m at 30 km/h should take ~86s, got %v", d)
	}
}

func TestEventContracts(t *testing.T) {
	order := uuid.NewString()
	lines := []PickedLine{{ProductID: "db-paneer", Qty: 2, PickedQty: 1}}
	contracttest.ValidateEvent(t, "OrderPicked", 1, OrderPicked{OrderID: order, StoreID: "blr-hsr", Lines: lines})
	contracttest.ValidateEvent(t, "OrderPacked", 1, OrderPacked{OrderID: order, StoreID: "blr-hsr", Lines: lines})
	contracttest.ValidateEvent(t, "RiderAssigned", 1, RiderAssigned{OrderID: order, StoreID: "blr-hsr", Rider: RiderRef{ID: "rider-hsr-1", Name: "Lokesh", Phone: "+91 90000 00009"}, DeliveryCode: NewDeliveryCode()})
	contracttest.ValidateEvent(t, "DeliveryStarted", 1, DeliveryStarted{OrderID: order, StoreID: "blr-hsr", RiderID: "rider-hsr-1", ETASeconds: 86})
	contracttest.ValidateEvent(t, "RiderLocationUpdated", 1, RiderLocationUpdated{OrderID: order, RiderID: "rider-hsr-1", Lat: 12.91, Lng: 77.64, Progress: 0.4, ETASeconds: 50})
	contracttest.ValidateEvent(t, "OrderDelivered", 1, OrderDelivered{OrderID: order, StoreID: "blr-hsr", RiderID: "rider-hsr-1", DeliveredAt: time.Now().UTC()})
}

func TestCashDue(t *testing.T) {
	one := 1
	items := []Item{{Qty: 2, PickedQty: &one, UnitPricePaise: 9000}, {Qty: 1, UnitPricePaise: 5000}}
	if got := CashDue("cod", 30000, items); got != 21000 {
		t.Fatalf("cod: %d", got)
	}
	if got := CashDue("online", 30000, items); got != 0 {
		t.Fatalf("online: %d", got)
	}
}
