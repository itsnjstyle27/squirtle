//go:build integration

package saga

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	paymentv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/payment/v1"
	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/testkit"
	"github.com/itsnjstyle27/squirtle/services/order/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/order/internal/store"
	"github.com/itsnjstyle27/squirtle/services/order/migrations"
)

var pg *testkit.Postgres

func TestMain(m *testing.M) {
	var err error
	if pg, err = testkit.StartPostgres(context.Background()); err != nil {
		log.Fatal(err)
	}
	code := m.Run()
	pg.Terminate()
	os.Exit(code)
}

// fakeInventory scripts inventory's answers and records calls.
type fakeInventory struct {
	inventoryv1.InventoryServiceClient
	mu           sync.Mutex
	insufficient bool
	holdGone     bool
	calls        []string
}

func (f *fakeInventory) record(c string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeInventory) called(c string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, x := range f.calls {
		if x == c {
			n++
		}
	}
	return n
}

func (f *fakeInventory) ReserveStock(context.Context, *inventoryv1.ReserveStockRequest, ...grpc.CallOption) (*inventoryv1.ReserveStockResponse, error) {
	f.record("reserve")
	if f.insufficient {
		return &inventoryv1.ReserveStockResponse{Status: inventoryv1.ReserveStatus_RESERVE_STATUS_INSUFFICIENT}, nil
	}
	return &inventoryv1.ReserveStockResponse{Status: inventoryv1.ReserveStatus_RESERVE_STATUS_RESERVED, ReservationId: "r1"}, nil
}

func (f *fakeInventory) ConfirmHold(context.Context, *inventoryv1.ConfirmHoldRequest, ...grpc.CallOption) (*inventoryv1.ConfirmHoldResponse, error) {
	f.record("confirm")
	if f.holdGone {
		return nil, status.Error(codes.FailedPrecondition, "released")
	}
	return &inventoryv1.ConfirmHoldResponse{}, nil
}

func (f *fakeInventory) CommitHold(context.Context, *inventoryv1.CommitHoldRequest, ...grpc.CallOption) (*inventoryv1.CommitHoldResponse, error) {
	f.record("commit")
	return &inventoryv1.CommitHoldResponse{}, nil
}

func (f *fakeInventory) ReleaseHold(context.Context, *inventoryv1.ReleaseHoldRequest, ...grpc.CallOption) (*inventoryv1.ReleaseHoldResponse, error) {
	f.record("release")
	return &inventoryv1.ReleaseHoldResponse{Released: true}, nil
}

// fakePayment scripts payment's answers.
type fakePayment struct {
	mu        sync.Mutex
	cancelOut paymentv1.CancelOutcome
	refunds   map[string]int64
	cancels   int
	down      bool
}

func (f *fakePayment) CreateIntent(context.Context, string, string, int64) (string, error) {
	if f.down {
		return "", status.Error(codes.Unavailable, "payment down")
	}
	return uuid.NewString(), nil
}

func (f *fakePayment) CancelIntent(context.Context, string, string) (paymentv1.CancelOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels++
	if f.cancelOut == 0 {
		return paymentv1.CancelOutcome_CANCEL_OUTCOME_CANCELLED, nil
	}
	return f.cancelOut, nil
}

func (f *fakePayment) Refund(_ context.Context, _, refundID string, amount int64, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refunds == nil {
		f.refunds = map[string]int64{}
	}
	f.refunds[refundID] = amount
	return nil
}

func (f *fakePayment) refunded() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for _, v := range f.refunds {
		n += v
	}
	return n
}

type env struct {
	saga *Saga
	pool *pgxpool.Pool
	inv  *fakeInventory
	pay  *fakePayment
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool, dsn := pg.NewDatabase(t)
	if _, err := migrate.Up(dsn, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, inv: &fakeInventory{}, pay: &fakePayment{}}
	e.saga = &Saga{
		Store: &store.Store{DB: pool}, Inventory: e.inv, Payment: e.pay,
		Log: slog.New(slog.DiscardHandler), PaymentTimeout: time.Minute,
	}
	if err := e.saga.Init(); err != nil {
		t.Fatal(err)
	}
	return e
}

// place inserts an online-paid order (total ₹300 = 2 x ₹100 + 1 x ₹100) and its first task.
func (e *env) place(t *testing.T) string {
	t.Helper()
	return e.placeWith(t, domain.PayOnline)
}

func (e *env) placeWith(t *testing.T, method domain.PaymentMethod) string {
	t.Helper()
	ctx := context.Background()
	o := domain.Order{
		ID: uuid.NewString(), UserID: uuid.NewString(), Store: domain.StoreRef{ID: "blr-hsr", Name: "HSR"},
		Address: domain.Address{Label: "Home", Line: "x"}, Status: domain.Created,
		Items: []domain.Line{
			{ProductID: "a", Name: "A", UnitPricePaise: 10000, Qty: 2},
			{ProductID: "b", Name: "B", UnitPricePaise: 10000, Qty: 1},
		},
		SubtotalPaise: 30000, TotalPaise: 30000, PaymentMethod: method,
	}
	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		if _, err := e.saga.Store.Insert(ctx, tx, &o, ""); err != nil {
			return err
		}
		_, err := e.saga.Store.Enqueue(ctx, tx, o.ID, TaskReserveStock, "", map[string]any{})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return o.ID
}

// drain runs every due task until none are left.
func (e *env) drain(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for range 50 {
		tasks, err := e.saga.Store.ClaimTasks(ctx, 20, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if len(tasks) == 0 {
			return
		}
		for _, task := range tasks {
			e.saga.execute(ctx, task)
		}
	}
	t.Fatal("tasks never settled")
}

func (e *env) event(t *testing.T, orderID, eventType string, payload map[string]any) events.Envelope {
	t.Helper()
	if payload == nil {
		payload = map[string]any{}
	}
	payload["order_id"] = orderID
	env, err := events.New(context.Background(), eventType, 1, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.saga.HandleEvent(context.Background(), kafka.Message{Envelope: env}); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	return env
}

func (e *env) status(t *testing.T, id string) domain.Status {
	t.Helper()
	o, err := e.saga.Store.Get(context.Background(), e.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return o.Status
}

func (e *env) outbox(t *testing.T, eventType string) int {
	t.Helper()
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE event_type = $1`, eventType).Scan(&n)
	return n
}

func expect(t *testing.T, got, want domain.Status) {
	t.Helper()
	if got != want {
		t.Fatalf("status = %s, want %s", got, want)
	}
}

func (e *env) toPaymentPending(t *testing.T) string {
	t.Helper()
	id := e.place(t)
	e.drain(t)
	expect(t, e.status(t, id), domain.PaymentPending)
	return id
}

func TestHappyPathToDelivered(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)

	e.event(t, id, "PaymentSucceeded", nil)
	expect(t, e.status(t, id), domain.Picking)
	if e.outbox(t, "OrderConfirmed") != 1 {
		t.Fatal("paid order was not handed to the store")
	}
	e.event(t, id, "OrderPicked", map[string]any{"lines": []map[string]any{{"product_id": "a", "picked_qty": 2}, {"product_id": "b", "picked_qty": 1}}})
	e.event(t, id, "OrderPacked", map[string]any{"lines": []map[string]any{{"product_id": "a", "picked_qty": 2}, {"product_id": "b", "picked_qty": 1}}})
	expect(t, e.status(t, id), domain.Packed)
	if e.inv.called("commit") != 1 {
		t.Fatal("hold was not converted at packing")
	}
	e.event(t, id, "RiderAssigned", map[string]any{"rider": map[string]string{"id": "r1", "name": "Arjun"}})
	e.event(t, id, "DeliveryStarted", nil)
	e.event(t, id, "OrderDelivered", nil)
	expect(t, e.status(t, id), domain.Delivered)
	if e.pay.refunded() != 0 || e.outbox(t, "OrderCancelled") != 0 {
		t.Fatal("happy path must not refund or cancel")
	}
}

func TestOutOfStockCancelsWithoutPayment(t *testing.T) {
	e := newEnv(t)
	e.inv.insufficient = true
	id := e.place(t)
	e.drain(t)
	expect(t, e.status(t, id), domain.Cancelled)
	if e.outbox(t, "OrderCancelled") != 1 {
		t.Fatal("OrderCancelled not emitted")
	}
}

func TestPaymentDeclinedReleasesStock(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	e.event(t, id, "PaymentFailed", map[string]any{"reason": "card_declined"})
	expect(t, e.status(t, id), domain.PaymentFailed)
	if e.inv.called("release") != 1 {
		t.Fatal("stock not released after a declined payment")
	}
}

func TestPaymentTimeout(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	if _, err := e.pool.Exec(context.Background(), `UPDATE orders SET payment_due_at = now() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	e.watchdogOnce(t)
	expect(t, e.status(t, id), domain.PaymentFailed)
	if e.inv.called("release") != 1 || e.pay.cancels != 1 {
		t.Fatalf("release=%d cancels=%d", e.inv.called("release"), e.pay.cancels)
	}

	// The customer actually paid just before we cancelled: refund in full.
	e.event(t, id, "PaymentSucceeded", nil)
	expect(t, e.status(t, id), domain.PaymentFailed)
	if e.pay.refunded() != 30000 {
		t.Fatalf("late payment refunded %d, want 30000", e.pay.refunded())
	}
}

func TestTimeoutLosesRaceToPayment(t *testing.T) {
	e := newEnv(t)
	e.pay.cancelOut = paymentv1.CancelOutcome_CANCEL_OUTCOME_ALREADY_SUCCEEDED
	id := e.toPaymentPending(t)
	_, _ = e.pool.Exec(context.Background(), `UPDATE orders SET payment_due_at = now() - interval '1 second' WHERE id = $1`, id)
	e.watchdogOnce(t)
	expect(t, e.status(t, id), domain.PaymentPending) // money moved: wait for the event
	e.event(t, id, "PaymentSucceeded", nil)
	expect(t, e.status(t, id), domain.Picking)
	if e.pay.refunded() != 0 {
		t.Fatal("must not refund a payment that won the race")
	}
}

func TestUserCancelAfterPaymentRefundsAndReleases(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	e.event(t, id, "PaymentSucceeded", nil)
	o, _ := e.saga.Store.Get(context.Background(), e.pool, id)
	if err := e.saga.Cancel(context.Background(), id, o.UserID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	expect(t, e.status(t, id), domain.Cancelled)
	if e.pay.refunded() != 30000 || e.inv.called("release") != 1 {
		t.Fatalf("refunded=%d release=%d", e.pay.refunded(), e.inv.called("release"))
	}
	// Packing after the cancel is an illegal transition and changes nothing.
	e.event(t, id, "OrderPacked", map[string]any{"lines": []map[string]any{}})
	expect(t, e.status(t, id), domain.Cancelled)
}

func TestCancelBeforeReserveCompletes(t *testing.T) {
	e := newEnv(t)
	id := e.place(t)
	o, _ := e.saga.Store.Get(context.Background(), e.pool, id)
	if err := e.saga.Cancel(context.Background(), id, o.UserID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	expect(t, e.status(t, id), domain.Cancelled)
	if e.inv.called("reserve") != 0 {
		t.Fatal("reserve must be skipped once the order is cancelled")
	}
}

func TestHoldExpiredAfterPaymentRefunds(t *testing.T) {
	e := newEnv(t)
	e.inv.holdGone = true
	id := e.toPaymentPending(t)
	e.event(t, id, "PaymentSucceeded", nil)
	expect(t, e.status(t, id), domain.Cancelled)
	if e.pay.refunded() != 30000 {
		t.Fatalf("refunded %d, want 30000", e.pay.refunded())
	}
}

func TestHoldExpiryWhilePaymentPending(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	e.event(t, id, "StockReleased", map[string]any{"reason": "expired"})
	expect(t, e.status(t, id), domain.PaymentFailed)
	if e.pay.cancels != 1 {
		t.Fatal("payment must be cancelled before giving up on the order")
	}
}

func TestPickerStockoutRefundsMissingItems(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	e.event(t, id, "PaymentSucceeded", nil)
	e.event(t, id, "OrderPicked", map[string]any{"lines": []map[string]any{{"product_id": "a", "picked_qty": 1}, {"product_id": "b", "picked_qty": 1}}})
	expect(t, e.status(t, id), domain.Picking)
	if e.pay.refunded() != 10000 {
		t.Fatalf("refunded %d, want 10000 for one missing unit", e.pay.refunded())
	}

	e2 := newEnv(t)
	id2 := e2.toPaymentPending(t)
	e2.event(t, id2, "PaymentSucceeded", nil)
	e2.event(t, id2, "OrderPicked", map[string]any{"lines": []map[string]any{}})
	expect(t, e2.status(t, id2), domain.Cancelled)
	if e2.pay.refunded() != 30000 {
		t.Fatalf("nothing picked: refunded %d, want 30000", e2.pay.refunded())
	}
	// The shelf was empty, so the units must not go back on sale.
	if e2.inv.called("commit") != 1 || e2.inv.called("release") != 0 {
		t.Fatalf("nothing picked: commit=%d release=%d, want 1 and 0", e2.inv.called("commit"), e2.inv.called("release"))
	}
}

func TestDuplicateEventsApplyOnce(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	env := e.event(t, id, "PaymentSucceeded", nil)
	// Redeliver the exact same event (same event_id).
	if err := e.saga.HandleEvent(context.Background(), kafka.Message{Envelope: env}); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	var transitionsToPaid int
	_ = e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM order_status_history WHERE order_id = $1 AND to_status = 'PAID'`, id).Scan(&transitionsToPaid)
	if transitionsToPaid != 1 || e.inv.called("confirm") != 1 {
		t.Fatalf("duplicate applied: paid=%d confirm=%d", transitionsToPaid, e.inv.called("confirm"))
	}
}

func TestPaymentOutageRetriesThenRecovers(t *testing.T) {
	e := newEnv(t)
	e.pay.down = true
	id := e.place(t)
	e.drain(t)
	expect(t, e.status(t, id), domain.StockReserved) // waiting, task scheduled for retry
	e.pay.down = false
	if _, err := e.pool.Exec(context.Background(), `UPDATE saga_tasks SET next_attempt_at = now() WHERE status = 'pending'`); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	expect(t, e.status(t, id), domain.PaymentPending)
}

func (e *env) watchdogOnce(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	_ = e.saga.RunWatchdog(ctx) // one tick fires after 2s
	e.drain(t)
}

func (e *env) order(t *testing.T, id string) domain.Order {
	t.Helper()
	o, err := e.saga.Store.Get(context.Background(), e.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

var allPicked = map[string]any{"lines": []map[string]any{{"product_id": "a", "picked_qty": 2}, {"product_id": "b", "picked_qty": 1}}}

// deliver takes an order that is PICKING through to DELIVERED.
func (e *env) deliver(t *testing.T, id string) {
	t.Helper()
	e.event(t, id, "OrderPicked", allPicked)
	e.event(t, id, "OrderPacked", allPicked)
	e.event(t, id, "RiderAssigned", map[string]any{"rider": map[string]string{"id": "r1", "name": "Arjun"}, "delivery_code": "4821"})
	e.event(t, id, "DeliveryStarted", nil)
	e.event(t, id, "OrderDelivered", nil)
	expect(t, e.status(t, id), domain.Delivered)
}

func TestCashOnDeliveryGoesStraightToTheStore(t *testing.T) {
	e := newEnv(t)
	id := e.placeWith(t, domain.PayCOD)
	e.drain(t)
	expect(t, e.status(t, id), domain.Picking)
	o := e.order(t, id)
	if o.PaymentIntentID != nil || e.inv.called("confirm") != 1 || o.AmountToCollectPaise != 30000 {
		t.Fatalf("intent=%v confirm=%d collect=%d", o.PaymentIntentID, e.inv.called("confirm"), o.AmountToCollectPaise)
	}
	var method string
	_ = e.pool.QueryRow(context.Background(), `SELECT payload->'payload'->>'payment_method' FROM outbox WHERE event_type = 'OrderConfirmed'`).Scan(&method)
	if method != "cod" {
		t.Fatalf("OrderConfirmed payment_method = %q", method)
	}

	// A missing item is not refunded (nothing was paid); the rider collects less.
	e.event(t, id, "OrderPicked", map[string]any{"lines": []map[string]any{{"product_id": "a", "picked_qty": 2}, {"product_id": "b", "picked_qty": 0}}})
	if got := e.order(t, id).AmountToCollectPaise; got != 20000 || e.pay.refunded() != 0 {
		t.Fatalf("collect=%d refunded=%d", got, e.pay.refunded())
	}
}

func TestCashOnDeliveryCancelReleasesWithoutRefund(t *testing.T) {
	e := newEnv(t)
	id := e.placeWith(t, domain.PayCOD)
	e.drain(t)
	o := e.order(t, id)
	if err := e.saga.Cancel(context.Background(), id, o.UserID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	expect(t, e.status(t, id), domain.Cancelled)
	if e.inv.called("release") != 1 || e.pay.refunded() != 0 {
		t.Fatalf("release=%d refunded=%d", e.inv.called("release"), e.pay.refunded())
	}
}

func TestIssueReportRefundsEachItemOnce(t *testing.T) {
	e := newEnv(t)
	id := e.toPaymentPending(t)
	e.event(t, id, "PaymentSucceeded", nil)
	user := e.order(t, id).UserID
	ctx := context.Background()

	if err := e.saga.ReportIssue(ctx, id, user, "damaged", "", []IssueItem{{ProductID: "a", Qty: 1}}); !errors.Is(err, ErrIssueNotDelivered) {
		t.Fatalf("before delivery: %v", err)
	}
	e.deliver(t, id)
	if err := e.saga.ReportIssue(ctx, id, user, "damaged", strings.Repeat("घ", 281), []IssueItem{{ProductID: "a", Qty: 1}}); !errors.Is(err, ErrIssueNote) {
		t.Fatalf("note too long: %v", err)
	}
	if err := e.saga.ReportIssue(ctx, id, user, "damaged", strings.Repeat("घ", 280), []IssueItem{{ProductID: "a", Qty: 1}}); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if e.pay.refunds[id+":issue-a"] != 10000 {
		t.Fatalf("refunds %v", e.pay.refunds)
	}
	if err := e.saga.ReportIssue(ctx, id, user, "missing", "", []IssueItem{{ProductID: "a", Qty: 1}}); !errors.Is(err, ErrIssueDuplicate) {
		t.Fatalf("second report: %v", err)
	}
	if err := e.saga.ReportIssue(ctx, id, user, "missing", "", []IssueItem{{ProductID: "b", Qty: 5}}); !errors.Is(err, ErrIssueInvalid) {
		t.Fatalf("too many units: %v", err)
	}
	if err := e.saga.ReportIssue(ctx, id, uuid.NewString(), "missing", "", []IssueItem{{ProductID: "b", Qty: 1}}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("someone else's order: %v", err)
	}
	if is := e.order(t, id).Issues; len(is) != 1 || is[0].RefundPaise != 10000 || is[0].Kind != "damaged" {
		t.Fatalf("issues %+v", is)
	}
}
