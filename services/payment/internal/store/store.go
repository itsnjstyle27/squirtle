// Package store implements payment persistence. Money-moving state changes
// are single conditional statements, so races resolve in the database.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/domain"
)

// Store wraps the pool.
type Store struct{ DB *pgxpool.Pool }

const cols = `id, order_id, user_id, amount_paise, status, failure_reason, psp_reference,
	simulated_outcome, refunded_paise, created_at, updated_at`

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func scan(row pgx.Row) (domain.Intent, error) {
	var i domain.Intent
	err := row.Scan(&i.ID, &i.OrderID, &i.UserID, &i.AmountPaise, &i.Status, &i.FailureReason, &i.PSPReference,
		&i.SimulatedOutcome, &i.RefundedPaise, &i.CreatedAt, &i.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, domain.ErrNotFound
	}
	return i, err
}

func emit(ctx context.Context, tx pgx.Tx, orderID, eventType string, payload any) error {
	env, err := events.New(ctx, eventType, 1, payload)
	if err != nil {
		return err
	}
	return outbox.Enqueue(ctx, tx, kafka.TopicPayment, orderID, env)
}

// Get returns an intent by id.
func (s *Store) Get(ctx context.Context, id string) (domain.Intent, error) {
	if _, err := uuid.Parse(id); err != nil {
		return domain.Intent{}, domain.ErrNotFound
	}
	return scan(s.DB.QueryRow(ctx, `SELECT `+cols+` FROM payment_intents WHERE id = $1`, id))
}

// ByOrder returns the intent for an order.
func (s *Store) ByOrder(ctx context.Context, q querier, orderID string) (domain.Intent, error) {
	return scan(q.QueryRow(ctx, `SELECT `+cols+` FROM payment_intents WHERE order_id = $1`, orderID))
}

// CreateIntent opens an intent; a repeat call for the same order returns the
// existing one (idempotent), unless the amount differs.
func (s *Store) CreateIntent(ctx context.Context, orderID, userID string, amount int64) (domain.Intent, error) {
	id := uuid.Must(uuid.NewV7()).String()
	_, err := s.DB.Exec(ctx, `
		INSERT INTO payment_intents (id, order_id, user_id, amount_paise, status)
		VALUES ($1, $2, $3, $4, 'REQUIRES_PAYMENT')
		ON CONFLICT (order_id) DO NOTHING`, id, orderID, userID, amount)
	if err != nil {
		return domain.Intent{}, err
	}
	in, err := s.ByOrder(ctx, s.DB, orderID)
	if err != nil {
		return in, err
	}
	if in.AmountPaise != amount {
		return in, domain.ErrAmountMismatch
	}
	return in, nil
}

// CancelIntent cancels an unpaid intent. It returns the intent's final status,
// which tells the caller whether money moved after all.
func (s *Store) CancelIntent(ctx context.Context, orderID, reason string) (string, error) {
	var st string
	err := s.DB.QueryRow(ctx, `
		UPDATE payment_intents SET status = 'CANCELLED', failure_reason = $2, updated_at = now()
		WHERE order_id = $1 AND status = 'REQUIRES_PAYMENT'
		RETURNING status`, orderID, reason).Scan(&st)
	if err == nil {
		return st, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	in, err := s.ByOrder(ctx, s.DB, orderID)
	if err != nil {
		return "", err
	}
	return in.Status, nil
}

// RecordSimulation notes which outcome the customer chose on the mock page.
func (s *Store) RecordSimulation(ctx context.Context, id, outcome string) (domain.Intent, error) {
	in, err := scan(s.DB.QueryRow(ctx, `
		UPDATE payment_intents SET simulated_outcome = $2, updated_at = now()
		WHERE id = $1 AND status = 'REQUIRES_PAYMENT'
		RETURNING `+cols, id, outcome))
	if errors.Is(err, domain.ErrNotFound) {
		if _, gerr := s.Get(ctx, id); gerr == nil {
			return in, domain.ErrNotPayable
		}
	}
	return in, err
}

// ApplyWebhook processes a provider webhook exactly once per event_id. The
// dedupe record, the intent update and the outgoing event share one
// transaction. It reports whether this delivery was a duplicate.
func (s *Store) ApplyWebhook(ctx context.Context, w domain.Webhook) (duplicate bool, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO psp_webhook_events (event_id, intent_id, type, applied) VALUES ($1, $2, $3, false)
			ON CONFLICT (event_id) DO NOTHING`, w.EventID, w.IntentID, w.Type)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			duplicate = true
			return nil
		}
		target, failure := domain.Succeeded, (*string)(nil)
		if w.Type == domain.WebhookFailed {
			target = domain.Failed
			reason := w.Reason
			if reason == "" {
				reason = "declined"
			}
			failure = &reason
		}
		// Only an intent still awaiting payment moves. A webhook for a
		// cancelled intent changes nothing: the saga already gave up on it.
		in, err := scan(tx.QueryRow(ctx, `
			UPDATE payment_intents SET status = $2, failure_reason = $3, psp_reference = $4, updated_at = now()
			WHERE id = $1 AND status = 'REQUIRES_PAYMENT'
			RETURNING `+cols, w.IntentID, target, failure, w.PSPReference))
		if errors.Is(err, domain.ErrNotFound) {
			return nil // stale webhook; recorded as seen, not applied
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE psp_webhook_events SET applied = true WHERE event_id = $1`, w.EventID); err != nil {
			return err
		}
		if target == domain.Succeeded {
			return emit(ctx, tx, in.OrderID, "PaymentSucceeded", domain.PaymentSucceeded{
				PaymentIntentID: in.ID, OrderID: in.OrderID, UserID: in.UserID, AmountPaise: in.AmountPaise, PSPReference: w.PSPReference,
			})
		}
		return emit(ctx, tx, in.OrderID, "PaymentFailed", domain.PaymentFailed{
			PaymentIntentID: in.ID, OrderID: in.OrderID, UserID: in.UserID, Reason: *failure,
		})
	})
	return duplicate, err
}

// Refund returns up to amount for a succeeded intent, never more than what
// remains unrefunded. Idempotent by refundID. It returns the intent's total
// refunded amount afterwards.
func (s *Store) Refund(ctx context.Context, orderID, refundID string, amount int64, reason string) (total int64, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		in, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM payment_intents WHERE order_id = $1 FOR UPDATE`, orderID))
		if err != nil {
			return err
		}
		total = in.RefundedPaise
		var seen bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM refunds WHERE id = $1)`, refundID).Scan(&seen); err != nil {
			return err
		}
		if seen {
			return nil // already refunded: idempotent retry
		}
		if in.Status != domain.Succeeded {
			return domain.ErrNotRefundable
		}
		amount = min(amount, in.AmountPaise-in.RefundedPaise)
		if amount <= 0 {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO refunds (id, intent_id, amount_paise, reason) VALUES ($1, $2, $3, $4)`,
			refundID, in.ID, amount, reason); err != nil {
			return fmt.Errorf("insert refund: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			UPDATE payment_intents SET refunded_paise = refunded_paise + $2, updated_at = now()
			WHERE id = $1 RETURNING refunded_paise`, in.ID, amount).Scan(&total); err != nil {
			return err
		}
		return emit(ctx, tx, in.OrderID, "RefundIssued", domain.RefundIssued{
			RefundID: refundID, PaymentIntentID: in.ID, OrderID: in.OrderID, UserID: in.UserID,
			AmountPaise: amount, TotalRefundedPaise: total, Reason: reason,
		})
	})
	return total, err
}

// Totals summarizes intents by status (ops and the chaos test).
type Totals struct {
	ByStatus      map[string]int `json:"by_status"`
	CapturedPaise int64          `json:"captured_paise"`
	RefundedPaise int64          `json:"refunded_paise"`
	WebhooksSeen  int            `json:"webhooks_seen"`
	WebhooksDupes int            `json:"webhooks_not_applied"`
	OverRefunded  int            `json:"over_refunded"`
	ChargedTwice  int            `json:"intents_charged_twice"`
}

// Totals returns invariant-relevant aggregates.
func (s *Store) Totals(ctx context.Context) (Totals, error) {
	t := Totals{ByStatus: map[string]int{}}
	rows, err := s.DB.Query(ctx, `SELECT status, count(*) FROM payment_intents GROUP BY status`)
	if err != nil {
		return t, err
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return t, err
		}
		t.ByStatus[st] = n
	}
	rows.Close()
	err = s.DB.QueryRow(ctx, `
		SELECT COALESCE(sum(amount_paise) FILTER (WHERE status = 'SUCCEEDED'), 0),
		       COALESCE(sum(refunded_paise), 0),
		       count(*) FILTER (WHERE refunded_paise > amount_paise),
		       (SELECT count(*) FROM psp_webhook_events),
		       (SELECT count(*) FROM psp_webhook_events WHERE NOT applied),
		       (SELECT count(*) FROM (
		           SELECT intent_id FROM psp_webhook_events
		           WHERE applied AND type = 'payment.succeeded' GROUP BY intent_id HAVING count(*) > 1) d)
		FROM payment_intents`).Scan(&t.CapturedPaise, &t.RefundedPaise, &t.OverRefunded, &t.WebhooksSeen, &t.WebhooksDupes, &t.ChargedTwice)
	return t, err
}
