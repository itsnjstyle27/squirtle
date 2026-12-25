// Package store is the order service's persistence: orders, their history,
// and the saga task log. Every state change goes through Transition so the
// state machine, history and outgoing events can never disagree.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/order/internal/domain"
)

// ErrNotFound is returned for unknown orders.
var ErrNotFound = errors.New("order not found")

// DBTX is satisfied by *pgxpool.Pool and pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store wraps the pool.
type Store struct{ DB *pgxpool.Pool }

const orderCols = `id, user_id, customer_name, store_id, store_name, store_lat, store_lng,
	address_label, address_line, address_lat, address_lng, status,
	subtotal_paise, delivery_fee_paise, total_paise, refunded_paise, refund_requested_paise,
	payment_intent_id, payment_due_at, eta_minutes, rider_id, rider_name, rider_phone, delivery_code,
	cancel_reason, trace_id, created_at, updated_at,
	mrp_total_paise, handling_fee_paise, small_cart_fee_paise, late_night_fee_paise, coupon_code,
	coupon_discount_paise, tip_paise, payment_method, instructions, delivery_note,
	address_house, address_floor, address_landmark, receiver_name, receiver_phone,
	rating, rider_rating, rating_comment, rated_at, item_discount_paise`

func scanOrder(row pgx.Row) (domain.Order, error) {
	var o domain.Order
	var riderID, riderName, riderPhone *string
	var rating, riderRating *int
	var ratingComment string
	var ratedAt *time.Time
	err := row.Scan(&o.ID, &o.UserID, &o.CustomerName, &o.Store.ID, &o.Store.Name, &o.Store.Lat, &o.Store.Lng,
		&o.Address.Label, &o.Address.Line, &o.Address.Lat, &o.Address.Lng, &o.Status,
		&o.SubtotalPaise, &o.DeliveryFeePaise, &o.TotalPaise, &o.RefundedPaise, &o.RefundRequestedPaise,
		&o.PaymentIntentID, &o.PaymentDueAt, &o.ETAMinutes, &riderID, &riderName, &riderPhone, &o.DeliveryCode,
		&o.CancelReason, &o.TraceID, &o.CreatedAt, &o.UpdatedAt,
		&o.MRPTotalPaise, &o.HandlingFeePaise, &o.SmallCartFeePaise, &o.LateNightFeePaise, &o.CouponCode,
		&o.CouponDiscountPaise, &o.TipPaise, &o.PaymentMethod, &o.Instructions, &o.DeliveryNote,
		&o.Address.House, &o.Address.Floor, &o.Address.Landmark, &o.Address.ReceiverName, &o.Address.ReceiverPhone,
		&rating, &riderRating, &ratingComment, &ratedAt, &o.ItemDiscountPaise)
	if postgres.IsNotFound(err) {
		return o, ErrNotFound
	}
	if riderID != nil {
		o.Rider = &domain.Rider{ID: *riderID, Name: deref(riderName), Phone: deref(riderPhone)}
	}
	if rating != nil && ratedAt != nil {
		o.Rating = &domain.Rating{Stars: *rating, RiderStars: riderRating, Comment: ratingComment, At: *ratedAt}
	}
	if o.Instructions == nil {
		o.Instructions = []string{}
	}
	// Cash on delivery: the rider collects the total less anything waived
	// (missing items, cancellation).
	if o.COD() && o.Status != domain.Cancelled && o.Status != domain.PaymentFailed {
		o.AmountToCollectPaise = max(o.TotalPaise-o.RefundRequestedPaise, 0)
	}
	return o, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Insert stores a new order with its items. If the user already placed an
// order with this idempotency key, it returns that order and existing=true.
func (s *Store) Insert(ctx context.Context, tx pgx.Tx, o *domain.Order, idemKey string) (existing bool, err error) {
	var key *string
	if idemKey != "" {
		key = &idemKey
	}
	if o.PaymentMethod == "" {
		o.PaymentMethod = domain.PayOnline
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO orders (id, user_id, customer_name, store_id, store_name, store_lat, store_lng,
		                    address_label, address_line, address_lat, address_lng, status,
		                    subtotal_paise, delivery_fee_paise, total_paise, eta_minutes, idempotency_key, trace_id,
		                    mrp_total_paise, handling_fee_paise, small_cart_fee_paise, late_night_fee_paise,
		                    coupon_code, coupon_discount_paise, tip_paise, payment_method, instructions, delivery_note,
		                    address_house, address_floor, address_landmark, receiver_name, receiver_phone, item_discount_paise)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,
		        $19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34)
		ON CONFLICT ON CONSTRAINT orders_idempotency_unique DO NOTHING`,
		o.ID, o.UserID, o.CustomerName, o.Store.ID, o.Store.Name, o.Store.Lat, o.Store.Lng,
		o.Address.Label, o.Address.Line, o.Address.Lat, o.Address.Lng, o.Status,
		o.SubtotalPaise, o.DeliveryFeePaise, o.TotalPaise, o.ETAMinutes, key, o.TraceID,
		o.MRPTotalPaise, o.HandlingFeePaise, o.SmallCartFeePaise, o.LateNightFeePaise,
		o.CouponCode, o.CouponDiscountPaise, o.TipPaise, o.PaymentMethod, nonNil(o.Instructions), o.DeliveryNote,
		o.Address.House, o.Address.Floor, o.Address.Landmark, o.Address.ReceiverName, o.Address.ReceiverPhone, o.ItemDiscountPaise)
	if err != nil {
		return false, fmt.Errorf("insert order: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return true, nil
	}
	for _, l := range o.Items {
		if _, err := tx.Exec(ctx, `
			INSERT INTO order_items (order_id, product_id, name, unit, emoji, unit_price_paise, qty)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, o.ID, l.ProductID, l.Name, l.Unit, l.Emoji, l.UnitPricePaise, l.Qty); err != nil {
			return false, fmt.Errorf("insert item: %w", err)
		}
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO order_status_history (order_id, from_status, to_status, reason) VALUES ($1, NULL, $2, $3)`,
		o.ID, o.Status, domain.ReasonOrderPlaced); err != nil {
		return false, err
	}
	items := make([]domain.CreatedLine, len(o.Items))
	for i, l := range o.Items {
		items[i] = domain.CreatedLine{ProductID: l.ProductID, Name: l.Name, Qty: l.Qty, UnitPricePaise: l.UnitPricePaise}
	}
	if err := Emit(ctx, tx, o.ID, "OrderCreated", domain.OrderCreated{
		OrderID: o.ID, UserID: o.UserID, StoreID: o.Store.ID, Items: items,
		SubtotalPaise: o.SubtotalPaise, DeliveryFeePaise: o.DeliveryFeePaise, TotalPaise: o.TotalPaise, Address: o.Address,
	}); err != nil {
		return false, err
	}
	return false, Emit(ctx, tx, o.ID, "OrderStatusChanged", domain.OrderStatusChanged{
		OrderID: o.ID, UserID: o.UserID, StoreID: o.Store.ID, To: o.Status, Reason: domain.ReasonOrderPlaced,
	})
}

// FindByIdempotencyKey returns the order a user created with key.
func (s *Store) FindByIdempotencyKey(ctx context.Context, userID, key string) (domain.Order, error) {
	var id string
	err := s.DB.QueryRow(ctx, `SELECT id FROM orders WHERE user_id = $1 AND idempotency_key = $2`, userID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, ErrNotFound
	}
	if err != nil {
		return domain.Order{}, err
	}
	return s.Get(ctx, s.DB, id)
}

// Emit writes an order event to the outbox (key: order_id).
func Emit(ctx context.Context, tx DBTX, orderID, eventType string, payload any) error {
	env, err := events.New(ctx, eventType, 1, payload)
	if err != nil {
		return err
	}
	return outbox.Enqueue(ctx, tx, kafka.TopicOrder, orderID, env)
}

// Get returns an order with items and history.
func (s *Store) Get(ctx context.Context, q DBTX, id string) (domain.Order, error) {
	o, err := scanOrder(q.QueryRow(ctx, `SELECT `+orderCols+` FROM orders WHERE id = $1`, id))
	if err != nil {
		return o, err
	}
	err = s.loadDetails(ctx, q, &o) // must run before o is copied into the return values
	return o, err
}

// Lock reads an order with FOR UPDATE inside tx. Every saga step that
// changes an order holds this lock, so concurrent events for the same order
// apply one at a time.
func (s *Store) Lock(ctx context.Context, tx pgx.Tx, id string) (domain.Order, error) {
	o, err := scanOrder(tx.QueryRow(ctx, `SELECT `+orderCols+` FROM orders WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return o, err
	}
	err = s.loadItems(ctx, tx, &o)
	return o, err
}

// loadItems fills in the items of all the given orders with one query.
func (s *Store) loadItems(ctx context.Context, q DBTX, orders ...*domain.Order) error {
	byID := make(map[string]*domain.Order, len(orders))
	ids := make([]string, len(orders))
	for i, o := range orders {
		byID[o.ID], ids[i] = o, o.ID
	}
	rows, err := q.Query(ctx, `
		SELECT order_id, product_id, name, unit, emoji, unit_price_paise, qty, picked_qty
		FROM order_items WHERE order_id = ANY($1) ORDER BY name`, ids)
	if err != nil {
		return err
	}
	var orderID string
	var l domain.Line
	_, err = pgx.ForEachRow(rows, []any{&orderID, &l.ProductID, &l.Name, &l.Unit, &l.Emoji, &l.UnitPricePaise, &l.Qty, &l.PickedQty}, func() error {
		o := byID[orderID]
		o.Items = append(o.Items, l)
		return nil
	})
	return err
}

func (s *Store) loadDetails(ctx context.Context, q DBTX, o *domain.Order) error {
	if err := s.loadItems(ctx, q, o); err != nil {
		return err
	}
	rows, err := q.Query(ctx, `
		SELECT from_status, to_status, reason, at FROM order_status_history WHERE order_id = $1 ORDER BY id`, o.ID)
	if err != nil {
		return err
	}
	o.History, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.HistoryEntry, error) {
		var h domain.HistoryEntry
		err := r.Scan(&h.From, &h.To, &h.Reason, &h.At)
		return h, err
	})
	if err != nil {
		return err
	}
	rows, err = q.Query(ctx, `
		SELECT product_id, qty, kind, note, refund_paise, created_at FROM order_issues WHERE order_id = $1 ORDER BY id`, o.ID)
	if err != nil {
		return err
	}
	o.Issues, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Issue, error) {
		var is domain.Issue
		err := r.Scan(&is.ProductID, &is.Qty, &is.Kind, &is.Note, &is.RefundPaise, &is.At)
		return is, err
	})
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// LockUser makes a user's orders go through one at a time until tx ends, so
// two placed at once cannot both count as the first.
func (s *Store) LockUser(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, userID)
	return err
}

// CountLiveOrders counts a user's orders that went through or are going
// through (not cancelled or failed). Zero means the next order is their first.
func (s *Store) CountLiveOrders(ctx context.Context, q DBTX, userID string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `
		SELECT count(*) FROM orders WHERE user_id = $1 AND status NOT IN ('CANCELLED', 'PAYMENT_FAILED')`, userID).Scan(&n)
	return n, err
}

// ErrNotRatable is returned when the order is not delivered or already rated.
var ErrNotRatable = errors.New("only a delivered order can be rated, once")

// Rate records the customer's rating of a delivered order.
func (s *Store) Rate(ctx context.Context, orderID, userID string, r domain.Rating) error {
	tag, err := s.DB.Exec(ctx, `
		UPDATE orders SET rating = $3, rider_rating = $4, rating_comment = $5, rated_at = now()
		WHERE id = $1 AND user_id = $2 AND status = 'DELIVERED' AND rated_at IS NULL`,
		orderID, userID, r.Stars, r.RiderStars, r.Comment)
	if postgres.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var owner string
	if err := s.DB.QueryRow(ctx, `SELECT user_id FROM orders WHERE id = $1`, orderID).Scan(&owner); errors.Is(err, pgx.ErrNoRows) || owner != userID {
		return ErrNotFound
	}
	return ErrNotRatable
}

// DeliveredAt returns when the order was delivered (zero if it was not).
func (s *Store) DeliveredAt(ctx context.Context, q DBTX, orderID string) (time.Time, error) {
	var at time.Time
	err := q.QueryRow(ctx, `
		SELECT at FROM order_status_history WHERE order_id = $1 AND to_status = 'DELIVERED' ORDER BY id LIMIT 1`, orderID).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return at, err
}

// AddIssue stores one reported problem. It returns false if that product
// was already reported for this order.
func (s *Store) AddIssue(ctx context.Context, tx pgx.Tx, orderID string, is domain.Issue) (bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO order_issues (order_id, product_id, qty, kind, note, refund_paise) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (order_id, product_id) DO NOTHING`, orderID, is.ProductID, is.Qty, is.Kind, is.Note, is.RefundPaise)
	return tag.RowsAffected() == 1, err
}

// ListForUser returns a user's orders, newest first (no history).
func (s *Store) ListForUser(ctx context.Context, userID string, limit int) ([]domain.Order, error) {
	return s.list(ctx, `WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2`, userID, limit)
}

// ListOps returns orders for operators, optionally filtered.
func (s *Store) ListOps(ctx context.Context, status, storeID string, limit int) ([]domain.Order, error) {
	return s.list(ctx, `WHERE ($1 = '' OR status = $1) AND ($2 = '' OR store_id = $2) ORDER BY updated_at DESC LIMIT $3`,
		status, storeID, limit)
}

func (s *Store) list(ctx context.Context, where string, args ...any) ([]domain.Order, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+orderCols+` FROM orders `+where, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Order, error) { return scanOrder(r) })
	if err != nil {
		return nil, err
	}
	orders := make([]*domain.Order, len(list))
	for i := range list {
		orders[i] = &list[i]
	}
	return list, s.loadItems(ctx, s.DB, orders...)
}

// Stats counts orders by status.
func (s *Store) Stats(ctx context.Context) (map[domain.Status]int, error) {
	rows, err := s.DB.Query(ctx, `SELECT status, count(*) FROM orders GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.Status]int{}
	for _, st := range domain.AllStatuses {
		out[st] = 0
	}
	for rows.Next() {
		var st domain.Status
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// Transition moves a locked order to a new status: validates the move,
// updates the row, appends history and publishes OrderStatusChanged (plus
// OrderCancelled when the order ends without delivery), all in tx.
func (s *Store) Transition(ctx context.Context, tx pgx.Tx, o *domain.Order, to domain.Status, reason string) error {
	if err := domain.CheckTransition(o.Status, to); err != nil {
		return err
	}
	from := o.Status
	ending := to.IsTerminal() && to != domain.Delivered
	tag, err := tx.Exec(ctx, `
		UPDATE orders SET status = $2, updated_at = now(), version = version + 1,
		       cancel_reason = CASE WHEN $3 THEN $4 ELSE cancel_reason END
		WHERE id = $1 AND status = $5`, o.ID, to, ending, reason, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("transition %s: order changed underneath us", o.ID)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO order_status_history (order_id, from_status, to_status, reason) VALUES ($1, $2, $3, $4)`,
		o.ID, from, to, reason); err != nil {
		return err
	}
	o.Status = to
	if ending {
		o.CancelReason = &reason
	}
	if err := Emit(ctx, tx, o.ID, "OrderStatusChanged", domain.OrderStatusChanged{
		OrderID: o.ID, UserID: o.UserID, StoreID: o.Store.ID, From: &from, To: to, Reason: reason,
	}); err != nil {
		return err
	}
	if ending {
		return Emit(ctx, tx, o.ID, "OrderCancelled", domain.OrderCancelled{
			OrderID: o.ID, UserID: o.UserID, StoreID: o.Store.ID, Reason: reason, PreviousStatus: from, FinalStatus: to,
		})
	}
	return nil
}

// SetPaymentIntent records the intent and when payment times out.
func (s *Store) SetPaymentIntent(ctx context.Context, tx pgx.Tx, o *domain.Order, intentID string, dueAt time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET payment_intent_id = $2, payment_due_at = $3 WHERE id = $1`, o.ID, intentID, dueAt)
	o.PaymentIntentID, o.PaymentDueAt = &intentID, &dueAt
	return err
}

// SetRider records the assigned rider and the delivery code for the customer.
func (s *Store) SetRider(ctx context.Context, tx pgx.Tx, o *domain.Order, r domain.Rider, deliveryCode string) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET rider_id = $2, rider_name = $3, rider_phone = $4, delivery_code = NULLIF($5, '') WHERE id = $1`,
		o.ID, r.ID, r.Name, r.Phone, deliveryCode)
	o.Rider = &r
	return err
}

// AddRefundRequest records money the saga has asked payment to refund.
func (s *Store) AddRefundRequest(ctx context.Context, tx pgx.Tx, o *domain.Order, amount int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET refund_requested_paise = refund_requested_paise + $2 WHERE id = $1`, o.ID, amount)
	o.RefundRequestedPaise += amount
	return err
}

// SetRefunded records payment's confirmed refund total (monotonic).
func (s *Store) SetRefunded(ctx context.Context, tx pgx.Tx, o *domain.Order, total int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET refunded_paise = GREATEST(refunded_paise, $2), updated_at = now() WHERE id = $1`, o.ID, total)
	return err
}

// SetPicked stores picked quantities per product.
func (s *Store) SetPicked(ctx context.Context, tx pgx.Tx, orderID string, picked map[string]int) error {
	for id, n := range picked {
		if _, err := tx.Exec(ctx, `
			UPDATE order_items SET picked_qty = LEAST(GREATEST($3, 0), qty) WHERE order_id = $1 AND product_id = $2`,
			orderID, id, n); err != nil {
			return err
		}
	}
	return nil
}

// Task is a pending saga step.
type Task struct {
	ID           int64
	OrderID      string
	Kind         string
	DedupeKey    string
	Payload      json.RawMessage
	Attempts     int
	TraceHeaders map[string]string
}

// Enqueue adds a saga task in tx. Duplicates (same order, kind and dedupe
// key) are ignored; inserted reports whether this call created the task.
func (s *Store) Enqueue(ctx context.Context, tx pgx.Tx, orderID, kind, dedupe string, payload any) (inserted bool, err error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	headers, _ := json.Marshal(carrier)
	tag, err := tx.Exec(ctx, `
		INSERT INTO saga_tasks (order_id, kind, dedupe_key, payload, trace_headers) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (order_id, kind, dedupe_key) DO NOTHING`, orderID, kind, dedupe, body, headers)
	if err != nil {
		return false, fmt.Errorf("enqueue %s: %w", kind, err)
	}
	return tag.RowsAffected() == 1, nil
}

// ClaimTasks leases up to limit due tasks. A lease (not a held transaction)
// keeps the task reserved while its RPC runs; if the runner dies the lease
// expires and another worker picks it up.
func (s *Store) ClaimTasks(ctx context.Context, limit int, lease time.Duration) ([]Task, error) {
	rows, err := s.DB.Query(ctx, `
		UPDATE saga_tasks SET locked_until = now() + make_interval(secs => $2), attempts = attempts + 1, updated_at = now()
		WHERE id IN (
			SELECT id FROM saga_tasks
			WHERE status = 'pending' AND next_attempt_at <= now() AND (locked_until IS NULL OR locked_until < now())
			ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, order_id, kind, dedupe_key, payload, attempts, trace_headers`, limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Task, error) {
		var t Task
		err := r.Scan(&t.ID, &t.OrderID, &t.Kind, &t.DedupeKey, &t.Payload, &t.Attempts, &t.TraceHeaders)
		return t, err
	})
}

// CompleteTask marks a task done (in the same tx as its effects).
func (s *Store) CompleteTask(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE saga_tasks SET status = 'done', locked_until = NULL, last_error = NULL, updated_at = now() WHERE id = $1`, id)
	return err
}

// RetryTask schedules another attempt after delay.
func (s *Store) RetryTask(ctx context.Context, id int64, delay time.Duration, cause string) error {
	_, err := s.DB.Exec(ctx, `
		UPDATE saga_tasks SET locked_until = NULL, next_attempt_at = now() + make_interval(secs => $2),
		       last_error = $3, updated_at = now()
		WHERE id = $1`, id, delay.Seconds(), postgres.Text(cause, 500))
	return err
}

// DueForPaymentTimeout lists PAYMENT_PENDING orders past their deadline.
func (s *Store) DueForPaymentTimeout(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id FROM orders WHERE status = 'PAYMENT_PENDING' AND payment_due_at < now()
		ORDER BY payment_due_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// StuckTask is a saga step that keeps failing or waiting.
type StuckTask struct {
	ID          int64     `json:"id"`
	OrderID     string    `json:"order_id"`
	Kind        string    `json:"kind"`
	Attempts    int       `json:"attempts"`
	LastError   *string   `json:"last_error"`
	NextAttempt time.Time `json:"next_attempt_at"`
	CreatedAt   time.Time `json:"created_at"`
	OrderStatus string    `json:"order_status"`
	TraceID     *string   `json:"trace_id"`
}

// StuckTasks lists pending tasks that have failed at least minAttempts times
// or have waited longer than olderThan.
func (s *Store) StuckTasks(ctx context.Context, minAttempts int, olderThan time.Duration, limit int) ([]StuckTask, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT t.id, t.order_id, t.kind, t.attempts, t.last_error, t.next_attempt_at, t.created_at, o.status, o.trace_id
		FROM saga_tasks t JOIN orders o ON o.id = t.order_id
		WHERE t.status = 'pending' AND (t.attempts >= $1 OR t.created_at < now() - make_interval(secs => $2))
		ORDER BY t.created_at LIMIT $3`, minAttempts, olderThan.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StuckTask, error) {
		var t StuckTask
		err := r.Scan(&t.ID, &t.OrderID, &t.Kind, &t.Attempts, &t.LastError, &t.NextAttempt, &t.CreatedAt, &t.OrderStatus, &t.TraceID)
		return t, err
	})
}

// PendingTasks counts pending saga tasks (metrics).
func (s *Store) PendingTasks(ctx context.Context) (int64, error) {
	var n int64
	err := s.DB.QueryRow(ctx, `SELECT count(*) FROM saga_tasks WHERE status = 'pending'`).Scan(&n)
	return n, err
}
