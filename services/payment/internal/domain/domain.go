// Package domain holds payment's types, errors and event payloads.
package domain

import (
	"errors"
	"time"
)

// Intent statuses.
const (
	RequiresPayment = "REQUIRES_PAYMENT"
	Succeeded       = "SUCCEEDED"
	Failed          = "FAILED"
	Cancelled       = "CANCELLED"
)

// Errors mapped by the API layers.
var (
	ErrNotFound       = errors.New("payment intent not found")
	ErrAmountMismatch = errors.New("an intent for this order exists with a different amount")
	ErrNotPayable     = errors.New("this payment is no longer awaiting payment")
	ErrNotRefundable  = errors.New("only a succeeded payment can be refunded")
	ErrBadSignature   = errors.New("invalid webhook signature")
)

// Intent is a request to collect money for one order.
type Intent struct {
	ID               string    `json:"id"`
	OrderID          string    `json:"order_id"`
	UserID           string    `json:"user_id"`
	AmountPaise      int64     `json:"amount_paise"`
	Status           string    `json:"status"`
	FailureReason    *string   `json:"failure_reason"`
	PSPReference     *string   `json:"psp_reference"`
	SimulatedOutcome *string   `json:"simulated_outcome"`
	RefundedPaise    int64     `json:"refunded_paise"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Simulated outcomes the mock payment page offers.
const (
	OutcomeSuccess = "success"
	OutcomeFail    = "fail"
	OutcomeTimeout = "timeout"
)

// Webhook is what the (mock) payment provider posts to us.
type Webhook struct {
	EventID      string `json:"event_id"`
	Type         string `json:"type"` // payment.succeeded | payment.failed
	IntentID     string `json:"intent_id"`
	PSPReference string `json:"psp_reference"`
	Reason       string `json:"reason,omitempty"`
}

// Webhook types.
const (
	WebhookSucceeded = "payment.succeeded"
	WebhookFailed    = "payment.failed"
)

// Event payloads (schemas in /contracts/events).

// PaymentSucceeded v1.
type PaymentSucceeded struct {
	PaymentIntentID string `json:"payment_intent_id"`
	OrderID         string `json:"order_id"`
	UserID          string `json:"user_id"`
	AmountPaise     int64  `json:"amount_paise"`
	PSPReference    string `json:"psp_reference"`
}

// PaymentFailed v1.
type PaymentFailed struct {
	PaymentIntentID string `json:"payment_intent_id"`
	OrderID         string `json:"order_id"`
	UserID          string `json:"user_id"`
	Reason          string `json:"reason"`
}

// RefundIssued v1.
type RefundIssued struct {
	RefundID           string `json:"refund_id"`
	PaymentIntentID    string `json:"payment_intent_id"`
	OrderID            string `json:"order_id"`
	UserID             string `json:"user_id"`
	AmountPaise        int64  `json:"amount_paise"`
	TotalRefundedPaise int64  `json:"total_refunded_paise"`
	Reason             string `json:"reason"`
}
