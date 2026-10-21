package config

import (
	"strings"
	"testing"
	"time"
)

func TestEnv(t *testing.T) {
	env := FromMap(map[string]string{
		"NAME":    "  order  ",
		"PORT":    "8080",
		"TIMEOUT": "250ms",
		"DEBUG":   "true",
		"BROKERS": "a:9092, b:9092,,",
		"EMPTY":   "   ",
	})

	if got := env.String("NAME", "x"); got != "order" {
		t.Errorf("String = %q, want trimmed value", got)
	}
	if got := env.String("EMPTY", "fallback"); got != "fallback" {
		t.Errorf("blank value should fall back, got %q", got)
	}
	if got := env.Int("PORT", 0); got != 8080 {
		t.Errorf("Int = %d", got)
	}
	if got := env.Duration("TIMEOUT", time.Second); got != 250*time.Millisecond {
		t.Errorf("Duration = %v", got)
	}
	if !env.Bool("DEBUG", false) {
		t.Error("Bool = false")
	}
	if got := env.List("BROKERS", nil); len(got) != 2 || got[1] != "b:9092" {
		t.Errorf("List = %q", got)
	}
	if err := env.Err(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnvCollectsAllErrors(t *testing.T) {
	env := FromMap(map[string]string{"PORT": "eighty", "TIMEOUT": "soon"})
	env.Required("DATABASE_URL")
	env.Int("PORT", 1)
	env.Duration("TIMEOUT", time.Second)

	err := env.Err()
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"DATABASE_URL is required", "PORT", "TIMEOUT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}
