package backoff

import (
	"context"
	"testing"
	"time"
)

func TestJitteredStaysWithinBounds(t *testing.T) {
	base, maxDelay := 100*time.Millisecond, time.Second
	for attempt := 0; attempt <= 64; attempt++ {
		want := maxDelay
		if attempt <= 4 {
			want = base << max(attempt-1, 0)
		}
		for range 50 {
			d := Jittered(attempt, base, maxDelay)
			if d < want/2 || d > want {
				t.Fatalf("attempt %d: %v outside [%v, %v]", attempt, d, want/2, want)
			}
		}
	}
}

func TestSleepStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if Sleep(ctx, time.Minute) {
		t.Fatal("Sleep reported a full wait on a cancelled context")
	}
	if time.Since(start) > time.Second {
		t.Fatal("Sleep did not return promptly")
	}
}
