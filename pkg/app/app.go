// Package app is the shared service bootstrap: configuration, logger,
// telemetry, signal handling and the lifecycle of every long-running
// component (HTTP server, gRPC server, outbox relay, consumers, sweepers).
//
// Shutdown order on SIGTERM:
//  1. readiness flips to "draining" so the gateway stops sending traffic
//  2. every component's context is cancelled; servers drain in-flight work
//  3. OnShutdown hooks run (close pools and clients), in reverse order
//  4. telemetry is flushed
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	"github.com/itsnjstyle27/squirtle/pkg/config"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/logging"
	"github.com/itsnjstyle27/squirtle/pkg/telemetry"
)

// App is one running service.
type App struct {
	Name     string
	Env      *config.Env
	Log      *slog.Logger
	Probes   *httpx.Probes
	HTTPAddr string
	GRPCAddr string

	grace        time.Duration
	writeTimeout time.Duration
	ctx          context.Context
	stop         context.CancelFunc
	group        *errgroup.Group
	groupCtx     context.Context
	closers      []func()
	telemetry    telemetry.Shutdown
}

// New reads the settings every service shares and starts telemetry:
//
//	SERVICE_VERSION, ENVIRONMENT, LOG_LEVEL, HTTP_ADDR (:8080), GRPC_ADDR (:9090),
//	OTEL_EXPORTER_OTLP_ENDPOINT, SHUTDOWN_GRACE (15s), HTTP_WRITE_TIMEOUT (30s)
//
// Service-specific settings are read from a.Env afterwards; call a.CheckConfig
// once they are all read.
func New(name string) (*App, error) {
	env := config.FromOS()
	a := &App{
		Name:     name,
		Env:      env,
		HTTPAddr: env.String("HTTP_ADDR", ":8080"),
		GRPCAddr: env.String("GRPC_ADDR", ":9090"),
		grace:    env.Duration("SHUTDOWN_GRACE", 15*time.Second),
		// 0 disables the server-wide write timeout; services that stream
		// (SSE) set it to 0 and bound normal requests per route instead.
		writeTimeout: env.Duration("HTTP_WRITE_TIMEOUT", 30*time.Second),
	}
	version := env.String("SERVICE_VERSION", "dev")
	environment := env.String("ENVIRONMENT", "local")
	a.Log = logging.New(os.Stdout, name, env.String("LOG_LEVEL", "info"))
	slog.SetDefault(a.Log)

	a.ctx, a.stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	shutdown, err := telemetry.Setup(a.ctx, telemetry.Config{
		ServiceName:    name,
		ServiceVersion: version,
		Environment:    environment,
		Endpoint:       env.String("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
	})
	if err != nil {
		return nil, fmt.Errorf("telemetry: %w", err)
	}
	a.telemetry = shutdown
	a.Probes = httpx.NewProbes()
	a.group, a.groupCtx = errgroup.WithContext(a.ctx)
	return a, nil
}

// CheckConfig fails if any required setting was missing or malformed.
func (a *App) CheckConfig() error { return a.Env.Err() }

// Context is cancelled on SIGINT/SIGTERM or when any component fails.
func (a *App) Context() context.Context { return a.groupCtx }

// AddCheck registers a readiness dependency.
func (a *App) AddCheck(name string, fn func(context.Context) error) {
	a.Probes.Add(httpx.Check{Name: name, Fn: fn})
}

// Go runs a component until the app stops. A component returning an error
// stops the whole service: better to restart than to run half-alive.
func (a *App) Go(name string, fn func(ctx context.Context) error) {
	a.group.Go(func() error {
		if err := fn(a.groupCtx); err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	})
}

// Every runs fn once per interval until the app stops, for housekeeping such
// as pruning old rows. A failed run is logged; the next one tries again.
func (a *App) Every(name string, interval time.Duration, fn func(ctx context.Context) error) {
	a.Go(name, func(ctx context.Context) error {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-t.C:
			}
			if err := fn(ctx); err != nil && ctx.Err() == nil {
				a.Log.WarnContext(ctx, name+" failed", slog.Any("error", err))
			}
		}
	})
}

// OnShutdown registers cleanup that runs after every component has stopped.
func (a *App) OnShutdown(fn func()) { a.closers = append(a.closers, fn) }

// ServeHTTP serves h (wrapped with tracing) plus /healthz and /readyz.
func (a *App) ServeHTTP(h http.Handler) {
	// A plain switch rather than http.ServeMux: the mux sets r.Pattern ("/"),
	// which otelhttp would then use to rename every span.
	inst := httpx.Instrument(h, a.Name)
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			a.Probes.Healthz(w, r)
		case "/readyz":
			a.Probes.Readyz(w, r)
		default:
			inst.ServeHTTP(w, r)
		}
	})
	srv := httpx.NewServer(a.HTTPAddr, root)
	srv.WriteTimeout = a.writeTimeout
	a.Go("http", func(ctx context.Context) error {
		a.Log.InfoContext(ctx, "http listening", slog.String("addr", a.HTTPAddr))
		return httpx.Serve(ctx, srv, a.grace)
	})
}

// ServeGRPC serves s on GRPC_ADDR and stops it gracefully on shutdown.
func (a *App) ServeGRPC(s *grpc.Server) {
	a.Go("grpc", func(ctx context.Context) error {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.GRPCAddr)
		if err != nil {
			return err
		}
		errCh := make(chan error, 1)
		go func() { errCh <- s.Serve(ln) }()
		a.Log.InfoContext(ctx, "grpc listening", slog.String("addr", a.GRPCAddr))
		select {
		case err := <-errCh:
			return err
		case <-ctx.Done():
		}
		done := make(chan struct{})
		go func() { s.GracefulStop(); close(done) }()
		select {
		case <-done:
		case <-time.After(a.grace):
			s.Stop()
		}
		return nil
	})
}

// Run blocks until shutdown and returns the first component error.
func (a *App) Run() error {
	a.Log.Info("service started")
	go func() {
		<-a.groupCtx.Done()
		a.Probes.Drain()
	}()
	err := a.group.Wait()
	a.stop()
	for _, fn := range slices.Backward(a.closers) {
		fn()
	}
	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if terr := a.telemetry(flushCtx); terr != nil {
		a.Log.Warn("telemetry flush failed", slog.Any("error", terr))
	}
	if err != nil {
		a.Log.Error("service stopped with error", slog.Any("error", err))
		return err
	}
	a.Log.Info("service stopped")
	return nil
}

// Main runs setup and the app, exiting non-zero on failure. It also handles
// the `healthcheck` subcommand used by Docker (distroless images have no curl).
func Main(name string, setup func(a *App) error) {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	a, err := New(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := setup(a); err != nil {
		a.Log.Error("startup failed", slog.Any("error", err))
		os.Exit(1)
	}
	if err := a.Run(); err != nil {
		os.Exit(1)
	}
}

// healthcheck probes this process's own /readyz on the loopback interface.
func healthcheck() int {
	port := "8080"
	if _, p, err := net.SplitHostPort(os.Getenv("HTTP_ADDR")); err == nil && p != "" {
		port = p
	}
	target := "http://" + net.JoinHostPort("127.0.0.1", port) + "/readyz"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil) //nolint:gosec // loopback only
	if err != nil {
		return 1
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // loopback only; the port comes from our own config
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
