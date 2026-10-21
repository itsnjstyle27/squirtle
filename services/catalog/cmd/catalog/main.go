// Command catalog runs the catalog service: categories, products, prices
// and search.
package main

import (
	"context"
	"time"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/grpcx"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/migrate"
	"github.com/itsnjstyle27/squirtle/pkg/postgres"
	"github.com/itsnjstyle27/squirtle/services/catalog/internal/api"
	"github.com/itsnjstyle27/squirtle/services/catalog/internal/store"
	"github.com/itsnjstyle27/squirtle/services/catalog/migrations"
)

func main() {
	app.Main("catalog", func(a *app.App) error {
		dbURL := a.Env.Required("DATABASE_URL")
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
		router := httpx.NewRouter(a.Log)
		(&api.HTTP{Repo: st, Log: a.Log}).Routes(router)
		a.ServeHTTP(router)

		gs := grpcx.NewServer(a.Log)
		catalogv1.RegisterCatalogServiceServer(gs, &api.GRPC{Repo: st})
		a.ServeGRPC(gs)
		return nil
	})
}
