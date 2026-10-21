package idempotency

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// createHandler counts how many times the "create" really ran.
func createHandler(calls *atomic.Int32, status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", "/v1/orders/1")
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"call":%d,"echo":%s}`, n, body)
	})
}

func post(h http.Handler, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/orders", strings.NewReader(body))
	req.Header.Set("X-User-ID", "user-1")
	if key != "" {
		req.Header.Set(Header, key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRetryReplaysStoredResponse(t *testing.T) {
	var calls atomic.Int32
	h := Middleware(Options{Store: NewMemoryStore()})(createHandler(&calls, http.StatusCreated))

	first := post(h, "k1", `{"qty":1}`)
	second := post(h, "k1", `{"qty":1}`)

	if calls.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", calls.Load())
	}
	if second.Code != http.StatusCreated || second.Body.String() != first.Body.String() {
		t.Fatalf("replay = %d %s, want %d %s", second.Code, second.Body, first.Code, first.Body)
	}
	if second.Header().Get(ReplayedHeader) != "true" || second.Header().Get("Location") != "/v1/orders/1" {
		t.Fatalf("replay headers: %v", second.Header())
	}
}

func TestMissingKeyIsRejected(t *testing.T) {
	var calls atomic.Int32
	h := Middleware(Options{Store: NewMemoryStore()})(createHandler(&calls, http.StatusCreated))
	if rec := post(h, "", `{}`); rec.Code != http.StatusBadRequest || calls.Load() != 0 {
		t.Fatalf("status %d, calls %d", rec.Code, calls.Load())
	}
}

func TestKeyReuseWithDifferentBody(t *testing.T) {
	var calls atomic.Int32
	h := Middleware(Options{Store: NewMemoryStore()})(createHandler(&calls, http.StatusCreated))
	post(h, "k1", `{"qty":1}`)
	if rec := post(h, "k1", `{"qty":2}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestScopesAreIsolated(t *testing.T) {
	var calls atomic.Int32
	h := Middleware(Options{Store: NewMemoryStore()})(createHandler(&calls, http.StatusCreated))
	post(h, "k1", `{}`)

	req := httptest.NewRequest(http.MethodPost, "/v1/orders", strings.NewReader(`{}`))
	req.Header.Set("X-User-ID", "user-2")
	req.Header.Set(Header, "k1")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if calls.Load() != 2 {
		t.Fatalf("same key from another user must run again, calls = %d", calls.Load())
	}
}

func TestServerErrorReleasesKey(t *testing.T) {
	var calls atomic.Int32
	h := Middleware(Options{Store: NewMemoryStore()})(createHandler(&calls, http.StatusServiceUnavailable))
	post(h, "k1", `{}`)
	post(h, "k1", `{}`)
	if calls.Load() != 2 {
		t.Fatalf("a 5xx must not be stored; calls = %d", calls.Load())
	}
}

func TestConcurrentRetryGetsConflict(t *testing.T) {
	store := NewMemoryStore()
	release := make(chan struct{})
	entered := make(chan struct{})
	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusCreated)
	})
	h := Middleware(Options{Store: store})(slow)

	done := make(chan *httptest.ResponseRecorder)
	go func() { done <- post(h, "k1", `{}`) }()
	<-entered

	if rec := post(h, "k1", `{}`); rec.Code != http.StatusConflict || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("in-flight duplicate: status %d", rec.Code)
	}
	close(release)
	if rec := <-done; rec.Code != http.StatusCreated {
		t.Fatalf("original request: %d", rec.Code)
	}
}

func TestExpiredLeaseCanBeReclaimed(t *testing.T) {
	store := NewMemoryStore()
	now := time.Now()
	store.now = func() time.Time { return now }

	ctx := context.Background()
	if ok, _, _ := store.Claim(ctx, "u", "k", "fp", time.Second); !ok {
		t.Fatal("first claim failed")
	}
	if ok, _, _ := store.Claim(ctx, "u", "k", "fp", time.Second); ok {
		t.Fatal("claim inside the lease must fail")
	}
	now = now.Add(2 * time.Second)
	if ok, _, _ := store.Claim(ctx, "u", "k", "fp", time.Second); !ok {
		t.Fatal("claim after the lease expired should succeed")
	}
}

func TestPanicReleasesKey(t *testing.T) {
	store := NewMemoryStore()
	h := Middleware(Options{Store: store})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	func() {
		defer func() { _ = recover() }()
		post(h, "k1", `{}`)
	}()
	if ok, _, _ := store.Claim(context.Background(), "user-1", "k1", fingerprint(http.MethodPost, "/v1/orders", []byte(`{}`)), time.Second); !ok {
		t.Fatal("key should have been released after the panic")
	}
}
