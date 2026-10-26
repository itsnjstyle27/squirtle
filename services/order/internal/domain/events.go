package domain

import "time"

// Event payloads this service publishes (schemas in /contracts/events) and
// the slices of other services' events it consumes. Consumers declare only
// the fields they use, so producers can add fields freely.

// OrderCreated v1.
type OrderCreated struct {
	OrderID          string        `json:"order_id"`
	UserID           string        `json:"user_id"`
	StoreID          string        `json:"store_id"`
	Items            []CreatedLine `json:"items"`
	SubtotalPaise    int64         `json:"subtotal_paise"`
	DeliveryFeePaise int64         `json:"delivery_fee_paise"`
	TotalPaise       int64         `json:"total_paise"`
	Address          Address       `json:"address"`
}

// CreatedLine is an OrderCreated item.
type CreatedLine struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	Qty            int    `json:"qty"`
	UnitPricePaise int64  `json:"unit_price_paise"`
}

// OrderStatusChanged v1: one per transition; drives the live timeline.
type OrderStatusChanged struct {
	OrderID string  `json:"order_id"`
	UserID  string  `json:"user_id"`
	StoreID string  `json:"store_id"`
	From    *Status `json:"from"`
	To      Status  `json:"to"`
	Reason  string  `json:"reason"`
}

// OrderConfirmed v1: an order handed to the store for picking (paid online,
// or cash on delivery). Carries what the store and the rider need.
type OrderConfirmed struct {
	OrderID       string          `json:"order_id"`
	UserID        string          `json:"user_id"`
	StoreID       string          `json:"store_id"`
	Store         StoreRef        `json:"store"`
	CustomerName  string          `json:"customer_name"`
	Address       Address         `json:"address"`
	Items         []ConfirmedLine `json:"items"`
	ETAMinutes    int             `json:"eta_minutes"`
	PlacedAt      time.Time       `json:"placed_at"`
	PaymentMethod PaymentMethod   `json:"payment_method"`
	TotalPaise    int64           `json:"total_paise"`
	TipPaise      int64           `json:"tip_paise"`
	Instructions  []string        `json:"instructions"`
	DeliveryNote  string          `json:"delivery_note,omitempty"`
}

// ConfirmedLine is an OrderConfirmed item.
type ConfirmedLine struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	Unit           string `json:"unit"`
	Emoji          string `json:"emoji"`
	Qty            int    `json:"qty"`
	UnitPricePaise int64  `json:"unit_price_paise"`
}

// OrderCancelled v1: the order ended without delivery.
type OrderCancelled struct {
	OrderID        string `json:"order_id"`
	UserID         string `json:"user_id"`
	StoreID        string `json:"store_id"`
	Reason         string `json:"reason"`
	PreviousStatus Status `json:"previous_status"`
	FinalStatus    Status `json:"final_status"`
}

// Consumed events.

// PaymentResult covers PaymentSucceeded and PaymentFailed.
type PaymentResult struct {
	PaymentIntentID string `json:"payment_intent_id"`
	OrderID         string `json:"order_id"`
	Reason          string `json:"reason"`
}

// RefundIssued is consumed to record refunded amounts.
type RefundIssued struct {
	RefundID           string `json:"refund_id"`
	OrderID            string `json:"order_id"`
	AmountPaise        int64  `json:"amount_paise"`
	TotalRefundedPaise int64  `json:"total_refunded_paise"`
}

// StockReleased is consumed to fail orders whose hold expired.
type StockReleased struct {
	OrderID string `json:"order_id"`
	Reason  string `json:"reason"`
}

// PickedLine reports how many units the picker found.
type PickedLine struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
	PickedQty int    `json:"picked_qty"`
}

// OrderPicked is consumed to refund missing items.
type OrderPicked struct {
	OrderID string       `json:"order_id"`
	Lines   []PickedLine `json:"lines"`
}

// OrderPacked is consumed to convert the hold.
type OrderPacked struct {
	OrderID string       `json:"order_id"`
	Lines   []PickedLine `json:"lines"`
}

// RiderAssignedEvent is consumed to record the rider.
type RiderAssignedEvent struct {
	OrderID      string `json:"order_id"`
	Rider        Rider  `json:"rider"`
	DeliveryCode string `json:"delivery_code"`
}

// FulfilmentStep covers DeliveryStarted and OrderDelivered.
type FulfilmentStep struct {
	OrderID string `json:"order_id"`
}
