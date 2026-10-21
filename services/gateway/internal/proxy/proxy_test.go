package proxy

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/services/gateway/internal/auth"
)

func TestMatchUsesLongestPrefixAndWholeSegments(t *testing.T) {
	u, _ := url.Parse("http://x")
	ups := map[string]*url.URL{}
	for _, r := range Table {
		ups[r.Upstream] = u
	}
	rt, err := NewRouter(Table, ups)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"/v1/orders":                       "order",
		"/v1/orders/123/cancel":            "order",
		"/v1/ops/orders":                   "order",
		"/v1/ops/stores/blr-hsr/inventory": "inventory",
		"/v1/ops/picks":                    "fulfilment",
		"/v1/events/stream":                "notification",
		"/v1/ordersx":                      "",
		"/internal/psp/webhook":            "",
	}
	for path, want := range cases {
		r, _, ok := rt.Match(path)
		if got := map[bool]string{true: r.Upstream, false: ""}[ok]; got != want {
			t.Errorf("%s -> %q, want %q", path, got, want)
		}
	}
}

// testEnv runs the handler in front of a fake upstream that echoes the
// identity headers it receives, with a JWKS server for a fresh key pair.
type testEnv struct {
	gw   *httptest.Server
	priv ed25519.PrivateKey
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "OKP", "crv": "Ed25519", "kid": "k1", "x": base64.RawURLEncoding.EncodeToString(pub),
		}}})
	}))
	t.Cleanup(jwks.Close)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"user": r.Header.Get(httpx.HeaderUserID), "role": r.Header.Get(httpx.HeaderUserRole), "path": r.URL.Path,
		})
	}))
	t.Cleanup(upstream.Close)

	u, _ := url.Parse(upstream.URL)
	ups := map[string]*url.URL{}
	for _, r := range Table {
		ups[r.Upstream] = u
	}
	rt, _ := NewRouter(Table, ups)
	v := auth.NewVerifier(jwks.URL, slog.New(slog.DiscardHandler))
	if err := v.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := &Handler{Router: rt, Verifier: v, Log: slog.New(slog.DiscardHandler), RequestTimeout: 5 * time.Second}
	if err := h.Init(); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(h)
	t.Cleanup(gw.Close)
	return &testEnv{gw: gw, priv: priv}
}

func (e *testEnv) token(t *testing.T, sub, role string, ttl time.Duration) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"sub": sub, "role": role, "email": sub + "@test.dev",
		"iss": auth.Issuer, "aud": auth.Audience, "exp": time.Now().Add(ttl).Unix(),
	})
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(e.priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *testEnv) get(t *testing.T, path, token string, extra map[string]string) (int, map[string]string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.gw.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	out := map[string]string{}
	_ = json.Unmarshal(body, &out)
	return resp.StatusCode, out
}

func TestPolicies(t *testing.T) {
	e := newTestEnv(t)
	customer := e.token(t, "u1", "customer", time.Hour)
	staff := e.token(t, "s1", "staff", time.Hour)
	expired := e.token(t, "u1", "customer", -time.Hour)

	cases := []struct {
		name, path, token string
		want              int
		wantUser          string
	}{
		{"public without token", "/v1/products", "", 200, ""},
		{"public forwards a valid token", "/v1/products", customer, 200, "u1"},
		{"customer route needs a token", "/v1/orders", "", 401, ""},
		{"customer route with token", "/v1/orders", customer, 200, "u1"},
		{"expired token is rejected", "/v1/orders", expired, 401, ""},
		{"garbage token is rejected", "/v1/orders", "not.a.jwt", 401, ""},
		{"staff route rejects customers", "/v1/ops/orders", customer, 403, ""},
		{"staff route accepts staff", "/v1/ops/orders", staff, 200, "s1"},
		{"unknown path is 404", "/internal/psp/webhook", staff, 404, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := e.get(t, tc.path, tc.token, nil)
			if code != tc.want || (tc.want == 200 && body["user"] != tc.wantUser) {
				t.Fatalf("status %d user %q, want %d %q", code, body["user"], tc.want, tc.wantUser)
			}
		})
	}
}

// TestClientCannotForgeIdentityHeaders: headers the gateway owns are always
// replaced, so a client cannot claim to be someone else or to be staff.
func TestClientCannotForgeIdentityHeaders(t *testing.T) {
	e := newTestEnv(t)
	forged := map[string]string{httpx.HeaderUserID: "admin", httpx.HeaderUserRole: "staff"}

	if _, body := e.get(t, "/v1/products", "", forged); body["user"] != "" || body["role"] != "" {
		t.Fatalf("forged headers reached upstream: %v", body)
	}
	_, body := e.get(t, "/v1/orders", e.token(t, "u1", "customer", time.Hour), forged)
	if body["user"] != "u1" || body["role"] != "customer" {
		t.Fatalf("got %v, want the token's identity", body)
	}
}
