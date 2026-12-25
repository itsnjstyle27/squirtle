// Package grpcx builds gRPC servers and clients with Squirtle's defaults:
// OpenTelemetry on both sides, panic recovery on the server, and on the
// client a deadline for every call plus retries with jittered backoff for
// methods the caller declares idempotent.
package grpcx

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/resolver/dns"
	"google.golang.org/grpc/status"

	"github.com/itsnjstyle27/squirtle/pkg/backoff"
)

// When a dependency's container is recreated it usually gets a new IP. gRPC
// re-resolves DNS after a connection failure, but by default at most every
// 30s, so callers would keep dialling the dead address for up to half a
// minute. Two seconds keeps recovery fast without hammering the resolver.
func init() { dns.SetMinResolutionInterval(2 * time.Second) }

// NewServer returns a server with tracing, metrics, panic recovery and the
// standard health service registered.
func NewServer(log *slog.Logger) *grpc.Server {
	s := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(recoverUnary(log), logUnary(log)),
	)
	healthpb.RegisterHealthServer(s, health.NewServer())
	return s
}

func recoverUnary(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				log.ErrorContext(ctx, "panic in gRPC handler", slog.String("method", info.FullMethod),
					slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return h(ctx, req)
	}
}

func logUnary(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := h(ctx, req)
		code := status.Code(err)
		level := slog.LevelDebug
		if code == codes.Internal || code == codes.Unknown || code == codes.DataLoss {
			level = slog.LevelError
		}
		log.LogAttrs(ctx, level, "grpc request",
			slog.String("method", info.FullMethod), slog.String("code", code.String()),
			slog.Duration("duration", time.Since(start)), slog.Any("error", err))
		return resp, err
	}
}

// ClientOptions configures Dial.
type ClientOptions struct {
	// Timeout applies to each attempt when the caller set no earlier deadline.
	// Default 2s. A call without a deadline can hang forever on a stuck peer.
	Timeout time.Duration
	// Idempotent lists full method names ("/pkg.Service/Method") that are safe
	// to retry. Anything not listed is attempted once.
	Idempotent []string
}

// Retries of idempotent methods.
const (
	maxAttempts = 3
	baseBackoff = 50 * time.Millisecond
	maxBackoff  = 500 * time.Millisecond
)

// Dial opens a client connection (connects lazily).
func Dial(target string, o ClientOptions) (*grpc.ClientConn, error) {
	if o.Timeout <= 0 {
		o.Timeout = 2 * time.Second
	}
	idem := make(map[string]bool, len(o.Idempotent))
	for _, m := range o.Idempotent {
		idem[m] = true
	}
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		// Order matters: retry wraps timeout, so every attempt gets a fresh deadline.
		grpc.WithChainUnaryInterceptor(retryUnary(idem), timeoutUnary(o.Timeout)),
	)
	if err != nil {
		return nil, fmt.Errorf("grpc dial %s: %w", target, err)
	}
	return conn, nil
}

func timeoutUnary(d time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx, cancel := context.WithTimeout(ctx, d) // keeps an earlier caller deadline
		defer cancel()
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// Retryable reports whether a failure is worth retrying: the peer was
// unreachable, overloaded, or the attempt ran out of time.
func Retryable(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Aborted:
		return true
	default:
		return false
	}
}

func retryUnary(idem map[string]bool) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if !idem[method] {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		for attempt := 1; ; attempt++ {
			err := invoker(ctx, method, req, reply, cc, opts...)
			if err == nil || !Retryable(err) || attempt == maxAttempts ||
				!backoff.Sleep(ctx, backoff.Jittered(attempt, baseBackoff, maxBackoff)) {
				return err
			}
		}
	}
}
