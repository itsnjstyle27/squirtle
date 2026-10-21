// Package hub fans messages out to connected SSE clients.
//
// It is in memory and per process: with several notification replicas, each
// client is attached to one of them, and every replica consumes every event
// (each replica would need its own consumer group). One replica is enough
// here; scaling out is noted in the ADRs.
package hub

import (
	"context"
	"encoding/json"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Message is one server-sent event.
type Message struct {
	ID      int64 // 0 for ephemeral messages (not replayable)
	Type    string
	UserID  string
	StoreID string
	Data    json.RawMessage
}

// Subscriber is one connected client.
type Subscriber struct {
	C       chan Message
	userID  string
	storeID string
	staff   bool
}

// Hub routes messages to matching subscribers.
type Hub struct {
	mu        sync.RWMutex
	subs      map[*Subscriber]struct{}
	delivered metric.Int64Counter
	dropped   metric.Int64Counter
}

// New creates a hub and its metrics.
func New() (*Hub, error) {
	h := &Hub{subs: map[*Subscriber]struct{}{}}
	meter := otel.Meter("notification")
	var err error
	if h.delivered, err = meter.Int64Counter("sse.messages.delivered", metric.WithUnit("{message}")); err != nil {
		return nil, err
	}
	if h.dropped, err = meter.Int64Counter("sse.messages.dropped",
		metric.WithDescription("Messages dropped because a client could not keep up"), metric.WithUnit("{message}")); err != nil {
		return nil, err
	}
	gauge, err := meter.Int64ObservableGauge("sse.clients", metric.WithDescription("Connected SSE clients"))
	if err != nil {
		return nil, err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		h.mu.RLock()
		defer h.mu.RUnlock()
		var customers, staff int64
		for s := range h.subs {
			if s.staff {
				staff++
			} else {
				customers++
			}
		}
		o.ObserveInt64(gauge, customers, metric.WithAttributes(attribute.String("audience", "customer")))
		o.ObserveInt64(gauge, staff, metric.WithAttributes(attribute.String("audience", "staff")))
		return nil
	}, gauge)
	return h, err
}

// Customer subscribes to one user's messages.
func (h *Hub) Customer(userID string) *Subscriber {
	return h.add(&Subscriber{C: make(chan Message, 64), userID: userID})
}

// Staff subscribes to a store's messages ("" for every store).
func (h *Hub) Staff(storeID string) *Subscriber {
	return h.add(&Subscriber{C: make(chan Message, 256), storeID: storeID, staff: true})
}

func (h *Hub) add(s *Subscriber) *Subscriber {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[s] = struct{}{}
	return s
}

// Remove unsubscribes.
func (h *Hub) Remove(s *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, s)
}

func (s *Subscriber) wants(m Message) bool {
	if s.staff {
		return s.storeID == "" || m.StoreID == "" || s.storeID == m.StoreID
	}
	return m.UserID != "" && s.userID == m.UserID
}

// Publish delivers m to every matching subscriber without blocking: a slow
// client loses messages (it can reconnect and replay) rather than stalling
// everyone else.
func (h *Hub) Publish(ctx context.Context, m Message) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for s := range h.subs {
		if !s.wants(m) {
			continue
		}
		select {
		case s.C <- m:
			h.delivered.Add(ctx, 1)
		default:
			h.dropped.Add(ctx, 1)
		}
	}
}
