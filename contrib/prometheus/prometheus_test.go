package prometheus_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/contrib/prometheus"
)

type appContext struct{ router.Base }

func TestObserver(t *testing.T) {
	reg := prom.NewRegistry()
	m := prometheus.New(reg, prometheus.Config{Namespace: "app"})
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Observe(prometheus.Observer[*appContext](m))
	r.GET("/users/{id}", func(c *appContext) error { return c.String(http.StatusOK, "hello") })
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/users/1", nil),
		httptest.NewRequest(http.MethodGet, "/users/2", nil),
		httptest.NewRequest(http.MethodGet, "/missing", nil),
		httptest.NewRequest("BREW", "/users/3", nil),
	} {
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
	want := `
# HELP app_http_requests_total HTTP requests answered, by method, route pattern and status.
# TYPE app_http_requests_total counter
app_http_requests_total{method="GET",route="/users/{id}",status="200"} 2
app_http_requests_total{method="GET",route="unmatched",status="404"} 1
app_http_requests_total{method="OTHER",route="/users/{id}",status="405"} 1
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "app_http_requests_total"); err != nil {
		t.Error(err)
	}
	if n := testutil.CollectAndCount(reg, "app_http_request_duration_seconds", "app_http_response_size_bytes"); n != 6 {
		t.Errorf("histogram series = %d, want 6", n)
	}
}

func TestUnregistered(t *testing.T) {
	m := prometheus.New(nil, prometheus.Config{})
	if len(m.Collectors()) != 3 {
		t.Error("want 3 collectors")
	}
	defer func() {
		if recover() == nil {
			t.Error("Observer(nil) did not panic")
		}
	}()
	prometheus.Observer[*appContext](nil)
}
