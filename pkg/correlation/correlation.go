// Package correlation carries one ID through everything a single user action
// causes: the edge request, the gRPC calls it fans out to, the events it emits
// and the consumers that react to them.
//
// The ID travels as an OpenTelemetry baggage member. The OTel propagators that
// otelhttp, otelgrpc and kotel already use therefore move it across HTTP, gRPC
// and Kafka without extra plumbing. Event envelopes also store it explicitly,
// so it survives the hop through the outbox table.
package correlation

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/trace"
)

const (
	// HeaderCorrelationID is accepted from callers that already have an ID.
	HeaderCorrelationID = "X-Correlation-ID"
	// HeaderRequestID is accepted on input and always set on the response.
	HeaderRequestID = "X-Request-ID"

	baggageKey = "correlation_id"
	maxLen     = 64
)

// WithID returns a context carrying id. An invalid id leaves ctx unchanged.
func WithID(ctx context.Context, id string) context.Context {
	if !Valid(id) {
		return ctx
	}
	m, err := baggage.NewMemberRaw(baggageKey, id)
	if err != nil {
		return ctx
	}
	b, err := baggage.FromContext(ctx).SetMember(m)
	if err != nil {
		return ctx
	}
	return baggage.ContextWithBaggage(ctx, b)
}

// FromContext returns the correlation ID in ctx, or "".
func FromContext(ctx context.Context) string {
	return baggage.FromContext(ctx).Member(baggageKey).Value()
}

// NewID returns a fresh, time-ordered ID.
func NewID() string {
	if id, err := uuid.NewV7(); err == nil {
		return id.String()
	}
	return uuid.NewString()
}

// Valid reports whether id is safe to log and forward: 1-64 characters from
// [A-Za-z0-9._-]. Anything else is ignored rather than trusted.
func Valid(id string) bool {
	if id == "" || len(id) > maxLen {
		return false
	}
	for _, c := range id {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		default:
			return false
		}
	}
	return true
}

// Middleware makes sure every request has a correlation ID. It keeps one that
// arrived in baggage (internal hops), then tries the request headers, and
// otherwise mints a new one. The ID is echoed in X-Request-ID and recorded on
// the active span. Mount it inside otelhttp so baggage is already extracted.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := FromContext(ctx)
		if !Valid(id) {
			id = ""
			for _, h := range []string{HeaderCorrelationID, HeaderRequestID} {
				if v := r.Header.Get(h); Valid(v) {
					id = v
					break
				}
			}
		}
		if id == "" {
			id = NewID()
		}
		ctx = WithID(ctx, id)
		trace.SpanFromContext(ctx).SetAttributes(attribute.String("correlation.id", id))
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
