// Package inbox makes event consumers idempotent.
//
// Kafka delivery is at-least-once: a consumer can see the same event again
// after a crash, a rebalance or an outbox republish. Process records each
// event ID in a processed_events table inside the same transaction as the
// consumer's own writes. A duplicate hits the primary key, and its side
// effects are skipped.
package inbox

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Schema is the reference DDL for the processed_events table.
//
//go:embed schema.sql
var Schema string

// Beginner is satisfied by *pgxpool.Pool and *pgx.Conn.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Process runs fn inside a transaction unless consumer already processed
// eventID. It reports whether fn ran and committed.
//
// The INSERT takes a row lock, so two concurrent deliveries of the same event
// serialize: the second waits, then sees the conflict and skips. fn must do
// all its writes through tx; anything it does outside (an HTTP call, say) is
// not covered and has to be idempotent on its own.
func Process(ctx context.Context, db Beginner, consumer, eventID string,
	fn func(ctx context.Context, tx pgx.Tx) error,
) (bool, error) {
	ran := false
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO processed_events (consumer, event_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			consumer, eventID)
		if err != nil {
			return fmt.Errorf("inbox: record %s: %w", eventID, err)
		}
		if tag.RowsAffected() == 0 {
			return nil // duplicate delivery
		}
		if err := fn(ctx, tx); err != nil {
			return err
		}
		ran = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return ran, nil
}

// Execer is satisfied by *pgxpool.Pool, *pgx.Conn and pgx.Tx.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// retention must stay well above the longest time an event could be
// redelivered (domain event topics keep 7 days).
const retention = 14 * 24 * time.Hour

// Prune deletes bookkeeping older than retention. Run it periodically.
func Prune(ctx context.Context, db Execer) error {
	_, err := db.Exec(ctx,
		`DELETE FROM processed_events WHERE processed_at < now() - make_interval(secs => $1)`,
		retention.Seconds())
	return err
}
