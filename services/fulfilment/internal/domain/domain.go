// Package domain holds fulfilment's rules: pick task states, rider selection
// and the simulated ride.
package domain

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"time"
)

// Errors mapped by the API.
var (
	ErrNotFound      = errors.New("not found")
	ErrWrongState    = errors.New("not allowed in the current state")
	ErrUnmarkedItems = errors.New("mark every item as picked or missing first")
	ErrBadQty        = errors.New("picked_qty must be between 0 and the ordered qty")
	ErrWrongCode     = errors.New("that is not the delivery code for this order")
	ErrCollectCash   = errors.New("collect the cash first: this is a cash on delivery order")
)

// Pick task statuses.
const (
	TaskQueued    = "QUEUED"
	TaskPicking   = "PICKING"
	TaskPicked    = "PICKED"
	TaskPacked    = "PACKED"
	TaskCancelled = "CANCELLED"
)

// Rider and delivery statuses.
const (
	RiderAvailable  = "AVAILABLE"
	RiderOnOrder    = "ASSIGNED"
	RiderDelivering = "DELIVERING"

	DeliveryAssigned       = "ASSIGNED"
	DeliveryOutForDelivery = "OUT_FOR_DELIVERY"
	DeliveryDelivered      = "DELIVERED"
	DeliveryCancelled      = "CANCELLED"
)

// Item is one line on a pick list.
type Item struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	Unit           string `json:"unit"`
	Emoji          string `json:"emoji"`
	Qty            int    `json:"qty"`
	PickedQty      *int   `json:"picked_qty"`
	UnitPricePaise int64  `json:"unit_price_paise"`
}

// Task is a pick task (the store's view of an order).
type Task struct {
	OrderID      string    `json:"order_id"`
	StoreID      string    `json:"store_id"`
	StoreName    string    `json:"store_name"`
	StoreLat     float64   `json:"store_lat"`
	StoreLng     float64   `json:"store_lng"`
	CustomerName string    `json:"customer_name"`
	AddressLabel string    `json:"address_label"`
	AddressLine  string    `json:"address_line"`
	AddressLat   float64   `json:"address_lat"`
	AddressLng   float64   `json:"address_lng"`
	Status       string    `json:"status"`
	ETAMinutes   int       `json:"eta_minutes"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Items        []Item    `json:"items"`
	Delivery     *Delivery `json:"delivery"`
	// From the order: the SLA clock, payment and the rider's door details.
	PlacedAt        time.Time `json:"placed_at"`
	PaymentMethod   string    `json:"payment_method"`
	TotalPaise      int64     `json:"total_paise"`
	TipPaise        int64     `json:"tip_paise"`
	CashToCollect   int64     `json:"cash_to_collect_paise"`
	Instructions    []string  `json:"instructions"`
	DeliveryNote    string    `json:"delivery_note"`
	AddressHouse    string    `json:"address_house"`
	AddressFloor    string    `json:"address_floor"`
	AddressLandmark string    `json:"address_landmark"`
	ReceiverPhone   string    `json:"receiver_phone"`
}

// CashDue is what the rider collects for a cash on delivery order: the total
// less anything the picker could not find. Zero for prepaid orders.
func CashDue(paymentMethod string, total int64, items []Item) int64 {
	if paymentMethod != "cod" {
		return 0
	}
	for _, it := range items {
		if it.PickedQty != nil && *it.PickedQty < it.Qty {
			total -= int64(it.Qty-*it.PickedQty) * it.UnitPricePaise
		}
	}
	return max(total, 0)
}

// Rider is a delivery partner.
type Rider struct {
	ID             string    `json:"id"`
	StoreID        string    `json:"store_id"`
	Name           string    `json:"name"`
	Phone          string    `json:"phone"`
	Status         string    `json:"status"`
	CurrentOrderID *string   `json:"current_order_id"`
	Lat            float64   `json:"lat"`
	Lng            float64   `json:"lng"`
	Version        int       `json:"-"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Delivery is a rider's trip for one order.
type Delivery struct {
	OrderID     string     `json:"order_id"`
	RiderID     string     `json:"rider_id"`
	RiderName   string     `json:"rider_name"`
	Status      string     `json:"status"`
	FromLat     float64    `json:"from_lat"`
	FromLng     float64    `json:"from_lng"`
	ToLat       float64    `json:"to_lat"`
	ToLng       float64    `json:"to_lng"`
	DurationS   int        `json:"duration_s"`
	AssignedAt  time.Time  `json:"assigned_at"`
	StartedAt   *time.Time `json:"started_at"`
	DeliveredAt *time.Time `json:"delivered_at"`
}

// HaversineM returns the distance in metres between two points.
func HaversineM(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6_371_000
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// RankRiders orders available riders by distance to the store: the greedy
// policy is "nearest free rider first".
func RankRiders(riders []Rider, storeLat, storeLng float64) []Rider {
	out := slices.Clone(riders)
	slices.SortStableFunc(out, func(a, b Rider) int {
		return cmp.Compare(HaversineM(a.Lat, a.Lng, storeLat, storeLng), HaversineM(b.Lat, b.Lng, storeLat, storeLng))
	})
	return out
}

// RideDuration estimates the ride time at speedKmh (minimum 20 seconds so
// the demo is watchable even for next-door deliveries).
func RideDuration(fromLat, fromLng, toLat, toLng, speedKmh float64) time.Duration {
	m := HaversineM(fromLat, fromLng, toLat, toLng)
	d := time.Duration(m / (speedKmh * 1000 / 3600) * float64(time.Second))
	return max(d, 20*time.Second)
}

// Position interpolates the rider along the straight line. A real system
// would follow a road route; the spec keeps routing out of scope.
func Position(d Delivery, now time.Time) (lat, lng, progress float64, etaSeconds int) {
	if d.StartedAt == nil || d.DurationS <= 0 {
		return d.FromLat, d.FromLng, 0, d.DurationS
	}
	elapsed := now.Sub(*d.StartedAt).Seconds()
	progress = math.Min(1, math.Max(0, elapsed/float64(d.DurationS)))
	lat = d.FromLat + (d.ToLat-d.FromLat)*progress
	lng = d.FromLng + (d.ToLng-d.FromLng)*progress
	etaSeconds = int(math.Max(0, float64(d.DurationS)-elapsed))
	return lat, lng, progress, etaSeconds
}

// Event payloads (schemas in /contracts/events).

// PickedLine is a line in OrderPicked / OrderPacked.
type PickedLine struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
	PickedQty int    `json:"picked_qty"`
}

// OrderPicked v1.
type OrderPicked struct {
	OrderID string       `json:"order_id"`
	StoreID string       `json:"store_id"`
	Lines   []PickedLine `json:"lines"`
}

// OrderPacked v1.
type OrderPacked struct {
	OrderID string       `json:"order_id"`
	StoreID string       `json:"store_id"`
	Lines   []PickedLine `json:"lines"`
}

// RiderRef identifies a rider in events.
type RiderRef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// RiderAssigned v1. DeliveryCode is the handover code for the customer.
type RiderAssigned struct {
	OrderID      string   `json:"order_id"`
	StoreID      string   `json:"store_id"`
	Rider        RiderRef `json:"rider"`
	DeliveryCode string   `json:"delivery_code,omitempty"`
}

// DeliveryStarted v1.
type DeliveryStarted struct {
	OrderID    string `json:"order_id"`
	StoreID    string `json:"store_id"`
	RiderID    string `json:"rider_id"`
	ETASeconds int    `json:"eta_seconds"`
}

// RiderLocationUpdated v1.
type RiderLocationUpdated struct {
	OrderID    string  `json:"order_id"`
	RiderID    string  `json:"rider_id"`
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	Progress   float64 `json:"progress"`
	ETASeconds int     `json:"eta_seconds"`
}

// OrderDelivered v1.
type OrderDelivered struct {
	OrderID     string    `json:"order_id"`
	StoreID     string    `json:"store_id"`
	RiderID     string    `json:"rider_id"`
	DeliveredAt time.Time `json:"delivered_at"`
}

// Consumed: OrderConfirmed (what fulfilment needs of it).
type OrderConfirmed struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	StoreID string `json:"store_id"`
	Store   struct {
		Name string  `json:"name"`
		Lat  float64 `json:"lat"`
		Lng  float64 `json:"lng"`
	} `json:"store"`
	CustomerName string `json:"customer_name"`
	Address      struct {
		Label         string  `json:"label"`
		Line          string  `json:"line"`
		Lat           float64 `json:"lat"`
		Lng           float64 `json:"lng"`
		House         string  `json:"house"`
		Floor         string  `json:"floor"`
		Landmark      string  `json:"landmark"`
		ReceiverPhone string  `json:"receiver_phone"`
	} `json:"address"`
	Items         []Item    `json:"items"`
	ETAMinutes    int       `json:"eta_minutes"`
	PlacedAt      time.Time `json:"placed_at"`
	PaymentMethod string    `json:"payment_method"`
	TotalPaise    int64     `json:"total_paise"`
	TipPaise      int64     `json:"tip_paise"`
	Instructions  []string  `json:"instructions"`
	DeliveryNote  string    `json:"delivery_note"`
}

// OrderCancelled is consumed to stop work on a cancelled order.
type OrderCancelled struct {
	OrderID string `json:"order_id"`
	Reason  string `json:"reason"`
}

// NewDeliveryCode returns a random 4-digit handover code.
func NewDeliveryCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(10_000))
	if err != nil {
		return "4821" // crypto/rand does not fail in practice
	}
	return fmt.Sprintf("%04d", n.Int64())
}
