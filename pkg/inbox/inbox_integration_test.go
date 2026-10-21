//go:build integration

package inbox_test

import (
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/itsnjstyle27/squirtle/pkg/inbox"
	"github.com/itsnjstyle27/squirtle/pkg/internal/testinfra"
)

var pg *testinfra.Postgres

func TestMain(m *testing.M) {
	var err error
	if pg, err = testinfra.StartPostgres(context.Background()); err != nil {
		log.Fatal(err)
	}
	code := m.Run()
	pg.Terminate()
	os.Exit(code)
}

const effects = `CREATE TABLE effects (id BIGINT GENERATED ALWAYS AS IDENTITY, note TEXT)`

// TestConcurrentDuplicatesApplyOnce delivers the same event to ten goroutines
// at once, the worst case of at-least-once delivery.
func TestConcurrentDuplicatesApplyOnce(t *testing.T) {
	pool, _ := pg.NewDatabase(t, inbox.Schema, effects)
	ctx := context.Background()
	eventID := uuid.NewString()

	var ran atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			ok, err := inbox.Process(ctx, pool, "order.payments", eventID, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO effects (note) VALUES ('charged')`)
				return err
			})
			if err != nil {
				t.Error(err)
			}
			if ok {
				ran.Add(1)
			}
		})
	}
	wg.Wait()

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM effects`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 1 || n != 1 {
		t.Fatalf("handler ran %d times, %d side effects; want exactly 1", ran.Load(), n)
	}
}

func TestFailedHandlerCanBeRetried(t *testing.T) {
	pool, _ := pg.NewDatabase(t, inbox.Schema, effects)
	ctx := context.Background()
	eventID := uuid.NewString()

	_, err := inbox.Process(ctx, pool, "c", eventID, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO effects (note) VALUES ('partial')`); err != nil {
			return err
		}
		return errors.New("downstream failed")
	})
	if err == nil {
		t.Fatal("expected handler error")
	}

	ok, err := inbox.Process(ctx, pool, "c", eventID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO effects (note) VALUES ('done')`)
		return err
	})
	if err != nil || !ok {
		t.Fatalf("retry: ok=%v err=%v", ok, err)
	}
	var notes []string
	rows, _ := pool.Query(ctx, `SELECT note FROM effects`)
	notes, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0] != "done" {
		t.Fatalf("the failed attempt must roll back completely, effects = %v", notes)
	}
}

func TestConsumersAreIndependent(t *testing.T) {
	pool, _ := pg.NewDatabase(t, inbox.Schema)
	ctx := context.Background()
	eventID := uuid.NewString()
	noop := func(context.Context, pgx.Tx) error { return nil }

	for _, consumer := range []string{"order.saga", "notification.push"} {
		ok, err := inbox.Process(ctx, pool, consumer, eventID, noop)
		if err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", consumer, ok, err)
		}
	}
	if ok, _ := inbox.Process(ctx, pool, "order.saga", eventID, noop); ok {
		t.Fatal("duplicate for the same consumer must be skipped")
	}
}
