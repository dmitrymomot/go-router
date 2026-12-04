package middleware_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
)

func TestCacheControl(t *testing.T) {
	r := newRouter()
	r.Use(middleware.CacheControl(middleware.CacheControlConfig[*appContext]{
		Public: true, MaxAge: time.Minute, SMaxAge: 5 * time.Minute,
		StaleWhileRevalidate: time.Hour, StaleIfError: 24 * time.Hour,
		Immutable: true, MustRevalidate: true, NoTransform: true,
		Skip: skipPath("/skip"),
	}))
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, "ok") })
	r.GET("/own", func(c *appContext) error {
		c.Response().Header().Set(router.HeaderCacheControl, "private")
		return c.String(http.StatusOK, "ok")
	})
	r.GET("/fail", func(*appContext) error { return errors.New("boom") })
	r.GET("/skip", func(c *appContext) error { return c.String(http.StatusOK, "ok") })

	want := "public, max-age=60, s-maxage=300, stale-while-revalidate=3600, stale-if-error=86400, immutable, must-revalidate, no-transform"
	if got := get(r, "/").Header().Get(router.HeaderCacheControl); got != want {
		t.Errorf("Cache-Control = %q, want %q", got, want)
	}
	if got := get(r, "/own").Header().Get(router.HeaderCacheControl); got != "private" {
		t.Errorf("the handler's own = %q, want private", got)
	}
	if got := get(r, "/fail").Header().Get(router.HeaderCacheControl); got != "" {
		t.Errorf("an error answer = %q, want none", got)
	}
	if got := get(r, "/skip").Header().Get(router.HeaderCacheControl); got != "" {
		t.Errorf("a skipped route = %q, want none", got)
	}
}

func TestCacheControlPrivateNoStore(t *testing.T) {
	r := newRouter()
	r.Use(middleware.CacheControl(middleware.CacheControlConfig[*appContext]{Private: true, NoCache: true, NoStore: true}))
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, "ok") })
	if got := get(r, "/").Header().Get(router.HeaderCacheControl); got != "private, no-cache, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestCacheControlPanics(t *testing.T) {
	for name, cfg := range map[string]middleware.CacheControlConfig[*appContext]{
		"public and private": {Public: true, Private: true},
		"negative":           {MaxAge: -time.Second},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			middleware.CacheControl(cfg)
		}()
	}
}
