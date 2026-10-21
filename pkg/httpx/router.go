package httpx

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/itsnjstyle27/squirtle/pkg/correlation"
)

// NewRouter returns a chi router with the standard middleware stack:
// correlation ID, panic recovery, access log and route-tagged spans.
// Wrap the result with Instrument so a server span exists first.
func NewRouter(log *slog.Logger) chi.Router {
	r := chi.NewRouter()
	r.Use(correlation.Middleware, Recoverer(log), AccessLog(log), RouteTag)
	return r
}

type routeKey struct{}

// routeHolder lets handlers deep in the chain report the matched route to the
// instrumentation wrapped around them.
type routeHolder struct{ route string }

// Instrument wraps h with OpenTelemetry HTTP server instrumentation. Spans
// are named "METHOD route" once a handler reports the route via SetRoute;
// otherwise "METHOD path". Probe endpoints are not traced.
func Instrument(h http.Handler, operation string) http.Handler {
	inner := otelhttp.NewHandler(h, operation,
		otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz" && r.URL.Path != "/readyz"
		}),
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			if rh, ok := r.Context().Value(routeKey{}).(*routeHolder); ok && rh.route != "" {
				return r.Method + " " + rh.route
			}
			return r.Method + " " + r.URL.Path
		}),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), routeKey{}, &routeHolder{})))
	})
}

// SetRoute records the matched route template ("/v1/products/{id}") for the
// current request: it names the server span and labels request metrics with
// http.route, so dashboards group by route instead of by every distinct URL.
func SetRoute(r *http.Request, route string) {
	ctx := r.Context()
	if rh, ok := ctx.Value(routeKey{}).(*routeHolder); ok {
		rh.route = route
	}
	attr := attribute.String("http.route", route)
	span := trace.SpanFromContext(ctx)
	span.SetName(r.Method + " " + route)
	span.SetAttributes(attr)
	if l, ok := otelhttp.LabelerFromContext(ctx); ok {
		l.Add(attr)
	}
}

// RouteTag reports chi's matched route pattern via SetRoute.
func RouteTag(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if rc := chi.RouteContext(r.Context()); rc != nil {
			if pattern := rc.RoutePattern(); pattern != "" {
				SetRoute(r, pattern)
			}
		}
	})
}
