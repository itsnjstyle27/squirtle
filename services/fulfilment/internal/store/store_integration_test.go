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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/testkit"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/store"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/migrations"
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

// packedOrder runs an order through confirm -> pick -> pack at blr-hsr.
func packedOrder(t *testing.T, st *store.Store) string {
	t.Helper()
	ctx := context.Background()
	var oc domain.OrderConfirmed
	oc.OrderID, oc.UserID, oc.StoreID = uuid.NewString(), uuid.NewString(), "blr-hsr"
	oc.Store.Name, oc.Store.Lat, oc.Store.Lng = "HSR", 12.9116, 77.6474
	oc.Address.Label, oc.Address.Line, oc.Address.Lat, oc.Address.Lng = "Home", "x", 12.9105, 77.646
	oc.Items = []domain.Item{{ProductID: "db-paneer", Name: "Paneer", Qty: 2}}
	if err := pgx.BeginFunc(ctx, st.DB, func(tx pgx.Tx) error { return st.CreateTask(ctx, tx, oc) }); err != nil {
		t.Fatal(err)
	}
	must(t, st.StartPicking(ctx, oc.OrderID))
	must(t, st.SetPicked(ctx, oc.OrderID, "db-paneer", 2))
	must(t, st.CompletePicking(ctx, oc.OrderID))
	must(t, st.Pack(ctx, oc.OrderID))
	return oc.OrderID
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestNoRiderHoldsTwoOrders races eight assigners over ten packed orders and
// four riders (the HSR store's pool).
func TestNoRiderHoldsTwoOrders(t *testing.T) {
	st, pool := newStore(t)
	ctx := context.Background()
	for range 10 {
		packedOrder(t, st)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, _, err := st.AssignWaiting(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	var active, distinctRiders int
	must(t, pool.QueryRow(ctx, `
		SELECT count(*), count(DISTINCT rider_id) FROM deliveries WHERE status IN ('ASSIGNED', 'OUT_FOR_DELIVERY')`).
		Scan(&active, &distinctRiders))
	if active != 4 || distinctRiders != 4 {
		t.Fatalf("active deliveries=%d distinct riders=%d, want 4/4 (HSR has 4 riders)", active, distinctRiders)
	}
	v, err := st.CheckRiders(ctx)
	if err != nil || len(v) != 0 {
		t.Fatalf("rider invariants broken: %v %+v", err, v)
	}
}

func TestDeliveryLifecycleFreesTheRider(t *testing.T) {
	st, _ := newStore(t)
	ctx := context.Background()
	id := packedOrder(t, st)
	if n, _, err := st.AssignWaiting(ctx); err != nil || n != 1 {
		t.Fatalf("assigned %d, %v", n, err)
	}
	must(t, st.StartDelivery(ctx, id, 30))
	if err := st.StartDelivery(ctx, id, 30); err == nil {
		t.Fatal("starting twice must fail")
	}
	if err := st.DeliverWithCode(ctx, id, "0000"); err == nil || !errors.Is(err, domain.ErrWrongCode) {
		t.Fatalf("wrong code accepted: %v", err)
	}
	must(t, st.Deliver(ctx, id))
	task, err := st.Task(ctx, id)
	if err != nil || task.Delivery == nil || task.Delivery.Status != domain.DeliveryDelivered {
		t.Fatalf("delivery: %+v %v", task.Delivery, err)
	}
	riders, _ := st.Riders(ctx, "blr-hsr")
	for _, r := range riders {
		if r.Status != domain.RiderAvailable {
			t.Fatalf("rider %s still %s after delivering", r.ID, r.Status)
		}
	}
}

func TestCancelledOrderReleasesAssignedRider(t *testing.T) {
	st, _ := newStore(t)
	ctx := context.Background()
	id := packedOrder(t, st)
	_, _, _ = st.AssignWaiting(ctx)
	must(t, pgx.BeginFunc(ctx, st.DB, func(tx pgx.Tx) error { return st.CancelForOrder(ctx, tx, id) }))
	riders, _ := st.Riders(ctx, "blr-hsr")
	for _, r := range riders {
		if r.Status != domain.RiderAvailable {
			t.Fatalf("rider %s not released after cancel", r.ID)
		}
	}
	if v, _ := st.CheckRiders(ctx); len(v) != 0 {
		t.Fatalf("violations: %+v", v)
	}
}

func TestPickingRules(t *testing.T) {
	st, _ := newStore(t)
	ctx := context.Background()
	var oc domain.OrderConfirmed
	oc.OrderID, oc.UserID, oc.StoreID = uuid.NewString(), uuid.NewString(), "blr-hsr"
	oc.Store.Name, oc.Address.Line, oc.Address.Label = "HSR", "x", "Home"
	oc.Items = []domain.Item{{ProductID: "a", Name: "A", Qty: 2}, {ProductID: "b", Name: "B", Qty: 1}}
	must(t, pgx.BeginFunc(ctx, st.DB, func(tx pgx.Tx) error { return st.CreateTask(ctx, tx, oc) }))

	if err := st.SetPicked(ctx, oc.OrderID, "a", 1); err == nil {
		t.Fatal("marking items before picking starts must fail")
	}
	must(t, st.StartPicking(ctx, oc.OrderID))
	if err := st.SetPicked(ctx, oc.OrderID, "a", 3); err == nil {
		t.Fatal("picking more than ordered must fail")
	}
	must(t, st.SetPicked(ctx, oc.OrderID, "a", 2))
	if err := st.CompletePicking(ctx, oc.OrderID); err == nil {
		t.Fatal("completing with unmarked items must fail")
	}
	must(t, st.SetPicked(ctx, oc.OrderID, "b", 0)) // missing
	must(t, st.CompletePicking(ctx, oc.OrderID))
}
