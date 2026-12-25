// Package auth verifies identity's JWTs at the edge using its published
// JWKS. The gateway never sees a private key: identity owns signing, and key
// rotation needs no gateway change because unknown key IDs trigger a refresh.
package auth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Issuer and Audience must match what identity signs.
const (
	Issuer   = "squirtle-identity"
	Audience = "squirtle"
)

// Errors returned by Verify.
var (
	ErrNoToken      = errors.New("missing bearer token")
	ErrInvalidToken = errors.New("invalid or expired token")
)

// Principal is a verified caller.
type Principal struct {
	UserID string
	Email  string
	Role   string
}

type claims struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	jwt.RegisteredClaims
}

// Verifier checks tokens against a cached JWKS.
type Verifier struct {
	url    string
	client *http.Client
	log    *slog.Logger

	mu          sync.RWMutex
	keys        map[string]ed25519.PublicKey
	lastRefresh time.Time // also after a failure, so an outage is not hammered
}

// NewVerifier fetches keys from jwksURL lazily and on Refresh.
func NewVerifier(jwksURL string, log *slog.Logger) *Verifier {
	return &Verifier{
		url:    jwksURL,
		client: &http.Client{Timeout: 3 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport)},
		log:    log,
		keys:   map[string]ed25519.PublicKey{},
	}
}

// Ready reports whether at least one key is loaded.
func (v *Verifier) Ready(context.Context) error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if len(v.keys) == 0 {
		return errors.New("no JWKS keys loaded yet")
	}
	return nil
}

// Run keeps the key set fresh: retries quickly until the first load
// succeeds, then refreshes every 5 minutes.
func (v *Verifier) Run(ctx context.Context) error {
	wait := time.Second
	for {
		if err := v.Refresh(ctx); err != nil {
			v.log.WarnContext(ctx, "jwks refresh failed", slog.Any("error", err))
			wait = min(wait*2, 30*time.Second)
		} else {
			wait = 5 * time.Minute
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

// Refresh downloads the JWKS.
func (v *Verifier) Refresh(ctx context.Context) error {
	keys, err := v.fetch(ctx)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.lastRefresh = time.Now()
	if err == nil {
		v.keys = keys
	}
	return err
}

func (v *Verifier) fetch(ctx context.Context) (map[string]ed25519.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks: status %d", resp.StatusCode)
	}
	var doc struct {
		Keys []struct {
			Kty, Crv, Kid, X string
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("jwks: %w", err)
	}
	keys := map[string]ed25519.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "OKP" || k.Crv != "Ed25519" {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			continue
		}
		keys[k.Kid] = ed25519.PublicKey(raw)
	}
	if len(keys) == 0 {
		return nil, errors.New("jwks: no usable Ed25519 keys")
	}
	return keys, nil
}

func (v *Verifier) key(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	v.mu.RLock()
	k, ok := v.keys[kid]
	stale := time.Since(v.lastRefresh) > 30*time.Second
	v.mu.RUnlock()
	if ok {
		return k, nil
	}
	if stale { // unknown kid: identity may have rotated keys
		if err := v.Refresh(ctx); err != nil {
			return nil, err
		}
		v.mu.RLock()
		k, ok = v.keys[kid]
		v.mu.RUnlock()
		if ok {
			return k, nil
		}
	}
	return nil, fmt.Errorf("unknown key id %q", kid)
}

// Verify parses and validates the bearer token in r.
func (v *Verifier) Verify(r *http.Request) (Principal, error) {
	h := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || token == "" {
		return Principal{}, ErrNoToken
	}
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return v.key(r.Context(), kid)
	},
		jwt.WithValidMethods([]string{"EdDSA"}),
		jwt.WithIssuer(Issuer),
		jwt.WithAudience(Audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second),
	)
	if err != nil || c.Subject == "" {
		return Principal{}, ErrInvalidToken
	}
	return Principal{UserID: c.Subject, Email: c.Email, Role: c.Role}, nil
}
