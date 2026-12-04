package middleware

import (
	"cmp"
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/dmitrymomot/go-router"
)

// The defaults of the memory store: how long it keeps a client it has not
// heard from, and how many clients it tracks.
const (
	DefaultRateLimitMaxAge     = 3 * time.Minute
	DefaultRateLimitMaxEntries = 64 << 10
)

// RateLimitStore decides whether one client may make one more request. Allow
// reports whether the request passes and, when it does not, how long the
// client has to wait. An error from Allow reaches the client as a 500.
//
// [NewRateLimitMemoryStore] holds the counters in this process. Implement the
// interface to share them across several, such as through Redis.
type RateLimitStore interface {
	Allow(c router.Context, id string) (bool, time.Duration, error)
}

// RateLimitQuotaStore is a [RateLimitStore] that can also charge a request
// more than one unit and report the quota of the client, which lets
// [RateLimit] weigh an expensive route with RateLimitConfig.Cost and send the
// RateLimit and RateLimit-Policy headers. The memory store implements it.
type RateLimitQuotaStore interface {
	RateLimitStore
	// AllowN charges cost units to id, and reports whether the request passes
	// and the quota as it stands after the charge.
	AllowN(c router.Context, id string, cost int) (RateLimitQuota, error)
}

// RateLimitQuota is the answer of [RateLimitQuotaStore.AllowN].
//
// Limit is how many units the client may spend in Window, the burst of a
// token bucket and the time it takes to refill. Remaining is what is left
// after this request, and Reset how long until the quota is whole again.
// RetryAfter is how long a refused client has to wait.
type RateLimitQuota struct {
	Window     time.Duration
	Reset      time.Duration
	RetryAfter time.Duration
	Limit      int
	Remaining  int
	Allowed    bool
}

// RateLimitConfig configures [RateLimitWithConfig].
//
// Store is required. Client says who the client is, and a nil one takes the
// address that [ClientIP] reports, with an IPv6 address cut to its /64, since
// one host holds a whole /64. A NAT64 address counts as the IPv4 client
// behind it. Report the account id instead to limit a
// signed-in user rather than an address. An empty id is one client like any
// other.
//
// OnReject answers a refused request. The Retry-After header is already set
// when it runs, and err is the 429 the middleware would report, wrapping a
// [*RateLimitError] that names the client and its wait. Return an error to
// report it in place of the request, or nil to say that OnReject wrote the
// answer itself; either way the request goes no further. A nil OnReject
// reports err.
//
// Cost, when set, is how many units a request spends, so an expensive route
// counts for more; a cost under one counts as one. It needs a Store that is a
// [RateLimitQuotaStore].
//
// Headers sends the quota on every answer, passed or refused, in the RateLimit
// and RateLimit-Policy headers of the IETF draft
// (draft-ietf-httpapi-ratelimit-headers): RateLimit-Policy: "default";q=10;w=5
// and RateLimit: "default";r=7;t=2. Policy names the policy in them, "default"
// when empty. It needs a Store that is a [RateLimitQuotaStore].
type RateLimitConfig[C router.Context] struct {
	Skip     func(c C) bool
	Store    RateLimitStore
	Client   func(c C) string
	OnReject func(c C, err error) error
	Cost     func(c C) int
	Policy   string
	Headers  bool
}

// RateLimitError is the cause of the 429 of [RateLimit]: the client the store
// turned away, and how long it has to wait. Reach it with [errors.As].
type RateLimitError struct {
	Client     string
	RetryAfter time.Duration
}

// Error reports the client and its wait.
func (e *RateLimitError) Error() string {
	return fmt.Sprintf("middleware: rate limit reached for %q; retry after %s", e.Client, e.RetryAfter)
}

// RateLimitMemoryStoreConfig configures [NewRateLimitMemoryStoreWithConfig].
// Rate is the requests per second that refill the bucket, and it is required.
// Burst is how many the bucket holds, and zero takes one. MaxAge is how
// long a client that went quiet is remembered, and zero takes
// [DefaultRateLimitMaxAge].
//
// MaxEntries caps how many clients the store tracks, so a flood of one-off
// clients cannot exhaust the memory, and zero takes
// [DefaultRateLimitMaxEntries]. The store splits the clients across shards by
// a hash of their id, and each shard holds an even share of MaxEntries. A full
// shard forgets its client whose entry expires first, which is the one
// closest to a full bucket, to make room for a new one. So a flood of new
// clients can refill the bucket of a quiet one early, and it can never lock a
// new client out. A shard can fill before the store as a whole does.
type RateLimitMemoryStoreConfig struct {
	Rate       float64
	Burst      int
	MaxAge     time.Duration
	MaxEntries int
}

// RateLimit refuses a request that store turns away, with a 429 and a
// Retry-After header. The client is the address that [ClientIP] reports, an
// IPv6 address cut to its /64, so put [RealIP] in front where a proxy is.
//
// See Order in the package doc for where it goes.
//
// RateLimit panics if store is nil.
func RateLimit[C router.Context](store RateLimitStore) router.Middleware[C] {
	return RateLimitWithConfig(RateLimitConfig[C]{Store: store})
}

// RateLimitWithConfig is [RateLimit] with a configuration.
//
// RateLimitWithConfig panics on a nil Store, and on Cost or Headers with a
// Store that is not a [RateLimitQuotaStore].
func RateLimitWithConfig[C router.Context](cfg RateLimitConfig[C]) router.Middleware[C] {
	if cfg.Store == nil {
		panic("middleware: RateLimitWithConfig needs a Store")
	}
	quotaStore, isQuota := cfg.Store.(RateLimitQuotaStore)
	if (cfg.Cost != nil || cfg.Headers) && !isQuota {
		panic("middleware: RateLimitConfig sets Cost or Headers with a Store that is not a RateLimitQuotaStore")
	}
	policy := strconv.Quote(cmp.Or(cfg.Policy, "default"))
	if cfg.Client == nil {
		cfg.Client = func(c C) string { return clientNetwork(c) }
	}

	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			if skipped(cfg.Skip, c) {
				return next(c)
			}

			id := cfg.Client(c)
			var (
				allowed    bool
				retryAfter time.Duration
				err        error
			)
			if cfg.Cost != nil || cfg.Headers {
				cost := 1
				if cfg.Cost != nil {
					cost = max(cfg.Cost(c), 1)
				}
				var q RateLimitQuota
				q, err = quotaStore.AllowN(c, id, cost)
				allowed, retryAfter = q.Allowed, q.RetryAfter
				if err == nil && cfg.Headers {
					setQuotaHeaders(c.Response(), policy, q)
				}
			} else {
				allowed, retryAfter, err = cfg.Store.Allow(c, id)
			}
			if err != nil {
				return router.ErrInternalServerError.WithError(
					fmt.Errorf("middleware: rate limit store: %w", err))
			}
			if !allowed {
				setRetryAfter(c.Response(), retryAfter)
				err := router.ErrTooManyRequests.WithError(&RateLimitError{Client: id, RetryAfter: retryAfter})
				if cfg.OnReject == nil {
					return err
				}
				return cfg.OnReject(c, err)
			}
			return next(c)
		}
	}
}

// setQuotaHeaders sets RateLimit-Policy and RateLimit, with the times in
// whole seconds, rounded up.
func setQuotaHeaders(res *router.Response, policy string, q RateLimitQuota) {
	h := res.Header()
	h.Set("RateLimit-Policy", policy+";q="+strconv.Itoa(q.Limit)+";w="+strconv.FormatInt(ceilSeconds(q.Window), 10))
	h.Set("RateLimit", policy+";r="+strconv.Itoa(max(q.Remaining, 0))+";t="+strconv.FormatInt(ceilSeconds(q.Reset), 10))
}

func ceilSeconds(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	seconds := d / time.Second
	if d%time.Second != 0 {
		seconds++
	}
	return int64(seconds)
}

// setRetryAfter sets Retry-After to wait, rounded up to whole seconds, when
// wait is above zero.
func setRetryAfter(res *router.Response, wait time.Duration) {
	if wait > 0 {
		// Rounding up by division and remainder, so the largest wait does not
		// overflow.
		seconds := wait / time.Second
		if wait%time.Second != 0 {
			seconds++
		}
		res.Header().Set(router.HeaderRetryAfter, strconv.FormatInt(int64(seconds), 10))
	}
}

// NewRateLimitMemoryStore builds a token bucket store in this process: rate
// tokens per second, burst tokens at most, and a client forgotten after
// maxAge of quiet. A burst of zero takes one, and a maxAge of zero
// takes [DefaultRateLimitMaxAge].
//
// The counters live in one process, so several instances each hold their own.
//
// NewRateLimitMemoryStore panics on a rate that is not above zero, and on a
// negative burst or maxAge.
func NewRateLimitMemoryStore(rate float64, burst int, maxAge time.Duration) RateLimitStore {
	return NewRateLimitMemoryStoreWithConfig(RateLimitMemoryStoreConfig{
		Rate:   rate,
		Burst:  burst,
		MaxAge: maxAge,
	})
}

// NewRateLimitMemoryStoreWithConfig is [NewRateLimitMemoryStore] with a
// configuration, which also caps how many clients the store tracks.
//
// NewRateLimitMemoryStoreWithConfig panics on a Rate that is not above zero,
// and on a negative Burst, MaxAge or MaxEntries.
func NewRateLimitMemoryStoreWithConfig(cfg RateLimitMemoryStoreConfig) RateLimitStore {
	if cfg.Rate <= 0 || math.IsNaN(cfg.Rate) || math.IsInf(cfg.Rate, 0) {
		panic("middleware: NewRateLimitMemoryStore needs a Rate above zero")
	}
	if cfg.Burst < 0 {
		panic("middleware: NewRateLimitMemoryStore needs a Burst of zero or more")
	}
	if cfg.MaxAge < 0 {
		panic("middleware: NewRateLimitMemoryStore needs a MaxAge of zero or more")
	}
	if cfg.MaxEntries < 0 {
		panic("middleware: NewRateLimitMemoryStore needs a MaxEntries of zero or more")
	}
	maxEntries := cmp.Or(cfg.MaxEntries, DefaultRateLimitMaxEntries)
	s := &memoryStore{
		seed:       maphash.MakeSeed(),
		rate:       cfg.Rate,
		burst:      float64(cmp.Or(cfg.Burst, 1)),
		maxAge:     cmp.Or(cfg.MaxAge, DefaultRateLimitMaxAge),
		maxEntries: maxEntries,
		nshards:    uint64(min(maxEntries, memoryStoreShards)),
	}
	// Each shard takes an even share, the first ones a client more, so the
	// shares add up to maxEntries. A store smaller than the shard count uses
	// fewer shards, one client each.
	n := int(s.nshards)
	for i := range n {
		s.shards[i].capacity = maxEntries / n
		if i < maxEntries%n {
			s.shards[i].capacity++
		}
		s.shards[i].sweepNext = (i + 1) % n
	}
	return s
}

type bucket struct {
	id        string
	seen      time.Time
	expires   time.Time
	tokens    float64
	heapIndex int
}

const (
	memoryStoreShards = 32
	memorySweepBatch  = 16
	// memorySweepEvery is how many calls a shard takes between sweeps of
	// another shard, which keeps a shard with no traffic of its own from
	// holding expired clients for good.
	memorySweepEvery = 8
)

type memoryShard struct {
	mu        sync.Mutex
	visitors  map[string]*bucket
	expiry    []*bucket
	capacity  int
	calls     int
	sweepNext int
}

type memoryStore struct {
	shards     [memoryStoreShards]memoryShard
	seed       maphash.Seed
	nshards    uint64
	rate       float64
	burst      float64
	maxAge     time.Duration
	maxEntries int
}

func (s *memoryStore) Allow(c router.Context, id string) (bool, time.Duration, error) {
	q, err := s.AllowN(c, id, 1)
	return q.Allowed, q.RetryAfter, err
}

// AllowN charges cost tokens. A refused request spends none.
func (s *memoryStore) AllowN(_ router.Context, id string, cost int) (RateLimitQuota, error) {
	need := float64(max(cost, 1))
	shard := s.shard(id)
	shard.mu.Lock()
	now := time.Now()
	shard.cleanup(now)

	b := shard.visitors[id]
	for b == nil && len(shard.visitors) >= shard.capacity && len(shard.expiry) > 0 {
		// The shard is full. Forget its client that expires first.
		shard.evictFirst()
	}
	if b == nil {
		if shard.visitors == nil {
			shard.visitors = make(map[string]*bucket)
		}
		b = &bucket{id: id, heapIndex: -1}
		b.tokens = s.burst
		shard.visitors[id] = b
	} else {
		b.tokens = min(s.burst, b.tokens+now.Sub(b.seen).Seconds()*s.rate)
	}
	b.seen = now

	allowed := b.tokens >= need
	var wait time.Duration
	if allowed {
		b.tokens -= need
	} else if need <= s.burst {
		wait = tokenDuration(need-b.tokens, s.rate)
	} else {
		// More than the bucket holds: it never passes. The wait is the
		// window, so the client still gets a Retry-After and backs off.
		wait = tokenDuration(s.burst, s.rate)
	}
	q := RateLimitQuota{
		Allowed:    allowed,
		RetryAfter: wait,
		Limit:      int(s.burst),
		Remaining:  int(b.tokens),
		Window:     tokenDuration(s.burst, s.rate),
		Reset:      tokenDuration(s.burst-b.tokens, s.rate),
	}
	s.schedule(shard, b, now)
	other := s.sweepTarget(shard)
	shard.mu.Unlock()

	// A shard that is busy is swept by its own traffic, so it is skipped
	// rather than waited for.
	if other != nil && other.mu.TryLock() {
		other.cleanup(now)
		other.mu.Unlock()
	}
	return q, nil
}

// sweepTarget reports the shard that this call of shard sweeps, or nil. It
// runs under the lock of shard.
func (s *memoryStore) sweepTarget(shard *memoryShard) *memoryShard {
	if shard.calls++; shard.calls < memorySweepEvery {
		return nil
	}
	shard.calls = 0
	other := &s.shards[shard.sweepNext]
	shard.sweepNext = (shard.sweepNext + 1) % int(s.nshards)
	if other == shard {
		return nil
	}
	return other
}

func (s *memoryStore) shard(id string) *memoryShard {
	i := maphash.String(s.seed, id) % s.nshards
	return &s.shards[i]
}

func (s *memoryStore) schedule(shard *memoryShard, b *bucket, now time.Time) {
	lifetime := s.maxAge
	if refill := tokenDuration(s.burst-b.tokens, s.rate); refill > lifetime {
		lifetime = refill
	}
	b.expires = now.Add(lifetime)
	if b.heapIndex < 0 {
		shard.heapPush(b)
		return
	}
	shard.heapFix(b.heapIndex)
}

func tokenDuration(tokens, rate float64) time.Duration {
	if tokens <= 0 {
		return 0
	}
	nanos := tokens / rate * float64(time.Second)
	if nanos >= float64(math.MaxInt64) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(math.Ceil(nanos))
}

// evictFirst drops the entry of the shard that expires first.
func (s *memoryShard) evictFirst() {
	if len(s.expiry) == 0 {
		return
	}
	b := s.heapPop()
	if s.visitors[b.id] == b {
		delete(s.visitors, b.id)
	}
}

func (s *memoryShard) cleanup(now time.Time) int {
	removed := 0
	for range memorySweepBatch {
		if len(s.expiry) == 0 || s.expiry[0].expires.After(now) {
			return removed
		}
		b := s.heapPop()
		if s.visitors[b.id] == b {
			delete(s.visitors, b.id)
			removed++
		}
	}
	return removed
}

func (s *memoryShard) heapPush(b *bucket) {
	b.heapIndex = len(s.expiry)
	s.expiry = append(s.expiry, b)
	s.heapUp(b.heapIndex)
}

func (s *memoryShard) heapPop() *bucket {
	b := s.expiry[0]
	last := len(s.expiry) - 1
	if last == 0 {
		s.expiry = s.expiry[:0]
		b.heapIndex = -1
		return b
	}
	s.expiry[0] = s.expiry[last]
	s.expiry[0].heapIndex = 0
	s.expiry[last] = nil
	s.expiry = s.expiry[:last]
	b.heapIndex = -1
	s.heapDown(0)
	return b
}

func (s *memoryShard) heapFix(i int) {
	if !s.heapDown(i) {
		s.heapUp(i)
	}
}

func (s *memoryShard) heapUp(i int) {
	for i > 0 {
		parent := (i - 1) / 2
		if !s.expiry[i].expires.Before(s.expiry[parent].expires) {
			return
		}
		s.heapSwap(i, parent)
		i = parent
	}
}

func (s *memoryShard) heapDown(i int) bool {
	start := i
	for {
		left := 2*i + 1
		if left >= len(s.expiry) {
			break
		}
		smallest := left
		if right := left + 1; right < len(s.expiry) &&
			s.expiry[right].expires.Before(s.expiry[left].expires) {
			smallest = right
		}
		if !s.expiry[smallest].expires.Before(s.expiry[i].expires) {
			break
		}
		s.heapSwap(i, smallest)
		i = smallest
	}
	return i != start
}

func (s *memoryShard) heapSwap(i, j int) {
	s.expiry[i], s.expiry[j] = s.expiry[j], s.expiry[i]
	s.expiry[i].heapIndex = i
	s.expiry[j].heapIndex = j
}
