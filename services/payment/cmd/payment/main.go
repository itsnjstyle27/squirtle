// Command payment runs the payment service: intents, the mock provider and
// its webhooks, and refunds.
package main

import (
	"context"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	paymentv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/payment/v1"
	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/grpcx"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/api"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/psp"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/store"
	"github.com/itsnjstyle27/squirtle/services/payment/migrations"
)

func main() {
	app.Main("payment", func(a *app.App) error {
		e := a.Env
		dbURL := e.Required("DATABASE_URL")
		brokers := e.List("KAFKA_BROKERS", []string{"localhost:19092"})
		secret := []byte(e.String("PSP_WEBHOOK_SECRET", "dev-only-webhook-secret"))
		webhookURL := e.String("PSP_WEBHOOK_URL", "http://127.0.0.1:8080/internal/psp/webhook")
		delay := e.Duration("PSP_WEBHOOK_DELAY", 1500*time.Millisecond)
		dupes := e.Bool("PSP_DUPLICATE_WEBHOOKS", true)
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

		producer, err := kafka.NewClient(kafka.Config{Brokers: brokers, ClientID: "payment"})
		if err != nil {
			return err
		}
		a.OnShutdown(producer.Close)
		relay, err := outbox.NewRelay(pool, outbox.NewKafkaPublisher(producer), a.Log)
		if err != nil {
			return err
		}
		a.Go("outbox-relay", relay.Run)

		webhooks, err := otel.Meter("payment").Int64Counter("payment.webhooks",
			metric.WithDescription("Provider webhooks received, by result (applied or duplicate)"), metric.WithUnit("{webhook}"))
		if err != nil {
			return err
		}
		provider := &psp.Provider{
			WebhookURL: webhookURL, Secret: secret, Delay: delay, Duplicates: dupes, Log: a.Log,
			Client: &http.Client{Timeout: 5 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport)},
		}

		idem := idempotency.NewPGStore(pool)
		a.Every("prune idempotency keys", time.Hour, idem.Prune)

		router := httpx.NewRouter(a.Log)
		(&api.HTTP{Store: st, PSP: provider, Secret: secret, Idem: idem, Log: a.Log, Webhooks: webhooks}).Routes(router)
		a.ServeHTTP(router)

		gs := grpcx.NewServer(a.Log)
		paymentv1.RegisterPaymentServiceServer(gs, &api.GRPC{Store: st, Log: a.Log})
		a.ServeGRPC(gs)
		return nil
	})
}
