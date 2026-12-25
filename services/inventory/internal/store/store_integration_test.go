//go:build integration

package store_test

import (
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/testkit"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/store"
	"github.com/itsnjstyle27/squirtle/services/inventory/migrations"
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

const storeID = "blr-indiranagar"

// newStore returns a store over a fresh, migrated and seeded database.
func newStore(t *testing.T, ttl time.Duration) (*store.Store, *pgxpool.Pool) {
	t.Helper()
	pool, dsn := pg.NewDatabase(t)
	if _, err := migrate.Up(dsn, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}
	return &store.Store{DB: pool, HoldTTL: ttl}, pool
}

func setStock(t *testing.T, pool *pgxpool.Pool, product string, onHand int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE stock SET on_hand = $3, reserved = 0 WHERE store_id = $1 AND product_id = $2`, storeID, product, onHand); err != nil {
		t.Fatal(err)
	}
}

func level(t *testing.T, pool *pgxpool.Pool, product string) (onHand, reserved int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(),
		`SELECT on_hand, reserved FROM stock WHERE store_id = $1 AND product_id = $2`, storeID, product).
		Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	return
}

// TestNoOversellUnderConcurrency is the core guarantee: 200 buyers race for
// 10 units; exactly 10 reservations succeed and reserved never exceeds on_hand.
func TestNoOversellUnderConcurrency(t *testing.T) {
	st, pool := newStore(t, time.Minute)
	const product, stock, buyers = "db-toned-milk", 10, 200
	setStock(t, pool, product, stock)

	var won atomic.Int32
	var wg sync.WaitGroup
	for range buyers {
		wg.Go(func() {
			res, err := st.Reserve(context.Background(), uuid.NewString(), storeID, []domain.Line{{ProductID: product, Qty: 1}})
			if err != nil {
				t.Error(err)
				return
			}
			if res.Reserved {
				won.Add(1)
			}
		})
	}
	wg.Wait()

	onHand, reserved := level(t, pool, product)
	if won.Load() != stock || reserved != stock || onHand != stock {
		t.Fatalf("won=%d reserved=%d on_hand=%d, want %d each", won.Load(), reserved, onHand, stock)
	}
	if m, err := st.Reconcile(context.Background()); err != nil || len(m) != 0 {
		t.Fatalf("reconcile: %v %+v", err, m)
	}
}

// TestMultiLineReservationsAreAllOrNothing races buyers who each want two
// products in opposite orders: no deadlocks, no partial holds.
func TestMultiLineReservationsAreAllOrNothing(t *testing.T) {
	st, pool := newStore(t, time.Minute)
	setStock(t, pool, "db-toned-milk", 30)
	setStock(t, pool, "db-brown-eggs", 15)

	var wg sync.WaitGroup
	var won atomic.Int32
	for i := range 60 {
		lines := []domain.Line{{ProductID: "db-toned-milk", Qty: 2}, {ProductID: "db-brown-eggs", Qty: 1}}
		if i%2 == 0 {
			lines[0], lines[1] = lines[1], lines[0]
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			res, err := st.Reserve(ctx, uuid.NewString(), storeID, lines)
			if err != nil {
				t.Error(err)
				return
			}
			if res.Reserved {
				won.Add(1)
			}
		})
	}
	wg.Wait()

	_, milk := level(t, pool, "db-toned-milk")
	_, eggs := level(t, pool, "db-brown-eggs")
	if won.Load() != 15 || milk != 30 || eggs != 15 {
		t.Fatalf("won=%d milk reserved=%d eggs reserved=%d", won.Load(), milk, eggs)
	}
}

func TestReserveIsIdempotentPerOrder(t *testing.T) {
	st, pool := newStore(t, time.Minute)
	setStock(t, pool, "db-paneer", 5)
	order := uuid.NewString()
	lines := []domain.Line{{ProductID: "db-paneer", Qty: 2}}

	first, err := st.Reserve(context.Background(), order, storeID, lines)
	if err != nil || !first.Reserved {
		t.Fatalf("first: %+v %v", first, err)
	}
	second, err := st.Reserve(context.Background(), order, storeID, lines)
	if err != nil || second.ReservationID != first.ReservationID {
		t.Fatalf("retry must return the same hold: %+v %v", second, err)
	}
	if _, reserved := level(t, pool, "db-paneer"); reserved != 2 {
		t.Fatalf("retry reserved twice: %d", reserved)
	}
}

func TestShortageReportsAvailability(t *testing.T) {
	st, pool := newStore(t, time.Minute)
	setStock(t, pool, "db-paneer", 1)
	res, err := st.Reserve(context.Background(), uuid.NewString(), storeID, []domain.Line{{ProductID: "db-paneer", Qty: 3}})
	if err != nil || res.Reserved || len(res.Shortages) != 1 || res.Shortages[0].Available != 1 {
		t.Fatalf("got %+v %v", res, err)
	}
	var outboxed int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE event_type = 'StockReservationFailed'`).Scan(&outboxed)
	if outboxed != 1 {
		t.Fatalf("StockReservationFailed events = %d", outboxed)
	}
}

func TestHoldLifecycle(t *testing.T) {
	ctx := context.Background()

	t.Run("sweeper releases expired holds", func(t *testing.T) {
		st, pool := newStore(t, 50*time.Millisecond)
		setStock(t, pool, "db-paneer", 5)
		order := uuid.NewString()
		if _, err := st.Reserve(ctx, order, storeID, []domain.Line{{ProductID: "db-paneer", Qty: 2}}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		n, err := st.SweepExpired(ctx, 100)
		if err != nil || n != 1 {
			t.Fatalf("swept %d, %v", n, err)
		}
		if _, reserved := level(t, pool, "db-paneer"); reserved != 0 {
			t.Fatalf("reserved = %d after sweep", reserved)
		}
		if err := st.ConfirmHold(ctx, order); err == nil {
			t.Fatal("confirming a released hold must fail")
		}
	})

	t.Run("confirmed holds never expire, commit converts", func(t *testing.T) {
		st, pool := newStore(t, 50*time.Millisecond)
		setStock(t, pool, "db-paneer", 5)
		order := uuid.NewString()
		if _, err := st.Reserve(ctx, order, storeID, []domain.Line{{ProductID: "db-paneer", Qty: 2}}); err != nil {
			t.Fatal(err)
		}
		if err := st.ConfirmHold(ctx, order); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		if n, _ := st.SweepExpired(ctx, 100); n != 0 {
			t.Fatalf("a confirmed hold was swept")
		}
		if err := st.CommitHold(ctx, order, map[string]int{"db-paneer": 2}); err != nil {
			t.Fatal(err)
		}
		if err := st.CommitHold(ctx, order, map[string]int{"db-paneer": 2}); err != nil {
			t.Fatalf("commit must be idempotent: %v", err)
		}
		if onHand, reserved := level(t, pool, "db-paneer"); onHand != 3 || reserved != 0 {
			t.Fatalf("on_hand=%d reserved=%d, want 3/0", onHand, reserved)
		}
	})

	t.Run("picker stockout empties the shelf", func(t *testing.T) {
		st, pool := newStore(t, time.Minute)
		setStock(t, pool, "db-paneer", 8)
		order := uuid.NewString()
		if _, err := st.Reserve(ctx, order, storeID, []domain.Line{{ProductID: "db-paneer", Qty: 3}}); err != nil {
			t.Fatal(err)
		}
		if err := st.CommitHold(ctx, order, map[string]int{"db-paneer": 1}); err != nil {
			t.Fatal(err)
		}
		if onHand, reserved := level(t, pool, "db-paneer"); onHand != 0 || reserved != 0 {
			t.Fatalf("on_hand=%d reserved=%d, want 0/0 after a stockout", onHand, reserved)
		}
	})

	t.Run("release is idempotent and accounting balances", func(t *testing.T) {
		st, pool := newStore(t, time.Minute)
		setStock(t, pool, "db-paneer", 5)
		order := uuid.NewString()
		if _, err := st.Reserve(ctx, order, storeID, []domain.Line{{ProductID: "db-paneer", Qty: 2}}); err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			released, status, err := st.ReleaseHold(ctx, order, "cancelled")
			if err != nil || released != (i == 0) || status != domain.HoldReleased {
				t.Fatalf("release #%d: %v %s %v", i, released, status, err)
			}
		}
		stats, err := st.HoldStats(ctx, time.Second)
		if err != nil || !stats.Balanced() || stats.Released != 1 {
			t.Fatalf("stats %+v %v", stats, err)
		}
		if _, reserved := level(t, pool, "db-paneer"); reserved != 0 {
			t.Fatalf("reserved = %d", reserved)
		}
	})
}

func TestAdjustRefusesToGoBelowReserved(t *testing.T) {
	st, pool := newStore(t, time.Minute)
	setStock(t, pool, "db-paneer", 5)
	if _, err := st.Reserve(context.Background(), uuid.NewString(), storeID, []domain.Line{{ProductID: "db-paneer", Qty: 4}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Adjust(context.Background(), storeID, "db-paneer", -2, "count", "test"); !errors.Is(err, domain.ErrBelowReserved) {
		t.Fatalf("got %v, want ErrBelowReserved", err)
	}
	lvl, err := st.Adjust(context.Background(), storeID, "db-paneer", 10, "delivery", "test")
	if err != nil || lvl.OnHand != 15 || lvl.Available != 11 {
		t.Fatalf("got %+v %v", lvl, err)
	}
}

// Expired holds are swept oldest first, which is not product order. Keeping
// every row lock until the whole batch is done would deadlock with a checkout
// that locks the same products in product order.
func TestSweeperDoesNotDeadlockWithReservations(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, pool := newStore(t, 10*time.Millisecond)
	const first, second = "db-brown-eggs", "db-toned-milk" // product order
	for _, p := range []string{second, first} {
		setStock(t, pool, p, 5)
		if _, err := st.Reserve(ctx, uuid.NewString(), storeID, []domain.Line{{ProductID: p, Qty: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(50 * time.Millisecond)

	checkout, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = checkout.Rollback(context.Background()) }()
	lock := func(product string) error {
		_, err := checkout.Exec(ctx, `UPDATE stock SET reserved = reserved + 1 WHERE store_id = $1 AND product_id = $2`, storeID, product)
		return err
	}
	if err := lock(first); err != nil {
		t.Fatal(err)
	}

	type result struct {
		n   int
		err error
	}
	swept := make(chan result, 1)
	go func() {
		n, err := st.SweepExpired(ctx, 100)
		swept <- result{n, err}
	}()
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := lock(second); err != nil {
		t.Errorf("checkout: %v", err)
	}
	if err := checkout.Commit(ctx); err != nil {
		t.Errorf("checkout commit: %v", err)
	}
	if got := <-swept; got.err != nil || got.n != 2 {
		t.Errorf("swept %d holds, err %v; want both", got.n, got.err)
	}
}

func TestAdjustRefusesWhatIsNotThere(t *testing.T) {
	ctx := context.Background()
	st, pool := newStore(t, time.Minute)
	if _, err := st.Adjust(ctx, storeID, "never-stocked", -3, "count correction", "test"); !errors.Is(err, domain.ErrBelowReserved) {
		t.Errorf("removing units of a product the store never had: %v", err)
	}
	var recorded int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM stock_adjustments`).Scan(&recorded); err != nil || recorded != 0 {
		t.Errorf("%d adjustments recorded for a refused change (err %v)", recorded, err)
	}
	if _, err := st.Adjust(ctx, "no-such-store", "db-paneer", 3, "delivery", "test"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown store: %v", err)
	}
	if lvl, err := st.Adjust(ctx, storeID, "new-product", 3, "delivery", "test"); err != nil || lvl.OnHand != 3 {
		t.Errorf("first delivery of a new product: %+v %v", lvl, err)
	}
}
