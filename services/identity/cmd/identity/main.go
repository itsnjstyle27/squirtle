// Command identity runs the identity service: OTP login, JWT issuing,
// user profiles and delivery addresses.
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	identityv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/identity/v1"
	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/grpcx"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/api"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/store"
	"github.com/itsnjstyle27/squirtle/services/identity/migrations"
)

func main() {
	app.Main("identity", func(a *app.App) error {
		dbURL := a.Env.Required("DATABASE_URL")
		tokenTTL := a.Env.Duration("JWT_TTL", 24*time.Hour)
		exposeOTP := a.Env.Bool("OTP_DEV_EXPOSE", false)
		if err := a.CheckConfig(); err != nil {
			return err
		}

		connectCtx, cancel := context.WithTimeout(a.Context(), 60*time.Second)
		defer cancel()
		pool, err := postgres.Connect(connectCtx, dbURL)
		if err != nil {
			return err
		}
		a.OnShutdown(pool.Close)
		a.AddCheck("postgres", pool.Ping)
		if _, err := migrate.Up(dbURL, migrations.FS, "."); err != nil {
			return err
		}

		st := &store.Store{DB: pool}
		keys, err := st.SigningKeys(connectCtx)
		if err != nil {
			return fmt.Errorf("signing keys: %w", err)
		}
		svc := &domain.Service{Repo: st, Now: time.Now, NewID: newID}

		idem := idempotency.NewPGStore(pool)
		a.Every("prune idempotency keys", time.Hour, idem.Prune)

		router := httpx.NewRouter(a.Log)
		(&api.HTTP{
			Svc: svc, Keys: keys, TokenTTL: tokenTTL, ExposeOTP: exposeOTP,
			Idem: idem, Log: a.Log,
		}).Routes(router)
		a.ServeHTTP(router)

		gs := grpcx.NewServer(a.Log)
		identityv1.RegisterIdentityServiceServer(gs, &api.GRPC{Repo: st})
		a.ServeGRPC(gs)
		return nil
	})
}

func newID() string {
	if id, err := uuid.NewV7(); err == nil {
		return id.String()
	}
	return uuid.NewString()
}
