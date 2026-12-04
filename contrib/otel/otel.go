// Package otel traces and measures go-router requests with OpenTelemetry.
//
// [Middleware] starts a server span per request, continues the trace the
// caller sent in its headers, and puts trace_id and span_id on the request's
// logger. [Observer] records the http.server.request.duration histogram
// through [router.Router.Observe]:
//
//	r.Use(otel.Middleware[*Context](otel.Config{}))
//	r.Observe(otel.Observer[*Context](otel.MetricsConfig{}))
//
// Both use the global providers and propagator unless the config names
// others. Attribute names follow the OpenTelemetry HTTP semantic conventions.
// The route attribute is the pattern that matched, never the raw path.
package otel

import (
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/dmitrymomot/go-router"
)

// ScopeName names the instrumentation scope of the tracer and the meter.
const ScopeName = "github.com/dmitrymomot/go-router/contrib/otel"

// Config tunes [Middleware]. The zero value uses the global tracer provider
// and propagator.
type Config[C router.Context] struct {
	// TracerProvider defaults to otel.GetTracerProvider.
	TracerProvider trace.TracerProvider
	// Propagator defaults to otel.GetTextMapPropagator.
	Propagator propagation.TextMapPropagator
	// Skip leaves a request untraced, such as a health check.
	Skip func(c C) bool
	// Attributes adds attributes to the span when the request ends, such as
	// the user id.
	Attributes func(c C) []attribute.KeyValue
	// DisableLogger keeps trace_id and span_id off the request's logger.
	DisableLogger bool
}

// Middleware returns a middleware that wraps each request in a server span.
// The span is named after the method and the route pattern, gets an error
// status for a 5xx answer, and records the handler's error. Register it near
// the top of the chain so the span covers the other middleware.
func Middleware[C router.Context](cfg Config[C]) router.Middleware[C] {
	tp := cfg.TracerProvider
	if tp == nil {
		tp = otel.GetTracerProvider()
	}
	tracer := tp.Tracer(ScopeName)
	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			if cfg.Skip != nil && cfg.Skip(c) {
				return next(c)
			}
			prop := cfg.Propagator
			if prop == nil {
				prop = otel.GetTextMapPropagator()
			}
			req := c.Request()
			ctx := prop.Extract(req.Context(), propagation.HeaderCarrier(req.Header))
			ctx, span := tracer.Start(ctx, spanName(req.Method, c.RoutePattern()),
				trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(requestAttributes(c)...))
			defer span.End()
			c.SetContext(ctx)
			if !cfg.DisableLogger {
				if b, ok := router.FromContext(c); ok {
					sc := span.SpanContext()
					b.SetLogger(b.Logger().With(
						slog.String("trace_id", sc.TraceID().String()),
						slog.String("span_id", sc.SpanID().String())))
				}
			}

			err := next(c)

			status := statusOf(c, err)
			span.SetAttributes(attribute.Int("http.response.status_code", status))
			if cfg.Attributes != nil {
				span.SetAttributes(cfg.Attributes(c)...)
			}
			if err != nil {
				span.RecordError(err)
			}
			if status >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, http.StatusText(status))
			}
			return err
		}
	}
}

// MetricsConfig tunes [Observer]. The zero value uses the global meter
// provider.
type MetricsConfig struct {
	// MeterProvider defaults to otel.GetMeterProvider.
	MeterProvider metric.MeterProvider
}

// Observer returns the function to pass to [router.Router.Observe]. It
// records http.server.request.duration in seconds and
// http.server.response.body.size in bytes, by method, route and status. It
// panics if the instruments cannot be created.
func Observer[C router.Context](cfg MetricsConfig) func(c C, status int, size int64, d time.Duration, err error) {
	mp := cfg.MeterProvider
	if mp == nil {
		mp = otel.GetMeterProvider()
	}
	meter := mp.Meter(ScopeName)
	duration, err := meter.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of HTTP server requests."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10))
	if err != nil {
		panic("otel: " + err.Error())
	}
	size, err := meter.Int64Histogram("http.server.response.body.size",
		metric.WithUnit("By"),
		metric.WithDescription("Size of HTTP server response bodies."))
	if err != nil {
		panic("otel: " + err.Error())
	}
	return func(c C, status int, n int64, d time.Duration, _ error) {
		attrs := []attribute.KeyValue{
			attribute.String("http.request.method", method(c.Request().Method)),
			attribute.Int("http.response.status_code", status),
		}
		if route := c.RoutePattern(); route != "" {
			attrs = append(attrs, attribute.String("http.route", route))
		}
		set := metric.WithAttributeSet(attribute.NewSet(attrs...))
		duration.Record(c, d.Seconds(), set)
		size.Record(c, n, set)
	}
}

func spanName(m, route string) string {
	m = method(m)
	if m == "_OTHER" {
		m = "HTTP"
	}
	if route == "" {
		return m
	}
	return m + " " + route
}

func requestAttributes(c router.Context) []attribute.KeyValue {
	req := c.Request()
	scheme := "http"
	if req.TLS != nil {
		scheme = "https"
	}
	attrs := []attribute.KeyValue{
		attribute.String("http.request.method", method(req.Method)),
		attribute.String("url.path", req.URL.Path),
		attribute.String("url.scheme", scheme),
		attribute.String("server.address", c.Host()),
		attribute.String("client.address", c.ClientIP()),
		attribute.String("network.protocol.version", protocolVersion(req)),
	}
	if route := c.RoutePattern(); route != "" {
		attrs = append(attrs, attribute.String("http.route", route))
	}
	if ua := req.UserAgent(); ua != "" {
		attrs = append(attrs, attribute.String("user_agent.original", ua))
	}
	return attrs
}

func protocolVersion(req *http.Request) string {
	switch req.ProtoMajor {
	case 2:
		return "2"
	case 3:
		return "3"
	}
	if req.ProtoMinor == 0 {
		return "1.0"
	}
	return "1.1"
}

// statusOf reports what went out: the written status, or the status the
// router will answer for err. StatusOf says 499 for a canceled error, which
// holds only when the client left; on a live request the router answers 500.
func statusOf(c router.Context, err error) int {
	if w := c.Response(); w.Committed {
		return w.Status
	}
	status := router.StatusOf(err)
	if status == 499 && c.Request().Context().Err() == nil {
		return http.StatusInternalServerError
	}
	return status
}

// method keeps the attribute bounded, as the semantic conventions ask.
func method(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return m
	}
	return "_OTHER"
}
