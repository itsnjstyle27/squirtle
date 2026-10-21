package api

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/itsnjstyle27/squirtle/services/inventory/internal/store"
)

func outcomeAttr(o string) attribute.KeyValue { return attribute.String("outcome", o) }

// RegisterMetrics creates the reservation counter and the hold gauges shown
// on the Grafana dashboard (active holds, holds past expiry).
func RegisterMetrics(st *store.Store) (metric.Int64Counter, error) {
	meter := otel.Meter("inventory")
	reserves, err := meter.Int64Counter("inventory.reservations",
		metric.WithDescription("Reservation attempts by outcome"), metric.WithUnit("{reservation}"))
	if err != nil {
		return nil, err
	}
	active, err := meter.Int64ObservableGauge("inventory.holds.active",
		metric.WithDescription("Holds currently ACTIVE"), metric.WithUnit("{hold}"))
	if err != nil {
		return nil, err
	}
	stuck, err := meter.Int64ObservableGauge("inventory.holds.stuck",
		metric.WithDescription("ACTIVE holds past expiry plus grace (should be 0)"), metric.WithUnit("{hold}"))
	if err != nil {
		return nil, err
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		s, err := st.HoldStats(ctx, StuckGrace)
		if err != nil {
			return err
		}
		o.ObserveInt64(active, int64(s.Active))
		o.ObserveInt64(stuck, int64(s.Stuck))
		return nil
	}, active, stuck)
	return reserves, err
}
