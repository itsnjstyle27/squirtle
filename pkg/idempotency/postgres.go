package idempotency

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema is the reference DDL for the idempotency_keys table.
//
//go:embed schema.sql
var Schema string

// PGStore keeps keys in the owning service's own Postgres database.
type PGStore struct{ pool *pgxpool.Pool }

// NewPGStore returns a Postgres-backed Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore { return &PGStore{pool: pool} }

// Claim inserts an in_progress row. On conflict it only takes over a row that
// is still in_progress, whose lease has expired (the previous owner crashed)
// and whose fingerprint matches. The upsert is a single statement, so two
// concurrent requests can never both win.
func (s *PGStore) Claim(ctx context.Context, scope, key, fp string, lease time.Duration) (bool, Record, error) {
	for range 3 {
		var one int
		err := s.pool.QueryRow(ctx, `
			INSERT INTO idempotency_keys (scope, key, fingerprint, status, locked_until)
			VALUES ($1, $2, $3, 'in_progress', now() + make_interval(secs => $4))
			ON CONFLICT (scope, key) DO UPDATE
			   SET locked_until = EXCLUDED.locked_until
			 WHERE idempotency_keys.status = 'in_progress'
			   AND idempotency_keys.locked_until < now()
			   AND idempotency_keys.fingerprint = EXCLUDED.fingerprint
			RETURNING 1`, scope, key, fp, lease.Seconds()).Scan(&one)
		if err == nil {
			return true, Record{}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, Record{}, fmt.Errorf("claim: %w", err)
		}

		rec, err := s.get(ctx, scope, key)
		if errors.Is(err, ErrNotFound) {
			continue // released between the two statements; try again
		}
		return false, rec, err
	}
	return false, Record{}, errors.New("claim: key kept changing, giving up")
}

func (s *PGStore) get(ctx context.Context, scope, key string) (Record, error) {
	var rec Record
	var code *int
	err := s.pool.QueryRow(ctx, `
		SELECT fingerprint, status, response_code, COALESCE(response_headers, '{}'::jsonb), response_body
		FROM idempotency_keys WHERE scope = $1 AND key = $2`, scope, key).
		Scan(&rec.Fingerprint, &rec.Status, &code, &rec.Headers, &rec.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("get: %w", err)
	}
	if code != nil {
		rec.StatusCode = *code
	}
	return rec, nil
}

// Complete stores the response for replay.
func (s *PGStore) Complete(ctx context.Context, scope, key string, rec Record) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE idempotency_keys
		   SET status = 'completed', response_code = $3, response_headers = $4,
		       response_body = $5, locked_until = NULL
		 WHERE scope = $1 AND key = $2`,
		scope, key, rec.StatusCode, rec.Headers, rec.Body)
	if err != nil {
		return fmt.Errorf("complete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Release deletes an in-progress claim.
func (s *PGStore) Release(ctx context.Context, scope, key string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM idempotency_keys WHERE scope = $1 AND key = $2 AND status = 'in_progress'`, scope, key)
	if err != nil {
		return fmt.Errorf("release: %w", err)
	}
	return nil
}

// retention is how long a key is remembered (24h is the usual promise).
const retention = 24 * time.Hour

// Prune deletes keys older than retention. Run it periodically.
func (s *PGStore) Prune(ctx context.Context) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM idempotency_keys WHERE created_at < now() - make_interval(secs => $1)`, retention.Seconds())
	return err
}
