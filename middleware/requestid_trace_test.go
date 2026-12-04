package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
)

const (
	traceID     = "4bf92f3577b34da6a3ce929d0e0e4736"
	traceParent = "00-" + traceID + "-00f067aa0ba902b7-01"
)

func TestParseTraceParent(t *testing.T) {
	for v, ok := range map[string]bool{
		traceParent: true,
		"01-" + traceID + "-00f067aa0ba902b7-01-extra":            true,
		"00-" + traceID + "-00f067aa0ba902b7-01-extra":            false,
		"ff-" + traceID + "-00f067aa0ba902b7-01":                  false,
		"00-" + strings.Repeat("0", 32) + "-00f067aa0ba902b7-01":  false,
		"00-" + traceID + "-0000000000000000-01":                  false,
		"00-" + strings.ToUpper(traceID) + "-00f067aa0ba902b7-01": false,
		"00-" + traceID + "-00f067aa0ba902b7-01x":                 false,
		"00_" + traceID + "-00f067aa0ba902b7-01":                  false,
		"short":                                                   false,
	} {
		trace, parent, got := middleware.ParseTraceParent(v)
		if got != ok || (ok && (trace != traceID || parent != "00f067aa0ba902b7")) {
			t.Errorf("ParseTraceParent(%q) = %q %q %v, want ok %v", v, trace, parent, got, ok)
		}
	}
}

func traceRouter(cfg middleware.RequestIDConfig[*appContext], logs *bytes.Buffer) *router.Router[*appContext] {
	r := newRouter()
	r.Logger(slog.New(slog.NewTextHandler(logs, nil)))
	r.Use(middleware.RequestIDWithConfig(cfg))
	r.GET("/", func(c *appContext) error {
		c.Logger().Info("work")
		return c.String(http.StatusOK, middleware.RequestIDFrom(c))
	})
	return r
}

func getWithTrace(r http.Handler, header string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(middleware.HeaderTraceParent, header)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// By default the request id stays unique and the trace id is logged apart.
func TestTraceParentLogsTheTraceBesideAFreshID(t *testing.T) {
	var logs bytes.Buffer
	r := traceRouter(middleware.RequestIDConfig[*appContext]{TraceParent: true}, &logs)
	a := getWithTrace(r, traceParent).Body.String()
	b := getWithTrace(r, traceParent).Body.String()
	if a == traceID || a == b {
		t.Errorf("request ids %q and %q, want two fresh ids", a, b)
	}
	if !strings.Contains(logs.String(), "request_id="+a) || !strings.Contains(logs.String(), "trace_id="+traceID) {
		t.Errorf("log = %q, want request_id and trace_id", logs.String())
	}

	logs.Reset()
	getWithTrace(r, "garbage")
	if strings.Contains(logs.String(), "trace_id") {
		t.Errorf("log = %q, want no trace_id for a bad traceparent", logs.String())
	}
}

func TestTraceIDAsRequestIDIsOptIn(t *testing.T) {
	var logs bytes.Buffer
	calls := 0
	r := traceRouter(middleware.RequestIDConfig[*appContext]{
		TraceParent: true, TraceIDAsRequestID: true,
		Generator: func() string { calls++; return "gen" },
	}, &logs)
	if id := getWithTrace(r, traceParent).Body.String(); id != traceID || calls != 0 {
		t.Errorf("id = %q after %d generator calls, want the trace id and none", id, calls)
	}
	if strings.Contains(logs.String(), "trace_id") {
		t.Errorf("log = %q, want no separate trace_id when it is the request id", logs.String())
	}
	if id := getWithTrace(r, "").Body.String(); id != "gen" {
		t.Errorf("no traceparent: id = %q, want a generated one", id)
	}

	// DisableInbound ignores traceparent too.
	r = traceRouter(middleware.RequestIDConfig[*appContext]{
		TraceParent: true, TraceIDAsRequestID: true, DisableInbound: true,
	}, &logs)
	if id := getWithTrace(r, traceParent).Body.String(); id == traceID {
		t.Error("DisableInbound still took the trace id")
	}
}
