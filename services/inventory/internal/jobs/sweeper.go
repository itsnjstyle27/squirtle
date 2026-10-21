// Package jobs holds inventory's background work.
package jobs

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/itsnjstyle27/squirtle/services/inventory/internal/store"
)

// Sweeper releases expired holds every Interval. Every released hold emits
// StockReleased (reason "expired"), which the order saga reacts to.
type Sweeper struct {
	Store    *store.Store
	Log      *slog.Logger
	Interval time.Duration
}

// Run sweeps until ctx is cancelled.
func (s *Sweeper) Run(ctx context.Context) error {
	tracer := otel.Tracer("inventory/sweeper")
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		for ctx.Err() == nil {
			// Each batch is its own root span, so the StockReleased events it
			// emits carry a trace you can follow into the order saga.
			spanCtx, span := tracer.Start(ctx, "inventory.sweep_expired_holds", trace.WithNewRoot())
			n, err := s.Store.SweepExpired(spanCtx, 100)
			span.SetAttributes(attribute.Int("holds.released", n))
			span.End()
			if err != nil {
				if ctx.Err() == nil {
					s.Log.WarnContext(ctx, "sweep failed", slog.Any("error", err))
				}
				break
			}
			if n > 0 {
				s.Log.InfoContext(spanCtx, "released expired holds", slog.Int("count", n))
			}
			if n < 100 {
				break
			}
		}
	}
}
