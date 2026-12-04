// Package signedurl makes links that expire and cannot be changed: a download
// that works for an hour, the confirmation link of an email, an unsubscribe
// link that needs no sign-in.
//
// A link does not cover its host unless [Signer.BindHost] is set, so it works
// on every host that shares the key. A multi-tenant application that serves
// tenants on subdomains must set BindHost, or a link signed for one tenant
// works on all of them.
//
// A [Signer] adds a signature to a URL, over its path and its query, and
// [Signer.Verify] checks it on the way back. The signature is HMAC-SHA256
// through [cookie.Codec], so a key rotates the same way: sign with the new key
// and keep the old one as previous until the longest link it signed expired.
//
//	links := signedurl.New(key)
//	u, err := links.Sign("/downloads/report.pdf?user=7", time.Now().Add(time.Hour))
//	// /downloads/report.pdf?user=7&sig=.1767225600.6Jq...
//
//	r.With(signedurl.Require[*Context](links)).GET("/downloads/{name}", download)
//
// A signature covers the HTTP method, the escaped path and every query
// parameter but its own, so none can change, and no parameter can be added
// or dropped. [Signer.Sign] signs a GET link, which HEAD also opens;
// [Signer.SignMethod] signs for another method, and [Signer.AnyMethod] leaves
// the method out. It does not cover the host or the scheme: the same link
// works on every host of the application, unless [Signer.BindHost] is set.
package signedurl

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/cookie"
)

// DefaultParam is the query parameter that carries the signature.
const DefaultParam = "sig"

var (
	// ErrInvalid reports a link with no signature, a malformed one, or one
	// that no key verifies: a link someone changed or made up.
	ErrInvalid = errors.New("signedurl: the link does not verify")

	// ErrExpired reports a link that verifies and has run out.
	ErrExpired = errors.New("signedurl: the link expired")
)

// Signer signs and verifies links. Build one with [New]; the zero Signer is
// invalid. A Signer is safe for concurrent use.
type Signer struct {
	codec *cookie.Codec
	// Param is the query parameter of the signature, [DefaultParam] when
	// empty. Set it before the first use.
	Param string
	// BindHost covers the host of the link too, so a link signed for one
	// host fails on another. Sign then needs an absolute URL, and Verify
	// reads the host of the request.
	BindHost bool
	// AnyMethod leaves the HTTP method out of the signature, so a link opens
	// with any method. Links signed before and after a change of it do not
	// verify with each other.
	AnyMethod bool
}

// New builds a [Signer] that signs with key and also accepts a link signed
// with any of previous. Use a key of its own, not the key of the cookies, so
// a signed link and a signed cookie can never stand in for one another.
//
// New panics on any key shorter than [cookie.MinKeyLen] bytes.
func New(key []byte, previous ...[]byte) *Signer {
	return &Signer{codec: cookie.NewCodec(key, previous...)}
}

func (s *Signer) param() string {
	if s.Param == "" {
		return DefaultParam
	}
	return s.Param
}

// Sign reports rawURL with a signature that runs out at expires, for a GET
// or HEAD request. rawURL is a path with its query, such as
// "/files/a.pdf?v=2", or an absolute URL; the signature covers the escaped
// path and the query. A query parameter of the name of the signature is
// dropped first.
func (s *Signer) Sign(rawURL string, expires time.Time) (string, error) {
	return s.SignMethod(http.MethodGet, rawURL, expires)
}

// SignMethod is [Signer.Sign] for a request of method, such as the POST of a
// one-click unsubscribe.
func (s *Signer) SignMethod(method, rawURL string, expires time.Time) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if s.BindHost && u.Host == "" {
		return "", errors.New("signedurl: Sign with BindHost needs an absolute URL")
	}
	q := u.Query()
	q.Del(s.param())
	sig := s.codec.Encode(s.canonical(method, u.Host, u.EscapedPath(), q), nil, expires)
	// The signature goes last, so the rest of the query keeps its order.
	u.RawQuery = q.Encode()
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += url.QueryEscape(s.param()) + "=" + url.QueryEscape(sig)
	return u.String(), nil
}

// Verify checks the signature of r: [ErrInvalid] for a link that is not one
// this Signer made, [ErrExpired] for one that ran out, and nil otherwise.
func (s *Signer) Verify(r *http.Request) error {
	q := r.URL.Query()
	sigs := q[s.param()]
	if len(sigs) != 1 || sigs[0] == "" {
		return ErrInvalid
	}
	q.Del(s.param())
	host := ""
	if s.BindHost {
		host = r.Host
	}
	_, err := s.codec.Decode(s.canonical(r.Method, host, r.URL.EscapedPath(), q), sigs[0])
	switch {
	case errors.Is(err, cookie.ErrExpired):
		return ErrExpired
	case err != nil:
		return ErrInvalid
	}
	return nil
}

// canonical is what a signature covers. url.Values.Encode sorts the keys, so
// the order of the parameters in the link does not matter; it keeps the
// order of the values of one key, which may.
func (s *Signer) canonical(method, host, path string, q url.Values) string {
	var b strings.Builder
	b.WriteString("signedurl\x00")
	if !s.AnyMethod {
		if method == http.MethodHead {
			method = http.MethodGet
		}
		b.WriteString(strings.ToUpper(method))
	}
	b.WriteByte(0)
	if s.BindHost {
		b.WriteString(strings.ToLower(host))
	}
	b.WriteByte(0)
	b.WriteString(path)
	b.WriteByte(0)
	b.WriteString(q.Encode())
	return b.String()
}

// Require refuses a request whose link s did not sign, or whose signature ran
// out, with a 403. The message tells an expired link from a bad one, so a
// page can offer to send a new one.
func Require[C router.Context](s *Signer) router.Middleware[C] {
	if s == nil || s.codec == nil {
		panic("signedurl: Require needs a Signer from New")
	}
	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			switch err := s.Verify(c.Request()); {
			case errors.Is(err, ErrExpired):
				return router.ErrForbidden.WithMessage("the link expired").WithError(err)
			case err != nil:
				return router.ErrForbidden.WithMessage("invalid link").WithError(err)
			}
			return next(c)
		}
	}
}
