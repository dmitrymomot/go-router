package middleware

import (
	"strconv"
	"strings"
	"time"

	"github.com/dmitrymomot/go-router"
)

// CacheControlConfig configures [CacheControl]. Each field is a directive of
// RFC 9111 and RFC 5861; the durations go out in whole seconds, rounded down,
// and a zero one is left out.
//
// Public lets a shared cache, such as a CDN, store the answer, and Private
// keeps it to the browser; set at most one. MaxAge is how long a cache may
// serve the answer without asking, and SMaxAge the same for a shared cache
// alone. StaleWhileRevalidate lets a cache serve a stale answer while it
// fetches a new one, and StaleIfError serve one when the server fails.
// Immutable says the body never changes at this URL, as for a fingerprinted
// asset. MustRevalidate forbids serving it stale otherwise, and NoTransform
// forbids a proxy to recompress it. NoCache makes a cache ask every time, and
// NoStore keeps it out of every cache, which the [NoCache] middleware does in
// full.
type CacheControlConfig[C router.Context] struct {
	Skip                 func(c C) bool
	MaxAge               time.Duration
	SMaxAge              time.Duration
	StaleWhileRevalidate time.Duration
	StaleIfError         time.Duration
	Public               bool
	Private              bool
	Immutable            bool
	MustRevalidate       bool
	NoTransform          bool
	NoCache              bool
	NoStore              bool
}

// CacheControl sets the Cache-Control header of the answers it covers, before
// the handler runs, so a handler that sets its own wins. An error answer goes
// out without it: the error handlers of the router drop Cache-Control, so a
// cache never keeps a failure for MaxAge.
//
//	r.With(middleware.CacheControl(middleware.CacheControlConfig[*Context]{
//		Public: true, MaxAge: time.Minute, StaleWhileRevalidate: time.Hour,
//	})).GET("/pricing", pricing)
//
// CacheControl panics on a negative duration and on Public with Private.
func CacheControl[C router.Context](cfg CacheControlConfig[C]) router.Middleware[C] {
	if cfg.Public && cfg.Private {
		panic("middleware: CacheControlConfig sets both Public and Private")
	}
	for _, d := range []time.Duration{cfg.MaxAge, cfg.SMaxAge, cfg.StaleWhileRevalidate, cfg.StaleIfError} {
		if d < 0 {
			panic("middleware: CacheControlConfig needs durations of zero or more")
		}
	}
	value := cacheControlValue(cfg)
	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			if !skipped(cfg.Skip, c) && value != "" {
				c.Response().Header().Set(router.HeaderCacheControl, value)
			}
			return next(c)
		}
	}
}

func cacheControlValue[C router.Context](cfg CacheControlConfig[C]) string {
	var parts []string
	flag := func(on bool, name string) {
		if on {
			parts = append(parts, name)
		}
	}
	seconds := func(d time.Duration, name string) {
		if d > 0 {
			parts = append(parts, name+"="+strconv.FormatInt(int64(d/time.Second), 10))
		}
	}
	flag(cfg.Public, "public")
	flag(cfg.Private, "private")
	flag(cfg.NoCache, "no-cache")
	flag(cfg.NoStore, "no-store")
	seconds(cfg.MaxAge, "max-age")
	seconds(cfg.SMaxAge, "s-maxage")
	seconds(cfg.StaleWhileRevalidate, "stale-while-revalidate")
	seconds(cfg.StaleIfError, "stale-if-error")
	flag(cfg.Immutable, "immutable")
	flag(cfg.MustRevalidate, "must-revalidate")
	flag(cfg.NoTransform, "no-transform")
	return strings.Join(parts, ", ")
}
