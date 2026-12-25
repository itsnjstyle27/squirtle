package saga

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/inbox"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/services/order/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/order/internal/store"
)

// ConsumerName identifies this consumer in processed_events.
const ConsumerName = "order-saga"

var handled = map[string]bool{
	"PaymentSucceeded": true, "PaymentFailed": true, "RefundIssued": true,
	"StockReleased": true,
	"OrderPicked":   true, "OrderPacked": true, "RiderAssigned": true, "DeliveryStarted": true, "OrderDelivered": true,
}

// HandleEvent applies one event from payment, inventory or fulfilment. The
// effects and the processed_events record commit together, so a redelivered
// event is skipped. Events that do not fit the order's current state
// (stale, duplicate, or arriving after a cancel) are logged and ignored.
func (s *Saga) HandleEvent(ctx context.Context, msg kafka.Message) error {
	env := msg.Envelope
	if !handled[env.EventType] {
		return nil
	}
	var ref struct {
		OrderID string `json:"order_id"`
	}
	if err := env.Decode(&ref); err != nil || ref.OrderID == "" {
		return kafka.Permanent(errors.New("event has no order_id"))
	}
	_, err := inbox.Process(ctx, s.Store.DB, ConsumerName, env.EventID, func(ctx context.Context, tx pgx.Tx) error {
		o, err := s.Store.Lock(ctx, tx, ref.OrderID)
		if errors.Is(err, store.ErrNotFound) {
			s.Log.WarnContext(ctx, "event for unknown order", slog.String("order_id", ref.OrderID), slog.String("event_type", env.EventType))
			return nil
		}
		if err != nil {
			return err
		}
		return s.onEvent(ctx, tx, &o, env)
	})
	if err == nil {
		s.Notify()
	}
	return err
}

func (s *Saga) onEvent(ctx context.Context, tx pgx.Tx, o *domain.Order, env events.Envelope) error {
	ignore := func() error {
		s.Log.InfoContext(ctx, "event does not apply to current state; ignored",
			slog.String("order_id", o.ID), slog.String("event_type", env.EventType), slog.String("status", string(o.Status)))
		return nil
	}

	switch env.EventType {
	case "PaymentSucceeded":
		switch o.Status {
		case domain.PaymentPending:
			if err := s.Store.Transition(ctx, tx, o, domain.Paid, domain.ReasonPaymentSucceeded); err != nil {
				return err
			}
			return s.enqueue(ctx, tx, o, TaskConfirmHold, "", payload{})
		case domain.Cancelled, domain.PaymentFailed:
			return s.refundRemaining(ctx, tx, o, domain.ReasonLatePayment)
		}
		return ignore()

	case "PaymentFailed":
		if o.Status != domain.PaymentPending {
			return ignore()
		}
		if err := s.Store.Transition(ctx, tx, o, domain.PaymentFailed, domain.ReasonPaymentDeclined); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, o, TaskReleaseHold, "", payload{Reason: domain.ReasonPaymentDeclined})

	case "RefundIssued":
		var e domain.RefundIssued
		if err := env.Decode(&e); err != nil {
			return kafka.Permanent(err)
		}
		return s.Store.SetRefunded(ctx, tx, o, e.TotalRefundedPaise)

	case "StockReleased":
		var e domain.StockReleased
		if err := env.Decode(&e); err != nil {
			return kafka.Permanent(err)
		}
		if e.Reason != "expired" {
			return nil // releases the saga asked for itself
		}
		switch o.Status {
		case domain.StockReserved:
			return s.Store.Transition(ctx, tx, o, domain.PaymentFailed, domain.ReasonHoldExpired)
		case domain.PaymentPending:
			// Stop the payment first; its outcome decides PAYMENT_FAILED vs refund.
			return s.enqueue(ctx, tx, o, TaskCancelIntent, domain.ReasonHoldExpired, payload{Reason: domain.ReasonHoldExpired})
		}
		return ignore()

	case "OrderPicked":
		if o.Status != domain.Picking {
			return ignore()
		}
		var e domain.OrderPicked
		if err := env.Decode(&e); err != nil {
			return kafka.Permanent(err)
		}
		picked := pickedMap(e.Lines)
		if err := s.Store.SetPicked(ctx, tx, o.ID, picked); err != nil {
			return err
		}
		missing, allMissing := domain.MissingAmount(o.Items, picked)
		if allMissing {
			if err := s.Store.Transition(ctx, tx, o, domain.Cancelled, domain.ReasonAllItemsMissing); err != nil {
				return err
			}
			// Not a release: the units are not on the shelf, so they must not go back on sale.
			if err := s.enqueue(ctx, tx, o, TaskCommitHold, "", payload{Picked: picked}); err != nil {
				return err
			}
			return s.refundRemaining(ctx, tx, o, domain.ReasonAllItemsMissing)
		}
		if missing > 0 {
			return s.refund(ctx, tx, o, "stockout", missing, domain.ReasonStockout)
		}
		return nil

	case "OrderPacked":
		if o.Status != domain.Picking {
			return ignore()
		}
		var e domain.OrderPacked
		if err := env.Decode(&e); err != nil {
			return kafka.Permanent(err)
		}
		if err := s.Store.Transition(ctx, tx, o, domain.Packed, domain.ReasonPacked); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, o, TaskCommitHold, "", payload{Picked: pickedMap(e.Lines)})

	case "RiderAssigned":
		if o.Status != domain.Packed {
			return ignore()
		}
		var e domain.RiderAssignedEvent
		if err := env.Decode(&e); err != nil {
			return kafka.Permanent(err)
		}
		if err := s.Store.SetRider(ctx, tx, o, e.Rider, e.DeliveryCode); err != nil {
			return err
		}
		return s.Store.Transition(ctx, tx, o, domain.RiderAssigned, domain.ReasonRiderAssigned)

	case "DeliveryStarted":
		if o.Status != domain.RiderAssigned {
			return ignore()
		}
		return s.Store.Transition(ctx, tx, o, domain.OutForDelivery, domain.ReasonDeliveryStarted)

	case "OrderDelivered":
		if o.Status != domain.OutForDelivery {
			return ignore()
		}
		return s.Store.Transition(ctx, tx, o, domain.Delivered, domain.ReasonDelivered)
	}
	return nil
}

func pickedMap(lines []domain.PickedLine) map[string]int {
	m := make(map[string]int, len(lines))
	for _, l := range lines {
		m[l.ProductID] = l.PickedQty
	}
	return m
}
