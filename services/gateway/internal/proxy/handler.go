package proxy

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/itsnjstyle27/squirtle/pkg/correlation"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/gateway/internal/auth"
	"github.com/itsnjstyle27/squirtle/services/gateway/internal/ratelimit"
)

// Limits configures rate limiting.
type Limits struct {
	Anonymous ratelimit.Bucket // per client IP, no token
	User      ratelimit.Bucket // per user ID
	Auth      ratelimit.Bucket // per client IP on /v1/auth (OTP endpoints)
}

// Handler authenticates, rate limits and forwards requests.
type Handler struct {
	Router         *Router
	Verifier       *auth.Verifier
	Limiter        *ratelimit.Limiter
	Limits         Limits
	RequestTimeout time.Duration
	Log            *slog.Logger

	proxies  map[string]*httputil.ReverseProxy
	rejected metric.Int64Counter
}

// identity headers set by the gateway; any client-supplied copy is dropped.
var identityHeaders = []string{httpx.HeaderUserID, httpx.HeaderUserRole, httpx.HeaderUserEmail}

// Init builds one reverse proxy per upstream.
func (h *Handler) Init() error {
	transport := otelhttp.NewTransport(&http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          512,
		MaxIdleConnsPerHost:   128,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	})
	h.proxies = map[string]*httputil.ReverseProxy{}
	for name, target := range h.Router.urls {
		h.proxies[name] = &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(target)
				pr.SetXForwarded()
			},
			Transport:     transport,
			FlushInterval: -1, // stream SSE immediately
			ErrorHandler:  h.upstreamError(name),
			ModifyResponse: func(res *http.Response) error {
				res.Header.Del(correlation.HeaderRequestID) // the gateway already set it
				return nil
			},
		}
	}
	var err error
	h.rejected, err = otel.Meter("gateway").Int64Counter("gateway.requests.rejected",
		metric.WithDescription("Requests rejected at the edge by reason"), metric.WithUnit("{request}"))
	return err
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	for _, hd := range identityHeaders {
		r.Header.Del(hd)
	}

	route, ok := h.Router.Match(r.URL.Path)
	if !ok {
		h.reject(w, r, "not_found", problem.New(http.StatusNotFound, "no such endpoint"))
		return
	}
	httpx.SetRoute(r, route.Prefix+"/*")
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("gateway.upstream", route.Upstream), attribute.String("gateway.policy", route.Policy.String()))
	if l, ok := otelhttp.LabelerFromContext(ctx); ok {
		l.Add(attribute.String("gateway.upstream", route.Upstream))
	}

	// Authenticate. Public routes forward a valid token if one was sent, but
	// an invalid one is ignored rather than rejected.
	principal, err := h.Verifier.Verify(r)
	authenticated := err == nil
	if route.Policy != Public && !authenticated {
		w.Header().Set("WWW-Authenticate", `Bearer realm="squirtle"`)
		h.reject(w, r, "unauthenticated", problem.New(http.StatusUnauthorized, "sign in required").WithType("unauthenticated"))
		return
	}
	if route.Policy == Staff && principal.Role != httpx.RoleStaff {
		h.reject(w, r, "forbidden", problem.New(http.StatusForbidden, "staff only").WithType("forbidden"))
		return
	}
	if authenticated {
		r.Header.Set(httpx.HeaderUserID, principal.UserID)
		r.Header.Set(httpx.HeaderUserRole, principal.Role)
		r.Header.Set(httpx.HeaderUserEmail, principal.Email)
		span.SetAttributes(attribute.String("enduser.id", principal.UserID))
	}

	if !h.allow(w, r, route, principal, authenticated) {
		return
	}

	if route.Stream {
		ctx, cancel := httpx.UntilShutdown(ctx)
		defer cancel()
		r = r.WithContext(ctx)
	} else if h.RequestTimeout > 0 {
		ctx, cancel := context.WithTimeout(ctx, h.RequestTimeout)
		defer cancel()
		r = r.WithContext(ctx)
	}
	h.proxies[route.Upstream].ServeHTTP(w, r)
}

func (h *Handler) allow(w http.ResponseWriter, r *http.Request, route Route, p auth.Principal, authenticated bool) bool {
	if h.Limiter == nil {
		return true
	}
	ip := clientIP(r)
	key, bucket := "ip:"+ip, h.Limits.Anonymous
	switch {
	case route.Prefix == "/v1/auth":
		key, bucket = "auth:"+ip, h.Limits.Auth
	case authenticated:
		key, bucket = "user:"+p.UserID, h.Limits.User
	}
	res, err := h.Limiter.Allow(r.Context(), key, bucket)
	if err != nil {
		// Fail open: a Redis outage should not take the whole shop down.
		h.Log.WarnContext(r.Context(), "rate limiter unavailable, allowing request", slog.Any("error", err))
		return true
	}
	w.Header().Set("RateLimit-Remaining", strconv.Itoa(res.Remaining))
	if res.Allowed {
		return true
	}
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(res.RetryAfter.Seconds()+0.999))))
	h.reject(w, r, "rate_limited", problem.New(http.StatusTooManyRequests, "too many requests; slow down").WithType("rate-limited"))
	return false
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request, reason string, p problem.Problem) {
	if h.rejected != nil {
		h.rejected.Add(r.Context(), 1, metric.WithAttributes(attribute.String("reason", reason)))
	}
	problem.Write(w, r, p)
}

func (h *Handler) upstreamError(name string) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		status, detail := http.StatusBadGateway, name+" service failed"
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			status, detail = http.StatusGatewayTimeout, name+" service timed out"
		case errors.Is(err, context.Canceled):
			return // client went away
		default:
			var opErr *net.OpError
			if errors.As(err, &opErr) {
				status, detail = http.StatusServiceUnavailable, name+" service is unavailable"
			}
		}
		h.Log.WarnContext(r.Context(), "upstream error", slog.String("upstream", name), slog.Any("error", err))
		p := problem.New(status, detail).WithType("upstream-unavailable")
		if status == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "2")
		}
		problem.Write(w, r, p)
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// CORS answers preflights and sets CORS headers for the allowed origins.
func CORS(origins []string) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range origins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && allowed[origin] {
				hd := w.Header()
				hd.Set("Access-Control-Allow-Origin", origin)
				hd.Add("Vary", "Origin")
				hd.Set("Access-Control-Expose-Headers", "X-Request-ID, Idempotent-Replayed, Retry-After, RateLimit-Remaining, Location")
				if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
					hd.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					hd.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-ID, Last-Event-ID")
					hd.Set("Access-Control-Max-Age", "600")
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// StripBaggage discards OTel baggage sent by clients, both the header and
// whatever instrumentation already extracted into the context, so nobody
// outside can plant values (like correlation_id) that internal services
// trust. Trace context is allowed in: a browser may legitimately start a trace.
func StripBaggage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("Baggage")
		next.ServeHTTP(w, r.WithContext(baggage.ContextWithoutBaggage(r.Context())))
	})
}

// ParseUpstreams reads NAME=URL pairs.
func ParseUpstreams(m map[string]string) (map[string]*url.URL, error) {
	out := map[string]*url.URL{}
	for name, raw := range m {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, errors.New("invalid upstream URL for " + name + ": " + raw)
		}
		out[name] = u
	}
	return out, nil
}
