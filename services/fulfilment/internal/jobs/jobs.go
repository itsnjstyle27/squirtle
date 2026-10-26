// Package jobs holds fulfilment's background work: the rider assigner, the
// GPS simulator and the order-event consumer.
package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/itsnjstyle27/squirtle/pkg/inbox"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/store"
)

// Assigner gives packed orders a rider. It runs on a ticker and whenever
// something is packed or a rider frees up (Wake).
type Assigner struct {
	Store *store.Store
	Log   *slog.Logger
	wake  chan struct{}
}

// NewAssigner builds an assigner.
func NewAssigner(st *store.Store, log *slog.Logger) *Assigner {
	return &Assigner{Store: st, Log: log, wake: make(chan struct{}, 1)}
}

// Wake triggers an immediate assignment round.
func (a *Assigner) Wake() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// Run assigns until ctx is cancelled.
func (a *Assigner) Run(ctx context.Context) error {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		assigned, waiting, err := a.Store.AssignWaiting(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			a.Log.WarnContext(ctx, "rider assignment failed", slog.Any("error", err))
		case assigned > 0:
			a.Log.InfoContext(ctx, "riders assigned", slog.Int("assigned", assigned), slog.Int("still_waiting", waiting))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		case <-a.wake:
		}
	}
}

// StoreSim plays the store staff and the rider's first leg so a demo order
// moves on its own: it starts picking, finds every item, packs the bag, and
// sends the rider out, pausing Step between stages so each one is visible
// on the ops console. Staff can still act first; a stage someone else
// already moved is skipped.
type StoreSim struct {
	Store    *store.Store
	Log      *slog.Logger
	Step     time.Duration
	SpeedKmh float64
	OnPacked func()
}

// Run simulates until ctx is cancelled.
func (s *StoreSim) Run(ctx context.Context) error {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		s.tick(ctx)
	}
}

func (s *StoreSim) tick(ctx context.Context) {
	each := func(stage string, ids []string, err error, fn func(id string) error) {
		if err != nil {
			if ctx.Err() == nil {
				s.Log.WarnContext(ctx, "store simulator query failed", slog.String("stage", stage), slog.Any("error", err))
			}
			return
		}
		for _, id := range ids {
			if err := fn(id); err != nil && !errors.Is(err, domain.ErrWrongState) && ctx.Err() == nil {
				s.Log.WarnContext(ctx, "store simulator step failed", slog.String("stage", stage), slog.String("order_id", id), slog.Any("error", err))
			}
		}
	}
	ids, err := s.Store.DueTasks(ctx, domain.TaskQueued, s.Step)
	each("start picking", ids, err, func(id string) error { return s.Store.StartPicking(ctx, id) })

	ids, err = s.Store.DueTasks(ctx, domain.TaskPicking, s.Step)
	each("finish picking", ids, err, func(id string) error {
		t, err := s.Store.Task(ctx, id)
		if err != nil {
			return err
		}
		for _, it := range t.Items {
			if it.PickedQty == nil {
				if err := s.Store.SetPicked(ctx, id, it.ProductID, it.Qty); err != nil {
					return err
				}
			}
		}
		return s.Store.CompletePicking(ctx, id)
	})

	ids, err = s.Store.DueTasks(ctx, domain.TaskPicked, s.Step)
	each("pack", ids, err, func(id string) error {
		if err := s.Store.Pack(ctx, id); err != nil {
			return err
		}
		if s.OnPacked != nil {
			s.OnPacked()
		}
		return nil
	})

	ids, err = s.Store.DueDepartures(ctx, s.Step)
	each("start delivery", ids, err, func(id string) error { return s.Store.StartDelivery(ctx, id, s.SpeedKmh) })
}

// Simulator moves riders on the road once a second and, optionally,
// completes deliveries when the rider reaches the door.
type Simulator struct {
	Store       *store.Store
	Log         *slog.Logger
	AutoDeliver bool
	OnDelivered func()
}

// Run simulates until ctx is cancelled.
func (s *Simulator) Run(ctx context.Context) error {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		trips, err := s.Store.OnTheRoad(ctx)
		if err != nil {
			if ctx.Err() == nil {
				s.Log.WarnContext(ctx, "simulator query failed", slog.Any("error", err))
			}
			continue
		}
		now := time.Now()
		for _, d := range trips {
			lat, lng, progress, eta := domain.Position(d, now)
			if err := s.Store.MoveRider(ctx, domain.RiderLocationUpdated{
				OrderID: d.OrderID, RiderID: d.RiderID, Lat: lat, Lng: lng, Progress: progress, ETASeconds: eta,
			}); err != nil {
				s.Log.WarnContext(ctx, "move rider failed", slog.String("rider_id", d.RiderID), slog.Any("error", err))
				continue
			}
			if s.AutoDeliver && progress >= 1 {
				if err := s.Store.Deliver(ctx, d.OrderID); err == nil && s.OnDelivered != nil {
					s.OnDelivered()
				}
			}
		}
	}
}

// ConsumerName identifies fulfilment's consumer in processed_events.
const ConsumerName = "fulfilment"

// Handler applies order events: a confirmed order becomes a pick task; a
// cancelled one stops work (and may free a rider).
func Handler(st *store.Store, log *slog.Logger, onChange func()) kafka.Handler {
	return func(ctx context.Context, msg kafka.Message) error {
		env := msg.Envelope
		switch env.EventType {
		case "OrderConfirmed", "OrderCancelled":
		default:
			return nil
		}
		_, err := inbox.Process(ctx, st.DB, ConsumerName, env.EventID, func(ctx context.Context, tx pgx.Tx) error {
			if env.EventType == "OrderConfirmed" {
				var oc domain.OrderConfirmed
				if err := env.Decode(&oc); err != nil || oc.OrderID == "" || len(oc.Items) == 0 {
					return kafka.Permanent(errors.Join(errors.New("bad OrderConfirmed"), err))
				}
				log.InfoContext(ctx, "new pick task", slog.String("order_id", oc.OrderID), slog.String("store_id", oc.StoreID))
				return st.CreateTask(ctx, tx, oc)
			}
			var oc domain.OrderCancelled
			if err := env.Decode(&oc); err != nil {
				return kafka.Permanent(err)
			}
			return st.CancelForOrder(ctx, tx, oc.OrderID)
		})
		if err == nil && onChange != nil {
			onChange()
		}
		return err
	}
}
