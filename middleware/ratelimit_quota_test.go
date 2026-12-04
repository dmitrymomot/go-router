package middleware_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
)

func TestRateLimitHeaders(t *testing.T) {
	store := middleware.NewRateLimitMemoryStore(1, 3, 0)
	r := newRouter()
	r.Use(middleware.RateLimitWithConfig(middleware.RateLimitConfig[*appContext]{
		Store: store, Headers: true, Policy: "api",
	}))
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, "ok") })

	want := []struct {
		quota string
		code  int
	}{
		{`"api";r=2;t=1`, http.StatusOK},
		{`"api";r=1;t=2`, http.StatusOK},
		{`"api";r=0;t=3`, http.StatusOK},
		{`"api";r=0;t=3`, http.StatusTooManyRequests},
	}
	for i, w := range want {
		rec := get(r, "/")
		if rec.Code != w.code {
			t.Errorf("request %d: status = %d, want %d", i, rec.Code, w.code)
		}
		if got := rec.Header().Get("RateLimit-Policy"); got != `"api";q=3;w=3` {
			t.Errorf("request %d: RateLimit-Policy = %q, want %q", i, got, `"api";q=3;w=3`)
		}
		if got := rec.Header().Get("RateLimit"); got != w.quota {
			t.Errorf("request %d: RateLimit = %q, want %q", i, got, w.quota)
		}
	}
}

func TestRateLimitCost(t *testing.T) {
	store := middleware.NewRateLimitMemoryStore(1, 5, 0)
	r := newRouter()
	r.Use(middleware.RateLimitWithConfig(middleware.RateLimitConfig[*appContext]{
		Store: store,
		Cost: func(c *appContext) int {
			if c.Request().URL.Path == "/export" {
				return 4
			}
			return 0 // counts as one
		},
	}))
	r.GET("/export", func(c *appContext) error { return c.String(http.StatusOK, "ok") })
	r.GET("/cheap", func(c *appContext) error { return c.String(http.StatusOK, "ok") })

	if rec := get(r, "/export"); rec.Code != http.StatusOK {
		t.Fatalf("first export = %d, want 200", rec.Code)
	}
	rec := get(r, "/export")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get(router.HeaderRetryAfter) != "3" {
		t.Errorf("second export = %d with Retry-After %q, want 429 after 3s", rec.Code, rec.Header().Get(router.HeaderRetryAfter))
	}
	if rec := get(r, "/cheap"); rec.Code != http.StatusOK {
		t.Errorf("a cheap request with one token left = %d, want 200", rec.Code)
	}
}

func TestRateLimitCostOverTheBurstNeverPasses(t *testing.T) {
	store := middleware.NewRateLimitMemoryStore(1, 2, 0).(middleware.RateLimitQuotaStore)
	q, err := store.AllowN(nil, "a", 3)
	if err != nil || q.Allowed || q.RetryAfter <= 0 || q.Remaining != 2 || q.Limit != 2 || q.Window != 2*time.Second {
		t.Errorf("AllowN(3) over a burst of 2 = %+v, %v; want refused with the quota whole", q, err)
	}
}

type plainStore struct{}

func (plainStore) Allow(router.Context, string) (bool, time.Duration, error) { return true, 0, nil }

func TestRateLimitHeadersNeedAQuotaStore(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Headers with a plain store did not panic")
		}
	}()
	middleware.RateLimitWithConfig(middleware.RateLimitConfig[*appContext]{Store: plainStore{}, Headers: true})
}
