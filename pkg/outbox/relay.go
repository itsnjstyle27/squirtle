package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/itsnjstyle27/squirtle/pkg/backoff"
)

// Message is one outbox row on its way to the broker.
type Message struct {
	ID        int64
	EventID   string
	Topic     string
	Key       string
	EventType string
	Payload   []byte
	Headers   map[string]string
}

// Publisher sends a batch of messages and returns only once the broker has
// acknowledged all of them (or failed).
type Publisher interface {
	Publish(ctx context.Context, msgs []Message) error
}

// relayLockKey guards relaying with a transaction-scoped advisory lock. Every
// service has its own database, so one arbitrary constant key is enough.
const relayLockKey int64 = 0x0b0c_5e1a_7001

// Relay polls the outbox and publishes unpublished rows in id order.
//
// Ordering: only one relay per database publishes at a time (advisory lock)
// and rows go out in insertion order, so events with the same partition key
// reach Kafka in the order they were committed.
//
// Delivery: if publishing succeeds but marking rows fails, or the process
// dies in between, the same rows are published again. That is the
// at-least-once contract; consumers deduplicate on event_id.
type Relay struct {
	pool      *pgxpool.Pool
	pub       Publisher
	log       *slog.Logger
	batchSize int
	interval  time.Duration
	retention time.Duration
	published metric.Int64Counter
}

// RelayOption configures a Relay.
type RelayOption func(*Relay)

// WithBatchSize sets how many rows one publish round takes (default 100).
func WithBatchSize(n int) RelayOption { return func(r *Relay) { r.batchSize = n } }

// WithPollInterval sets the idle polling interval (default 250ms).
func WithPollInterval(d time.Duration) RelayOption { return func(r *Relay) { r.interval = d } }

// WithRetention sets how long published rows are kept for debugging (default 24h).
func WithRetention(d time.Duration) RelayOption { return func(r *Relay) { r.retention = d } }

// NewRelay builds a relay and registers its metrics: outbox.published,
// outbox.pending and outbox.oldest_pending_age (seconds).
func NewRelay(pool *pgxpool.Pool, pub Publisher, log *slog.Logger, opts ...RelayOption) (*Relay, error) {
	r := &Relay{
		pool:      pool,
		pub:       pub,
		log:       log,
		batchSize: 100,
		interval:  250 * time.Millisecond,
		retention: 24 * time.Hour,
	}
	for _, o := range opts {
		o(r)
	}

	meter := otel.Meter("github.com/itsnjstyle27/squirtle/pkg/outbox")
	var err error
	r.published, err = meter.Int64Counter("outbox.published",
		metric.WithDescription("Events published from the outbox"), metric.WithUnit("{event}"))
	if err != nil {
		return nil, err
	}
	pending, err := meter.Int64ObservableGauge("outbox.pending",
		metric.WithDescription("Outbox rows not yet published"), metric.WithUnit("{event}"))
	if err != nil {
		return nil, err
	}
	age, err := meter.Float64ObservableGauge("outbox.oldest_pending_age",
		metric.WithDescription("Age of the oldest unpublished outbox row"), metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		var n int64
		var oldest float64
		err := pool.QueryRow(ctx, `
			SELECT count(*), COALESCE(EXTRACT(EPOCH FROM now() - min(created_at)), 0)::float8
			FROM outbox WHERE published_at IS NULL`).Scan(&n, &oldest)
		if err != nil {
			return err
		}
		o.ObserveInt64(pending, n)
		o.ObserveFloat64(age, oldest)
		return nil
	}, pending, age)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// Run relays until ctx is cancelled. Failures back off with jitter.
func (r *Relay) Run(ctx context.Context) error {
	r.log.InfoContext(ctx, "outbox relay started", slog.Duration("interval", r.interval))
	defer r.log.Info("outbox relay stopped")

	nextCleanup := time.Now().Add(time.Minute)
	failures := 0
	for {
		n, err := r.RelayOnce(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			failures++
			wait := backoff.Jittered(failures, r.interval, 10*time.Second)
			r.log.WarnContext(ctx, "outbox relay failed", slog.Any("error", err),
				slog.Int("consecutive_failures", failures), slog.Duration("retry_in", wait))
			if !backoff.Sleep(ctx, wait) {
				return nil
			}
			continue
		}
		failures = 0

		if time.Now().After(nextCleanup) {
			if err := r.cleanup(ctx); err != nil && ctx.Err() == nil {
				r.log.WarnContext(ctx, "outbox cleanup failed", slog.Any("error", err))
			}
			nextCleanup = time.Now().Add(10 * time.Minute)
		}

		if n == r.batchSize {
			continue // backlog: keep draining without waiting
		}
		if !backoff.Sleep(ctx, r.interval) {
			return nil
		}
	}
}

// RelayOnce publishes at most one batch and reports how many events went out.
func (r *Relay) RelayOnce(ctx context.Context) (int, error) {
	var sent int
	var publishErr error
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, relayLockKey).Scan(&locked); err != nil {
			return fmt.Errorf("advisory lock: %w", err)
		}
		if !locked {
			return nil // another replica holds the relay lock
		}

		rows, err := tx.Query(ctx, `
			SELECT id, event_id, topic, partition_key, event_type, payload, headers
			FROM outbox WHERE published_at IS NULL
			ORDER BY id LIMIT $1`, r.batchSize)
		if err != nil {
			return fmt.Errorf("select outbox: %w", err)
		}
		msgs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Message, error) {
			var m Message
			err := row.Scan(&m.ID, &m.EventID, &m.Topic, &m.Key, &m.EventType, &m.Payload, &m.Headers)
			return m, err
		})
		if err != nil {
			return fmt.Errorf("scan outbox: %w", err)
		}
		if len(msgs) == 0 {
			return nil
		}

		ids := make([]int64, len(msgs))
		for i, m := range msgs {
			ids[i] = m.ID
		}

		if err := r.pub.Publish(ctx, msgs); err != nil {
			// Record the failure but commit, so attempts/last_error are visible
			// to operators. The rows stay unpublished and are retried.
			publishErr = fmt.Errorf("publish %d events: %w", len(msgs), err)
			_, uerr := tx.Exec(ctx,
				`UPDATE outbox SET attempts = attempts + 1, last_error = $2 WHERE id = ANY($1)`,
				ids, truncate(err.Error(), 500))
			return uerr
		}
		if _, err := tx.Exec(ctx,
			`UPDATE outbox SET published_at = now(), attempts = attempts + 1, last_error = NULL WHERE id = ANY($1)`,
			ids); err != nil {
			return fmt.Errorf("mark published: %w", err)
		}
		sent = len(msgs)
		return nil
	})
	if err != nil {
		return 0, errors.Join(err, publishErr)
	}
	if publishErr != nil {
		return 0, publishErr
	}
	if sent > 0 {
		r.published.Add(ctx, int64(sent))
	}
	return sent, nil
}

func (r *Relay) cleanup(ctx context.Context) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM outbox WHERE published_at < now() - make_interval(secs => $1)`,
		r.retention.Seconds())
	if err == nil && tag.RowsAffected() > 0 {
		r.log.DebugContext(ctx, "outbox cleanup", slog.Int64("deleted", tag.RowsAffected()))
	}
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
