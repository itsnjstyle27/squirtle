package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Check is one readiness dependency, e.g. {"postgres", pool.Ping}.
type Check struct {
	Name string
	Fn   func(context.Context) error
}

// Probes serves /healthz and /readyz.
//
// Liveness answers "is the process alive?" and never touches dependencies:
// a database outage must not get every pod restarted. Readiness answers
// "should I receive traffic?" and fails while a dependency is down or while
// the service is draining during shutdown.
type Probes struct {
	mu       sync.RWMutex
	checks   []Check
	timeout  time.Duration
	draining atomic.Bool
}

// NewProbes builds probes over the given readiness checks.
func NewProbes(checks ...Check) *Probes {
	return &Probes{checks: checks, timeout: 2 * time.Second}
}

// Add registers another readiness check. Safe to call while serving.
func (p *Probes) Add(c Check) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checks = append(p.checks, c)
}

// Drain marks the service not ready. Call it as soon as shutdown begins so
// the gateway stops routing new requests here before the server closes.
func (p *Probes) Drain() { p.draining.Store(true) }

// Mount registers both endpoints on any router with a Handle method
// (http.ServeMux and chi.Router both qualify).
func (p *Probes) Mount(r interface {
	Handle(pattern string, h http.Handler)
},
) {
	r.Handle("/healthz", http.HandlerFunc(p.Healthz))
	r.Handle("/readyz", http.HandlerFunc(p.Readyz))
}

// Healthz is the liveness probe.
func (p *Probes) Healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// Readyz runs every check concurrently with a short timeout.
func (p *Probes) Readyz(w http.ResponseWriter, r *http.Request) {
	if p.draining.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "draining"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), p.timeout)
	defer cancel()

	p.mu.RLock()
	checks := append([]Check(nil), p.checks...)
	p.mu.RUnlock()

	results := make(map[string]string, len(checks))
	var mu sync.Mutex
	var wg sync.WaitGroup
	ready := true
	for _, c := range checks {
		wg.Go(func() {
			status := "ok"
			if err := c.Fn(ctx); err != nil {
				status = err.Error()
			}
			mu.Lock()
			defer mu.Unlock()
			results[c.Name] = status
			if status != "ok" {
				ready = false
			}
		})
	}
	wg.Wait()

	code, status := http.StatusOK, "ready"
	if !ready {
		code, status = http.StatusServiceUnavailable, "not_ready"
	}
	writeJSON(w, code, map[string]any{"status": status, "checks": results})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
