// Command inventory runs the inventory service: stores, serviceability,
// stock levels and holds, plus the expired-hold sweeper and outbox relay.
package main

import (
	"context"
	"time"

	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/grpcx"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/api"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/jobs"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/store"
	"github.com/itsnjstyle27/squirtle/services/inventory/migrations"
)

func main() {
	app.Main("inventory", func(a *app.App) error {
		dbURL := a.Env.Required("DATABASE_URL")
		brokers := a.Env.List("KAFKA_BROKERS", []string{"localhost:19092"})
		holdTTL := a.Env.Duration("HOLD_TTL", domain.DefaultHoldTTL)
		sweepEvery := a.Env.Duration("SWEEP_INTERVAL", 5*time.Second)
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
		st := &store.Store{DB: pool, HoldTTL: holdTTL}

		producer, err := kafka.NewClient(kafka.Config{Brokers: brokers, ClientID: "inventory"})
		if err != nil {
			return err
		}
		a.OnShutdown(producer.Close)
		relay, err := outbox.NewRelay(pool, outbox.NewKafkaPublisher(producer), a.Log)
		if err != nil {
			return err
		}
		a.Go("outbox-relay", relay.Run)
		a.Go("hold-sweeper", (&jobs.Sweeper{Store: st, Log: a.Log, Interval: sweepEvery}).Run)

		reserves, err := api.RegisterMetrics(st)
		if err != nil {
			return err
		}

		router := httpx.NewRouter(a.Log)
		(&api.HTTP{Store: st, Log: a.Log}).Routes(router)
		a.ServeHTTP(router)

		gs := grpcx.NewServer(a.Log)
		inventoryv1.RegisterInventoryServiceServer(gs, &api.GRPC{Store: st, Log: a.Log, Reserves: reserves})
		a.ServeGRPC(gs)
		return nil
	})
}
