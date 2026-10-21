// Package problem writes RFC 9457 (formerly RFC 7807) problem details, the
// single error format every Squirtle REST API returns.
//
//	HTTP/1.1 409 Conflict
//	Content-Type: application/problem+json
//
//	{"type":"urn:squirtle:problem:insufficient-stock","title":"Conflict","status":409,
//	 "detail":"only 2 left","instance":"/v1/orders","trace_id":"4bf9...","correlation_id":"0192..."}
//
// trace_id and correlation_id are added automatically so an error a user sees
// can be looked up in Jaeger and in the logs.
package problem

import (
	"encoding/json"
	"maps"
	"net/http"

	"go.opentelemetry.io/otel/trace"

	"github.com/itsnjstyle27/squirtle/pkg/correlation"
)

// ContentType is the media type for problem details.
const ContentType = "application/problem+json"

const typePrefix = "urn:squirtle:problem:"

// Problem is an RFC 9457 problem details object. Extensions are flattened into
// the top-level JSON object.
type Problem struct {
	Type       string
	Title      string
	Status     int
	Detail     string
	Instance   string
	Extensions map[string]any
}

// FieldError describes one invalid input field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// New returns a problem for status with the standard status text as title.
func New(status int, detail string) Problem {
	return Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: detail}
}

// Validation returns a 400 listing every invalid field.
func Validation(errs ...FieldError) Problem {
	return New(http.StatusBadRequest, "request validation failed").
		WithType("validation").
		With("errors", errs)
}

// WithType sets a machine-readable problem type, e.g. "insufficient-stock".
// Clients should switch on type, never on detail text.
func (p Problem) WithType(slug string) Problem {
	p.Type = typePrefix + slug
	return p
}

// With adds an extension member.
func (p Problem) With(key string, value any) Problem {
	ext := make(map[string]any, len(p.Extensions)+1)
	maps.Copy(ext, p.Extensions)
	ext[key] = value
	p.Extensions = ext
	return p
}

// Error lets a Problem travel as an error.
func (p Problem) Error() string {
	if p.Detail != "" {
		return p.Title + ": " + p.Detail
	}
	return p.Title
}

// MarshalJSON flattens extensions next to the standard members.
func (p Problem) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(p.Extensions)+5)
	maps.Copy(m, p.Extensions)
	m["type"] = p.Type
	m["title"] = p.Title
	m["status"] = p.Status
	if p.Detail != "" {
		m["detail"] = p.Detail
	}
	if p.Instance != "" {
		m["instance"] = p.Instance
	}
	return json.Marshal(m)
}

// UnmarshalJSON is the inverse of MarshalJSON, used by clients and tests.
func (p *Problem) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	str := func(k string) string {
		s, _ := m[k].(string)
		delete(m, k)
		return s
	}
	p.Type, p.Title, p.Detail, p.Instance = str("type"), str("title"), str("detail"), str("instance")
	if s, ok := m["status"].(float64); ok {
		p.Status = int(s)
	}
	delete(m, "status")
	p.Extensions = m
	return nil
}

// Write sends p as the response. It fills instance from the request path and
// adds trace_id and correlation_id when the request context has them.
func Write(w http.ResponseWriter, r *http.Request, p Problem) {
	if p.Status == 0 {
		p.Status = http.StatusInternalServerError
	}
	if p.Title == "" {
		p.Title = http.StatusText(p.Status)
	}
	if p.Type == "" {
		p.Type = "about:blank"
	}
	if p.Instance == "" && r != nil {
		p.Instance = r.URL.Path
	}
	if r != nil {
		ctx := r.Context()
		if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
			p = p.With("trace_id", sc.TraceID().String())
		}
		if id := correlation.FromContext(ctx); id != "" {
			p = p.With("correlation_id", id)
		}
	}
	body, err := json.Marshal(p)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(p.Status)
	_, _ = w.Write(body)
}
