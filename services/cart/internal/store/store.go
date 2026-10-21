// Package store keeps carts in Redis: one hash per user per store,
// product_id -> qty, expiring a week after the last change.
package store

import (
	"context"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/itsnjstyle27/squirtle/services/cart/internal/domain"
)

// TTL is how long an untouched cart lives.
const TTL = 7 * 24 * time.Hour

// Redis implements domain.Repo.
type Redis struct{ RDB *redis.Client }

func key(userID, storeID string) string { return "cart:" + userID + ":" + storeID }

// Lines returns the stored lines.
func (r *Redis) Lines(ctx context.Context, userID, storeID string) ([]domain.Line, error) {
	m, err := r.RDB.HGetAll(ctx, key(userID, storeID)).Result()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Line, 0, len(m))
	for id, v := range m {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			out = append(out, domain.Line{ProductID: id, Qty: n})
		}
	}
	return out, nil
}

// Set writes one line (0 deletes it) and refreshes the TTL atomically.
func (r *Redis) Set(ctx context.Context, userID, storeID, productID string, qty int) error {
	k := key(userID, storeID)
	_, err := r.RDB.TxPipelined(ctx, func(p redis.Pipeliner) error {
		if qty == 0 {
			p.HDel(ctx, k, productID)
		} else {
			p.HSet(ctx, k, productID, qty)
		}
		p.Expire(ctx, k, TTL)
		return nil
	})
	return err
}

// Clear deletes the cart.
func (r *Redis) Clear(ctx context.Context, userID, storeID string) error {
	return r.RDB.Del(ctx, key(userID, storeID)).Err()
}
