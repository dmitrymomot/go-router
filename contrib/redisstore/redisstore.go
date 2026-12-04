// Package redisstore keeps the counters of middleware.RateLimit and the keys
// of middleware.Idempotency in Redis, so every instance of an application
// shares them. It is a module of its own, so the router itself stays free of
// dependencies.
//
//	rdb := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
//	r.Use(middleware.RateLimitWithConfig(middleware.RateLimitConfig[*Context]{
//		Store:   redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{Rate: 5, Burst: 20}),
//		Headers: true,
//	}))
//	r.Use(middleware.Idempotency[*Context](redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{})))
//
// Each operation is one Lua script, so it is atomic across instances, and the
// time of a token bucket is the time of the Redis server, so the clocks of the
// instances do not matter.
package redisstore

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
)

// Client is what the stores need of a Redis client: *redis.Client,
// *redis.ClusterClient and redis.UniversalClient all are.
type Client interface {
	redis.Scripter
}

// RateLimitConfig configures [NewRateLimit]. Rate is the tokens per second
// that refill a bucket, and it is required. Burst is how many a bucket holds,
// one when zero. Prefix starts every key, "ratelimit:" when empty.
type RateLimitConfig struct {
	Prefix string
	Rate   float64
	Burst  int
}

// RateLimit is a token bucket in Redis. It is a
// [middleware.RateLimitQuotaStore], so RateLimit can charge a cost and send
// the RateLimit headers.
type RateLimit struct {
	rdb    Client
	prefix string
	rate   float64
	burst  float64
}

// NewRateLimit builds a [RateLimit] over rdb.
//
// NewRateLimit panics on a nil client, a Rate that is not above zero, and a
// negative Burst.
func NewRateLimit(rdb Client, cfg RateLimitConfig) *RateLimit {
	if rdb == nil {
		panic("redisstore: NewRateLimit needs a client")
	}
	if cfg.Rate <= 0 || math.IsNaN(cfg.Rate) || math.IsInf(cfg.Rate, 0) {
		panic("redisstore: NewRateLimit needs a Rate above zero")
	}
	if cfg.Burst < 0 {
		panic("redisstore: NewRateLimit needs a Burst of zero or more")
	}
	return &RateLimit{
		rdb:    rdb,
		prefix: cmp.Or(cfg.Prefix, "ratelimit:"),
		rate:   cfg.Rate,
		burst:  float64(cmp.Or(cfg.Burst, 1)),
	}
}

// The bucket: tokens and the time of the last call, in microseconds of the
// server clock. A refused call spends nothing. The key lives as long as a
// bucket takes to fill, and a little more.
var tokenBucket = redis.NewScript(`
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local cost = tonumber(ARGV[3])
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000000 + tonumber(t[2])
local data = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])
if tokens == nil or ts == nil then
  tokens = burst
  ts = now
end
tokens = math.min(burst, tokens + math.max(0, now - ts) / 1000000 * rate)
local allowed = 0
if tokens >= cost then
  tokens = tokens - cost
  allowed = 1
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', tostring(now))
redis.call('PEXPIRE', KEYS[1], math.ceil(burst / rate * 1000) + 1000)
return {allowed, tostring(tokens)}
`)

// Allow spends one token.
func (s *RateLimit) Allow(c router.Context, id string) (bool, time.Duration, error) {
	q, err := s.AllowN(c, id, 1)
	return q.Allowed, q.RetryAfter, err
}

// AllowN spends cost tokens, at least one.
func (s *RateLimit) AllowN(c router.Context, id string, cost int) (middleware.RateLimitQuota, error) {
	need := float64(max(cost, 1))
	res, err := tokenBucket.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + id},
		s.rate, s.burst, need).Slice()
	if err != nil {
		return middleware.RateLimitQuota{}, fmt.Errorf("redisstore: rate limit: %w", err)
	}
	if len(res) != 2 {
		return middleware.RateLimitQuota{}, fmt.Errorf("redisstore: rate limit: the script answered %v", res)
	}
	allowed, _ := res[0].(int64)
	tokensText, _ := res[1].(string)
	tokens, err := strconv.ParseFloat(tokensText, 64)
	if err != nil {
		return middleware.RateLimitQuota{}, fmt.Errorf("redisstore: rate limit: the script answered %v", res)
	}
	q := middleware.RateLimitQuota{
		Allowed:   allowed == 1,
		Limit:     int(s.burst),
		Remaining: int(tokens),
		Window:    s.dur(s.burst),
		Reset:     s.dur(s.burst - tokens),
	}
	if !q.Allowed {
		if need <= s.burst {
			q.RetryAfter = s.dur(need - tokens)
		} else {
			q.RetryAfter = q.Window
		}
	}
	return q, nil
}

func (s *RateLimit) dur(tokens float64) time.Duration {
	if tokens <= 0 {
		return 0
	}
	return time.Duration(math.Ceil(tokens / s.rate * float64(time.Second)))
}

// IdempotencyConfig configures [NewIdempotency]. MaxAge is how long a key
// lives from its claim, [middleware.DefaultIdempotencyMaxAge] when zero.
// Prefix starts every key, "idempotency:" when empty.
type IdempotencyConfig struct {
	Prefix string
	MaxAge time.Duration
}

// Idempotency is a [middleware.IdempotencyStore] in Redis.
type Idempotency struct {
	rdb    Client
	prefix string
	maxAge time.Duration
}

// NewIdempotency builds an [Idempotency] over rdb.
//
// NewIdempotency panics on a nil client and a negative MaxAge.
func NewIdempotency(rdb Client, cfg IdempotencyConfig) *Idempotency {
	if rdb == nil {
		panic("redisstore: NewIdempotency needs a client")
	}
	if cfg.MaxAge < 0 {
		panic("redisstore: NewIdempotency needs a MaxAge of zero or more")
	}
	return &Idempotency{
		rdb:    rdb,
		prefix: cmp.Or(cfg.Prefix, "idempotency:"),
		maxAge: cmp.Or(cfg.MaxAge, middleware.DefaultIdempotencyMaxAge),
	}
}

// An entry is a hash: fp, and answer once it is stored. claim answers nil
// when it took the key, and the fields otherwise.
var (
	claimScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then
  return redis.call('HMGET', KEYS[1], 'fp', 'answer')
end
redis.call('HSET', KEYS[1], 'fp', ARGV[1])
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return nil
`)
	completeScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 and redis.call('HEXISTS', KEYS[1], 'answer') == 0 then
  redis.call('HSET', KEYS[1], 'answer', ARGV[1])
  return 1
end
return 0
`)
	releaseScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 and redis.call('HEXISTS', KEYS[1], 'answer') == 0 then
  return redis.call('DEL', KEYS[1])
end
return 0
`)
)

// Claim takes key for a request with the fingerprint fp, or reports the entry
// that holds it.
func (s *Idempotency) Claim(c router.Context, key string, fp []byte) (middleware.IdempotencyEntry, bool, error) {
	res, err := claimScript.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + key},
		fp, s.maxAge.Milliseconds()).Slice()
	if errors.Is(err, redis.Nil) {
		return middleware.IdempotencyEntry{}, true, nil
	}
	if err != nil {
		return middleware.IdempotencyEntry{}, false, fmt.Errorf("redisstore: claim: %w", err)
	}
	var entry middleware.IdempotencyEntry
	if len(res) == 2 {
		if v, ok := res[0].(string); ok {
			entry.Fingerprint = []byte(v)
		}
		if v, ok := res[1].(string); ok {
			var rec router.Recorded
			if err := json.Unmarshal([]byte(v), &rec); err != nil {
				return middleware.IdempotencyEntry{}, false, fmt.Errorf("redisstore: decode the answer of %q: %w", key, err)
			}
			entry.Answer = &rec
		}
	}
	return entry, false, nil
}

// Complete stores the answer of a running key.
func (s *Idempotency) Complete(c router.Context, key string, rec router.Recorded) error {
	body, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("redisstore: encode the answer of %q: %w", key, err)
	}
	if err := completeScript.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + key}, body).Err(); err != nil {
		return fmt.Errorf("redisstore: complete: %w", err)
	}
	return nil
}

// Release deletes a running key, so a repeat runs again.
func (s *Idempotency) Release(c router.Context, key string) error {
	if err := releaseScript.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + key}).Err(); err != nil {
		return fmt.Errorf("redisstore: release: %w", err)
	}
	return nil
}

var (
	_ middleware.RateLimitQuotaStore = (*RateLimit)(nil)
	_ middleware.IdempotencyStore    = (*Idempotency)(nil)
)
