package otel_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/contrib/otel"
)

type appContext struct{ router.Base }

func newRouter() *router.Router[*appContext] {
	return router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
}

func attr(attrs []attribute.KeyValue, key string) (attribute.Value, bool) {
	for _, a := range attrs {
		if string(a.Key) == key {
			return a.Value, true
		}
	}
	return attribute.Value{}, false
}

func TestMiddleware(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	var logs bytes.Buffer
	r := newRouter()
	r.Logger(slog.New(slog.NewTextHandler(&logs, nil)))
	r.Use(otel.Middleware(otel.Config[*appContext]{
		TracerProvider: tp,
		Propagator:     propagation.TraceContext{},
		Skip:           func(c *appContext) bool { return c.Request().URL.Path == "/health" },
		Attributes:     func(*appContext) []attribute.KeyValue { return []attribute.KeyValue{attribute.String("user.id", "u1")} },
	}))
	var inner trace.SpanContext
	r.GET("/users/{id}", func(c *appContext) error {
		inner = trace.SpanContextFromContext(c)
		c.Logger().Info("hi")
		return c.String(http.StatusOK, "ok")
	})
	r.GET("/fail", func(*appContext) error { return errors.New("boom") })
	r.GET("/canceled", func(*appContext) error { return fmt.Errorf("job: %w", context.Canceled) })
	r.GET("/health", func(c *appContext) error { return c.NoContent(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/users/7", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	req.Header.Set("User-Agent", "test")
	r.ServeHTTP(httptest.NewRecorder(), req)
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/fail", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/canceled", nil))

	spans := rec.Ended()
	if len(spans) != 3 {
		t.Fatalf("spans = %d, want 3 (health skipped)", len(spans))
	}
	// A canceled error of a live request is answered 500, not 499.
	if v, _ := attr(spans[2].Attributes(), "http.response.status_code"); v.AsInt64() != 500 {
		t.Errorf("canceled status = %d, want 500", v.AsInt64())
	}
	s := spans[0]
	if s.Name() != "GET /users/{id}" || s.SpanKind() != trace.SpanKindServer {
		t.Errorf("span = %q kind %v", s.Name(), s.SpanKind())
	}
	if s.Parent().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" || !s.Parent().IsRemote() {
		t.Errorf("parent = %v, want the caller's trace", s.Parent())
	}
	if inner.SpanID() != s.SpanContext().SpanID() {
		t.Error("the handler's context does not carry the span")
	}
	for key, want := range map[string]string{"http.route": "/users/{id}", "url.path": "/users/7", "user.id": "u1", "user_agent.original": "test", "url.scheme": "http"} {
		if v, _ := attr(s.Attributes(), key); v.AsString() != want {
			t.Errorf("%s = %q, want %q", key, v.AsString(), want)
		}
	}
	if v, _ := attr(s.Attributes(), "http.response.status_code"); v.AsInt64() != 200 {
		t.Errorf("status = %d", v.AsInt64())
	}
	if !strings.Contains(logs.String(), "trace_id=4bf92f3577b34da6a3ce929d0e0e4736") || !strings.Contains(logs.String(), "span_id=") {
		t.Errorf("log = %q", logs.String())
	}

	f := spans[1]
	if f.Status().Code != codes.Error || len(f.Events()) != 1 {
		t.Errorf("failed span status %v events %d", f.Status(), len(f.Events()))
	}
	if v, _ := attr(f.Attributes(), "http.response.status_code"); v.AsInt64() != 500 {
		t.Errorf("failed status = %d", v.AsInt64())
	}
}

func TestMiddlewareGlobalsAndUnmatched(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	r := newRouter()
	r.Use(otel.Middleware(otel.Config[*appContext]{
		TracerProvider: sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)),
		DisableLogger:  true,
	}))
	r.GET("/", func(c *appContext) error { return c.NoContent(http.StatusNoContent) })
	req := httptest.NewRequest("BREW", "/", nil)
	req.Proto, req.ProtoMajor, req.ProtoMinor = "HTTP/2.0", 2, 0
	r.ServeHTTP(httptest.NewRecorder(), req)
	if spans := rec.Ended(); len(spans) == 1 {
		if v, _ := attr(spans[0].Attributes(), "http.request.method"); v.AsString() != "_OTHER" {
			t.Errorf("method = %q", v.AsString())
		}
		if v, _ := attr(spans[0].Attributes(), "network.protocol.version"); v.AsString() != "2" {
			t.Errorf("proto = %q", v.AsString())
		}
	}
	// The zero config falls back to the global (no-op) providers.
	r2 := newRouter()
	r2.Use(otel.Middleware(otel.Config[*appContext]{}))
	r2.GET("/", func(c *appContext) error { return c.NoContent(http.StatusNoContent) })
	w := httptest.NewRecorder()
	r2.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d", w.Code)
	}
}

func TestObserver(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	r := newRouter()
	r.Observe(otel.Observer[*appContext](otel.MetricsConfig{MeterProvider: mp}))
	r.GET("/users/{id}", func(c *appContext) error {
		time.Sleep(time.Millisecond)
		return c.String(http.StatusOK, "hello")
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/users/1", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nope", nil))

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Histogram[float64]:
				got[m.Name] = len(d.DataPoints)
				for _, dp := range d.DataPoints {
					if route, ok := dp.Attributes.Value("http.route"); ok && (route.AsString() != "/users/{id}" || dp.Sum <= 0) {
						t.Errorf("route %q sum %v", route.AsString(), dp.Sum)
					}
				}
			case metricdata.Histogram[int64]:
				got[m.Name] = len(d.DataPoints)
			}
		}
	}
	if got["http.server.request.duration"] != 2 || got["http.server.response.body.size"] != 2 {
		t.Errorf("data points = %v", got)
	}
	otel.Observer[*appContext](otel.MetricsConfig{}) // global provider
}
