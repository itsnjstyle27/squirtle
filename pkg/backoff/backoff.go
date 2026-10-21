// Package backoff computes retry delays.
//
// Retrying at fixed intervals makes every client that failed together retry
// together, hammering a dependency just as it recovers. Exponential growth
// spaces attempts out; jitter spreads clients apart.
package backoff

import (
	"context"
	"math/rand/v2"
	"time"
)

// Jittered returns the delay before retry number attempt (1-based): base
// doubled per attempt, capped at maxDelay, then randomised to [d/2, d].
func Jittered(attempt int, base, maxDelay time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := base << min(attempt-1, 30)
	if d <= 0 || d > maxDelay {
		d = maxDelay
	}
	return d/2 + rand.N(d/2+1) //nolint:gosec // jitter needs spread, not unpredictability
}

// Sleep waits for d or until ctx is done, reporting whether the full delay elapsed.
func Sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
