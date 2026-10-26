// Package proxy is the gateway's routing core: a route table mapping public
// path prefixes to upstream services with an access policy, and the reverse
// proxy that forwards requests.
package proxy

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
)

// Policy says who may call a route.
type Policy int

// Policies, from most to least open.
const (
	Public   Policy = iota // anyone; a valid token is still forwarded if present
	Customer               // any signed-in user
	Staff                  // signed-in users with the staff role
)

func (p Policy) String() string {
	return [...]string{"public", "customer", "staff"}[p]
}

// Route maps a path prefix to an upstream.
type Route struct {
	Prefix   string
	Upstream string // service name, resolved through Upstreams
	Policy   Policy
	Stream   bool // long-lived response (SSE): no request timeout
}

// Table is the full public API surface. Anything not listed is 404 at the
// edge, so internal endpoints (e.g. payment webhooks) are never reachable.
var Table = []Route{
	{Prefix: "/v1/auth", Upstream: "identity", Policy: Public},
	{Prefix: "/v1/me", Upstream: "identity", Policy: Customer},

	{Prefix: "/v1/categories", Upstream: "catalog", Policy: Public},
	{Prefix: "/v1/products", Upstream: "catalog", Policy: Public},
	{Prefix: "/v1/search", Upstream: "catalog", Policy: Public},

	{Prefix: "/v1/serviceability", Upstream: "inventory", Policy: Public},
	{Prefix: "/v1/stores", Upstream: "inventory", Policy: Public},
	{Prefix: "/v1/ops/stores", Upstream: "inventory", Policy: Staff},
	{Prefix: "/v1/ops/holds", Upstream: "inventory", Policy: Staff},
	{Prefix: "/v1/ops/inventory", Upstream: "inventory", Policy: Staff},

	{Prefix: "/v1/cart", Upstream: "cart", Policy: Customer},

	{Prefix: "/v1/orders", Upstream: "order", Policy: Customer},
	{Prefix: "/v1/checkout", Upstream: "order", Policy: Customer},
	{Prefix: "/v1/ops/orders", Upstream: "order", Policy: Staff},
	{Prefix: "/v1/ops/sagas", Upstream: "order", Policy: Staff},

	{Prefix: "/v1/payments", Upstream: "payment", Policy: Customer},
	{Prefix: "/v1/ops/payments", Upstream: "payment", Policy: Staff},

	{Prefix: "/v1/ops/picks", Upstream: "fulfilment", Policy: Staff},
	{Prefix: "/v1/ops/riders", Upstream: "fulfilment", Policy: Staff},
	{Prefix: "/v1/ops/deliveries", Upstream: "fulfilment", Policy: Staff},

	{Prefix: "/v1/events", Upstream: "notification", Policy: Customer, Stream: true},
	{Prefix: "/v1/ops/events", Upstream: "notification", Policy: Staff, Stream: true},
	{Prefix: "/v1/ops/dlq", Upstream: "notification", Policy: Staff},
}

// Router resolves request paths to routes by longest matching prefix.
type Router struct {
	routes []Route
	urls   map[string]*url.URL
}

// NewRouter validates the table against the configured upstream URLs.
func NewRouter(table []Route, upstreams map[string]*url.URL) (*Router, error) {
	routes := slices.Clone(table)
	slices.SortFunc(routes, func(a, b Route) int { return cmp.Compare(len(b.Prefix), len(a.Prefix)) })
	for _, r := range routes {
		if upstreams[r.Upstream] == nil {
			return nil, &MissingUpstreamError{Name: r.Upstream}
		}
	}
	return &Router{routes: routes, urls: upstreams}, nil
}

// MissingUpstreamError means a route names a service with no URL configured.
type MissingUpstreamError struct{ Name string }

func (e *MissingUpstreamError) Error() string { return "no URL configured for upstream " + e.Name }

// Match returns the route for path. A prefix matches whole path segments
// only: "/v1/orders" matches "/v1/orders/123" but not "/v1/ordersx".
func (rt *Router) Match(path string) (Route, *url.URL, bool) {
	for _, r := range rt.routes {
		if path == r.Prefix || strings.HasPrefix(path, r.Prefix+"/") {
			return r, rt.urls[r.Upstream], true
		}
	}
	return Route{}, nil, false
}
