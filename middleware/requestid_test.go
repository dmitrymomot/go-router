package middleware_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
)

func requestIDRouter(cfg middleware.RequestIDConfig[*appContext]) *router.Router[*appContext] {
	r := newRouter()
	r.Use(middleware.RequestIDWithConfig[*appContext](cfg))
	r.GET("/", func(c *appContext) error {
		return c.String(http.StatusOK, middleware.RequestIDFrom(c))
	})
	return r
}

func TestRequestIDGeneratesAndEchoes(t *testing.T) {
	r := requestIDRouter(middleware.RequestIDConfig[*appContext]{})

	rec := get(r, "/")
	id := rec.Body.String()
	if id == "" {
		t.Fatal("no identifier on the context")
	}
	if got := rec.Header().Get(router.HeaderXRequestID); got != id {
		t.Errorf("header = %q, want %q", got, id)
	}
}

func TestRequestIDKeepsTheInboundValue(t *testing.T) {
	r := requestIDRouter(middleware.RequestIDConfig[*appContext]{})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(router.HeaderXRequestID, "abc-123")
	if got := do(r, req).Body.String(); got != "abc-123" {
		t.Errorf("identifier = %q, want %q", got, "abc-123")
	}
}

func TestRequestIDDisableInbound(t *testing.T) {
	r := requestIDRouter(middleware.RequestIDConfig[*appContext]{DisableInbound: true})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(router.HeaderXRequestID, "abc-123")
	if got := do(r, req).Body.String(); got == "abc-123" {
		t.Error("the middleware kept a client supplied identifier")
	}
}

func TestRequestIDCustomHeaderAndGenerator(t *testing.T) {
	n := 0
	r := requestIDRouter(middleware.RequestIDConfig[*appContext]{
		Header:    "X-Trace",
		Generator: func() string { n++; return "trace-1" },
	})

	rec := get(r, "/")
	if got := rec.Body.String(); got != "trace-1" {
		t.Errorf("identifier = %q, want %q", got, "trace-1")
	}
	if got := rec.Header().Get("X-Trace"); got != "trace-1" {
		t.Errorf("header = %q, want %q", got, "trace-1")
	}
	if n != 1 {
		t.Errorf("the generator ran %d times, want 1", n)
	}
}

func TestRequestIDSkip(t *testing.T) {
	r := requestIDRouter(middleware.RequestIDConfig[*appContext]{Skip: skipPath("/")})

	if got := get(r, "/").Body.String(); got != "" {
		t.Errorf("identifier = %q, want none", got)
	}
}

func TestRequestIDReplacesAMalformedInboundID(t *testing.T) {
	r := newRouter()
	r.Use(middleware.RequestID[*appContext])
	r.GET("/", func(c *appContext) error { return c.NoContent(http.StatusOK) })
	for _, in := range []string{"has space", strings.Repeat("a", 129), "a\"b"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(router.HeaderXRequestID, in)
		if got := do(r, req).Header().Get(router.HeaderXRequestID); got == in {
			t.Errorf("inbound %q was kept", in)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(router.HeaderXRequestID, "abc-123_x.y")
	if got := do(r, req).Header().Get(router.HeaderXRequestID); got != "abc-123_x.y" {
		t.Errorf("a good inbound id was replaced by %q", got)
	}
}

func TestMiddlewareContextKeysLeaveTheApplicationKeysAlone(t *testing.T) {
	for _, key := range []string{middleware.RequestIDKey, middleware.CSRFTokenKey} {
		if !strings.HasPrefix(key, "middleware.") {
			t.Errorf("key %q has no middleware. prefix", key)
		}
	}

	r := newRouter()
	r.Use(middleware.RequestID[*appContext])
	r.GET("/", func(c *appContext) error {
		c.Set("request_id", 42)
		return c.String(http.StatusOK, middleware.RequestIDFrom(c))
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(router.HeaderXRequestID, "abc-123")
	if got := do(r, req).Body.String(); got != "abc-123" {
		t.Errorf("RequestIDFrom = %q after the application set its own request_id, want abc-123", got)
	}
}

func TestRequestIDGoesOnTheLoggerOfTheRequest(t *testing.T) {
	var buf bytes.Buffer
	r := newRouter()
	r.Logger(slog.New(slog.NewTextHandler(&buf, nil)))
	r.Use(middleware.RequestID[*appContext])
	r.GET("/", func(c *appContext) error {
		c.Logger().Info("work")
		return errors.New("boom")
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(router.HeaderXRequestID, "abc-1")
	do(r, req)
	if n := strings.Count(buf.String(), "request_id=abc-1"); n != 2 {
		t.Errorf("log = %q, want request_id on the handler line and the failure line", buf.String())
	}
}

func TestRequestIDDisableLogger(t *testing.T) {
	var buf bytes.Buffer
	r := newRouter()
	r.Logger(slog.New(slog.NewTextHandler(&buf, nil)))
	r.Use(middleware.RequestIDWithConfig(middleware.RequestIDConfig[*appContext]{DisableLogger: true}))
	r.GET("/", func(c *appContext) error {
		c.Logger().Info("work")
		c.SetLogger(nil)
		return nil
	})
	get(r, "/")
	if strings.Contains(buf.String(), "request_id") {
		t.Errorf("log = %q, want no request_id", buf.String())
	}
}
