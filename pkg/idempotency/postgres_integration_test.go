//go:build integration

package idempotency_test

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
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

func TestClaimIsExclusiveUnderConcurrency(t *testing.T) {
	pool, _ := pg.NewDatabase(t, idempotency.Schema)
	store := idempotency.NewPGStore(pool)
	ctx := context.Background()

	var winners atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			ok, _, err := store.Claim(ctx, "user-1", "key-1", "fp", 30*time.Second)
			if err != nil {
				t.Error(err)
			}
			if ok {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("%d concurrent claims won, want 1", winners.Load())
	}
}

func TestLifecycle(t *testing.T) {
	pool, _ := pg.NewDatabase(t, idempotency.Schema)
	store := idempotency.NewPGStore(pool)
	ctx := context.Background()

	if ok, _, err := store.Claim(ctx, "u", "k", "fp1", time.Minute); err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	ok, rec, err := store.Claim(ctx, "u", "k", "fp1", time.Minute)
	if err != nil || ok || rec.Status != idempotency.StatusInProgress {
		t.Fatalf("second claim: ok=%v rec=%+v err=%v", ok, rec, err)
	}

	err = store.Complete(ctx, "u", "k", idempotency.Record{
		Fingerprint: "fp1", Status: idempotency.StatusCompleted, StatusCode: 201,
		Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"id":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, rec, err = store.Claim(ctx, "u", "k", "fp1", time.Minute)
	if err != nil || rec.Status != idempotency.StatusCompleted || rec.StatusCode != http.StatusCreated ||
		string(rec.Body) != `{"id":1}` || rec.Headers["Content-Type"] != "application/json" {
		t.Fatalf("completed record: %+v err=%v", rec, err)
	}

	_, rec, _ = store.Claim(ctx, "u", "k", "fp2", time.Minute)
	if rec.Fingerprint != "fp1" {
		t.Fatalf("mismatch should report the original fingerprint, got %q", rec.Fingerprint)
	}
}

func TestExpiredLeaseIsReclaimedButCompletedIsNot(t *testing.T) {
	pool, _ := pg.NewDatabase(t, idempotency.Schema)
	store := idempotency.NewPGStore(pool)
	ctx := context.Background()

	if ok, _, _ := store.Claim(ctx, "u", "crashed", "fp", 10*time.Millisecond); !ok {
		t.Fatal("first claim")
	}
	time.Sleep(50 * time.Millisecond)
	if ok, _, err := store.Claim(ctx, "u", "crashed", "fp", time.Minute); err != nil || !ok {
		t.Fatalf("expired in-progress claim should be reclaimable: %v %v", ok, err)
	}
	if ok, _, _ := store.Claim(ctx, "u", "crashed", "other-fp", time.Minute); ok {
		t.Fatal("a different request must never take over a key")
	}
}

func TestMiddlewareWithPostgres(t *testing.T) {
	pool, _ := pg.NewDatabase(t, idempotency.Schema)
	var calls atomic.Int32
	h := idempotency.Middleware(idempotency.Options{Store: idempotency.NewPGStore(pool)})(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"order_id":"o-1"}`))
		}))

	var bodies []string
	for range 3 {
		req := httptest.NewRequest(http.MethodPost, "/v1/orders", strings.NewReader(`{"cart":"c1"}`))
		req.Header.Set("X-User-ID", "u1")
		req.Header.Set(idempotency.Header, "checkout-123")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		bodies = append(bodies, rec.Body.String())
	}
	if calls.Load() != 1 || bodies[0] != bodies[2] {
		t.Fatalf("calls=%d bodies=%q", calls.Load(), bodies)
	}
}
