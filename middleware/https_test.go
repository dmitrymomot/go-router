package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dmitrymomot/go-router/middleware"
)

func TestAssumeHTTPS(t *testing.T) {
	r := newRouter()
	r.Use(middleware.RealIP[*appContext])
	r.Use(middleware.AssumeHTTPS[*appContext])
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, c.Scheme()) })

	// RealIP drops the header of an untrusted peer; the scheme holds anyway.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.7:1234"
	req.Header.Set("X-Forwarded-Proto", "https")
	if rec := do(r, req); rec.Body.String() != "https" {
		t.Errorf("Scheme() = %q, want https", rec.Body.String())
	}
	if rec := get(r, "/"); rec.Body.String() != "https" {
		t.Errorf("Scheme() of a plain request = %q, want https", rec.Body.String())
	}
}

func TestRedirectHTTPS(t *testing.T) {
	r := newRouter()
	r.Use(middleware.RedirectHTTPSWithConfig(middleware.RedirectHTTPSConfig[*appContext]{
		Skip: skipPath("/healthz"),
	}))
	r.GET("/healthz", func(c *appContext) error { return c.String(http.StatusOK, "ok") })
	r.POST("/a/b", func(c *appContext) error { return c.String(http.StatusOK, "served") })

	rec := do(r, httptest.NewRequest(http.MethodPost, "http://example.com/a/b?x=1", nil))
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "https://example.com/a/b?x=1" {
		t.Errorf("answer = %d %q, want 308 to https://example.com/a/b?x=1", rec.Code, rec.Header().Get("Location"))
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.com/a/b", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	if rec := do(r, req); rec.Body.String() != "served" {
		t.Errorf("an https request got %d %q, want it served", rec.Code, rec.Body.String())
	}
	if rec := get(r, "/healthz"); rec.Body.String() != "ok" {
		t.Errorf("a skipped path got %d, want it served", rec.Code)
	}
}

func TestRedirectHTTPSWithAHostAndAStatus(t *testing.T) {
	r := newRouter()
	r.Use(middleware.RedirectHTTPSWithConfig(middleware.RedirectHTTPSConfig[*appContext]{
		Host: "www.example.com", Status: http.StatusMovedPermanently,
	}))
	r.GET("/", func(c *appContext) error { return nil })
	rec := do(r, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "https://www.example.com/" {
		t.Errorf("answer = %d %q, want 301 to https://www.example.com/", rec.Code, rec.Header().Get("Location"))
	}
	defer func() {
		if recover() == nil {
			t.Error("a 200 Status did not panic")
		}
	}()
	middleware.RedirectHTTPSWithConfig(middleware.RedirectHTTPSConfig[*appContext]{Status: http.StatusOK})
}

// A load balancer on a private address that RealIP does not trust is the
// usual cause of a scheme that reads http; RealIP says so once.
func TestRealIPWarnsOnceOfAnUntrustedPrivateProxy(t *testing.T) {
	var buf bytes.Buffer
	r := newRouter()
	r.Logger(slog.New(slog.NewTextHandler(&buf, nil)))
	r.Use(middleware.RealIP[*appContext])
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, c.Scheme()) })

	for _, peer := range []string{"203.0.113.9:1", "10.1.2.3:1", "10.1.2.3:1", "100.64.0.1:1"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-Proto", "https")
		do(r, req)
	}
	// A private peer without forwarding headers says nothing.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.168.0.1:1"
	do(r, req)

	if n := strings.Count(buf.String(), "level=WARN"); n != 1 {
		t.Fatalf("logged %d warnings, want 1:\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), "peer=10.1.2.3") {
		t.Errorf("warning = %q, want the peer 10.1.2.3", buf.String())
	}
}

func TestRealIPDoesNotWarnOfATrustedProxy(t *testing.T) {
	var buf bytes.Buffer
	r := newRouter()
	r.Logger(slog.New(slog.NewTextHandler(&buf, nil)))
	r.Use(middleware.RealIPWithConfig(middleware.RealIPConfig[*appContext]{Trust: middleware.NewTrustSet()}))
	r.GET("/", func(c *appContext) error { return c.String(http.StatusOK, c.Scheme()) })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.1.2.3:1"
	req.Header.Set("X-Forwarded-Proto", "https")
	if rec := do(r, req); rec.Body.String() != "https" || buf.Len() != 0 {
		t.Errorf("scheme = %q, log = %q; want https and no warning", rec.Body.String(), buf.String())
	}
}
