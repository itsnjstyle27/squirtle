package problem

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/itsnjstyle27/squirtle/pkg/correlation"
)

func TestWrite(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/orders", nil)
	req = req.WithContext(correlation.WithID(req.Context(), "corr-9"))
	rec := httptest.NewRecorder()

	Write(rec, req, New(http.StatusConflict, "only 2 left").WithType("insufficient-stock").With("available", 2))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != ContentType {
		t.Fatalf("content-type = %q", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type":           "urn:squirtle:problem:insufficient-stock",
		"title":          "Conflict",
		"status":         float64(409),
		"detail":         "only 2 left",
		"instance":       "/v1/orders",
		"available":      float64(2),
		"correlation_id": "corr-9",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("%s = %v, want %v", k, body[k], v)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	in := Validation(FieldError{Field: "qty", Message: "must be positive"})
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Problem
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Status != 400 || out.Type != "urn:squirtle:problem:validation" || out.Extensions["errors"] == nil {
		t.Fatalf("round trip lost data: %+v", out)
	}
}

func TestWithDoesNotMutate(t *testing.T) {
	base := New(http.StatusBadRequest, "x").With("a", 1)
	_ = base.With("b", 2)
	if _, ok := base.Extensions["b"]; ok {
		t.Fatal("With mutated the original problem")
	}
}
