package domain

import (
	"testing"

	"github.com/google/uuid"

	"github.com/itsnjstyle27/squirtle/pkg/contracttest"
)

func TestEventContracts(t *testing.T) {
	intent, order, user := uuid.NewString(), uuid.NewString(), uuid.NewString()
	contracttest.ValidateEvent(t, "PaymentSucceeded", 1, PaymentSucceeded{
		PaymentIntentID: intent, OrderID: order, UserID: user, AmountPaise: 7900, PSPReference: "psp_123",
	})
	contracttest.ValidateEvent(t, "PaymentFailed", 1, PaymentFailed{
		PaymentIntentID: intent, OrderID: order, UserID: user, Reason: "card_declined",
	})
	contracttest.ValidateEvent(t, "RefundIssued", 1, RefundIssued{
		RefundID: order + ":stockout", PaymentIntentID: intent, OrderID: order, UserID: user,
		AmountPaise: 2700, TotalRefundedPaise: 2700, Reason: "stockout",
	})
}
