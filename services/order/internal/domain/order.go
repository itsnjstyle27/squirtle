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
	StockReserved:  {PaymentPending, PaymentFailed, Picking, Cancelled}, // Picking: cash on delivery skips online payment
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
	ReasonIssueReported    = "issue_reported"
)

// Order size limits (each product also has its own max_per_order in catalog).
const (
	MaxLines      = 30
	MaxQtyPerLine = 20
)

// PaymentMethod is how the customer pays.
type PaymentMethod string

// Payment methods. Online goes through the payment service (UPI, card or net
// banking on the sandbox page); cash on delivery skips it and the rider
// collects the amount at the door.
const (
	PayOnline PaymentMethod = "online"
	PayCOD    PaymentMethod = "cod"
)

// Valid reports whether m is a known payment method.
func (m PaymentMethod) Valid() bool { return m == PayOnline || m == PayCOD }

// Instructions are the delivery instruction chips on the checkout page.
var Instructions = map[string]string{
	"no_bell":          "Avoid ringing the bell",
	"leave_at_door":    "Leave at the door",
	"leave_with_guard": "Leave with security",
	"no_call":          "Avoid calling",
	"pet_at_home":      "Pet at home",
}

// MaxDeliveryNote bounds the free-text note for the rider.
const MaxDeliveryNote = 140

// MaxIssueNote bounds the free-text note on a problem report.
const MaxIssueNote = 280

// Issue kinds a customer can report after delivery.
var IssueKinds = map[string]string{
	"missing":    "Item missing",
	"damaged":    "Item damaged or spilled",
	"wrong_item": "Wrong item received",
	"expired":    "Item expired or stale",
}

// IssueWindow is how long after delivery a problem can be reported.
const IssueWindow = 48 * time.Hour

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

// Address is the delivery address snapshot taken at checkout, with the door
// details the rider needs.
type Address struct {
	Label         string  `json:"label"`
	Line          string  `json:"line"`
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	House         string  `json:"house,omitempty"`
	Floor         string  `json:"floor,omitempty"`
	Landmark      string  `json:"landmark,omitempty"`
	ReceiverName  string  `json:"receiver_name,omitempty"`
	ReceiverPhone string  `json:"receiver_phone,omitempty"`
}

// Rating is the customer's feedback on a delivered order.
type Rating struct {
	Stars      int       `json:"stars"`
	RiderStars *int      `json:"rider_stars"`
	Comment    string    `json:"comment"`
	At         time.Time `json:"at"`
}

// Issue is a problem reported after delivery, and what was refunded for it.
type Issue struct {
	ProductID   string    `json:"product_id"`
	Qty         int       `json:"qty"`
	Kind        string    `json:"kind"`
	Note        string    `json:"note"`
	RefundPaise int64     `json:"refund_paise"`
	At          time.Time `json:"at"`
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
	SubtotalPaise        int64          `json:"subtotal_paise"` // item total at selling prices
	MRPTotalPaise        int64          `json:"mrp_total_paise"`
	DeliveryFeePaise     int64          `json:"delivery_fee_paise"`
	HandlingFeePaise     int64          `json:"handling_fee_paise"`
	SmallCartFeePaise    int64          `json:"small_cart_fee_paise"`
	LateNightFeePaise    int64          `json:"late_night_fee_paise"`
	CouponCode           *string        `json:"coupon_code"`
	CouponDiscountPaise  int64          `json:"coupon_discount_paise"`
	ItemDiscountPaise    int64          `json:"item_discount_paise"`
	TipPaise             int64          `json:"tip_paise"`
	TotalPaise           int64          `json:"total_paise"`
	PaymentMethod        PaymentMethod  `json:"payment_method"`
	AmountToCollectPaise int64          `json:"amount_to_collect_paise"` // cash on delivery: what the rider collects
	Instructions         []string       `json:"instructions"`
	DeliveryNote         string         `json:"delivery_note"`
	Rating               *Rating        `json:"rating"`
	Issues               []Issue        `json:"issues,omitempty"`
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

// COD reports whether the order is cash on delivery.
func (o *Order) COD() bool { return o.PaymentMethod == PayCOD }

// ApplyBill copies a quote's amounts onto the order.
func (o *Order) ApplyBill(b Bill) {
	o.SubtotalPaise, o.MRPTotalPaise = b.ItemTotalPaise, b.MRPTotalPaise
	o.DeliveryFeePaise, o.HandlingFeePaise = b.DeliveryFeePaise, b.HandlingFeePaise
	o.SmallCartFeePaise, o.LateNightFeePaise = b.SmallCartFeePaise, b.LateNightFeePaise
	o.CouponDiscountPaise, o.ItemDiscountPaise = b.CouponDiscountPaise, b.ItemDiscountPaise
	o.TipPaise, o.TotalPaise = b.TipPaise, b.TotalPaise
	o.CouponCode = nil
	if b.CouponCode != "" {
		code := b.CouponCode
		o.CouponCode = &code
	}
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
