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

	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/testkit"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/store"
	"github.com/itsnjstyle27/squirtle/services/identity/migrations"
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

func newStore(t *testing.T) *store.Store {
	t.Helper()
	pool, dsn := pg.NewDatabase(t)
	if _, err := migrate.Up(dsn, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}
	return &store.Store{DB: pool}
}

// Every replica must sign with a key the others publish, so replicas starting
// together on a fresh database have to agree on one.
func TestReplicasStartingTogetherShareOneSigningKey(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	for range 20 {
		if _, err := st.DB.Exec(ctx, `DELETE FROM signing_keys`); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, err := st.SigningKeys(ctx); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if keys, err := st.SigningKeys(ctx); err != nil || len(keys) != 1 {
			t.Fatalf("the database holds %d keys, want 1 (err %v)", len(keys), err)
		}
	}
}

func TestParallelGuessesShareOneAttemptLimit(t *testing.T) {
	ctx := context.Background()
	svc := &domain.Service{Repo: newStore(t), Now: time.Now, NewID: uuid.NewString}
	if _, err := svc.RequestOTP(ctx, "a@b.co"); err != nil {
		t.Fatal(err)
	}
	var checked atomic.Int32
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			_, err := svc.VerifyOTP(ctx, "a@b.co", "not-the-code")
			switch {
			case errors.Is(err, domain.ErrInvalidCode):
				checked.Add(1)
			case !errors.Is(err, domain.ErrTooManyAttempts):
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := checked.Load(); n != domain.OTPMaxAttempts {
		t.Fatalf("%d guesses were checked, want %d", n, domain.OTPMaxAttempts)
	}
}

func TestMalformedAddressIDIsNotFound(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, err := st.UpsertUser(ctx, uuid.NewString(), "a@b.co")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAddress(ctx, u.ID, "home"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := st.UpdateAddress(ctx, domain.Address{ID: "home", UserID: u.ID}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := st.DeleteAddress(ctx, u.ID, "home"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
}
