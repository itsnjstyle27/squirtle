package correlation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValid(t *testing.T) {
	cases := map[string]bool{
		"0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f": true,
		"req_123.abc":                          true,
		"":                                     false,
		"has space":                            false,
		"semi;colon":                           false,
		"newline\n":                            false,
		strings.Repeat("a", 65):                false,
	}
	for in, want := range cases {
		if got := Valid(in); got != want {
			t.Errorf("Valid(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestContextRoundTrip(t *testing.T) {
	ctx := WithID(context.Background(), "abc-123")
	if got := FromContext(ctx); got != "abc-123" {
		t.Fatalf("FromContext = %q", got)
	}
	if got := FromContext(WithID(context.Background(), "bad id")); got != "" {
		t.Fatalf("invalid id should be ignored, got %q", got)
	}
}

func TestMiddleware(t *testing.T) {
	var seen string
	h := Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = FromContext(r.Context())
	}))

	t.Run("generates an id", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if seen == "" || rec.Header().Get(HeaderRequestID) != seen {
			t.Fatalf("id %q, header %q", seen, rec.Header().Get(HeaderRequestID))
		}
	})

	t.Run("keeps a valid incoming id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(HeaderCorrelationID, "from-client-1")
		h.ServeHTTP(httptest.NewRecorder(), req)
		if seen != "from-client-1" {
			t.Fatalf("got %q", seen)
		}
	})

	t.Run("replaces an invalid incoming id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(HeaderRequestID, "<script>")
		h.ServeHTTP(httptest.NewRecorder(), req)
		if seen == "<script>" || !Valid(seen) {
			t.Fatalf("got %q", seen)
		}
	})
}
