// Package saga is the checkout orchestrator.
//
// The order row's status is the saga state. A step that needs another
// service is written to saga_tasks in the same transaction as the state
// change that requires it. The Runner then executes each task (a gRPC call),
// and applies the outcome in a new transaction under the order's row lock.
// If the order moved on in the meantime (the user cancelled, a hold
// expired), the outcome handler compensates instead of advancing. Events
// from other services (payment, inventory, fulfilment) drive the remaining
// transitions; see events.go.
package saga

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	paymentv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/payment/v1"
	"github.com/itsnjstyle27/squirtle/pkg/backoff"
	"github.com/itsnjstyle27/squirtle/services/order/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/order/internal/store"
)

// Task kinds.
const (
	TaskReserveStock = "reserve_stock"
	TaskCreateIntent = "create_payment_intent"
	TaskCancelIntent = "cancel_payment_intent"
	TaskConfirmHold  = "confirm_hold"
	TaskCommitHold   = "commit_hold"
	TaskReleaseHold  = "release_hold"
	TaskRefund       = "refund"
)

// PaymentPort is what the saga needs from payment (implemented by
// clients.Payment, behind a circuit breaker).
type PaymentPort interface {
	CreateIntent(ctx context.Context, orderID, userID string, amount int64) (string, error)
	CancelIntent(ctx context.Context, orderID, reason string) (paymentv1.CancelOutcome, error)
	Refund(ctx context.Context, orderID, refundID string, amount int64, reason string) error
}

// Saga runs tasks and applies events.
type Saga struct {
	Store          *store.Store
	Inventory      inventoryv1.InventoryServiceClient
	Payment        PaymentPort
	Log            *slog.Logger
	PaymentTimeout time.Duration
	Workers        int

	wake     chan struct{}
	outcomes metric.Int64Counter
}

// Init prepares channels and metrics. Call once before Run.
func (s *Saga) Init() error {
	if s.Workers <= 0 {
		s.Workers = 8
	}
	s.wake = make(chan struct{}, 1)
	var err error
	s.outcomes, err = otel.Meter("order").Int64Counter("saga.tasks",
		metric.WithDescription("Saga task executions by kind and result"), metric.WithUnit("{task}"))
	return err
}

// Notify wakes the runner right away (new tasks were committed).
func (s *Saga) Notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

type payload struct {
	Reason   string         `json:"reason,omitempty"`
	RefundID string         `json:"refund_id,omitempty"`
	Amount   int64          `json:"amount_paise,omitempty"`
	Picked   map[string]int `json:"picked,omitempty"`
}

// Run claims and executes due tasks until ctx is cancelled.
func (s *Saga) Run(ctx context.Context) error {
	sem := make(chan struct{}, s.Workers)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		free := cap(sem) - len(sem)
		var tasks []store.Task
		if free > 0 {
			var err error
			tasks, err = s.Store.ClaimTasks(ctx, free, 30*time.Second)
			if err != nil && ctx.Err() == nil {
				s.Log.WarnContext(ctx, "claim saga tasks failed", slog.Any("error", err))
			}
		}
		for _, t := range tasks {
			sem <- struct{}{}
			go func() {
				defer func() { <-sem }()
				s.execute(ctx, t)
			}()
		}
		if len(tasks) == free && free > 0 {
			continue // more may be due
		}
		select {
		case <-ctx.Done():
			for range cap(sem) { // let in-flight tasks finish
				sem <- struct{}{}
			}
			return nil
		case <-s.wake:
		case <-tick.C:
		}
	}
}

// outcome is what a task's RPC returned, before it is applied.
type outcome struct {
	skipped   bool
	reserved  bool
	intentID  string
	cancel    paymentv1.CancelOutcome
	confirmed bool
}

func (s *Saga) execute(ctx context.Context, t store.Task) {
	ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(t.TraceHeaders))
	ctx, span := otel.Tracer("order/saga").Start(ctx, "saga "+t.Kind)
	defer span.End()
	span.SetAttributes(attribute.String("order.id", t.OrderID), attribute.Int("saga.attempt", t.Attempts))
	log := s.Log.With(slog.String("order_id", t.OrderID), slog.String("task", t.Kind), slog.Int("attempt", t.Attempts))

	var p payload
	_ = json.Unmarshal(t.Payload, &p)

	out, err := s.perform(ctx, t, p)
	if err == nil {
		err = pgx.BeginFunc(ctx, s.Store.DB, func(tx pgx.Tx) error {
			o, err := s.Store.Lock(ctx, tx, t.OrderID)
			if err != nil {
				return err
			}
			if err := s.apply(ctx, tx, &o, t, p, out); err != nil {
				return err
			}
			return s.Store.CompleteTask(ctx, tx, t.ID)
		})
	}
	if err != nil {
		delay := backoff.Jittered(t.Attempts, 500*time.Millisecond, 30*time.Second)
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		level := slog.LevelWarn
		if t.Attempts >= 5 {
			level = slog.LevelError
		}
		log.Log(ctx, level, "saga task failed, will retry", slog.Any("error", err), slog.Duration("retry_in", delay))
		if rerr := s.Store.RetryTask(context.WithoutCancel(ctx), t.ID, delay, err.Error()); rerr != nil {
			log.ErrorContext(ctx, "could not reschedule task", slog.Any("error", rerr))
		}
		s.count(ctx, t.Kind, "retry")
		return
	}
	result := "done"
	if out.skipped {
		result = "skipped"
	}
	s.count(ctx, t.Kind, result)
	log.DebugContext(ctx, "saga task "+result)
	s.Notify()
}

func (s *Saga) count(ctx context.Context, kind, result string) {
	s.outcomes.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind), attribute.String("result", result)))
}

// perform makes the remote call. It reads the order without a lock only to
// skip work that is no longer needed; the authoritative check happens again
// under the lock in apply.
func (s *Saga) perform(ctx context.Context, t store.Task, p payload) (outcome, error) {
	o, err := s.Store.Get(ctx, s.Store.DB, t.OrderID)
	if err != nil {
		return outcome{}, err
	}
	switch t.Kind {
	case TaskReserveStock:
		if o.Status != domain.Created {
			return outcome{skipped: true}, nil
		}
		req := &inventoryv1.ReserveStockRequest{OrderId: o.ID, StoreId: o.Store.ID}
		for _, l := range o.Items {
			req.Items = append(req.Items, &inventoryv1.LineItem{ProductId: l.ProductID, Qty: int32(l.Qty)}) //nolint:gosec // qty <= 20
		}
		resp, err := s.Inventory.ReserveStock(ctx, req)
		if err != nil {
			return outcome{}, err
		}
		return outcome{reserved: resp.GetStatus() == inventoryv1.ReserveStatus_RESERVE_STATUS_RESERVED}, nil

	case TaskCreateIntent:
		if o.Status != domain.StockReserved {
			return outcome{skipped: true}, nil
		}
		id, err := s.Payment.CreateIntent(ctx, o.ID, o.UserID, o.TotalPaise)
		return outcome{intentID: id}, err

	case TaskCancelIntent:
		res, err := s.Payment.CancelIntent(ctx, o.ID, p.Reason)
		return outcome{cancel: res}, err

	case TaskConfirmHold:
		if !readyForStore(&o) {
			return outcome{skipped: true}, nil
		}
		_, err := s.Inventory.ConfirmHold(ctx, &inventoryv1.ConfirmHoldRequest{OrderId: o.ID})
		switch status.Code(err) {
		case codes.OK:
			return outcome{confirmed: true}, nil
		case codes.FailedPrecondition, codes.NotFound:
			return outcome{confirmed: false}, nil // the hold is gone
		default:
			return outcome{}, err
		}

	case TaskCommitHold:
		req := &inventoryv1.CommitHoldRequest{OrderId: o.ID}
		for id, n := range p.Picked {
			req.Picked = append(req.Picked, &inventoryv1.LineItem{ProductId: id, Qty: int32(n)}) //nolint:gosec // qty <= 20
		}
		_, err := s.Inventory.CommitHold(ctx, req)
		if c := status.Code(err); c == codes.FailedPrecondition || c == codes.NotFound {
			s.Log.WarnContext(ctx, "commit skipped: hold not active", slog.String("order_id", o.ID))
			return outcome{}, nil
		}
		return outcome{}, err

	case TaskReleaseHold:
		_, err := s.Inventory.ReleaseHold(ctx, &inventoryv1.ReleaseHoldRequest{OrderId: o.ID, Reason: p.Reason})
		return outcome{}, err

	case TaskRefund:
		err := s.Payment.Refund(ctx, o.ID, p.RefundID, p.Amount, p.Reason)
		if c := status.Code(err); c == codes.FailedPrecondition || c == codes.NotFound {
			s.Log.WarnContext(ctx, "refund not applicable", slog.String("order_id", o.ID), slog.Any("error", err))
			return outcome{}, nil
		}
		return outcome{}, err
	}
	return outcome{}, fmt.Errorf("unknown task kind %q", t.Kind)
}

// apply records a task's outcome on the locked order.
func (s *Saga) apply(ctx context.Context, tx pgx.Tx, o *domain.Order, t store.Task, p payload, out outcome) error {
	if out.skipped {
		return nil
	}
	switch t.Kind {
	case TaskReserveStock:
		switch {
		case o.Status != domain.Created:
			// Cancelled while we were reserving: give the stock back.
			if out.reserved {
				return s.enqueue(ctx, tx, o, TaskReleaseHold, "", payload{Reason: "order_closed"})
			}
			return nil
		case out.reserved:
			if err := s.Store.Transition(ctx, tx, o, domain.StockReserved, domain.ReasonStockReserved); err != nil {
				return err
			}
			if o.COD() {
				// Cash on delivery: nothing to pay now, hand the order to the store.
				return s.enqueue(ctx, tx, o, TaskConfirmHold, "", payload{})
			}
			return s.enqueue(ctx, tx, o, TaskCreateIntent, "", payload{})
		default:
			return s.Store.Transition(ctx, tx, o, domain.Cancelled, domain.ReasonOutOfStock)
		}

	case TaskCreateIntent:
		if o.Status != domain.StockReserved {
			// The order failed or was cancelled meanwhile; void the intent.
			return s.enqueue(ctx, tx, o, TaskCancelIntent, "order_closed", payload{Reason: "order_closed"})
		}
		if err := s.Store.SetPaymentIntent(ctx, tx, o, out.intentID, time.Now().Add(s.PaymentTimeout)); err != nil {
			return err
		}
		return s.Store.Transition(ctx, tx, o, domain.PaymentPending, domain.ReasonIntentCreated)

	case TaskCancelIntent:
		paid := out.cancel == paymentv1.CancelOutcome_CANCEL_OUTCOME_ALREADY_SUCCEEDED
		switch {
		case o.Status == domain.PaymentPending && !paid:
			if err := s.Store.Transition(ctx, tx, o, domain.PaymentFailed, p.Reason); err != nil {
				return err
			}
			return s.enqueue(ctx, tx, o, TaskReleaseHold, "", payload{Reason: p.Reason})
		case o.Status.IsTerminal() && o.Status != domain.Delivered && paid:
			// The customer paid an order we had already given up on.
			return s.refundRemaining(ctx, tx, o, domain.ReasonLatePayment)
		}
		return nil // paid while still pending: PaymentSucceeded will move it on

	case TaskConfirmHold:
		if !readyForStore(o) {
			return nil
		}
		if !out.confirmed {
			if err := s.Store.Transition(ctx, tx, o, domain.Cancelled, domain.ReasonHoldExpired); err != nil {
				return err
			}
			return s.refundRemaining(ctx, tx, o, domain.ReasonHoldExpired)
		}
		if err := s.Store.Transition(ctx, tx, o, domain.Picking, domain.ReasonHandedToStore); err != nil {
			return err
		}
		return s.emitConfirmed(ctx, tx, o)
	}
	return nil // commit, release and refund need nothing more
}

func (s *Saga) emitConfirmed(ctx context.Context, tx pgx.Tx, o *domain.Order) error {
	items := make([]domain.ConfirmedLine, len(o.Items))
	for i, l := range o.Items {
		items[i] = domain.ConfirmedLine{ProductID: l.ProductID, Name: l.Name, Unit: l.Unit, Emoji: l.Emoji, Qty: l.Qty, UnitPricePaise: l.UnitPricePaise}
	}
	instr := o.Instructions
	if instr == nil {
		instr = []string{}
	}
	return store.Emit(ctx, tx, o.ID, "OrderConfirmed", domain.OrderConfirmed{
		OrderID: o.ID, UserID: o.UserID, StoreID: o.Store.ID, Store: o.Store, CustomerName: o.CustomerName,
		Address: o.Address, Items: items, ETAMinutes: o.ETAMinutes,
		PlacedAt: o.CreatedAt, PaymentMethod: o.PaymentMethod, TotalPaise: o.TotalPaise, TipPaise: o.TipPaise,
		Instructions: instr, DeliveryNote: o.DeliveryNote,
	})
}

func (s *Saga) enqueue(ctx context.Context, tx pgx.Tx, o *domain.Order, kind, dedupe string, p payload) error {
	_, err := s.Store.Enqueue(ctx, tx, o.ID, kind, dedupe, p)
	return err
}

// readyForStore reports whether an order may be handed to the store: paid
// online, or cash on delivery with its stock reserved.
func readyForStore(o *domain.Order) bool {
	return o.Status == domain.Paid || (o.COD() && o.Status == domain.StockReserved)
}

// refund asks payment to return amount (capped at what is still
// refundable). dedupe makes it exactly-once per purpose: "full", "stockout".
func (s *Saga) refund(ctx context.Context, tx pgx.Tx, o *domain.Order, dedupe string, amount int64, reason string) error {
	amount = min(amount, o.RefundableRemaining())
	if amount <= 0 {
		return nil
	}
	if o.COD() {
		// No money was taken: the rider simply collects less.
		return s.Store.AddRefundRequest(ctx, tx, o, amount)
	}
	inserted, err := s.Store.Enqueue(ctx, tx, o.ID, TaskRefund, dedupe, payload{
		RefundID: o.ID + ":" + dedupe, Amount: amount, Reason: reason,
	})
	if err != nil || !inserted {
		return err
	}
	return s.Store.AddRefundRequest(ctx, tx, o, amount)
}

func (s *Saga) refundRemaining(ctx context.Context, tx pgx.Tx, o *domain.Order, reason string) error {
	return s.refund(ctx, tx, o, "full", o.RefundableRemaining(), reason)
}

// ErrNotCancellable is returned when the order is past the point of no return.
var ErrNotCancellable = errors.New("order can no longer be cancelled")

// Reasons a problem report is refused.
var (
	ErrIssueNotDelivered = errors.New("problems can be reported once the order is delivered")
	ErrIssueWindow       = errors.New("problems must be reported within 48 hours of delivery")
	ErrIssueCOD          = errors.New("cash orders cannot be refunded online; please contact support")
	ErrIssueDuplicate    = errors.New("this item was already reported")
	ErrIssueInvalid      = errors.New("pick an item from this order and a quantity you received")
	ErrIssueNote         = fmt.Errorf("a note can have at most %d characters", domain.MaxIssueNote)
)

// IssueItem is one product in a problem report.
type IssueItem struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
}

// ReportIssue records problems with a delivered order and refunds each
// affected item to the original payment, through the same refund task as
// every other refund (idempotent per product: "<order>:issue-<product>").
func (s *Saga) ReportIssue(ctx context.Context, orderID, userID, kind, note string, items []IssueItem) error {
	if _, ok := domain.IssueKinds[kind]; !ok || len(items) == 0 {
		return ErrIssueInvalid
	}
	if utf8.RuneCountInString(note) > domain.MaxIssueNote {
		return ErrIssueNote
	}
	err := pgx.BeginFunc(ctx, s.Store.DB, func(tx pgx.Tx) error {
		o, err := s.Store.Lock(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o.UserID != userID {
			return store.ErrNotFound
		}
		if o.Status != domain.Delivered {
			return ErrIssueNotDelivered
		}
		if o.COD() {
			return ErrIssueCOD
		}
		at, err := s.Store.DeliveredAt(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if time.Since(at) > domain.IssueWindow {
			return ErrIssueWindow
		}
		for _, it := range items {
			var line *domain.Line
			for i := range o.Items {
				if o.Items[i].ProductID == it.ProductID {
					line = &o.Items[i]
				}
			}
			received := 0
			if line != nil {
				received = line.Qty
				if line.PickedQty != nil {
					received = *line.PickedQty
				}
			}
			if line == nil || it.Qty < 1 || it.Qty > received {
				return ErrIssueInvalid
			}
			amount := min(int64(it.Qty)*line.UnitPricePaise, o.RefundableRemaining())
			added, err := s.Store.AddIssue(ctx, tx, o.ID, domain.Issue{ProductID: it.ProductID, Qty: it.Qty, Kind: kind, Note: note, RefundPaise: amount})
			if err != nil {
				return err
			}
			if !added {
				return ErrIssueDuplicate
			}
			if err := s.refund(ctx, tx, &o, "issue-"+it.ProductID, amount, domain.ReasonIssueReported); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.Notify()
	}
	return err
}

// Cancel handles a customer's cancellation: close the order now, then queue
// the compensations its current state needs.
func (s *Saga) Cancel(ctx context.Context, orderID, userID string) error {
	err := pgx.BeginFunc(ctx, s.Store.DB, func(tx pgx.Tx) error {
		o, err := s.Store.Lock(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o.UserID != userID {
			return store.ErrNotFound
		}
		if !o.Status.UserCancellable() {
			return ErrNotCancellable
		}
		prev := o.Status
		if err := s.Store.Transition(ctx, tx, &o, domain.Cancelled, domain.ReasonUserCancelled); err != nil {
			return err
		}
		if prev == domain.PaymentPending {
			if err := s.enqueue(ctx, tx, &o, TaskCancelIntent, domain.ReasonUserCancelled, payload{Reason: domain.ReasonUserCancelled}); err != nil {
				return err
			}
		}
		if prev.HasActiveHold() {
			if err := s.enqueue(ctx, tx, &o, TaskReleaseHold, "", payload{Reason: domain.ReasonUserCancelled}); err != nil {
				return err
			}
		}
		if prev.IsPaid() {
			return s.refundRemaining(ctx, tx, &o, domain.ReasonUserCancelled)
		}
		return nil
	})
	if err == nil {
		s.Notify()
	}
	return err
}

// RunWatchdog cancels payment for orders stuck in PAYMENT_PENDING past their
// deadline (the customer walked away, or the webhook never came).
func (s *Saga) RunWatchdog(ctx context.Context) error {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		ids, err := s.Store.DueForPaymentTimeout(ctx, 100)
		if err != nil {
			if ctx.Err() == nil {
				s.Log.WarnContext(ctx, "payment watchdog query failed", slog.Any("error", err))
			}
			continue
		}
		for _, id := range ids {
			err := pgx.BeginFunc(ctx, s.Store.DB, func(tx pgx.Tx) error {
				o, err := s.Store.Lock(ctx, tx, id)
				if err != nil || o.Status != domain.PaymentPending {
					return err
				}
				return s.enqueue(ctx, tx, &o, TaskCancelIntent, domain.ReasonPaymentTimeout, payload{Reason: domain.ReasonPaymentTimeout})
			})
			if err != nil {
				s.Log.WarnContext(ctx, "payment timeout enqueue failed", slog.String("order_id", id), slog.Any("error", err))
			}
		}
		if len(ids) > 0 {
			s.Notify()
		}
	}
}
