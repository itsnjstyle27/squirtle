// Package domain holds the order state machine and pricing rules. It is the
// one place that decides which status changes are legal.
package domain

import (
	"errors"
	"fmt"
	"time"
)

// Status is an order's position in the checkout saga.
type Status string

// Saga states, in the happy-path order.
const (
	Created        Status = "CREATED"
	StockReserved  Status = "STOCK_RESERVED"
	PaymentPending Status = "PAYMENT_PENDING"
	Paid           Status = "PAID"
	Picking        Status = "PICKING"
	Packed         Status = "PACKED"
	RiderAssigned  Status = "RIDER_ASSIGNED"
	OutForDelivery Status = "OUT_FOR_DELIVERY"
	Delivered      Status = "DELIVERED"
	// Terminal failure states.
	PaymentFailed Status = "PAYMENT_FAILED"
	Cancelled     Status = "CANCELLED"
)

// AllStatuses lists every status (useful for tests and dashboards).
var AllStatuses = []Status{
	Created, StockReserved, PaymentPending, Paid, Picking, Packed,
	RiderAssigned, OutForDelivery, Delivered, PaymentFailed, Cancelled,
}

// transitions is the complete set of legal moves. Anything else is a bug or a
// stale/duplicate event, and is rejected.
var transitions = map[Status][]Status{
	Created:        {StockReserved, Cancelled},
	StockReserved:  {PaymentPending, PaymentFailed, Cancelled},
	PaymentPending: {Paid, PaymentFailed, Cancelled},
	Paid:           {Picking, Cancelled},
	Picking:        {Packed, Cancelled},
	Packed:         {RiderAssigned},
	RiderAssigned:  {OutForDelivery},
	OutForDelivery: {Delivered},
	Delivered:      {},
	PaymentFailed:  {},
	Cancelled:      {},
}

// ErrIllegalTransition is returned for a move the state machine forbids.
var ErrIllegalTransition = errors.New("illegal status transition")

// CanTransition reports whether from -> to is legal.
func CanTransition(from, to Status) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// CheckTransition returns a descriptive error for an illegal move.
func CheckTransition(from, to Status) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("%w: %s -> %s", ErrIllegalTransition, from, to)
	}
	return nil
}

// IsTerminal reports whether no further transitions exist.
func (s Status) IsTerminal() bool { return len(transitions[s]) == 0 }

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	_, ok := transitions[s]
	return ok
}

// UserCancellable reports whether the customer may still cancel: anything
// before the bag is packed.
func (s Status) UserCancellable() bool { return CanTransition(s, Cancelled) }

// HasActiveHold reports whether inventory holds stock for an order in s.
func (s Status) HasActiveHold() bool {
	switch s {
	case StockReserved, PaymentPending, Paid, Picking:
		return true
	default:
		return false
	}
}

// IsPaid reports whether money was captured for an order in s.
func (s Status) IsPaid() bool {
	switch s {
	case Paid, Picking, Packed, RiderAssigned, OutForDelivery, Delivered:
		return true
	default:
		return false
	}
}

// Cancel reasons.
const (
	ReasonOutOfStock       = "out_of_stock"
	ReasonUserCancelled    = "user_cancelled"
	ReasonPaymentDeclined  = "payment_declined"
	ReasonPaymentTimeout   = "payment_timeout"
	ReasonHoldExpired      = "hold_expired"
	ReasonAllItemsMissing  = "all_items_unavailable"
	ReasonLatePayment      = "late_payment"
	ReasonStockout         = "stockout"
	ReasonPaymentSucceeded = "payment_succeeded"
	ReasonStockReserved    = "stock_reserved"
	ReasonIntentCreated    = "payment_intent_created"
	ReasonHandedToStore    = "handed_to_store"
	ReasonPacked           = "packed"
	ReasonRiderAssigned    = "rider_assigned"
	ReasonDeliveryStarted  = "delivery_started"
	ReasonDelivered        = "delivered"
	ReasonOrderPlaced      = "order_placed"
)

// Pricing.
const (
	FreeDeliveryAbove int64 = 19900 // ₹199
	DeliveryFee       int64 = 2500  // ₹25
	MaxLines                = 30
	MaxQtyPerLine           = 20
)

// DeliveryFeeFor returns the delivery fee for a subtotal.
func DeliveryFeeFor(subtotal int64) int64 {
	if subtotal >= FreeDeliveryAbove {
		return 0
	}
	return DeliveryFee
}

// Line is one product in an order.
type Line struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	Unit           string `json:"unit"`
	Emoji          string `json:"emoji"`
	UnitPricePaise int64  `json:"unit_price_paise"`
	Qty            int    `json:"qty"`
	PickedQty      *int   `json:"picked_qty"`
}

// Address is the delivery address snapshot taken at checkout.
type Address struct {
	Label string  `json:"label"`
	Line  string  `json:"line"`
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
}

// StoreRef is the fulfilling store snapshot.
type StoreRef struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
}

// Rider is set once fulfilment assigns one.
type Rider struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// HistoryEntry is one status change.
type HistoryEntry struct {
	From   *Status   `json:"from"`
	To     Status    `json:"to"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// Order is the aggregate.
type Order struct {
	ID                   string         `json:"id"`
	UserID               string         `json:"user_id"`
	CustomerName         string         `json:"customer_name"`
	Store                StoreRef       `json:"store"`
	Address              Address        `json:"address"`
	Status               Status         `json:"status"`
	SubtotalPaise        int64          `json:"subtotal_paise"`
	DeliveryFeePaise     int64          `json:"delivery_fee_paise"`
	TotalPaise           int64          `json:"total_paise"`
	RefundedPaise        int64          `json:"refunded_paise"`
	RefundRequestedPaise int64          `json:"-"`
	PaymentIntentID      *string        `json:"payment_intent_id"`
	PaymentDueAt         *time.Time     `json:"payment_due_at"`
	ETAMinutes           int            `json:"eta_minutes"`
	Rider                *Rider         `json:"rider"`
	DeliveryCode         *string        `json:"delivery_code"`
	CancelReason         *string        `json:"cancel_reason"`
	TraceID              *string        `json:"trace_id"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
	Items                []Line         `json:"items,omitempty"`
	History              []HistoryEntry `json:"history,omitempty"`
}

// RefundableRemaining is what can still be refunded without exceeding what
// was paid, counting refunds already requested.
func (o *Order) RefundableRemaining() int64 {
	return max(o.TotalPaise-o.RefundRequestedPaise, 0)
}

// MissingAmount totals the value of items the picker could not find.
func MissingAmount(lines []Line, picked map[string]int) (amount int64, allMissing bool) {
	allMissing = true
	for _, l := range lines {
		got := min(max(picked[l.ProductID], 0), l.Qty)
		if got > 0 {
			allMissing = false
		}
		amount += int64(l.Qty-got) * l.UnitPricePaise
	}
	return amount, allMissing
}
