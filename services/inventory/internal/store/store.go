// Package store implements inventory persistence. The interesting part is
// Reserve: one conditional UPDATE per line inside one transaction, so stock
// can never be oversold no matter how many checkouts race.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/domain"
)

// Store is inventory's database access.
type Store struct {
	DB      *pgxpool.Pool
	HoldTTL time.Duration
}

// Stores returns every active store.
func (s *Store) Stores(ctx context.Context) ([]domain.Store, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, address, lat, lng, radius_m FROM stores WHERE active ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Store, error) {
		var st domain.Store
		err := r.Scan(&st.ID, &st.Name, &st.Address, &st.Lat, &st.Lng, &st.RadiusM)
		return st, err
	})
}

// StoreExists reports whether id is an active store.
func (s *Store) StoreExists(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stores WHERE id = $1 AND active)`, id).Scan(&ok)
	return ok, err
}

// Availability returns available units per product. An empty productIDs
// means every product at the store.
func (s *Store) Availability(ctx context.Context, storeID string, productIDs []string) (map[string]int, error) {
	if productIDs == nil {
		productIDs = []string{} // nil would encode as NULL and match nothing
	}
	rows, err := s.DB.Query(ctx, `
		SELECT product_id, on_hand - reserved FROM stock
		WHERE store_id = $1 AND (cardinality($2::text[]) = 0 OR product_id = ANY($2))`, storeID, productIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// Levels returns on_hand/reserved/available for every product at a store.
func (s *Store) Levels(ctx context.Context, storeID string) ([]domain.StockLevel, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT product_id, on_hand, reserved, on_hand - reserved, updated_at
		FROM stock WHERE store_id = $1 ORDER BY product_id`, storeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.StockLevel, error) {
		var l domain.StockLevel
		err := r.Scan(&l.ProductID, &l.OnHand, &l.Reserved, &l.Available, &l.UpdatedAt)
		return l, err
	})
}

// Adjust changes on_hand by delta (a delivery, a count correction) and records
// who did it. A product new to the store starts at zero. It refuses to push
// on_hand below the units already reserved.
func (s *Store) Adjust(ctx context.Context, storeID, productID string, delta int, reason, actor string) (domain.StockLevel, error) {
	var lvl domain.StockLevel
	if ok, err := s.StoreExists(ctx, storeID); err != nil {
		return lvl, err
	} else if !ok {
		return lvl, domain.ErrNotFound
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO stock (store_id, product_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, storeID, productID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			UPDATE stock SET on_hand = on_hand + $3, updated_at = now()
			WHERE store_id = $1 AND product_id = $2 AND on_hand + $3 >= reserved
			RETURNING product_id, on_hand, reserved, on_hand - reserved, updated_at`,
			storeID, productID, delta).Scan(&lvl.ProductID, &lvl.OnHand, &lvl.Reserved, &lvl.Available, &lvl.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrBelowReserved
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO stock_adjustments (store_id, product_id, delta, reason, actor) VALUES ($1, $2, $3, $4, $5)`,
			storeID, productID, delta, reason, actor)
		return err
	})
	return lvl, err
}

func traceID(ctx context.Context) *string {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		id := sc.TraceID().String()
		return &id
	}
	return nil
}

func enqueue(ctx context.Context, tx pgx.Tx, storeID, eventType string, payload any) error {
	env, err := events.New(ctx, eventType, 1, payload)
	if err != nil {
		return err
	}
	return outbox.Enqueue(ctx, tx, kafka.TopicInventory, storeID, env)
}

// Reserve places a hold for every line, or for none.
//
// Each line runs `UPDATE stock SET reserved = reserved + qty WHERE ... AND
// on_hand - reserved >= qty`. Under concurrency Postgres re-checks that WHERE
// clause against the newest row version after waiting for the row lock, so
// two buyers can never both take the last unit. Any short line rolls back the
// whole transaction. Lines are locked in product order (see NormalizeLines),
// so concurrent reservations cannot deadlock.
//
// Idempotent by orderID: a retry returns the existing hold.
func (s *Store) Reserve(ctx context.Context, orderID, storeID string, lines []domain.Line) (domain.ReserveResult, error) {
	lines, err := domain.NormalizeLines(lines)
	if err != nil {
		return domain.ReserveResult{}, err
	}
	if existing, ok, err := s.existingHold(ctx, orderID); err != nil || ok {
		return existing, err
	}

	var res domain.ReserveResult
	var short []domain.Line
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		id := uuid.Must(uuid.NewV7()).String()
		var expires time.Time
		err := tx.QueryRow(ctx, `
			INSERT INTO reservations (id, order_id, store_id, status, expires_at, trace_id)
			VALUES ($1, $2, $3, 'ACTIVE', now() + make_interval(secs => $4), $5)
			ON CONFLICT (order_id) DO NOTHING
			RETURNING expires_at`, id, orderID, storeID, s.HoldTTL.Seconds(), traceID(ctx)).Scan(&expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return errConcurrentReserve // a duplicate request won the race
		}
		if err != nil {
			return err
		}

		for _, l := range lines {
			tag, err := tx.Exec(ctx, `
				UPDATE stock SET reserved = reserved + $3, updated_at = now()
				WHERE store_id = $1 AND product_id = $2 AND on_hand - reserved >= $3`,
				storeID, l.ProductID, l.Qty)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				short = append(short, l) // keep checking so we can report every shortage
			}
		}
		if len(short) > 0 {
			return errInsufficient
		}

		for _, l := range lines {
			if _, err := tx.Exec(ctx,
				`INSERT INTO reservation_items (reservation_id, product_id, qty) VALUES ($1, $2, $3)`,
				id, l.ProductID, l.Qty); err != nil {
				return err
			}
		}
		res = domain.ReserveResult{Reserved: true, ReservationID: id, ExpiresAt: expires}
		return enqueue(ctx, tx, storeID, "StockReserved", domain.StockReserved{
			ReservationID: id, OrderID: orderID, StoreID: storeID, Items: lines, ExpiresAt: expires,
		})
	})

	switch {
	case errors.Is(err, errConcurrentReserve):
		existing, _, err := s.existingHold(ctx, orderID)
		return existing, err
	case errors.Is(err, errInsufficient):
		return s.recordShortage(ctx, orderID, storeID, short)
	case err != nil:
		return domain.ReserveResult{}, fmt.Errorf("reserve: %w", err)
	}
	return res, nil
}

var (
	errInsufficient      = errors.New("insufficient stock")
	errConcurrentReserve = errors.New("concurrent reserve")
)

func (s *Store) existingHold(ctx context.Context, orderID string) (domain.ReserveResult, bool, error) {
	var id string
	var expires *time.Time
	err := s.DB.QueryRow(ctx, `SELECT id, expires_at FROM reservations WHERE order_id = $1`, orderID).Scan(&id, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ReserveResult{}, false, nil
	}
	if err != nil {
		return domain.ReserveResult{}, false, err
	}
	res := domain.ReserveResult{Reserved: true, ReservationID: id}
	if expires != nil {
		res.ExpiresAt = *expires
	}
	return res, true, nil
}

// recordShortage reports current availability for the short lines and emits
// StockReservationFailed. It runs after the reservation rolled back, so the
// numbers may already have moved; they are informational.
func (s *Store) recordShortage(ctx context.Context, orderID, storeID string, short []domain.Line) (domain.ReserveResult, error) {
	ids := make([]string, len(short))
	for i, l := range short {
		ids[i] = l.ProductID
	}
	avail, err := s.Availability(ctx, storeID, ids)
	if err != nil {
		return domain.ReserveResult{}, err
	}
	res := domain.ReserveResult{}
	for _, l := range short {
		res.Shortages = append(res.Shortages, domain.Shortage{ProductID: l.ProductID, Requested: l.Qty, Available: max(avail[l.ProductID], 0)})
	}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		return enqueue(ctx, tx, storeID, "StockReservationFailed", domain.StockReservationFailed{
			OrderID: orderID, StoreID: storeID, Shortages: res.Shortages,
		})
	})
	return res, err
}

// ConfirmHold clears the expiry of an active hold once its order is paid. A
// hold already converted counts as confirmed (idempotent retry).
func (s *Store) ConfirmHold(ctx context.Context, orderID string) error {
	tag, err := s.DB.Exec(ctx, `
		UPDATE reservations SET expires_at = NULL, confirmed_at = COALESCE(confirmed_at, now())
		WHERE order_id = $1 AND status = 'ACTIVE'`, orderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	status, err := s.holdStatus(ctx, s.DB, orderID)
	if err != nil {
		return err
	}
	if status == domain.HoldConverted {
		return nil
	}
	return domain.ErrHoldNotActive
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Store) holdStatus(ctx context.Context, q querier, orderID string) (string, error) {
	var status string
	err := q.QueryRow(ctx, `SELECT status FROM reservations WHERE order_id = $1`, orderID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return status, err
}

func holdItems(ctx context.Context, tx pgx.Tx, reservationID string) ([]domain.Line, error) {
	rows, err := tx.Query(ctx,
		`SELECT product_id, qty FROM reservation_items WHERE reservation_id = $1 ORDER BY product_id`, reservationID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Line, error) {
		var l domain.Line
		err := r.Scan(&l.ProductID, &l.Qty)
		return l, err
	})
}

// CommitHold converts a hold when its order is packed. All held units leave
// on_hand: picked ones were sold, missing ones never physically existed. A
// line with missing units also means the shelf is empty, so its available
// stock is set to zero and the write-off is recorded.
func (s *Store) CommitHold(ctx context.Context, orderID string, picked map[string]int) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id, storeID, status string
		err := tx.QueryRow(ctx,
			`SELECT id, store_id, status FROM reservations WHERE order_id = $1 FOR UPDATE`, orderID).
			Scan(&id, &storeID, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		switch status {
		case domain.HoldConverted:
			return nil
		case domain.HoldReleased:
			return domain.ErrHoldNotActive
		}
		items, err := holdItems(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, l := range items {
			if _, err := tx.Exec(ctx, `
				UPDATE stock SET on_hand = on_hand - $3, reserved = reserved - $3, updated_at = now()
				WHERE store_id = $1 AND product_id = $2`, storeID, l.ProductID, l.Qty); err != nil {
				return err
			}
			if got, ok := picked[l.ProductID]; ok && got >= l.Qty {
				continue
			}
			var before, after int
			if err := tx.QueryRow(ctx, `
				WITH old AS (SELECT on_hand FROM stock WHERE store_id = $1 AND product_id = $2 FOR UPDATE)
				UPDATE stock s SET on_hand = s.reserved, updated_at = now()
				FROM old WHERE s.store_id = $1 AND s.product_id = $2
				RETURNING old.on_hand, s.on_hand`, storeID, l.ProductID).Scan(&before, &after); err != nil {
				return err
			}
			if after != before {
				if _, err := tx.Exec(ctx, `
					INSERT INTO stock_adjustments (store_id, product_id, delta, reason, actor)
					VALUES ($1, $2, $3, 'picker_stockout', $4)`, storeID, l.ProductID, after-before, "order:"+orderID); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(ctx,
			`UPDATE reservations SET status = 'CONVERTED', expires_at = NULL, closed_at = now() WHERE id = $1`, id)
		return err
	})
}

// ReleaseHold returns an active hold's units to available stock and emits
// StockReleased. It reports false when there was nothing active to release
// (already released, converted, or never reserved): safe to call repeatedly.
func (s *Store) ReleaseHold(ctx context.Context, orderID, reason string) (released bool, status string, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id, storeID string
		err := tx.QueryRow(ctx, `
			UPDATE reservations SET status = 'RELEASED', release_reason = $2, closed_at = now()
			WHERE order_id = $1 AND status = 'ACTIVE'
			RETURNING id, store_id`, orderID, reason).Scan(&id, &storeID)
		if errors.Is(err, pgx.ErrNoRows) {
			status, err = s.holdStatus(ctx, tx, orderID)
			if errors.Is(err, domain.ErrNotFound) {
				status, err = "NONE", nil
			}
			return err
		}
		if err != nil {
			return err
		}
		released, status = true, domain.HoldReleased
		return releaseItems(ctx, tx, id, orderID, storeID, reason)
	})
	return released, status, err
}

func releaseItems(ctx context.Context, tx pgx.Tx, reservationID, orderID, storeID, reason string) error {
	items, err := holdItems(ctx, tx, reservationID)
	if err != nil {
		return err
	}
	for _, l := range items {
		if _, err := tx.Exec(ctx, `
			UPDATE stock SET reserved = reserved - $3, updated_at = now()
			WHERE store_id = $1 AND product_id = $2`, storeID, l.ProductID, l.Qty); err != nil {
			return err
		}
	}
	return enqueue(ctx, tx, storeID, "StockReleased", domain.StockReleased{
		ReservationID: reservationID, OrderID: orderID, StoreID: storeID, Items: items, Reason: reason,
	})
}

// SweepExpired releases up to limit ACTIVE holds whose TTL has passed and
// returns how many it released. Each hold is its own transaction, so stock
// rows are only ever locked in product order (see Reserve).
func (s *Store) SweepExpired(ctx context.Context, limit int) (int, error) {
	for n := range limit {
		released, err := s.releaseOldestExpired(ctx)
		if err != nil || !released {
			return n, err
		}
	}
	return limit, nil
}

// releaseOldestExpired releases one expired hold and reports whether there was
// one. SKIP LOCKED lets several sweepers (replicas) work side by side, and
// skips holds that a ConfirmHold or ReleaseHold call currently has locked:
// whoever holds the row lock decides that hold's fate.
func (s *Store) releaseOldestExpired(ctx context.Context) (released bool, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id, orderID, storeID string
		err := tx.QueryRow(ctx, `
			UPDATE reservations SET status = 'RELEASED', release_reason = $1, closed_at = now()
			WHERE id = (SELECT id FROM reservations WHERE status = 'ACTIVE' AND expires_at < now()
			            ORDER BY expires_at LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id, order_id, store_id`, domain.ReasonExpired).Scan(&id, &orderID, &storeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		released = true
		return releaseItems(ctx, tx, id, orderID, storeID, domain.ReasonExpired)
	})
	return released, err
}

// Holds lists holds for operators. stuckOnly keeps ACTIVE holds whose expiry
// passed more than grace ago.
func (s *Store) Holds(ctx context.Context, storeID, status string, stuckOnly bool, grace time.Duration, limit int) ([]domain.Hold, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT r.id, r.order_id, r.store_id, r.status, r.expires_at, r.release_reason, r.trace_id, r.created_at,
		       COALESCE(json_agg(json_build_object('product_id', i.product_id, 'qty', i.qty)) FILTER (WHERE i.product_id IS NOT NULL), '[]')
		FROM reservations r LEFT JOIN reservation_items i ON i.reservation_id = r.id
		WHERE ($1 = '' OR r.store_id = $1) AND ($2 = '' OR r.status = $2)
		  AND (NOT $3 OR (r.status = 'ACTIVE' AND r.expires_at < now() - make_interval(secs => $4)))
		GROUP BY r.id ORDER BY r.created_at DESC LIMIT $5`,
		storeID, status, stuckOnly, grace.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Hold, error) {
		var h domain.Hold
		err := r.Scan(&h.ID, &h.OrderID, &h.StoreID, &h.Status, &h.ExpiresAt, &h.ReleaseReason, &h.TraceID, &h.CreatedAt, &h.Items)
		return h, err
	})
}

// HoldStats counts holds by status.
func (s *Store) HoldStats(ctx context.Context, grace time.Duration) (domain.HoldStats, error) {
	var st domain.HoldStats
	err := s.DB.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE status = 'ACTIVE'),
		       count(*) FILTER (WHERE status = 'CONVERTED'),
		       count(*) FILTER (WHERE status = 'RELEASED'),
		       count(*) FILTER (WHERE status = 'ACTIVE' AND expires_at < now() - make_interval(secs => $1))
		FROM reservations`, grace.Seconds()).Scan(&st.Total, &st.Active, &st.Converted, &st.Released, &st.Stuck)
	return st, err
}

// ReservedMismatch is a stock row whose reserved count disagrees with the sum
// of its ACTIVE holds.
type ReservedMismatch struct {
	StoreID    string `json:"store_id"`
	ProductID  string `json:"product_id"`
	Reserved   int    `json:"reserved"`
	HeldUnits  int    `json:"held_units"`
	OnHand     int    `json:"on_hand"`
	Negative   bool   `json:"negative"`
	Oversold   bool   `json:"oversold"`
	Difference int    `json:"difference"`
}

// Reconcile checks the stock invariants: reserved equals the units in ACTIVE
// holds, nothing is negative, and reserved never exceeds on_hand.
func (s *Store) Reconcile(ctx context.Context) ([]ReservedMismatch, error) {
	rows, err := s.DB.Query(ctx, `
		WITH held AS (
			SELECT r.store_id, i.product_id, sum(i.qty)::int AS units
			FROM reservations r JOIN reservation_items i ON i.reservation_id = r.id
			WHERE r.status = 'ACTIVE' GROUP BY 1, 2
		)
		SELECT s.store_id, s.product_id, s.reserved, COALESCE(h.units, 0), s.on_hand
		FROM stock s LEFT JOIN held h USING (store_id, product_id)
		WHERE s.reserved <> COALESCE(h.units, 0) OR s.reserved < 0 OR s.on_hand < 0 OR s.reserved > s.on_hand`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReservedMismatch, error) {
		var m ReservedMismatch
		err := r.Scan(&m.StoreID, &m.ProductID, &m.Reserved, &m.HeldUnits, &m.OnHand)
		m.Negative = m.Reserved < 0 || m.OnHand < 0
		m.Oversold = m.Reserved > m.OnHand
		m.Difference = m.Reserved - m.HeldUnits
		return m, err
	})
}
