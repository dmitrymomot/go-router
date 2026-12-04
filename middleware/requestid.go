package middleware

import (
	"log/slog"
	"strings"
	"uuid"

	"github.com/dmitrymomot/go-router"
)

// RequestIDKey is where [RequestID] stores the id on the context. The
// "middleware." prefix keeps it apart from the keys of the application.
const RequestIDKey = "middleware.request_id"

// MaxRequestIDLength is the longest id [RequestID] takes from a client.
const MaxRequestIDLength = 128

// RequestIDConfig configures [RequestIDWithConfig]. Header is the header to
// read and write, and an empty one takes [router.HeaderXRequestID]. Generator
// builds an id, and a nil one takes a UUIDv7. DisableInbound drops the id the
// client sent and always generates one, which suits a public endpoint.
// DisableLogger keeps the id off the logger of the request.
//
// TraceParent reads the trace id of a W3C traceparent header (Trace Context)
// and puts it on the logger as trace_id, beside the request_id, so the lines
// of a request join the trace a tracer or a load balancer started. The
// request id stays one per request. TraceIDAsRequestID also takes the trace
// id as the request id when the request carries no id of its own, so every
// request of one trace shares it; it is off by default, and needs
// TraceParent. DisableInbound ignores traceparent too.
type RequestIDConfig[C router.Context] struct {
	Skip               func(c C) bool
	Header             string
	Generator          func() string
	DisableInbound     bool
	DisableLogger      bool
	TraceParent        bool
	TraceIDAsRequestID bool
}

// RequestID gives each request an id: the one the client sent, or a new UUIDv7.
// The id goes into the X-Request-Id header of the response and onto the
// context, where [RequestIDFrom] reads it. It also goes onto the logger of the
// request as request_id, so every line that c.Logger() writes, and the line of
// the router for a failed request, carries it; [Logger] adds it to the access
// line itself.
//
// An id from the client counts only when it has 1 to [MaxRequestIDLength]
// letters, digits, dots, dashes and underscores; any other gets a new id, so
// a client cannot put arbitrary bytes into the logs.
//
// See Order in the package doc for where it goes.
func RequestID[C router.Context](next router.HandlerFunc[C]) router.HandlerFunc[C] {
	return RequestIDWithConfig(RequestIDConfig[C]{})(next)
}

// RequestIDWithConfig is [RequestID] with a configuration.
func RequestIDWithConfig[C router.Context](cfg RequestIDConfig[C]) router.Middleware[C] {
	if cfg.Header == "" {
		cfg.Header = router.HeaderXRequestID
	}
	if cfg.Generator == nil {
		cfg.Generator = func() string { return uuid.NewV7().String() }
	}

	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			if skipped(cfg.Skip, c) {
				return next(c)
			}
			id := ""
			if !cfg.DisableInbound {
				id = c.Request().Header.Get(cfg.Header)
			}
			traceID := ""
			if cfg.TraceParent && !cfg.DisableInbound {
				traceID, _, _ = ParseTraceParent(c.Request().Header.Get(HeaderTraceParent))
			}
			if !validRequestID(id) {
				id = ""
				if cfg.TraceIDAsRequestID {
					id = traceID
				}
				if id == "" {
					id = cfg.Generator()
				}
			}
			c.Response().Header().Set(cfg.Header, id)
			c.Set(RequestIDKey, id)
			if !cfg.DisableLogger {
				if b, ok := router.FromContext(c); ok {
					if traceID != "" && traceID != id {
						b.AddLogAttrs(slog.String("request_id", id), slog.String("trace_id", traceID))
					} else {
						b.AddLogAttrs(slog.String("request_id", id))
					}
				}
			}
			return next(c)
		}
	}
}

// RequestIDFrom reports the id that [RequestID] stored, or "" when the
// middleware did not run.
func RequestIDFrom(c router.Context) string {
	s, _ := c.Value(RequestIDKey).(string)
	return s
}

// HeaderTraceParent is the header of W3C Trace Context.
const HeaderTraceParent = "Traceparent"

// ParseTraceParent reads a W3C traceparent value,
// "00-<32 hex trace id>-<16 hex parent id>-<2 hex flags>", and reports the
// trace id and the parent id. ok is false for a value of another shape, a
// version of ff, and an id of all zeros, which the specification forbids. A
// version above 00 is read as 00 is, as the specification asks.
func ParseTraceParent(v string) (traceID, parentID string, ok bool) {
	if len(v) < 55 || (len(v) > 55 && v[55] != '-') {
		return "", "", false
	}
	version, trace, parent, flags := v[0:2], v[3:35], v[36:52], v[53:55]
	if v[2] != '-' || v[35] != '-' || v[52] != '-' || version == "ff" ||
		!lowerHex(version) || !lowerHex(trace) || !lowerHex(parent) || !lowerHex(flags) ||
		(version == "00" && len(v) != 55) ||
		strings.Count(trace, "0") == len(trace) || strings.Count(parent, "0") == len(parent) {
		return "", "", false
	}
	return trace, parent, true
}

func lowerHex(s string) bool {
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validRequestID(id string) bool {
	if id == "" || len(id) > MaxRequestIDLength {
		return false
	}
	for i := range len(id) {
		switch b := id[i]; {
		case 'A' <= b && b <= 'Z', 'a' <= b && b <= 'z', '0' <= b && b <= '9', b == '.', b == '_', b == '-':
		default:
			return false
		}
	}
	return true
}
