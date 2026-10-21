// Command notification turns domain events into live updates (SSE) for
// customers and store staff, and collects dead letters for the ops console.
package main

import (
	"context"
	"time"

	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/api"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/consumer"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/hub"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/store"
	"github.com/itsnjstyle27/squirtle/services/notification/migrations"
)

func main() {
	app.Main("notification", func(a *app.App) error {
		dbURL := a.Env.Required("DATABASE_URL")
		brokers := a.Env.List("KAFKA_BROKERS", []string{"localhost:19092"})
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
		h, err := hub.New()
		if err != nil {
			return err
		}

		conn := kafka.Config{Brokers: brokers, ClientID: "notification"}
		events, err := kafka.NewConsumer(conn, kafka.ConsumerConfig{
			Group:    consumer.EventsGroup,
			Topics:   []string{kafka.TopicOrder, kafka.TopicPayment, kafka.TopicFulfilment, kafka.TopicInventory},
			DLQTopic: kafka.TopicDLQ,
		}, (&consumer.Events{Store: st, Hub: h, Log: a.Log}).Handle, a.Log)
		if err != nil {
			return err
		}
		a.Go("events-consumer", events.Run)

		dlq, err := kafka.NewConsumer(conn, kafka.ConsumerConfig{
			Group: consumer.DLQGroup, Topics: []string{kafka.TopicDLQ}, Raw: true,
		}, (&consumer.DeadLetters{Store: st, Hub: h, Log: a.Log}).Handle, a.Log)
		if err != nil {
			return err
		}
		a.Go("dlq-consumer", dlq.Run)

		a.Go("prune", func(ctx context.Context) error {
			t := time.NewTicker(time.Hour)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return nil
				case <-t.C:
					if err := st.Prune(ctx); err != nil {
						a.Log.WarnContext(ctx, "prune failed", "error", err)
					}
				}
			}
		})

		router := httpx.NewRouter(a.Log)
		(&api.HTTP{Store: st, Hub: h, Log: a.Log}).Routes(router)
		a.ServeHTTP(router)
		return nil
	})
}
