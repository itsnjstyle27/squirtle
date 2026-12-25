// Command order runs the order service and checkout saga orchestrator.
package main

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/inbox"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/order/internal/api"
	"github.com/itsnjstyle27/squirtle/services/order/internal/clients"
	"github.com/itsnjstyle27/squirtle/services/order/internal/saga"
	"github.com/itsnjstyle27/squirtle/services/order/internal/store"
	"github.com/itsnjstyle27/squirtle/services/order/migrations"
)

func main() {
	app.Main("order", func(a *app.App) error {
		e := a.Env
		dbURL := e.Required("DATABASE_URL")
		brokers := e.List("KAFKA_BROKERS", []string{"localhost:19092"})
		targets := clients.Targets{
			Identity:  e.String("IDENTITY_GRPC", "localhost:9091"),
			Catalog:   e.String("CATALOG_GRPC", "localhost:9092"),
			Inventory: e.String("INVENTORY_GRPC", "localhost:9093"),
			Payment:   e.String("PAYMENT_GRPC", "localhost:9096"),
		}
		paymentTimeout := e.Duration("PAYMENT_TIMEOUT", 2*time.Minute)
		workers := e.Int("SAGA_WORKERS", 16)
		if err := a.CheckConfig(); err != nil {
			return err
		}

		ctx, cancel := context.WithTimeout(a.Context(), 60*time.Second)
		defer cancel()
		pool, err := postgres.Connect(ctx, dbURL)
		if err != nil {
			return err
		}
		a.OnShutdown(pool.Close)
		a.AddCheck("postgres", pool.Ping)
		if _, err := migrate.Up(dbURL, migrations.FS, "."); err != nil {
			return err
		}
		st := &store.Store{DB: pool}

		cl, err := clients.Dial(targets, a.Log)
		if err != nil {
			return err
		}
		a.OnShutdown(cl.Close)

		sg := &saga.Saga{
			Store: st, Inventory: cl.Inventory, Payment: cl.Payment, Log: a.Log,
			PaymentTimeout: paymentTimeout, Workers: workers,
		}
		if err := sg.Init(); err != nil {
			return err
		}
		a.Go("saga-runner", sg.Run)
		a.Go("payment-watchdog", sg.RunWatchdog)

		producer, err := kafka.NewClient(kafka.Config{Brokers: brokers, ClientID: "order"})
		if err != nil {
			return err
		}
		a.OnShutdown(producer.Close)
		relay, err := outbox.NewRelay(pool, outbox.NewKafkaPublisher(producer), a.Log)
		if err != nil {
			return err
		}
		a.Go("outbox-relay", relay.Run)

		consumer, err := kafka.NewConsumer(kafka.Config{Brokers: brokers, ClientID: "order"}, kafka.ConsumerConfig{
			Group:    saga.ConsumerName,
			Topics:   []string{kafka.TopicPayment, kafka.TopicInventory, kafka.TopicFulfilment},
			DLQTopic: kafka.TopicDLQ,
		}, sg.HandleEvent, a.Log)
		if err != nil {
			return err
		}
		a.Go("consumer", consumer.Run)

		if err := registerMetrics(st); err != nil {
			return err
		}

		idem := idempotency.NewPGStore(pool)
		a.Every("prune idempotency keys", time.Hour, idem.Prune)
		a.Every("prune processed events", time.Hour, func(ctx context.Context) error { return inbox.Prune(ctx, pool) })

		router := httpx.NewRouter(a.Log)
		(&api.HTTP{
			Store: st, Saga: sg, Identity: cl.Identity, Catalog: cl.Catalog, Inventory: cl.Inventory,
			Idem: idem, Breaker: cl.Payment.State, Log: a.Log,
		}).Routes(router)
		a.ServeHTTP(router)
		return nil
	})
}

// registerMetrics exposes orders by status and pending saga tasks for the
// "orders by state" dashboard panel.
func registerMetrics(st *store.Store) error {
	meter := otel.Meter("order")
	byStatus, err := meter.Int64ObservableGauge("orders.by_status",
		metric.WithDescription("Orders currently in each saga state"), metric.WithUnit("{order}"))
	if err != nil {
		return err
	}
	pending, err := meter.Int64ObservableGauge("saga.tasks.pending",
		metric.WithDescription("Saga tasks waiting to run or retry"), metric.WithUnit("{task}"))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		stats, err := st.Stats(ctx)
		if err != nil {
			return err
		}
		for s, n := range stats {
			o.ObserveInt64(byStatus, int64(n), metric.WithAttributes(attribute.String("status", string(s))))
		}
		p, err := st.PendingTasks(ctx)
		if err != nil {
			return err
		}
		o.ObserveInt64(pending, p)
		return nil
	}, byStatus, pending)
	return err
}
