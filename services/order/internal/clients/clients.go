// Package clients holds the order service's gRPC clients. Payment calls go
// through a circuit breaker: when payment is down, the saga stops hammering it
// and its tasks back off instead.
package clients

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sony/gobreaker/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	identityv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/identity/v1"
	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	paymentv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/payment/v1"
	"github.com/itsnjstyle27/squirtle/pkg/grpcx"
)

// Targets are the gRPC addresses of the services order calls.
type Targets struct {
	Identity, Catalog, Inventory, Payment string
}

// Clients bundles every downstream client.
type Clients struct {
	Identity  identityv1.IdentityServiceClient
	Catalog   catalogv1.CatalogServiceClient
	Inventory inventoryv1.InventoryServiceClient
	Payment   *Payment
	conns     []*grpc.ClientConn
}

// Close closes every connection.
func (c *Clients) Close() {
	for _, conn := range c.conns {
		_ = conn.Close()
	}
}

// Every RPC order makes is idempotent by design (keyed by order_id or
// refund_id), so all of them may be retried on transient failures.
var idempotent = []string{
	identityv1.IdentityService_GetAddress_FullMethodName,
	catalogv1.CatalogService_GetProducts_FullMethodName,
	inventoryv1.InventoryService_FindStore_FullMethodName,
	inventoryv1.InventoryService_GetAvailability_FullMethodName,
	inventoryv1.InventoryService_ReserveStock_FullMethodName,
	inventoryv1.InventoryService_ConfirmHold_FullMethodName,
	inventoryv1.InventoryService_CommitHold_FullMethodName,
	inventoryv1.InventoryService_ReleaseHold_FullMethodName,
	paymentv1.PaymentService_CreateIntent_FullMethodName,
	paymentv1.PaymentService_CancelIntent_FullMethodName,
	paymentv1.PaymentService_Refund_FullMethodName,
}

// Dial connects (lazily) to every downstream service.
func Dial(t Targets, log *slog.Logger) (*Clients, error) {
	opts := grpcx.ClientOptions{Timeout: 2 * time.Second, Idempotent: idempotent}
	c := &Clients{}
	dial := func(target string) (*grpc.ClientConn, error) {
		conn, err := grpcx.Dial(target, opts)
		if err == nil {
			c.conns = append(c.conns, conn)
		}
		return conn, err
	}
	var errs []error
	if conn, err := dial(t.Identity); err == nil {
		c.Identity = identityv1.NewIdentityServiceClient(conn)
	} else {
		errs = append(errs, err)
	}
	if conn, err := dial(t.Catalog); err == nil {
		c.Catalog = catalogv1.NewCatalogServiceClient(conn)
	} else {
		errs = append(errs, err)
	}
	if conn, err := dial(t.Inventory); err == nil {
		c.Inventory = inventoryv1.NewInventoryServiceClient(conn)
	} else {
		errs = append(errs, err)
	}
	if conn, err := dial(t.Payment); err == nil {
		p, perr := NewPayment(paymentv1.NewPaymentServiceClient(conn), log)
		if perr != nil {
			errs = append(errs, perr)
		}
		c.Payment = p
	} else {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// ErrPaymentUnavailable means the breaker is open (or half-open and full).
var ErrPaymentUnavailable = errors.New("payment service unavailable (circuit open)")

// Payment wraps the payment client in a circuit breaker.
//
// Closed: calls pass through. After 5 consecutive infrastructure failures the
// breaker opens and fails fast for 10s, giving payment room to recover. Then
// it lets a few probe calls through (half-open) and closes again if they
// succeed. Business answers (a refund that is not allowed, say) are not
// failures: payment is up, it just said no.
type Payment struct {
	client paymentv1.PaymentServiceClient
	cb     *gobreaker.CircuitBreaker[any]
}

// NewPayment builds the breaker and its state gauge (payment.breaker.state:
// 0 closed, 1 half-open, 2 open).
func NewPayment(client paymentv1.PaymentServiceClient, log *slog.Logger) (*Payment, error) {
	p := &Payment{client: client}
	p.cb = gobreaker.NewCircuitBreaker[any](gobreaker.Settings{
		Name:        "payment",
		MaxRequests: 2,
		Interval:    time.Minute,
		Timeout:     10 * time.Second,
		ReadyToTrip: func(c gobreaker.Counts) bool { return c.ConsecutiveFailures >= 5 },
		IsSuccessful: func(err error) bool {
			if err == nil {
				return true
			}
			return !grpcx.Retryable(err) && status.Code(err) != codes.Internal && status.Code(err) != codes.Unknown
		},
		OnStateChange: func(name string, from, to gobreaker.State) {
			log.Warn("circuit breaker state change", slog.String("breaker", name),
				slog.String("from", from.String()), slog.String("to", to.String()))
		},
	})
	gauge, err := otel.Meter("order").Int64ObservableGauge("payment.breaker.state",
		metric.WithDescription("Circuit breaker on order->payment: 0 closed, 1 half-open, 2 open"))
	if err != nil {
		return nil, err
	}
	_, err = otel.Meter("order").RegisterCallback(func(_ context.Context, o metric.Observer) error {
		o.ObserveInt64(gauge, int64(p.cb.State()))
		return nil
	}, gauge)
	return p, err
}

// State exposes the breaker state for the ops console.
func (p *Payment) State() string { return p.cb.State().String() }

func call[T any](p *Payment, fn func() (T, error)) (T, error) {
	res, err := p.cb.Execute(func() (any, error) { return fn() })
	if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
		var zero T
		return zero, ErrPaymentUnavailable
	}
	if err != nil {
		var zero T
		return zero, err
	}
	return res.(T), nil
}

// CreateIntent opens (or returns the existing) intent for the order.
func (p *Payment) CreateIntent(ctx context.Context, orderID, userID string, amount int64) (string, error) {
	resp, err := call(p, func() (*paymentv1.CreateIntentResponse, error) {
		return p.client.CreateIntent(ctx, &paymentv1.CreateIntentRequest{OrderId: orderID, UserId: userID, AmountPaise: amount})
	})
	if err != nil {
		return "", err
	}
	return resp.GetIntentId(), nil
}

// CancelIntent stops an unpaid intent and reports what actually happened.
func (p *Payment) CancelIntent(ctx context.Context, orderID, reason string) (paymentv1.CancelOutcome, error) {
	resp, err := call(p, func() (*paymentv1.CancelIntentResponse, error) {
		return p.client.CancelIntent(ctx, &paymentv1.CancelIntentRequest{OrderId: orderID, Reason: reason})
	})
	if err != nil {
		return paymentv1.CancelOutcome_CANCEL_OUTCOME_UNSPECIFIED, err
	}
	return resp.GetOutcome(), nil
}

// Refund returns money; idempotent by refundID.
func (p *Payment) Refund(ctx context.Context, orderID, refundID string, amount int64, reason string) error {
	_, err := call(p, func() (*paymentv1.RefundResponse, error) {
		return p.client.Refund(ctx, &paymentv1.RefundRequest{OrderId: orderID, RefundId: refundID, AmountPaise: amount, Reason: reason})
	})
	return err
}
