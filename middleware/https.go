package middleware

import (
	"cmp"
	"fmt"
	"net/http"

	"github.com/dmitrymomot/go-router"
)

// AssumeHTTPS makes [router.SchemeOf] report "https" for every request it
// passes, whatever the connection and X-Forwarded-Proto say. Use it on an
// application that only ever serves HTTPS behind a proxy that ends TLS: the
// Secure flag and the __Host- prefix of the session and CSRF cookies, and the
// HSTS of [Secure], then hold even when RealIP does not trust the proxy and
// drops its X-Forwarded-Proto. Put it first; its place relative to RealIP does
// not matter.
//
// Do not use it on a server that also answers plain HTTP to browsers: they
// drop a Secure cookie that came over http.
func AssumeHTTPS[C router.Context](next router.HandlerFunc[C]) router.HandlerFunc[C] {
	return func(c C) error {
		c.SetContext(router.AssumeHTTPS(c.Request().Context()))
		return next(c)
	}
}

// RedirectHTTPSConfig configures [RedirectHTTPSWithConfig]. Status is the
// redirect, 308 by default, which keeps the method and the body; it has to be
// a 3xx. Host, when set, replaces the host of the request in the target, for a
// server reached under a name that has no certificate.
type RedirectHTTPSConfig[C router.Context] struct {
	Skip   func(c C) bool
	Host   string
	Status int
}

// RedirectHTTPS sends a request that [router.SchemeOf] reports as http to the
// same URL over https. Put it after RealIP, which vouches for the scheme a
// proxy states, and leave out [AssumeHTTPS], under which no request is http.
// Skip the paths a load balancer probes over plain HTTP, such as a health
// check.
func RedirectHTTPS[C router.Context](next router.HandlerFunc[C]) router.HandlerFunc[C] {
	return RedirectHTTPSWithConfig(RedirectHTTPSConfig[C]{})(next)
}

// RedirectHTTPSWithConfig is [RedirectHTTPS] with a configuration.
//
// RedirectHTTPSWithConfig panics on a Status that is neither zero nor a 3xx.
func RedirectHTTPSWithConfig[C router.Context](cfg RedirectHTTPSConfig[C]) router.Middleware[C] {
	if cfg.Status != 0 && (cfg.Status < 300 || cfg.Status > 399) {
		panic(fmt.Sprintf("middleware: RedirectHTTPSConfig got the Status %d; take a 3xx, or zero for 308", cfg.Status))
	}
	cfg.Status = cmp.Or(cfg.Status, http.StatusPermanentRedirect)
	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			req := c.Request()
			if skipped(cfg.Skip, c) || router.SchemeOf(req) == "https" {
				return next(c)
			}
			host := cmp.Or(cfg.Host, req.Host)
			res := c.Response()
			res.Header().Set(router.HeaderLocation, "https://"+host+req.URL.RequestURI())
			res.WriteHeader(cfg.Status)
			return nil
		}
	}
}
