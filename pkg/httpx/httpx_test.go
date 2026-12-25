package httpx

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReadyz(t *testing.T) {
	healthy := Check{Name: "postgres", Fn: func(context.Context) error { return nil }}
	broken := Check{Name: "redis", Fn: func(context.Context) error { return errors.New("connection refused") }}

	cases := []struct {
		name   string
		probes *Probes
		drain  bool
		want   int
	}{
		{"all checks pass", NewProbes(healthy), false, http.StatusOK},
		{"one check fails", NewProbes(healthy, broken), false, http.StatusServiceUnavailable},
		{"draining", NewProbes(healthy), true, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.drain {
				tc.probes.Drain()
			}
			rec := httptest.NewRecorder()
			tc.probes.Readyz(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestHealthzIgnoresDependencies(t *testing.T) {
	p := NewProbes(Check{Name: "db", Fn: func(context.Context) error { return errors.New("down") }})
	rec := httptest.NewRecorder()
	p.Healthz(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("liveness must not depend on dependencies, got %d", rec.Code)
	}
}

func TestRecovererWritesProblem(t *testing.T) {
	h := Recoverer(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Header().Get("Content-Type"), "problem+json") {
		t.Fatalf("status %d, content-type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// TestServeDrainsInFlightRequests checks graceful shutdown: a request that is
// running when the context is cancelled still completes.
func TestServeDrainsInFlightRequests(t *testing.T) {
	started := make(chan struct{})
	srv := NewServer("", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, "done")
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- ServeListener(ctx, srv, ln, 5*time.Second) }()

	type result struct {
		body string
		err  error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			resCh <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		resCh <- result{string(b), err}
	}()

	<-started
	cancel()

	if r := <-resCh; r.err != nil || r.body != "done" {
		t.Fatalf("in-flight request: body %q, err %v", r.body, r.err)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve returned %v", err)
	}
}

func TestShutdownDoesNotWaitForStreams(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	srv := NewServer("", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, end := UntilShutdown(r.Context())
		defer end()
		_ = http.NewResponseController(w).Flush()
		<-stream.Done()
	}))
	done := make(chan error, 1)
	go func() { done <- ServeListener(ctx, srv, ln, 2*time.Second) }()
	resp, err := http.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	start := time.Now()
	stop()
	if err := <-done; err != nil || time.Since(start) > time.Second {
		t.Fatalf("shutdown took %v: %v", time.Since(start), err)
	}
}
