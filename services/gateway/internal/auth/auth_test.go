package auth

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// While identity is down, tokens with unknown keys must not turn into one
// request to it each.
func TestFailedRefreshIsNotRepeatedPerRequest(t *testing.T) {
	hits := 0
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer jwks.Close()
	v := NewVerifier(jwks.URL, slog.New(slog.DiscardHandler))
	for range 5 {
		if _, err := v.key(t.Context(), "unknown"); err == nil {
			t.Fatal("an unknown key was accepted")
		}
	}
	if hits != 1 {
		t.Fatalf("%d refresh attempts, want 1", hits)
	}
}
