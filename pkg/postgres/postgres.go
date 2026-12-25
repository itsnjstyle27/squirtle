// Package postgres opens an instrumented pgx connection pool.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/backoff"
)

// Connect parses dsn, attaches OpenTelemetry tracing (every query becomes a
// span under the request that ran it) and waits until the database answers,
// retrying with backoff until ctx expires. Containers start in any order, so
// a service must tolerate the database coming up after it.
func Connect(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	cfg.ConnConfig.Tracer = otelpgx.NewTracer()

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	for attempt := 1; ; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err == nil {
			break
		}
		if !backoff.Sleep(ctx, backoff.Jittered(attempt, 200*time.Millisecond, 3*time.Second)) {
			pool.Close()
			return nil, fmt.Errorf("postgres not reachable: %w", err)
		}
	}

	if err := otelpgx.RecordStats(pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pool metrics: %w", err)
	}
	return pool, nil
}

// Text makes s safe for a text column: at most maxBytes long, cut between
// characters, and without the NUL bytes and invalid UTF-8 that Postgres
// refuses. Use it for text from outside, such as error messages.
func Text(s string, maxBytes int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
	if len(s) <= maxBytes {
		return s
	}
	return strings.ToValidUTF8(s[:maxBytes], "")
}

// IsNotFound reports whether a lookup by ID failed because there is no such
// row. IDs arrive from URLs, and one that is not a UUID cannot name a row
// either: Postgres refuses it with invalid_text_representation (22P02).
func IsNotFound(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02")
}
