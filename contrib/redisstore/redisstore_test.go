package redisstore_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/contrib/redisstore"
	"github.com/dmitrymomot/go-router/middleware"
)

type appContext struct{ router.Base }

func newRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return mr, rdb
}

func newRouter() *router.Router[*appContext] {
	return router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestRateLimitSharedAcrossInstances(t *testing.T) {
	mr, rdb := newRedis(t)
	mr.SetTime(time.Unix(1_800_000_000, 0))
	build := func() *router.Router[*appContext] {
		r := newRouter()
		r.Use(middleware.RateLimitWithConfig(middleware.RateLimitConfig[*appContext]{
			Store:   redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{Rate: 1, Burst: 2}),
			Headers: true,
		}))
		r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, "ok") })
		return r
	}
	a, b := build(), build()
	if rec := get(a, "/"); rec.Code != http.StatusOK || rec.Header().Get("RateLimit") != `"default";r=1;t=1` {
		t.Errorf("first = %d %q", rec.Code, rec.Header().Get("RateLimit"))
	}
	if rec := get(b, "/"); rec.Code != http.StatusOK {
		t.Errorf("second, other instance = %d", rec.Code)
	}
	rec := get(a, "/")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get(router.HeaderRetryAfter) != "1" {
		t.Errorf("third = %d, Retry-After %q, want 429 after 1s", rec.Code, rec.Header().Get(router.HeaderRetryAfter))
	}
	mr.SetTime(time.Unix(1_800_000_001, 0))
	if rec := get(b, "/"); rec.Code != http.StatusOK {
		t.Errorf("after a second = %d, want 200", rec.Code)
	}
	if ttl := mr.TTL("ratelimit:192.0.2.1"); ttl <= 0 || ttl > 4*time.Second {
		t.Errorf("TTL = %v", ttl)
	}
}

func TestRateLimitCostOverTheBurst(t *testing.T) {
	_, rdb := newRedis(t)
	s := redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{Rate: 2, Burst: 2, Prefix: "rl:"})
	r := newRouter()
	r.GET("/", func(c *appContext) error {
		q, err := s.AllowN(c, "a", 5)
		if err != nil {
			return err
		}
		ok, _, err := s.Allow(c, "a")
		if err != nil {
			return err
		}
		if q.Allowed || q.RetryAfter != time.Second || !ok {
			return c.String(http.StatusTeapot, "bad")
		}
		return c.String(http.StatusOK, "ok")
	})
	if rec := get(r, "/"); rec.Code != http.StatusOK {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestRateLimitStoreDown(t *testing.T) {
	mr, rdb := newRedis(t)
	r := newRouter()
	r.Use(middleware.RateLimit[*appContext](redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{Rate: 1})))
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, "ok") })
	mr.Close()
	if rec := get(r, "/"); rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

func post(h http.Handler, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/pay", strings.NewReader(body))
	req.Header.Set(router.HeaderContentType, router.MIMEApplicationJSON)
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIdempotencyAcrossInstances(t *testing.T) {
	_, rdb := newRedis(t)
	var runs atomic.Int32
	build := func() *router.Router[*appContext] {
		r := newRouter()
		r.Use(middleware.Idempotency[*appContext](redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{})))
		r.POST("/pay", func(c *appContext) error {
			n := runs.Add(1)
			c.Response().Header().Set("X-Run", string(rune('0'+n)))
			if c.Request().Header.Get("X-Fail") != "" {
				return router.ErrServiceUnavailable
			}
			return c.String(http.StatusCreated, "paid")
		})
		return r
	}
	a, b := build(), build()

	if rec := post(a, "k1", `{"amount":5}`); rec.Code != http.StatusCreated {
		t.Fatalf("first = %d", rec.Code)
	}
	rec := post(b, "k1", `{"amount":5}`)
	if rec.Code != http.StatusCreated || rec.Body.String() != "paid" || rec.Header().Get("X-Run") != "1" ||
		rec.Header().Get(middleware.HeaderIdempotentReplayed) != "true" {
		t.Errorf("replay on the other instance = %d %q run %q", rec.Code, rec.Body.String(), rec.Header().Get("X-Run"))
	}
	if runs.Load() != 1 {
		t.Errorf("runs = %d, want 1", runs.Load())
	}
	if rec := post(b, "k1", `{"amount":6}`); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusConflict {
		t.Errorf("another body with the key = %d, want a refusal", rec.Code)
	}
}

func TestIdempotencyReleaseOnFailure(t *testing.T) {
	_, rdb := newRedis(t)
	store := redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{MaxAge: time.Minute, Prefix: "idem:"})
	r := newRouter()
	r.POST("/claim", func(c *appContext) error {
		_, claimed, err := store.Claim(c, "k", []byte("fp"))
		if err != nil || !claimed {
			return c.String(http.StatusTeapot, "first claim failed")
		}
		held, claimed, err := store.Claim(c, "k", []byte("other"))
		if err != nil || claimed || string(held.Fingerprint) != "fp" || held.Answer != nil {
			return c.String(http.StatusTeapot, "second claim")
		}
		if err := store.Release(c, "k"); err != nil {
			return err
		}
		if _, claimed, _ := store.Claim(c, "k", []byte("fp")); !claimed {
			return c.String(http.StatusTeapot, "claim after release")
		}
		if err := store.Complete(c, "k", router.Recorded{Status: 201, Body: []byte("x"), Header: http.Header{"A": {"b"}, "Gone": {}}}); err != nil {
			return err
		}
		// A stored answer is neither completed again nor released.
		_ = store.Complete(c, "k", router.Recorded{Status: 500})
		_ = store.Release(c, "k")
		held, _, err = store.Claim(c, "k", []byte("fp"))
		if err != nil || held.Answer == nil || held.Answer.Status != 201 || string(held.Answer.Body) != "x" {
			return c.String(http.StatusTeapot, "stored answer")
		}
		if v, ok := held.Answer.Header["Gone"]; !ok || len(v) != 0 {
			return c.String(http.StatusTeapot, "a removed header was lost")
		}
		return c.String(http.StatusOK, "ok")
	})
	req := httptest.NewRequest(http.MethodPost, "/claim", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestIdempotencyStoreDown(t *testing.T) {
	mr, rdb := newRedis(t)
	store := redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{})
	mr.Close()
	b := router.NewBase(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if _, _, err := store.Claim(b, "k", nil); err == nil {
		t.Error("Claim on a closed server = nil")
	}
	if err := store.Complete(b, "k", router.Recorded{}); err == nil {
		t.Error("Complete on a closed server = nil")
	}
	if err := store.Release(b, "k"); err == nil {
		t.Error("Release on a closed server = nil")
	}
}

func TestPanics(t *testing.T) {
	_, rdb := newRedis(t)
	for name, f := range map[string]func(){
		"rate nil client":  func() { redisstore.NewRateLimit(nil, redisstore.RateLimitConfig{Rate: 1}) },
		"rate zero":        func() { redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{}) },
		"negative burst":   func() { redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{Rate: 1, Burst: -1}) },
		"idem nil client":  func() { redisstore.NewIdempotency(nil, redisstore.IdempotencyConfig{}) },
		"negative max age": func() { redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{MaxAge: -1}) },
		"negative lock":    func() { redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{LockTTL: -1}) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			f()
		}()
	}
}

func TestIdempotencyLockTTLThenMaxAge(t *testing.T) {
	mr, rdb := newRedis(t)
	store := redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{LockTTL: 10 * time.Second, MaxAge: time.Hour})
	b := router.NewBase(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if _, claimed, err := store.Claim(b, "k", []byte("fp")); err != nil || !claimed {
		t.Fatalf("Claim = %v %v", claimed, err)
	}
	if ttl := mr.TTL("idempotency:k"); ttl != 10*time.Second {
		t.Errorf("claim TTL = %v, want the lock TTL", ttl)
	}
	// A process that dies mid-request frees the key after the lock TTL.
	mr.FastForward(11 * time.Second)
	if _, claimed, _ := store.Claim(b, "k", []byte("fp")); !claimed {
		t.Error("the key is still held after the lock TTL")
	}
	if err := store.Complete(b, "k", router.Recorded{Status: 201}); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL("idempotency:k"); ttl != time.Hour {
		t.Errorf("answer TTL = %v, want MaxAge", ttl)
	}
}

func TestFailOpen(t *testing.T) {
	mr, rdb := newRedis(t)
	var errs atomic.Int32
	onError := func(error) { errs.Add(1) }
	rl := redisstore.NewRateLimit(rdb, redisstore.RateLimitConfig{Rate: 1, FailOpen: true, OnError: onError})
	idem := redisstore.NewIdempotency(rdb, redisstore.IdempotencyConfig{FailOpen: true, OnError: onError})
	mr.Close()
	b := router.NewBase(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if ok, _, err := rl.Allow(b, "a"); !ok || err != nil {
		t.Errorf("Allow = %v %v, want allowed", ok, err)
	}
	if _, claimed, err := idem.Claim(b, "k", nil); !claimed || err != nil {
		t.Errorf("Claim = %v %v, want claimed", claimed, err)
	}
	if err := idem.Complete(b, "k", router.Recorded{}); err != nil {
		t.Errorf("Complete = %v", err)
	}
	if err := idem.Release(b, "k"); err != nil {
		t.Errorf("Release = %v", err)
	}
	if errs.Load() != 4 {
		t.Errorf("OnError ran %d times, want 4", errs.Load())
	}
}
