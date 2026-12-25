// Package consumer turns domain events into notifications and collects dead
// letters.
package consumer

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/itsnjstyle27/squirtle/pkg/inbox"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/hub"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/store"
)

// Names in processed_events / consumer groups.
const (
	EventsGroup = "notification"
	DLQGroup    = "notification-dlq"
)

// notify lists the events customers and staff see.
var notify = map[string]bool{
	"OrderCreated": true, "OrderStatusChanged": true, "OrderConfirmed": true, "OrderCancelled": true,
	"PaymentSucceeded": true, "PaymentFailed": true, "RefundIssued": true,
	"OrderPicked": true, "OrderPacked": true, "RiderAssigned": true, "DeliveryStarted": true, "OrderDelivered": true,
	"StockReserved": true, "StockReleased": true, "StockReservationFailed": true,
}

// Events handles domain events.
type Events struct {
	Store *store.Store
	Hub   *hub.Hub
	Log   *slog.Logger
}

// Handle stores the notification (deduplicated through the inbox) and pushes
// it to connected clients after commit. Rider GPS pings skip storage: they
// are pushed live only, and a missed one is replaced a second later.
func (e *Events) Handle(ctx context.Context, msg kafka.Message) error {
	env := msg.Envelope
	refs := store.ParseRefs(env.Payload)

	if env.EventType == "RiderLocationUpdated" {
		userID, storeID, err := e.Store.Owner(ctx, e.Store.DB, refs.OrderID)
		if err != nil {
			return err
		}
		e.Hub.Publish(ctx, hub.Message{Type: env.EventType, UserID: userID, StoreID: storeID, Data: env.Payload})
		return nil
	}
	if !notify[env.EventType] {
		return nil
	}

	var out hub.Message
	ran, err := inbox.Process(ctx, e.Store.DB, EventsGroup, env.EventID, func(ctx context.Context, tx pgx.Tx) error {
		if refs.UserID != "" && refs.StoreID != "" && refs.OrderID != "" {
			if err := e.Store.IndexOrder(ctx, tx, refs.OrderID, refs.UserID, refs.StoreID); err != nil {
				return err
			}
		}
		userID, storeID := refs.UserID, refs.StoreID
		if (userID == "" || storeID == "") && refs.OrderID != "" {
			u, s, err := e.Store.Owner(ctx, tx, refs.OrderID)
			if err != nil {
				return err
			}
			userID, storeID = firstNonEmpty(userID, u), firstNonEmpty(storeID, s)
		}
		out = hub.Message{Type: env.EventType, UserID: userID, StoreID: storeID, Data: env.Payload}
		id, err := e.Store.Save(ctx, tx, out, refs.OrderID)
		out.ID = id
		return err
	})
	if err != nil {
		return err
	}
	if ran {
		e.Hub.Publish(ctx, out)
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// DeadLetters stores records from dlq.events and alerts staff.
type DeadLetters struct {
	Store *store.Store
	Hub   *hub.Hub
	Log   *slog.Logger
}

// Handle records one dead letter (raw record: it may not be an envelope).
func (d *DeadLetters) Handle(ctx context.Context, msg kafka.Message) error {
	rec := msg.Record
	h := headers(rec)
	partition, _ := strconv.Atoi(h["dlq.original_partition"])
	offset, _ := strconv.ParseInt(h["dlq.original_offset"], 10, 64)
	attempts, _ := strconv.Atoi(h["dlq.attempts"])
	dl := store.DeadLetter{
		ConsumerGroup: firstNonEmpty(h["dlq.consumer_group"], "unknown"),
		Topic:         firstNonEmpty(h["dlq.original_topic"], rec.Topic),
		Partition:     partition,
		Offset:        offset,
		EventType:     opt(h["event_type"]),
		EventID:       opt(h["event_id"]),
		Error:         firstNonEmpty(h["dlq.error"], "unknown"),
		Attempts:      attempts,
		Key:           opt(postgres.Text(string(rec.Key), maxHeader)),
		Value:         printable(rec.Value),
		TraceID:       opt(traceID(h["traceparent"])),
	}
	if t, err := time.Parse(time.RFC3339Nano, h["dlq.failed_at"]); err == nil {
		dl.FailedAt = &t
	}
	inserted, err := d.Store.SaveDeadLetter(ctx, dl)
	if err != nil {
		return err
	}
	if inserted {
		d.Log.WarnContext(ctx, "dead letter recorded", slog.String("consumer_group", dl.ConsumerGroup),
			slog.String("topic", dl.Topic), slog.Int64("offset", dl.Offset), slog.String("error", dl.Error))
		data, err := json.Marshal(map[string]string{"consumer_group": dl.ConsumerGroup})
		if err != nil {
			return err
		}
		d.Hub.Publish(ctx, hub.Message{Type: "DeadLetter", Data: data})
	}
	return nil
}

// Bounds on what is kept of a dead letter, in bytes.
const (
	maxHeader = 1000
	maxValue  = 4096
)

// headers returns rec's headers as storable text. A dead letter may hold
// anything, and one that cannot be stored would block the queue for good.
func headers(rec *kgo.Record) map[string]string {
	m := make(map[string]string, len(rec.Headers))
	for _, h := range rec.Headers {
		m[h.Key] = postgres.Text(string(h.Value), maxHeader)
	}
	return m
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// traceID extracts the trace id from a W3C traceparent ("00-<trace>-<span>-01").
func traceID(tp string) string {
	parts := strings.Split(tp, "-")
	if len(parts) == 4 && len(parts[1]) == 32 {
		return parts[1]
	}
	return ""
}

// printable returns text as is and escapes anything binary.
func printable(b []byte) string {
	if utf8.Valid(b) && !bytes.ContainsRune(b, 0) {
		return postgres.Text(string(b), maxValue)
	}
	return strconv.Quote(string(b[:min(len(b), maxValue)]))
}
