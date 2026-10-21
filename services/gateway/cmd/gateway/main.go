// Command gateway is the only public entry point: it authenticates
// requests, applies rate limits and CORS, and forwards to the services.
package main

import (
	"context"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"

	"github.com/itsnjstyle27/squirtle/pkg/app"
	"github.com/itsnjstyle27/squirtle/pkg/correlation"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/services/gateway/internal/auth"
	"github.com/itsnjstyle27/squirtle/services/gateway/internal/proxy"
	"github.com/itsnjstyle27/squirtle/services/gateway/internal/ratelimit"
)

func main() {
	app.Main("gateway", func(a *app.App) error {
		e := a.Env
		names := []string{"identity", "catalog", "inventory", "cart", "order", "payment", "fulfilment", "notification"}
		raw := map[string]string{}
		for _, n := range names {
			raw[n] = e.String(strings.ToUpper(n)+"_URL", "")
		}
		jwksURL := e.String("JWKS_URL", raw["identity"]+"/.well-known/jwks.json")
		redisAddr := e.String("REDIS_ADDR", "localhost:6379")
		origins := e.List("CORS_ORIGINS", []string{"http://localhost:3000", "http://localhost:3001"})
		timeout := e.Duration("UPSTREAM_TIMEOUT", 15*time.Second)
		limits := proxy.Limits{
			Anonymous: ratelimit.Bucket{Rate: float64(e.Int("RATE_LIMIT_ANON_RPS", 30)), Burst: e.Int("RATE_LIMIT_ANON_BURST", 60)},
			User:      ratelimit.Bucket{Rate: float64(e.Int("RATE_LIMIT_USER_RPS", 20)), Burst: e.Int("RATE_LIMIT_USER_BURST", 40)},
			Auth:      ratelimit.Bucket{Rate: float64(e.Int("RATE_LIMIT_AUTH_PER_MIN", 20)) / 60, Burst: e.Int("RATE_LIMIT_AUTH_BURST", 10)},
		}
		if err := a.CheckConfig(); err != nil {
			return err
		}

		upstreams, err := proxy.ParseUpstreams(raw)
		if err != nil {
			return err
		}
		router, err := proxy.NewRouter(proxy.Table, upstreams)
		if err != nil {
			return err
		}

		rdb := redis.NewClient(&redis.Options{Addr: redisAddr, DialTimeout: 2 * time.Second, ReadTimeout: 500 * time.Millisecond})
		if err := redisotel.InstrumentTracing(rdb); err != nil {
			return err
		}
		a.OnShutdown(func() { _ = rdb.Close() })
		a.AddCheck("redis", func(ctx context.Context) error { return rdb.Ping(ctx).Err() })

		verifier := auth.NewVerifier(jwksURL, a.Log)
		a.AddCheck("jwks", verifier.Ready)
		a.Go("jwks-refresh", verifier.Run)

		h := &proxy.Handler{
			Router: router, Verifier: verifier, Limiter: ratelimit.New(rdb), Limits: limits,
			RequestTimeout: timeout, Log: a.Log,
		}
		if err := h.Init(); err != nil {
			return err
		}

		// Not httpx.NewRouter: its route tagging would name every span
		// "/*". The proxy handler names spans after the matched route.
		r := chi.NewRouter()
		r.Use(correlation.Middleware, httpx.Recoverer(a.Log), httpx.AccessLog(a.Log), proxy.CORS(origins))
		r.Handle("/*", h)
		a.ServeHTTP(proxy.StripBaggage(r))
		return nil
	})
}
