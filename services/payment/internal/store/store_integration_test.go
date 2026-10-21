//go:build integration

package store_test

import (
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/testkit"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/store"
	"github.com/itsnjstyle27/squirtle/services/payment/migrations"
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

func newStore(t *testing.T) (*store.Store, *pgxpool.Pool) {
	t.Helper()
	pool, dsn := pg.NewDatabase(t)
	if _, err := migrate.Up(dsn, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}
	return &store.Store{DB: pool}, pool
}

func outboxCount(t *testing.T, pool *pgxpool.Pool, eventType string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE event_type = $1`, eventType).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateIntentIsIdempotent(t *testing.T) {
	st, _ := newStore(t)
	ctx := context.Background()
	order, user := uuid.NewString(), uuid.NewString()
	a, err := st.CreateIntent(ctx, order, user, 25000)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateIntent(ctx, order, user, 25000)
	if err != nil || a.ID != b.ID {
		t.Fatalf("retry created a second intent: %v %s %s", err, a.ID, b.ID)
	}
	if _, err := st.CreateIntent(ctx, order, user, 99); !errors.Is(err, domain.ErrAmountMismatch) {
		t.Fatalf("amount change must be rejected, got %v", err)
	}
}

// TestDuplicateWebhooksApplyOnce sends the same webhook concurrently, the
// way a retrying provider can.
func TestDuplicateWebhooksApplyOnce(t *testing.T) {
	st, pool := newStore(t)
	ctx := context.Background()
	in, _ := st.CreateIntent(ctx, uuid.NewString(), uuid.NewString(), 25000)
	wh := domain.Webhook{EventID: "evt_1", Type: domain.WebhookSucceeded, IntentID: in.ID, PSPReference: "psp_1"}

	var wg sync.WaitGroup
	dups := make(chan bool, 5)
	for range 5 {
		wg.Go(func() {
			dup, err := st.ApplyWebhook(ctx, wh)
			if err != nil {
				t.Error(err)
			}
			dups <- dup
		})
	}
	wg.Wait()
	close(dups)
	applied := 0
	for d := range dups {
		if !d {
			applied++
		}
	}
	if applied != 1 || outboxCount(t, pool, "PaymentSucceeded") != 1 {
		t.Fatalf("applied %d times, %d events", applied, outboxCount(t, pool, "PaymentSucceeded"))
	}
}

// TestCancelledIntentCannotBePaid: once the saga cancels, a late success
// webhook changes nothing and emits nothing (no charge without an order).
func TestCancelledIntentCannotBePaid(t *testing.T) {
	st, pool := newStore(t)
	ctx := context.Background()
	order := uuid.NewString()
	in, _ := st.CreateIntent(ctx, order, uuid.NewString(), 25000)
	if s, err := st.CancelIntent(ctx, order, "payment_timeout"); err != nil || s != domain.Cancelled {
		t.Fatalf("cancel: %s %v", s, err)
	}
	if _, err := st.ApplyWebhook(ctx, domain.Webhook{EventID: "evt_late", Type: domain.WebhookSucceeded, IntentID: in.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Get(ctx, in.ID)
	if got.Status != domain.Cancelled || outboxCount(t, pool, "PaymentSucceeded") != 0 {
		t.Fatalf("late webhook took effect: %s", got.Status)
	}
	// And the reverse: a paid intent cannot be cancelled.
	order2 := uuid.NewString()
	in2, _ := st.CreateIntent(ctx, order2, uuid.NewString(), 100)
	_, _ = st.ApplyWebhook(ctx, domain.Webhook{EventID: "evt_2", Type: domain.WebhookSucceeded, IntentID: in2.ID})
	if s, _ := st.CancelIntent(ctx, order2, "too late"); s != domain.Succeeded {
		t.Fatalf("cancel after payment returned %s, want SUCCEEDED", s)
	}
}

func TestRefundsAreIdempotentAndCapped(t *testing.T) {
	st, pool := newStore(t)
	ctx := context.Background()
	order := uuid.NewString()
	in, _ := st.CreateIntent(ctx, order, uuid.NewString(), 10000)

	if _, err := st.Refund(ctx, order, order+":full", 10000, "x"); !errors.Is(err, domain.ErrNotRefundable) {
		t.Fatalf("refund before payment: %v", err)
	}
	_, _ = st.ApplyWebhook(ctx, domain.Webhook{EventID: "evt", Type: domain.WebhookSucceeded, IntentID: in.ID})

	for range 3 { // retries of the same refund
		if total, err := st.Refund(ctx, order, order+":stockout", 3000, "stockout"); err != nil || total != 3000 {
			t.Fatalf("stockout refund: %d %v", total, err)
		}
	}
	total, err := st.Refund(ctx, order, order+":full", 999999, "cancel")
	if err != nil || total != 10000 {
		t.Fatalf("full refund must be capped at the captured amount: %d %v", total, err)
	}
	if outboxCount(t, pool, "RefundIssued") != 2 {
		t.Fatalf("RefundIssued events = %d, want 2", outboxCount(t, pool, "RefundIssued"))
	}
	tot, err := st.Totals(ctx)
	if err != nil || tot.OverRefunded != 0 || tot.ChargedTwice != 0 {
		t.Fatalf("totals %+v %v", tot, err)
	}
}
