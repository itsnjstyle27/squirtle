// Package store implements fulfilment persistence: pick tasks, the rider
// pool and deliveries. Every state change is a conditional update, so two
// operators clicking at once (or two assigner replicas) cannot both win.
package store

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/domain"
)

// Store wraps the pool.
type Store struct{ DB *pgxpool.Pool }

type dbtx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func emit(ctx context.Context, tx pgx.Tx, orderID, eventType string, payload any) error {
	env, err := events.New(ctx, eventType, 1, payload)
	if err != nil {
		return err
	}
	return outbox.Enqueue(ctx, tx, kafka.TopicFulfilment, orderID, env)
}

// CreateTask stores a pick task from OrderConfirmed (idempotent).
func (s *Store) CreateTask(ctx context.Context, tx pgx.Tx, oc domain.OrderConfirmed) error {
	tag, err := tx.Exec(ctx, `
		INSERT INTO pick_tasks (order_id, user_id, store_id, store_name, store_lat, store_lng, customer_name,
		                        address_label, address_line, address_lat, address_lng, status, eta_minutes,
		                        placed_at, payment_method, total_paise, tip_paise, instructions, delivery_note,
		                        address_house, address_floor, address_landmark, receiver_phone)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'QUEUED',$12,
		        COALESCE($13, now()),$14,$15,$16,$17,$18,$19,$20,$21,$22)
		ON CONFLICT (order_id) DO NOTHING`,
		oc.OrderID, oc.UserID, oc.StoreID, oc.Store.Name, oc.Store.Lat, oc.Store.Lng, oc.CustomerName,
		oc.Address.Label, oc.Address.Line, oc.Address.Lat, oc.Address.Lng, max(oc.ETAMinutes, 1),
		placedAt(oc.PlacedAt), method(oc.PaymentMethod), oc.TotalPaise, oc.TipPaise, nonNil(oc.Instructions), oc.DeliveryNote,
		oc.Address.House, oc.Address.Floor, oc.Address.Landmark, oc.Address.ReceiverPhone)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	for _, it := range oc.Items {
		if _, err := tx.Exec(ctx, `
			INSERT INTO pick_items (order_id, product_id, name, unit, emoji, qty, unit_price_paise) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			oc.OrderID, it.ProductID, it.Name, it.Unit, it.Emoji, it.Qty, it.UnitPricePaise); err != nil {
			return err
		}
	}
	return nil
}

// CancelForOrder stops work on a cancelled order: an unpacked task is
// cancelled; a packed one whose rider has not left gets its rider released.
// Once the rider is on the road, the delivery completes.
func (s *Store) CancelForOrder(ctx context.Context, tx pgx.Tx, orderID string) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM pick_tasks WHERE order_id = $1 FOR UPDATE`, orderID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // never confirmed to this store
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE pick_tasks SET status = 'CANCELLED', updated_at = now()
		WHERE order_id = $1 AND status IN ('QUEUED', 'PICKING', 'PICKED', 'PACKED')`, orderID); err != nil {
		return err
	}
	var riderID string
	err = tx.QueryRow(ctx, `
		UPDATE deliveries SET status = 'CANCELLED' WHERE order_id = $1 AND status = 'ASSIGNED' RETURNING rider_id`,
		orderID).Scan(&riderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE riders SET status = 'AVAILABLE', current_order_id = NULL, version = version + 1, updated_at = now()
		WHERE id = $1 AND current_order_id = $2`, riderID, orderID)
	return err
}

const taskCols = `t.order_id, t.store_id, t.store_name, t.store_lat, t.store_lng, t.customer_name,
	t.address_label, t.address_line, t.address_lat, t.address_lng, t.status, t.eta_minutes, t.created_at, t.updated_at,
	COALESCE(t.placed_at, t.created_at), t.payment_method, t.total_paise, t.tip_paise, t.instructions, t.delivery_note,
	t.address_house, t.address_floor, t.address_landmark, t.receiver_phone`

func scanTask(row pgx.Row) (domain.Task, error) {
	var t domain.Task
	err := row.Scan(&t.OrderID, &t.StoreID, &t.StoreName, &t.StoreLat, &t.StoreLng, &t.CustomerName,
		&t.AddressLabel, &t.AddressLine, &t.AddressLat, &t.AddressLng, &t.Status, &t.ETAMinutes, &t.CreatedAt, &t.UpdatedAt,
		&t.PlacedAt, &t.PaymentMethod, &t.TotalPaise, &t.TipPaise, &t.Instructions, &t.DeliveryNote,
		&t.AddressHouse, &t.AddressFloor, &t.AddressLandmark, &t.ReceiverPhone)
	if postgres.IsNotFound(err) {
		return t, domain.ErrNotFound
	}
	return t, err
}

func (s *Store) items(ctx context.Context, q dbtx, orderID string) ([]domain.Item, error) {
	rows, err := q.Query(ctx, `
		SELECT product_id, name, unit, emoji, qty, picked_qty, unit_price_paise FROM pick_items WHERE order_id = $1 ORDER BY name`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Item, error) {
		var it domain.Item
		err := r.Scan(&it.ProductID, &it.Name, &it.Unit, &it.Emoji, &it.Qty, &it.PickedQty, &it.UnitPricePaise)
		return it, err
	})
}

const deliveryCols = `d.order_id, d.rider_id, r.name, d.status, d.from_lat, d.from_lng, d.to_lat, d.to_lng,
	d.duration_s, d.assigned_at, d.started_at, d.delivered_at`

func scanDelivery(row pgx.Row) (domain.Delivery, error) {
	var d domain.Delivery
	err := row.Scan(&d.OrderID, &d.RiderID, &d.RiderName, &d.Status, &d.FromLat, &d.FromLng, &d.ToLat, &d.ToLng,
		&d.DurationS, &d.AssignedAt, &d.StartedAt, &d.DeliveredAt)
	if postgres.IsNotFound(err) {
		return d, domain.ErrNotFound
	}
	return d, err
}

func (s *Store) delivery(ctx context.Context, q dbtx, orderID string) (*domain.Delivery, error) {
	d, err := scanDelivery(q.QueryRow(ctx,
		`SELECT `+deliveryCols+` FROM deliveries d JOIN riders r ON r.id = d.rider_id WHERE d.order_id = $1`, orderID))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// Task returns one pick task with items and delivery.
func (s *Store) Task(ctx context.Context, orderID string) (domain.Task, error) {
	return s.task(ctx, s.DB, orderID)
}

func (s *Store) task(ctx context.Context, q dbtx, orderID string) (domain.Task, error) {
	t, err := scanTask(q.QueryRow(ctx, `SELECT `+taskCols+` FROM pick_tasks t WHERE t.order_id = $1`, orderID))
	if err != nil {
		return t, err
	}
	err = s.load(ctx, q, &t)
	return t, err
}

// load fills in a task's items, the cash due and the delivery.
func (s *Store) load(ctx context.Context, q dbtx, t *domain.Task) (err error) {
	if t.Items, err = s.items(ctx, q, t.OrderID); err != nil {
		return err
	}
	t.CashToCollect = domain.CashDue(t.PaymentMethod, t.TotalPaise, t.Items)
	t.Delivery, err = s.delivery(ctx, q, t.OrderID)
	return err
}

// ActiveTasks lists the store's queue: everything not yet handed to a rider
// on the road (or finished), oldest first.
func (s *Store) ActiveTasks(ctx context.Context, storeID string) ([]domain.Task, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT `+taskCols+` FROM pick_tasks t LEFT JOIN deliveries d ON d.order_id = t.order_id
		WHERE ($1 = '' OR t.store_id = $1)
		  AND (t.status IN ('QUEUED', 'PICKING', 'PICKED')
		       OR (t.status = 'PACKED' AND (d.order_id IS NULL OR d.status = 'ASSIGNED')))
		ORDER BY t.created_at`, storeID)
	if err != nil {
		return nil, err
	}
	tasks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Task, error) { return scanTask(r) })
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if err := s.load(ctx, s.DB, &tasks[i]); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

// transition moves a task from one status to the next, or explains why not.
func (s *Store) transition(ctx context.Context, q dbtx, orderID, from, to, stamp string) error {
	extra := ""
	if stamp != "" {
		extra = ", " + stamp + " = now()"
	}
	tag, err := q.Exec(ctx, `UPDATE pick_tasks SET status = $3, updated_at = now()`+extra+`
		WHERE order_id = $1 AND status = $2`, orderID, from, to)
	if postgres.IsNotFound(err) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var cur string
	if err := q.QueryRow(ctx, `SELECT status FROM pick_tasks WHERE order_id = $1`, orderID).Scan(&cur); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return fmt.Errorf("%w: task is %s, expected %s", domain.ErrWrongState, cur, from)
}

// StartPicking moves QUEUED -> PICKING.
func (s *Store) StartPicking(ctx context.Context, orderID string) error {
	return s.transition(ctx, s.DB, orderID, domain.TaskQueued, domain.TaskPicking, "")
}

// SetPicked records how many units of a product the picker found.
func (s *Store) SetPicked(ctx context.Context, orderID, productID string, picked int) error {
	tag, err := s.DB.Exec(ctx, `
		UPDATE pick_items i SET picked_qty = $3
		FROM pick_tasks t
		WHERE i.order_id = $1 AND i.product_id = $2 AND t.order_id = i.order_id
		  AND t.status = 'PICKING' AND $3 BETWEEN 0 AND i.qty`, orderID, productID, picked)
	if postgres.IsNotFound(err) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	t, err := s.Task(ctx, orderID)
	if err != nil {
		return err
	}
	if t.Status != domain.TaskPicking {
		return fmt.Errorf("%w: task is %s", domain.ErrWrongState, t.Status)
	}
	for _, it := range t.Items {
		if it.ProductID == productID {
			return domain.ErrBadQty
		}
	}
	return domain.ErrNotFound
}

func linesOf(items []domain.Item) ([]domain.PickedLine, int) {
	lines := make([]domain.PickedLine, len(items))
	total := 0
	for i, it := range items {
		n := 0
		if it.PickedQty != nil {
			n = *it.PickedQty
		}
		total += n
		lines[i] = domain.PickedLine{ProductID: it.ProductID, Qty: it.Qty, PickedQty: n}
	}
	return lines, total
}

// CompletePicking moves PICKING -> PICKED once every item is marked, and
// publishes OrderPicked (the order saga refunds anything missing).
func (s *Store) CompletePicking(ctx context.Context, orderID string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		t, err := scanTask(tx.QueryRow(ctx, `SELECT `+taskCols+` FROM pick_tasks t WHERE t.order_id = $1 FOR UPDATE`, orderID))
		if err != nil {
			return err
		}
		if t.Status != domain.TaskPicking {
			return fmt.Errorf("%w: task is %s", domain.ErrWrongState, t.Status)
		}
		items, err := s.items(ctx, tx, orderID)
		if err != nil {
			return err
		}
		for _, it := range items {
			if it.PickedQty == nil {
				return domain.ErrUnmarkedItems
			}
		}
		if err := s.transition(ctx, tx, orderID, domain.TaskPicking, domain.TaskPicked, "picked_at"); err != nil {
			return err
		}
		lines, _ := linesOf(items)
		return emit(ctx, tx, orderID, "OrderPicked", domain.OrderPicked{OrderID: orderID, StoreID: t.StoreID, Lines: lines})
	})
}

// Pack moves PICKED -> PACKED and publishes OrderPacked; the assigner then
// finds a rider.
func (s *Store) Pack(ctx context.Context, orderID string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		t, err := scanTask(tx.QueryRow(ctx, `SELECT `+taskCols+` FROM pick_tasks t WHERE t.order_id = $1 FOR UPDATE`, orderID))
		if err != nil {
			return err
		}
		items, err := s.items(ctx, tx, orderID)
		if err != nil {
			return err
		}
		lines, total := linesOf(items)
		if total == 0 {
			return fmt.Errorf("%w: nothing was picked, so there is nothing to pack", domain.ErrWrongState)
		}
		if err := s.transition(ctx, tx, orderID, domain.TaskPicked, domain.TaskPacked, "packed_at"); err != nil {
			return err
		}
		return emit(ctx, tx, orderID, "OrderPacked", domain.OrderPacked{OrderID: orderID, StoreID: t.StoreID, Lines: lines})
	})
}

// AssignWaiting gives each packed order without a rider the nearest free
// rider at its store. The lease is a compare-and-set on the rider's version:
// if another assigner (or a replica) took the rider first, the update
// matches nothing and we try the next one. Each round takes the oldest 50
// orders of every store, so a store without free riders cannot hold up the
// others. It returns how many orders got a rider and how many still wait.
func (s *Store) AssignWaiting(ctx context.Context) (assigned, waiting int, err error) {
	rows, err := s.DB.Query(ctx, `
		SELECT order_id FROM (
			SELECT t.order_id, t.packed_at, row_number() OVER (PARTITION BY t.store_id ORDER BY t.packed_at) AS place
			FROM pick_tasks t LEFT JOIN deliveries d ON d.order_id = t.order_id
			WHERE t.status = 'PACKED' AND d.order_id IS NULL) queue
		WHERE place <= 50 ORDER BY packed_at`)
	if err != nil {
		return 0, 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, 0, err
	}
	for _, id := range ids {
		ok, err := s.assignOne(ctx, id)
		if err != nil {
			return assigned, waiting, err
		}
		if ok {
			assigned++
		} else {
			waiting++
		}
	}
	return assigned, waiting, nil
}

func (s *Store) assignOne(ctx context.Context, orderID string) (bool, error) {
	var ok bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		t, err := scanTask(tx.QueryRow(ctx, `SELECT `+taskCols+` FROM pick_tasks t WHERE t.order_id = $1 FOR UPDATE SKIP LOCKED`, orderID))
		if errors.Is(err, domain.ErrNotFound) {
			return nil // locked by another assigner
		}
		if err != nil {
			return err
		}
		if t.Status != domain.TaskPacked {
			return nil
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries WHERE order_id = $1)`, orderID).Scan(&exists); err != nil || exists {
			return err
		}
		riders, err := s.riders(ctx, tx, t.StoreID, domain.RiderAvailable)
		if err != nil {
			return err
		}
		for _, r := range domain.RankRiders(riders, t.StoreLat, t.StoreLng) {
			tag, err := tx.Exec(ctx, `
				UPDATE riders SET status = 'ASSIGNED', current_order_id = $2, version = version + 1, updated_at = now()
				WHERE id = $1 AND status = 'AVAILABLE' AND version = $3`, r.ID, orderID, r.Version)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue // lost the race for this rider; try the next nearest
			}
			code := domain.NewDeliveryCode()
			if _, err := tx.Exec(ctx, `
				INSERT INTO deliveries (order_id, rider_id, status, from_lat, from_lng, to_lat, to_lng, delivery_code)
				VALUES ($1, $2, 'ASSIGNED', $3, $4, $5, $6, $7)`,
				orderID, r.ID, t.StoreLat, t.StoreLng, t.AddressLat, t.AddressLng, code); err != nil {
				return err
			}
			ok = true
			return emit(ctx, tx, orderID, "RiderAssigned", domain.RiderAssigned{
				OrderID: orderID, StoreID: t.StoreID, Rider: domain.RiderRef{ID: r.ID, Name: r.Name, Phone: r.Phone},
				DeliveryCode: code,
			})
		}
		return nil // nobody free right now; try again on the next tick
	})
	return ok, err
}

const riderCols = `id, store_id, name, phone, status, current_order_id, lat, lng, version, updated_at`

func (s *Store) riders(ctx context.Context, q dbtx, storeID, status string) ([]domain.Rider, error) {
	rows, err := q.Query(ctx, `SELECT `+riderCols+` FROM riders
		WHERE ($1 = '' OR store_id = $1) AND ($2 = '' OR status = $2) ORDER BY store_id, name`, storeID, status)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Rider, error) {
		var x domain.Rider
		err := r.Scan(&x.ID, &x.StoreID, &x.Name, &x.Phone, &x.Status, &x.CurrentOrderID, &x.Lat, &x.Lng, &x.Version, &x.UpdatedAt)
		return x, err
	})
}

// Riders lists riders (optionally for one store).
func (s *Store) Riders(ctx context.Context, storeID string) ([]domain.Rider, error) {
	return s.riders(ctx, s.DB, storeID, "")
}

// Deliveries lists active deliveries (optionally for one store).
func (s *Store) Deliveries(ctx context.Context, storeID string) ([]domain.Delivery, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT `+deliveryCols+` FROM deliveries d JOIN riders r ON r.id = d.rider_id
		WHERE d.status IN ('ASSIGNED', 'OUT_FOR_DELIVERY') AND ($1 = '' OR r.store_id = $1)
		ORDER BY d.assigned_at`, storeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Delivery, error) { return scanDelivery(r) })
}

// StartDelivery sends the rider out: ASSIGNED -> OUT_FOR_DELIVERY.
func (s *Store) StartDelivery(ctx context.Context, orderID string, speedKmh float64) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		d, err := scanDelivery(tx.QueryRow(ctx,
			`SELECT `+deliveryCols+` FROM deliveries d JOIN riders r ON r.id = d.rider_id WHERE d.order_id = $1 FOR UPDATE OF d`, orderID))
		if err != nil {
			return err
		}
		if d.Status != domain.DeliveryAssigned {
			return fmt.Errorf("%w: delivery is %s", domain.ErrWrongState, d.Status)
		}
		dur := domain.RideDuration(d.FromLat, d.FromLng, d.ToLat, d.ToLng, speedKmh)
		if _, err := tx.Exec(ctx, `
			UPDATE deliveries SET status = 'OUT_FOR_DELIVERY', started_at = now(), duration_s = $2 WHERE order_id = $1`,
			orderID, int(dur.Seconds())); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE riders SET status = 'DELIVERING', version = version + 1, updated_at = now()
			WHERE id = $1 AND current_order_id = $2 AND status = 'ASSIGNED'`, d.RiderID, orderID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("%w: rider %s does not hold this order", domain.ErrWrongState, d.RiderID)
		}
		var storeID string
		if err := tx.QueryRow(ctx, `SELECT store_id FROM pick_tasks WHERE order_id = $1`, orderID).Scan(&storeID); err != nil {
			return err
		}
		return emit(ctx, tx, orderID, "DeliveryStarted", domain.DeliveryStarted{
			OrderID: orderID, StoreID: storeID, RiderID: d.RiderID, ETASeconds: int(dur.Seconds()),
		})
	})
}

// DeliverWithCode hands the order over when the code the customer reads out
// matches. Deliveries created before codes existed have none and always match.
// For a cash on delivery order the rider must also confirm the cash.
func (s *Store) DeliverWithCode(ctx context.Context, orderID, code string, cashCollected bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var want string
		err := tx.QueryRow(ctx, `SELECT delivery_code FROM deliveries WHERE order_id = $1`, orderID).Scan(&want)
		if postgres.IsNotFound(err) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(strings.TrimSpace(code))) != 1 {
			return domain.ErrWrongCode
		}
		t, err := s.task(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if t.CashToCollect > 0 {
			if !cashCollected {
				return domain.ErrCollectCash
			}
			if _, err := tx.Exec(ctx, `UPDATE deliveries SET cash_collected_paise = $2 WHERE order_id = $1`, orderID, t.CashToCollect); err != nil {
				return err
			}
		}
		return s.deliver(ctx, tx, orderID)
	})
}

func placedAt(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func method(m string) string {
	if m == "cod" {
		return m
	}
	return "online"
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// DueTasks returns orders whose pick task has sat in status for at least wait.
func (s *Store) DueTasks(ctx context.Context, status string, wait time.Duration) ([]string, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT order_id FROM pick_tasks
		WHERE status = $1 AND updated_at < now() - make_interval(secs => $2)
		ORDER BY updated_at LIMIT 20`, status, wait.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// DueDepartures returns assigned deliveries whose rider has waited at least wait.
func (s *Store) DueDepartures(ctx context.Context, wait time.Duration) ([]string, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT order_id FROM deliveries
		WHERE status = 'ASSIGNED' AND assigned_at < now() - make_interval(secs => $1)
		ORDER BY assigned_at LIMIT 20`, wait.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Deliver completes a delivery and frees the rider (who rides back to the
// store instantly in this simulation).
func (s *Store) Deliver(ctx context.Context, orderID string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error { return s.deliver(ctx, tx, orderID) })
}

func (s *Store) deliver(ctx context.Context, tx pgx.Tx, orderID string) error {
	var riderID string
	err := tx.QueryRow(ctx, `
		UPDATE deliveries SET status = 'DELIVERED', delivered_at = now()
		WHERE order_id = $1 AND status = 'OUT_FOR_DELIVERY' RETURNING rider_id`, orderID).Scan(&riderID)
	if errors.Is(err, pgx.ErrNoRows) {
		if d, derr := s.delivery(ctx, tx, orderID); derr == nil && d != nil {
			return fmt.Errorf("%w: delivery is %s", domain.ErrWrongState, d.Status)
		}
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE riders SET status = 'AVAILABLE', current_order_id = NULL, lat = home_lat, lng = home_lng,
		       version = version + 1, updated_at = now()
		WHERE id = $1 AND current_order_id = $2`, riderID, orderID); err != nil {
		return err
	}
	var storeID string
	if err := tx.QueryRow(ctx, `SELECT store_id FROM pick_tasks WHERE order_id = $1`, orderID).Scan(&storeID); err != nil {
		return err
	}
	return emit(ctx, tx, orderID, "OrderDelivered", domain.OrderDelivered{
		OrderID: orderID, StoreID: storeID, RiderID: riderID, DeliveredAt: time.Now().UTC(),
	})
}

// OnTheRoad returns deliveries currently moving.
func (s *Store) OnTheRoad(ctx context.Context) ([]domain.Delivery, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT `+deliveryCols+` FROM deliveries d JOIN riders r ON r.id = d.rider_id WHERE d.status = 'OUT_FOR_DELIVERY'`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Delivery, error) { return scanDelivery(r) })
}

// MoveRider updates a rider's position and publishes RiderLocationUpdated.
func (s *Store) MoveRider(ctx context.Context, ev domain.RiderLocationUpdated) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE riders SET lat = $2, lng = $3, updated_at = now() WHERE id = $1 AND current_order_id = $4`,
			ev.RiderID, ev.Lat, ev.Lng, ev.OrderID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return emit(ctx, tx, ev.OrderID, "RiderLocationUpdated", ev)
	})
}

// RiderViolation is a broken rider invariant.
type RiderViolation struct {
	RiderID string `json:"rider_id"`
	Problem string `json:"problem"`
}

// CheckRiders verifies: no rider has two active deliveries, and every
// rider's lease agrees with the deliveries table.
func (s *Store) CheckRiders(ctx context.Context) ([]RiderViolation, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT rider_id, 'on ' || count(*) || ' active deliveries'
		FROM deliveries WHERE status IN ('ASSIGNED', 'OUT_FOR_DELIVERY') GROUP BY rider_id HAVING count(*) > 1
		UNION ALL
		SELECT r.id, 'status ' || r.status || ' disagrees with deliveries'
		FROM riders r LEFT JOIN deliveries d ON d.rider_id = r.id AND d.status IN ('ASSIGNED', 'OUT_FOR_DELIVERY')
		WHERE (r.current_order_id IS NULL) <> (d.order_id IS NULL)
		   OR (r.current_order_id IS NOT NULL AND r.current_order_id <> d.order_id)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RiderViolation, error) {
		var v RiderViolation
		err := r.Scan(&v.RiderID, &v.Problem)
		return v, err
	})
}
