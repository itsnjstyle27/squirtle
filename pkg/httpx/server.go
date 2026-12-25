// Package httpx holds the HTTP plumbing every service shares: a server with
// sane timeouts and graceful shutdown, liveness/readiness probes, panic
// recovery and access logging.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// NewServer returns an http.Server with timeouts that protect against slow
// clients. WriteTimeout is left to handlers: SSE streams extend their own
// deadline through http.ResponseController.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

type serverKey struct{}

// UntilShutdown returns a context that also ends when the server starts to
// shut down. Handlers that stream use it: a graceful shutdown waits for every
// open request, and a stream never finishes by itself.
func UntilShutdown(ctx context.Context) (context.Context, context.CancelFunc) {
	server, ok := ctx.Value(serverKey{}).(context.Context)
	ctx, cancel := context.WithCancel(ctx)
	if !ok {
		return ctx, cancel
	}
	stop := context.AfterFunc(server, cancel)
	return ctx, func() { stop(); cancel() }
}

// Serve runs srv until ctx is cancelled, then stops accepting connections and
// waits up to grace for in-flight requests to finish.
func Serve(ctx context.Context, srv *http.Server, grace time.Duration) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", srv.Addr, err)
	}
	return ServeListener(ctx, srv, ln, grace)
}

// ServeListener is Serve on an existing listener (tests bind to :0).
func ServeListener(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
	srv.BaseContext = func(net.Listener) context.Context {
		return context.WithValue(context.WithoutCancel(ctx), serverKey{}, ctx)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), grace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("http shutdown: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
