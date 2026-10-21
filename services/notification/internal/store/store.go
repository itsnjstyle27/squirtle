// Package store persists notifications, the order index and dead letters.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/services/notification/internal/hub"
)

// Store wraps the pool.
type Store struct{ DB *pgxpool.Pool }

// IndexOrder remembers an order's owner and store.
func (s *Store) IndexOrder(ctx context.Context, tx pgx.Tx, orderID, userID, storeID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO order_index (order_id, user_id, store_id) VALUES ($1, $2, $3)
		ON CONFLICT (order_id) DO UPDATE SET user_id = EXCLUDED.user_id, store_id = EXCLUDED.store_id, updated_at = now()`,
		orderID, userID, storeID)
	return err
}

// Owner looks up an order's user and store.
func (s *Store) Owner(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, orderID string,
) (userID, storeID string, err error) {
	err = q.QueryRow(ctx, `SELECT user_id, store_id FROM order_index WHERE order_id = $1`, orderID).Scan(&userID, &storeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return userID, storeID, err
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Save stores a notification and returns its id (the SSE event id).
func (s *Store) Save(ctx context.Context, tx pgx.Tx, m hub.Message, orderID string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO notifications (user_id, store_id, order_id, type, payload) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		nullable(m.UserID), nullable(m.StoreID), nullable(orderID), m.Type, m.Data).Scan(&id)
	return id, err
}

// Since returns a user's notifications after lastID (replay on reconnect).
func (s *Store) Since(ctx context.Context, userID string, lastID int64, limit int) ([]hub.Message, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id, type, COALESCE(store_id, ''), payload FROM notifications
		WHERE user_id = $1 AND id > $2 AND created_at > now() - interval '1 hour'
		ORDER BY id LIMIT $3`, userID, lastID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (hub.Message, error) {
		m := hub.Message{UserID: userID}
		err := r.Scan(&m.ID, &m.Type, &m.StoreID, &m.Data)
		return m, err
	})
}

// DeadLetter is a message a consumer gave up on.
type DeadLetter struct {
	ID            int64      `json:"id"`
	ConsumerGroup string     `json:"consumer_group"`
	Topic         string     `json:"original_topic"`
	Partition     int        `json:"original_partition"`
	Offset        int64      `json:"original_offset"`
	EventType     *string    `json:"event_type"`
	EventID       *string    `json:"event_id"`
	Error         string     `json:"error"`
	Attempts      int        `json:"attempts"`
	FailedAt      *time.Time `json:"failed_at"`
	Key           *string    `json:"key"`
	Value         string     `json:"value"`
	TraceID       *string    `json:"trace_id"`
	ReceivedAt    time.Time  `json:"received_at"`
}

// SaveDeadLetter stores a DLQ record once per original position.
func (s *Store) SaveDeadLetter(ctx context.Context, d DeadLetter) (bool, error) {
	tag, err := s.DB.Exec(ctx, `
		INSERT INTO dead_letters (consumer_group, original_topic, original_partition, original_offset, event_type, event_id,
		                          error, attempts, failed_at, message_key, message_value, trace_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (consumer_group, original_topic, original_partition, original_offset) DO NOTHING`,
		d.ConsumerGroup, d.Topic, d.Partition, d.Offset, d.EventType, d.EventID, d.Error, d.Attempts, d.FailedAt, d.Key, d.Value, d.TraceID)
	return tag.RowsAffected() == 1, err
}

// DeadLetters lists the newest dead letters.
func (s *Store) DeadLetters(ctx context.Context, limit int) ([]DeadLetter, int, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM dead_letters`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.Query(ctx, `
		SELECT id, consumer_group, original_topic, original_partition, original_offset, event_type, event_id, error,
		       attempts, failed_at, message_key, message_value, trace_id, received_at
		FROM dead_letters ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DeadLetter, error) {
		var d DeadLetter
		err := r.Scan(&d.ID, &d.ConsumerGroup, &d.Topic, &d.Partition, &d.Offset, &d.EventType, &d.EventID, &d.Error,
			&d.Attempts, &d.FailedAt, &d.Key, &d.Value, &d.TraceID, &d.ReceivedAt)
		return d, err
	})
	return list, total, err
}

// Prune deletes old notifications (they only matter for reconnect replay).
func (s *Store) Prune(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM notifications WHERE created_at < now() - interval '1 day'`)
	return err
}

// Envelope payload helpers.

// Refs are the routing fields common to most payloads.
type Refs struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	StoreID string `json:"store_id"`
}

// ParseRefs extracts routing fields from a payload.
func ParseRefs(payload json.RawMessage) Refs {
	var r Refs
	_ = json.Unmarshal(payload, &r)
	return r
}
