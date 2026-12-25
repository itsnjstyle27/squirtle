// Package store implements identity's persistence with plain SQL over pgx.
package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/domain"
)

// Store is the pgx-backed domain.Repo.
type Store struct{ DB *pgxpool.Pool }

func notFound(err error) error {
	if postgres.IsNotFound(err) {
		return domain.ErrNotFound
	}
	return err
}

const challengeCols = `email, code_hash, expires_at, attempts, created_at`

func scanChallenge(row pgx.Row) (domain.Challenge, error) {
	var c domain.Challenge
	err := row.Scan(&c.Email, &c.CodeHash, &c.ExpiresAt, &c.Attempts, &c.CreatedAt)
	return c, notFound(err)
}

// GetChallenge implements domain.Repo.
func (s *Store) GetChallenge(ctx context.Context, email string) (domain.Challenge, error) {
	return scanChallenge(s.DB.QueryRow(ctx, `SELECT `+challengeCols+` FROM otp_challenges WHERE email = $1`, email))
}

// PutChallenge replaces any previous challenge for the email.
func (s *Store) PutChallenge(ctx context.Context, c domain.Challenge) error {
	_, err := s.DB.Exec(ctx, `
		INSERT INTO otp_challenges (email, code_hash, expires_at, attempts, created_at)
		VALUES ($1, $2, $3, 0, $4)
		ON CONFLICT (email) DO UPDATE
		   SET code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at,
		       attempts = 0, created_at = EXCLUDED.created_at`,
		c.Email, c.CodeHash, c.ExpiresAt, c.CreatedAt)
	return err
}

// CountAttempt implements domain.Repo.
func (s *Store) CountAttempt(ctx context.Context, email string) (domain.Challenge, error) {
	return scanChallenge(s.DB.QueryRow(ctx,
		`UPDATE otp_challenges SET attempts = attempts + 1 WHERE email = $1 RETURNING `+challengeCols, email))
}

// DeleteChallenge implements domain.Repo.
func (s *Store) DeleteChallenge(ctx context.Context, email string) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM otp_challenges WHERE email = $1`, email)
	return err
}

const userCols = `id, email, name, role, created_at`

func scanUser(row pgx.Row) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.CreatedAt)
	return u, notFound(err)
}

// UpsertUser returns the user with email, creating it with id if needed.
func (s *Store) UpsertUser(ctx context.Context, id, email string) (domain.User, error) {
	return scanUser(s.DB.QueryRow(ctx, `
		INSERT INTO users (id, email) VALUES ($1, $2)
		ON CONFLICT (email) DO UPDATE SET email = EXCLUDED.email
		RETURNING `+userCols, id, email))
}

// GetUser implements domain.Repo.
func (s *Store) GetUser(ctx context.Context, id string) (domain.User, error) {
	return scanUser(s.DB.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

// UpdateName implements domain.Repo.
func (s *Store) UpdateName(ctx context.Context, id, name string) (domain.User, error) {
	return scanUser(s.DB.QueryRow(ctx, `UPDATE users SET name = $2 WHERE id = $1 RETURNING `+userCols, id, name))
}

const addrCols = `id, user_id, label, line, lat, lng, created_at, house, floor, landmark, receiver_name, receiver_phone`

func scanAddress(row pgx.Row) (domain.Address, error) {
	var a domain.Address
	err := row.Scan(&a.ID, &a.UserID, &a.Label, &a.Line, &a.Lat, &a.Lng, &a.CreatedAt,
		&a.House, &a.Floor, &a.Landmark, &a.ReceiverName, &a.ReceiverPhone)
	return a, notFound(err)
}

// ListAddresses implements domain.Repo.
func (s *Store) ListAddresses(ctx context.Context, userID string) ([]domain.Address, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+addrCols+` FROM addresses WHERE user_id = $1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Address, error) { return scanAddress(r) })
}

// CreateAddress implements domain.Repo.
func (s *Store) CreateAddress(ctx context.Context, a domain.Address) (domain.Address, error) {
	return scanAddress(s.DB.QueryRow(ctx, `
		INSERT INTO addresses (id, user_id, label, line, lat, lng, house, floor, landmark, receiver_name, receiver_phone)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING `+addrCols, a.ID, a.UserID, a.Label, a.Line, a.Lat, a.Lng,
		a.House, a.Floor, a.Landmark, a.ReceiverName, a.ReceiverPhone))
}

// UpdateAddress implements domain.Repo.
func (s *Store) UpdateAddress(ctx context.Context, a domain.Address) (domain.Address, error) {
	return scanAddress(s.DB.QueryRow(ctx, `
		UPDATE addresses SET label = $3, line = $4, lat = $5, lng = $6, house = $7, floor = $8,
		       landmark = $9, receiver_name = $10, receiver_phone = $11, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING `+addrCols, a.ID, a.UserID, a.Label, a.Line, a.Lat, a.Lng,
		a.House, a.Floor, a.Landmark, a.ReceiverName, a.ReceiverPhone))
}

// DeleteAddress implements domain.Repo.
func (s *Store) DeleteAddress(ctx context.Context, userID, id string) error {
	tag, err := s.DB.Exec(ctx, `DELETE FROM addresses WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return notFound(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// GetAddress implements domain.Repo.
func (s *Store) GetAddress(ctx context.Context, userID, id string) (domain.Address, error) {
	return scanAddress(s.DB.QueryRow(ctx, `SELECT `+addrCols+` FROM addresses WHERE id = $1 AND user_id = $2`, id, userID))
}

// SigningKeys returns every key, newest first, creating the first one on a
// fresh database. The table lock makes replicas that start together agree on
// one key: without it each would sign with a key the others don't publish.
func (s *Store) SigningKeys(ctx context.Context) ([]domain.SigningKey, error) {
	keys, err := s.loadKeys(ctx)
	if err != nil || len(keys) > 0 {
		return keys, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	kidBytes := make([]byte, 8)
	if _, err := rand.Read(kidBytes); err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE signing_keys IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO signing_keys (kid, private_key) SELECT $1, $2 WHERE NOT EXISTS (SELECT 1 FROM signing_keys)`,
			hex.EncodeToString(kidBytes), priv.Seed())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("create signing key: %w", err)
	}
	return s.loadKeys(ctx)
}

func (s *Store) loadKeys(ctx context.Context) ([]domain.SigningKey, error) {
	rows, err := s.DB.Query(ctx, `SELECT kid, private_key FROM signing_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.SigningKey, error) {
		var k domain.SigningKey
		var seed []byte
		if err := r.Scan(&k.KID, &seed); err != nil {
			return k, err
		}
		if len(seed) != ed25519.SeedSize {
			return k, fmt.Errorf("signing key %s: bad seed length", k.KID)
		}
		k.Private = ed25519.NewKeyFromSeed(seed)
		return k, nil
	})
}
