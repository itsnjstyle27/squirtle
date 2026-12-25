// Command fulfilment runs pick tasks, rider assignment and the rider
// location simulator.
package main

import (
	"context"
	"time"

	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/inbox"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/api"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/jobs"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/store"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/migrations"
)

func main() {
	app.Main("fulfilment", func(a *app.App) error {
		e := a.Env
		dbURL := e.Required("DATABASE_URL")
		brokers := e.List("KAFKA_BROKERS", []string{"localhost:19092"})
		speed := float64(e.Int("SIM_SPEED_KMH", 30))
		autoDeliver := e.Bool("SIM_AUTO_DELIVER", false)
		autoStore := e.Bool("SIM_AUTO_STORE", false)
		step := e.Duration("SIM_STEP", 6*time.Second)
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

		producer, err := kafka.NewClient(kafka.Config{Brokers: brokers, ClientID: "fulfilment"})
		if err != nil {
			return err
		}
		a.OnShutdown(producer.Close)
		relay, err := outbox.NewRelay(pool, outbox.NewKafkaPublisher(producer), a.Log, outbox.WithPollInterval(200*time.Millisecond))
		if err != nil {
			return err
		}
		a.Go("outbox-relay", relay.Run)

		assigner := jobs.NewAssigner(st, a.Log)
		a.Go("rider-assigner", assigner.Run)
		if autoStore {
			a.Go("store-simulator", (&jobs.StoreSim{Store: st, Log: a.Log, Step: step, SpeedKmh: speed, OnPacked: assigner.Wake}).Run)
		}
		a.Go("rider-simulator", (&jobs.Simulator{Store: st, Log: a.Log, AutoDeliver: autoDeliver, OnDelivered: assigner.Wake}).Run)

		consumer, err := kafka.NewConsumer(kafka.Config{Brokers: brokers, ClientID: "fulfilment"}, kafka.ConsumerConfig{
			Group: jobs.ConsumerName, Topics: []string{kafka.TopicOrder}, DLQTopic: kafka.TopicDLQ,
		}, jobs.Handler(st, a.Log, assigner.Wake), a.Log)
		if err != nil {
			return err
		}
		a.Go("consumer", consumer.Run)
		a.Every("prune processed events", time.Hour, func(ctx context.Context) error { return inbox.Prune(ctx, pool) })

		router := httpx.NewRouter(a.Log)
		(&api.HTTP{Store: st, SpeedKmh: speed, OnPacked: assigner.Wake, Log: a.Log}).Routes(router)
		a.ServeHTTP(router)
		return nil
	})
}
