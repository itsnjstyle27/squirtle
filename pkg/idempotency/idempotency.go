// Package idempotency implements the Idempotency-Key header for POST
// endpoints that create things.
//
// A client that times out cannot tell whether its request was applied. With an
// Idempotency-Key it can retry safely: the first request runs, and every retry
// with the same key and the same body gets the stored response replayed
// instead of creating a second order or a second charge.
//
// Flow for one key:
//
//	claim (in_progress) ──handler──▶ status < 500 ──▶ complete (response stored, replayed later)
//	                               └▶ 5xx / panic ──▶ release (client may retry)
//
// Limitation: the stored response and the handler's own database writes are
// not one transaction. If the process dies after the handler commits but
// before the response is stored, the lease expires and a retry runs the
// handler again. Handlers that must never double-apply also put the key on
// the row they create (e.g. orders.idempotency_key UNIQUE).
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/itsnjstyle27/squirtle/pkg/problem"
)

const (
	// Header carries the client-chosen key (a UUID is a good choice).
	Header = "Idempotency-Key"
	// ReplayedHeader is set to "true" on replayed responses.
	ReplayedHeader = "Idempotent-Replayed"

	maxKeyLen = 255
)

// Status of a stored key.
type Status string

// Key states.
const (
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
)

// Record is what the store keeps for a key.
type Record struct {
	Fingerprint string
	Status      Status
	StatusCode  int
	Headers     map[string]string
	Body        []byte
}

// ErrNotFound is returned by Store implementations when a key vanished
// between operations.
var ErrNotFound = errors.New("idempotency key not found")

// Store persists keys. Implementations must make Claim atomic.
type Store interface {
	// Claim takes ownership of (scope, key) for lease. When claimed is false,
	// existing describes the current holder of the key.
	Claim(ctx context.Context, scope, key, fingerprint string, lease time.Duration) (claimed bool, existing Record, err error)
	// Complete stores the final response.
	Complete(ctx context.Context, scope, key string, rec Record) error
	// Release drops an in-progress claim so the request can be retried.
	Release(ctx context.Context, scope, key string) error
}

// Options configures the middleware.
type Options struct {
	Store Store
	// Scope namespaces keys, normally by caller identity, so two users can
	// pick the same key. Defaults to the X-User-ID header set by the gateway.
	Scope func(r *http.Request) string
	// Lease is how long an in-progress claim blocks retries. Default 30s.
	Lease time.Duration
	// MaxBody bounds the request body that is read and fingerprinted. Default 1 MiB.
	MaxBody int64
	Logger  *slog.Logger
}

// replayHeaders are the response headers stored and replayed.
var replayHeaders = []string{"Content-Type", "Location"}

// Middleware enforces and applies Idempotency-Key. Mount it only on routes
// that create resources.
func Middleware(opts Options) func(http.Handler) http.Handler {
	if opts.Scope == nil {
		opts.Scope = func(r *http.Request) string { return r.Header.Get("X-User-ID") }
	}
	if opts.Lease <= 0 {
		opts.Lease = 30 * time.Second
	}
	if opts.MaxBody <= 0 {
		opts.MaxBody = 1 << 20
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			key := r.Header.Get(Header)
			switch {
			case key == "":
				problem.Write(w, r, problem.New(http.StatusBadRequest,
					"the Idempotency-Key header is required for this request").WithType("idempotency-key-missing"))
				return
			case len(key) > maxKeyLen:
				problem.Write(w, r, problem.New(http.StatusBadRequest,
					"Idempotency-Key must be at most 255 characters").WithType("idempotency-key-invalid"))
				return
			}

			body, err := io.ReadAll(io.LimitReader(r.Body, opts.MaxBody+1))
			if err != nil {
				problem.Write(w, r, problem.New(http.StatusBadRequest, "could not read request body"))
				return
			}
			if int64(len(body)) > opts.MaxBody {
				problem.Write(w, r, problem.New(http.StatusRequestEntityTooLarge, "request body too large"))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))

			scope := opts.Scope(r)
			fp := fingerprint(r.Method, r.URL.Path, body)

			claimed, existing, err := opts.Store.Claim(ctx, scope, key, fp, opts.Lease)
			if err != nil {
				opts.Logger.ErrorContext(ctx, "idempotency claim failed", slog.Any("error", err))
				problem.Write(w, r, problem.New(http.StatusInternalServerError, "could not check Idempotency-Key"))
				return
			}
			if !claimed {
				respondExisting(w, r, existing, fp)
				return
			}

			// From here on the claim must end as completed or released.
			finished := false
			defer func() {
				if !finished {
					// Panic: release so the client can retry, then let the
					// panic reach the recoverer.
					releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
					defer cancel()
					_ = opts.Store.Release(releaseCtx, scope, key)
				}
			}()

			rec := &recorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)

			storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			code := rec.code()
			if code >= 500 || code == http.StatusTooManyRequests {
				err = opts.Store.Release(storeCtx, scope, key)
			} else {
				headers := make(map[string]string, len(replayHeaders))
				for _, h := range replayHeaders {
					if v := w.Header().Get(h); v != "" {
						headers[h] = v
					}
				}
				err = opts.Store.Complete(storeCtx, scope, key, Record{
					Fingerprint: fp, Status: StatusCompleted, StatusCode: code, Headers: headers, Body: rec.body.Bytes(),
				})
			}
			finished = true
			if err != nil {
				opts.Logger.ErrorContext(ctx, "idempotency finalize failed", slog.Any("error", err))
			}
		})
	}
}

func respondExisting(w http.ResponseWriter, r *http.Request, existing Record, fp string) {
	switch {
	case existing.Fingerprint != fp:
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity,
			"this Idempotency-Key was already used with a different request").WithType("idempotency-key-reused"))
	case existing.Status == StatusCompleted:
		for k, v := range existing.Headers {
			w.Header().Set(k, v)
		}
		w.Header().Set(ReplayedHeader, "true")
		w.WriteHeader(existing.StatusCode)
		_, _ = w.Write(existing.Body)
	default:
		w.Header().Set("Retry-After", strconv.Itoa(1))
		problem.Write(w, r, problem.New(http.StatusConflict,
			"a request with this Idempotency-Key is still being processed").WithType("idempotency-key-in-progress"))
	}
}

func fingerprint(method, path string, body []byte) string {
	h := sha256.New()
	h.Write([]byte(method))
	h.Write([]byte{0})
	h.Write([]byte(path))
	h.Write([]byte{0})
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// recorder passes the response through while keeping a copy of the body.
type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) code() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}
