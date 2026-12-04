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
//
// The calls run on a context that ignores the cancellation of the request, so
// a client that leaves does not abandon an update half done; bound them with
// the timeouts of the Redis client instead. By default an error of Redis
// fails the request with a 500. FailOpen lets the request through instead,
// for a limit that is a courtesy rather than a guard.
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
// one when zero. Prefix starts every key, "ratelimit:" when empty. FailOpen
// allows a request when Redis fails, and OnError, when set, hears of each such
// failure, so it can be logged.
type RateLimitConfig struct {
	OnError  func(error)
	Prefix   string
	Rate     float64
	Burst    int
	FailOpen bool
}

// RateLimit is a token bucket in Redis. It is a
// [middleware.RateLimitQuotaStore], so RateLimit can charge a cost and send
// the RateLimit headers.
type RateLimit struct {
	rdb      Client
	onError  func(error)
	prefix   string
	rate     float64
	burst    float64
	failOpen bool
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
		rdb:      rdb,
		prefix:   cmp.Or(cfg.Prefix, "ratelimit:"),
		rate:     cfg.Rate,
		burst:    float64(cmp.Or(cfg.Burst, 1)),
		failOpen: cfg.FailOpen,
		onError:  cfg.OnError,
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
	q, err := s.allowN(c, id, cost)
	if err != nil {
		if s.onError != nil {
			s.onError(err)
		}
		if s.failOpen {
			return middleware.RateLimitQuota{Allowed: true, Limit: int(s.burst), Remaining: int(s.burst), Window: s.dur(s.burst)}, nil
		}
	}
	return q, err
}

func (s *RateLimit) allowN(c router.Context, id string, cost int) (middleware.RateLimitQuota, error) {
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

// IdempotencyConfig configures [NewIdempotency]. MaxAge is how long a stored
// answer lives, [middleware.DefaultIdempotencyMaxAge] when zero. LockTTL is how
// long a claim holds its key before the answer is stored, [DefaultLockTTL]
// when zero: a process that dies mid-request leaves the key held that long,
// and a request that runs longer can run twice, so set it above the timeout
// of the handler. Prefix starts every key, "idempotency:" when empty.
//
// FailOpen runs the request without the guard when Redis fails, rather than
// failing it, and OnError, when set, hears of each such failure.
type IdempotencyConfig struct {
	OnError  func(error)
	Prefix   string
	MaxAge   time.Duration
	LockTTL  time.Duration
	FailOpen bool
}

// DefaultLockTTL is how long a claim holds its key by default: well above
// the 30s of middleware.DefaultTimeout.
const DefaultLockTTL = 2 * time.Minute

// Idempotency is a [middleware.IdempotencyStore] in Redis.
type Idempotency struct {
	rdb      Client
	onError  func(error)
	prefix   string
	maxAge   time.Duration
	lockTTL  time.Duration
	failOpen bool
}

// NewIdempotency builds an [Idempotency] over rdb.
//
// NewIdempotency panics on a nil client and a negative MaxAge or LockTTL.
func NewIdempotency(rdb Client, cfg IdempotencyConfig) *Idempotency {
	if rdb == nil {
		panic("redisstore: NewIdempotency needs a client")
	}
	if cfg.MaxAge < 0 || cfg.LockTTL < 0 {
		panic("redisstore: NewIdempotency needs a MaxAge and a LockTTL of zero or more")
	}
	return &Idempotency{
		rdb:      rdb,
		prefix:   cmp.Or(cfg.Prefix, "idempotency:"),
		maxAge:   cmp.Or(cfg.MaxAge, middleware.DefaultIdempotencyMaxAge),
		lockTTL:  cmp.Or(cfg.LockTTL, DefaultLockTTL),
		failOpen: cfg.FailOpen,
		onError:  cfg.OnError,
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
  redis.call('PEXPIRE', KEYS[1], ARGV[2])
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
	entry, claimed, err := s.claim(c, key, fp)
	if err != nil && s.fail(err) {
		return middleware.IdempotencyEntry{}, true, nil
	}
	return entry, claimed, err
}

// fail reports err to OnError, and whether to go on without the guard.
func (s *Idempotency) fail(err error) bool {
	if s.onError != nil {
		s.onError(err)
	}
	return s.failOpen
}

func (s *Idempotency) claim(c router.Context, key string, fp []byte) (middleware.IdempotencyEntry, bool, error) {
	res, err := claimScript.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + key},
		fp, s.lockTTL.Milliseconds()).Slice()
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
	if err := completeScript.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + key},
		body, s.maxAge.Milliseconds()).Err(); err != nil {
		if err = fmt.Errorf("redisstore: complete: %w", err); s.fail(err) {
			return nil
		}
		return err
	}
	return nil
}

// Release deletes a running key, so a repeat runs again.
func (s *Idempotency) Release(c router.Context, key string) error {
	if err := releaseScript.Run(context.WithoutCancel(c), s.rdb, []string{s.prefix + key}).Err(); err != nil {
		if err = fmt.Errorf("redisstore: release: %w", err); s.fail(err) {
			return nil
		}
		return err
	}
	return nil
}

var (
	_ middleware.RateLimitQuotaStore = (*RateLimit)(nil)
	_ middleware.IdempotencyStore    = (*Idempotency)(nil)
)
