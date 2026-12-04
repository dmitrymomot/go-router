// Package prometheus records go-router requests as Prometheus metrics.
//
// It plugs into [router.Router.Observe], which runs once per request after
// the response is written:
//
//	m := prometheus.New(prom.DefaultRegisterer, prometheus.Config{})
//	r.Observe(prometheus.Observer[*Context](m))
//
// Three metrics are recorded, labelled by method, route pattern and status:
// a request counter, a duration histogram and a response size histogram. The
// route label is the pattern that matched, such as "/users/{id}", never
// the raw path, so the number of series stays bounded. A request that matched
// no route is labelled "unmatched". A method outside the standard set is
// labelled "OTHER".
package prometheus

import (
	"net/http"
	"strconv"
	"time"

	prom "github.com/prometheus/client_golang/prometheus"

	"github.com/dmitrymomot/go-router"
)

// Unmatched is the route label of a request that matched no route.
const Unmatched = "unmatched"

// Config tunes the metrics. The zero value is ready to use.
type Config struct {
	// Namespace and Subsystem prefix the metric names, as in
	// namespace_subsystem_http_requests_total.
	Namespace string
	Subsystem string
	// ConstLabels are added to every series, such as the service name.
	ConstLabels prom.Labels
	// DurationBuckets are the duration histogram's buckets in seconds. They
	// default to prom.DefBuckets.
	DurationBuckets []float64
	// SizeBuckets are the response size histogram's buckets in bytes. They
	// default to powers of ten from 100 bytes to 100 MB.
	SizeBuckets []float64
}

// Metrics holds the collectors. Build it once with [New] and share it.
type Metrics struct {
	requests *prom.CounterVec
	duration *prom.HistogramVec
	size     *prom.HistogramVec
}

var labels = []string{"method", "route", "status"}

// New builds the collectors and registers them with reg. A nil reg leaves
// them unregistered, for a caller that registers [Metrics.Collectors] itself.
// New panics if registration fails, as prom.MustRegister does.
func New(reg prom.Registerer, cfg Config) *Metrics {
	if cfg.DurationBuckets == nil {
		cfg.DurationBuckets = prom.DefBuckets
	}
	if cfg.SizeBuckets == nil {
		cfg.SizeBuckets = prom.ExponentialBuckets(100, 10, 7)
	}
	m := &Metrics{
		requests: prom.NewCounterVec(prom.CounterOpts{
			Namespace: cfg.Namespace, Subsystem: cfg.Subsystem, ConstLabels: cfg.ConstLabels,
			Name: "http_requests_total",
			Help: "HTTP requests answered, by method, route pattern and status.",
		}, labels),
		duration: prom.NewHistogramVec(prom.HistogramOpts{
			Namespace: cfg.Namespace, Subsystem: cfg.Subsystem, ConstLabels: cfg.ConstLabels,
			Name:    "http_request_duration_seconds",
			Help:    "Time to answer an HTTP request, by method, route pattern and status.",
			Buckets: cfg.DurationBuckets,
		}, labels),
		size: prom.NewHistogramVec(prom.HistogramOpts{
			Namespace: cfg.Namespace, Subsystem: cfg.Subsystem, ConstLabels: cfg.ConstLabels,
			Name:    "http_response_size_bytes",
			Help:    "Size of the HTTP response body, by method, route pattern and status.",
			Buckets: cfg.SizeBuckets,
		}, labels),
	}
	if reg != nil {
		reg.MustRegister(m.Collectors()...)
	}
	return m
}

// Collectors returns the collectors, for registering them by hand.
func (m *Metrics) Collectors() []prom.Collector {
	return []prom.Collector{m.requests, m.duration, m.size}
}

// Observer returns the function to pass to [router.Router.Observe].
func Observer[C router.Context](m *Metrics) func(c C, status int, size int64, d time.Duration, err error) {
	if m == nil {
		panic("prometheus: Observer needs Metrics")
	}
	return func(c C, status int, size int64, d time.Duration, _ error) {
		route := c.RoutePattern()
		if route == "" {
			route = Unmatched
		}
		l := prom.Labels{"method": method(c.Request().Method), "route": route, "status": strconv.Itoa(status)}
		m.requests.With(l).Inc()
		m.duration.With(l).Observe(d.Seconds())
		m.size.With(l).Observe(float64(size))
	}
}

// method keeps the label set bounded: a client can send any method.
func method(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return m
	}
	return "OTHER"
}
