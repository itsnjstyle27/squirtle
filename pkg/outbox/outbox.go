// Package outbox implements the transactional outbox pattern.
//
// The problem: a service that updates its database and then publishes to
// Kafka can crash in between, leaving the two out of sync (a "dual write").
// The fix: write the event to an outbox table in the same transaction as the
// business change, so both commit or neither does. A relay then reads
// unpublished rows and publishes them. Delivery is at-least-once, so every
// consumer must be idempotent (see package inbox).
package outbox

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/itsnjstyle27/squirtle/pkg/events"
)

// Schema is the reference DDL for the outbox table.
//
//go:embed schema.sql
var Schema string

// Execer is satisfied by pgx.Tx (and pgx.Conn / pgxpool.Pool, though writing
// outside a transaction defeats the point).
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Enqueue stores env in the outbox using the caller's transaction. key is the
// Kafka partition key (order_id for order events, store_id for inventory).
// The current trace context is saved alongside, so the eventual Kafka message
// still belongs to the trace of the request that caused it.
func Enqueue(ctx context.Context, tx Execer, topic, key string, env events.Envelope) error {
	if err := env.Validate(); err != nil {
		return fmt.Errorf("outbox: invalid envelope: %w", err)
	}
	body, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("outbox: marshal envelope: %w", err)
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	headers, err := json.Marshal(carrier)
	if err != nil {
		return fmt.Errorf("outbox: marshal headers: %w", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO outbox (event_id, topic, partition_key, event_type, payload, headers)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		env.EventID, topic, key, env.EventType, body, headers)
	if err != nil {
		return fmt.Errorf("outbox: insert %s: %w", env.EventType, err)
	}
	return nil
}
