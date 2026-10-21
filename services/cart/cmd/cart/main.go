// Command cart runs the cart service (Redis-backed carts per user per store).
package main

import (
	"context"
	"time"

	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/grpcx"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/services/cart/internal/api"
	"github.com/itsnjstyle27/squirtle/services/cart/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/cart/internal/store"
)

func main() {
	app.Main("cart", func(a *app.App) error {
		e := a.Env
		redisAddr := e.String("REDIS_ADDR", "localhost:6379")
		catalogAddr := e.String("CATALOG_GRPC", "localhost:9092")
		inventoryAddr := e.String("INVENTORY_GRPC", "localhost:9093")
		if err := a.CheckConfig(); err != nil {
			return err
		}

		rdb := redis.NewClient(&redis.Options{Addr: redisAddr, DialTimeout: 2 * time.Second, ReadTimeout: time.Second})
		if err := redisotel.InstrumentTracing(rdb); err != nil {
			return err
		}
		a.OnShutdown(func() { _ = rdb.Close() })
		a.AddCheck("redis", func(ctx context.Context) error { return rdb.Ping(ctx).Err() })

		// Both lookups are reads, so both are safe to retry.
		opts := grpcx.ClientOptions{Timeout: time.Second, Idempotent: []string{
			catalogv1.CatalogService_GetProducts_FullMethodName,
			inventoryv1.InventoryService_GetAvailability_FullMethodName,
		}}
		catConn, err := grpcx.Dial(catalogAddr, opts)
		if err != nil {
			return err
		}
		a.OnShutdown(func() { _ = catConn.Close() })
		invConn, err := grpcx.Dial(inventoryAddr, opts)
		if err != nil {
			return err
		}
		a.OnShutdown(func() { _ = invConn.Close() })

		svc := &domain.Service{
			Repo:      &store.Redis{RDB: rdb},
			Catalog:   api.CatalogAdapter{Client: catalogv1.NewCatalogServiceClient(catConn)},
			Inventory: api.InventoryAdapter{Client: inventoryv1.NewInventoryServiceClient(invConn)},
		}
		router := httpx.NewRouter(a.Log)
		(&api.HTTP{Svc: svc, Log: a.Log}).Routes(router)
		a.ServeHTTP(router)
		return nil
	})
}
