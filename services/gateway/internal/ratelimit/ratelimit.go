// Package ratelimit implements a token bucket in Redis, shared by every
// gateway replica.
package ratelimit

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// Bucket parameters.
type Bucket struct {
	Rate  float64 // tokens added per second
	Burst int     // bucket size
}

// Limiter checks buckets in Redis.
type Limiter struct {
	rdb *redis.Client
}

// New returns a limiter on rdb.
func New(rdb *redis.Client) *Limiter { return &Limiter{rdb: rdb} }

// The bucket lives in a hash {tokens, ts}. Redis TIME keeps every gateway on
// the same clock; the whole check-and-take runs atomically in Redis.
var script = redis.NewScript(`
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local data = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(data[1]) or burst
local ts = tonumber(data[2]) or now
tokens = math.min(burst, tokens + math.max(0, now - ts) / 1000 * rate)
local allowed = 0
local retry = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  retry = (1 - tokens) / rate
end
redis.call('HSET', KEYS[1], 'tokens', tokens, 'ts', now)
redis.call('PEXPIRE', KEYS[1], math.ceil(burst / rate * 1000) + 1000)
return {allowed, tostring(retry), tostring(math.floor(tokens))}
`)

// Result of one check.
type Result struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

// Allow takes one token from key's bucket.
func (l *Limiter) Allow(ctx context.Context, key string, b Bucket) (Result, error) {
	res, err := script.Run(ctx, l.rdb, []string{"rl:" + key}, b.Rate, b.Burst).Slice()
	if err != nil {
		return Result{}, fmt.Errorf("ratelimit: %w", err)
	}
	if len(res) != 3 {
		return Result{}, fmt.Errorf("ratelimit: unexpected reply %v", res)
	}
	allowed, _ := res[0].(int64)
	retrySec, _ := strconv.ParseFloat(fmt.Sprint(res[1]), 64)
	remaining, _ := strconv.Atoi(fmt.Sprint(res[2]))
	return Result{
		Allowed:    allowed == 1,
		Remaining:  remaining,
		RetryAfter: time.Duration(retrySec * float64(time.Second)),
	}, nil
}
