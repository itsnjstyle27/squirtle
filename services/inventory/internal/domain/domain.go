// Package domain holds inventory's rules: serviceability, stock arithmetic
// and the hold lifecycle. Persistence lives in internal/store.
package domain

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// Errors mapped by the API layer.
var (
	ErrNotFound      = errors.New("not found")
	ErrHoldNotActive = errors.New("hold is no longer active")
	ErrBelowReserved = errors.New("on_hand cannot drop below reserved units")
	ErrInvalidLines  = errors.New("invalid order lines")
)

// Hold statuses.
const (
	HoldActive    = "ACTIVE"
	HoldConverted = "CONVERTED"
	HoldReleased  = "RELEASED"
)

// Release reasons.
const (
	ReasonExpired = "expired"
)

// DefaultHoldTTL is how long stock stays reserved for an unpaid order.
const DefaultHoldTTL = 5 * time.Minute

// Store is a dark store with a delivery radius.
type Store struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	RadiusM int     `json:"radius_m"`
}

// Serviceability is the answer to "who delivers here?".
type Serviceability struct {
	Serviceable bool   `json:"serviceable"`
	Store       *Store `json:"store,omitempty"`
	DistanceM   int    `json:"distance_m,omitempty"`
	ETAMinutes  int    `json:"eta_minutes,omitempty"`
}

// HaversineM returns the great-circle distance in metres.
func HaversineM(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusM = 6_371_000
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusM * math.Asin(math.Sqrt(a))
}

// Nearest picks the closest store whose radius covers the point.
func Nearest(stores []Store, lat, lng float64) Serviceability {
	best := -1
	bestDist := math.MaxFloat64
	for i, s := range stores {
		d := HaversineM(lat, lng, s.Lat, s.Lng)
		if d <= float64(s.RadiusM) && d < bestDist {
			best, bestDist = i, d
		}
	}
	if best < 0 {
		return Serviceability{}
	}
	s := stores[best]
	return Serviceability{Serviceable: true, Store: &s, DistanceM: int(bestDist), ETAMinutes: ETAMinutes(bestDist)}
}

// ETAMinutes estimates delivery time: ~7 minutes to pick and pack, plus ride
// time at city speed. Quick commerce promises "10 mins" for nearby addresses.
func ETAMinutes(distanceM float64) int {
	return 7 + int(math.Ceil(distanceM/1000*1.5))
}

// Line is a product and quantity.
type Line struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
}

// NormalizeLines merges duplicate products and sorts by product ID. Sorting
// matters: every transaction then locks stock rows in the same order, so two
// concurrent reservations can never deadlock on each other.
func NormalizeLines(lines []Line) ([]Line, error) {
	if len(lines) == 0 {
		return nil, fmt.Errorf("%w: at least one is required", ErrInvalidLines)
	}
	merged := map[string]int{}
	for _, l := range lines {
		if l.ProductID == "" || l.Qty <= 0 || l.Qty > 50 {
			return nil, fmt.Errorf("%w: %q x %d", ErrInvalidLines, l.ProductID, l.Qty)
		}
		merged[l.ProductID] += l.Qty
	}
	out := make([]Line, 0, len(merged))
	for id, q := range merged {
		out = append(out, Line{ProductID: id, Qty: q})
	}
	slices.SortFunc(out, func(a, b Line) int { return cmp.Compare(a.ProductID, b.ProductID) })
	return out, nil
}

// Shortage explains why a reservation failed.
type Shortage struct {
	ProductID string `json:"product_id"`
	Requested int    `json:"requested"`
	Available int    `json:"available"`
}

// ReserveResult is the outcome of a reservation attempt.
type ReserveResult struct {
	Reserved      bool
	ReservationID string
	ExpiresAt     time.Time
	Shortages     []Shortage
}

// StockLevel is one row of the ops inventory table.
type StockLevel struct {
	ProductID string    `json:"product_id"`
	OnHand    int       `json:"on_hand"`
	Reserved  int       `json:"reserved"`
	Available int       `json:"available"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Hold is a reservation as shown to operators.
type Hold struct {
	ID            string     `json:"id"`
	OrderID       string     `json:"order_id"`
	StoreID       string     `json:"store_id"`
	Status        string     `json:"status"`
	ExpiresAt     *time.Time `json:"expires_at"`
	ReleaseReason *string    `json:"release_reason"`
	TraceID       *string    `json:"trace_id"`
	CreatedAt     time.Time  `json:"created_at"`
	Items         []Line     `json:"items"`
}

// HoldStats feeds the system view and the reconciliation check.
type HoldStats struct {
	Total     int `json:"total"`
	Active    int `json:"active"`
	Converted int `json:"converted"`
	Released  int `json:"released"`
	// Stuck counts ACTIVE holds past their expiry by more than the grace
	// period: the sweeper should have released them.
	Stuck int `json:"stuck"`
}

// Balanced reports whether every hold is accounted for.
func (s HoldStats) Balanced() bool { return s.Total == s.Active+s.Converted+s.Released }

// Event payloads (schemas in /contracts/events).

// StockReserved is published when a hold is placed.
type StockReserved struct {
	ReservationID string    `json:"reservation_id"`
	OrderID       string    `json:"order_id"`
	StoreID       string    `json:"store_id"`
	Items         []Line    `json:"items"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// StockReservationFailed is published when stock is insufficient.
type StockReservationFailed struct {
	OrderID   string     `json:"order_id"`
	StoreID   string     `json:"store_id"`
	Shortages []Shortage `json:"shortages"`
}

// StockReleased is published when a hold is released.
type StockReleased struct {
	ReservationID string `json:"reservation_id"`
	OrderID       string `json:"order_id"`
	StoreID       string `json:"store_id"`
	Items         []Line `json:"items"`
	Reason        string `json:"reason"`
}
