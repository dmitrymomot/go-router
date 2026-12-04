// Package session carries the session of a signed-in user: a random token in
// a cookie names a row that the application keeps, such as a row of its
// sessions table, and the middleware puts that row on the request context.
//
// The package owns the mechanics: it makes the token, sets and clears the
// cookie, hashes the token of each request and asks the application for the
// row. The application owns the row: its columns, its tenant, the device it
// records, and the queries that list or revoke sessions. Only the hash of a
// token reaches the database, so a copy of the table opens no session.
//
//	sessions := session.New[*Context](session.Config[Row]{
//		Find: store.SessionByHash, // SELECT ... WHERE token_hash = $1 AND expires_at > now()
//	})
//	r.Use(sessions.Middleware())
//
//	func login(c *Context) error {
//		... check the credentials ...
//		tok := session.NewToken()
//		row, err := c.Store.CreateSession(c, account.ID, tok.Hash)
//		if err != nil {
//			return err
//		}
//		if err := sessions.Start(c, tok, row, row.ExpiresAt); err != nil {
//			return err
//		}
//		return c.Redirect(http.StatusSeeOther, "/")
//	}
//
// A session exists only once a user signed in. Each sign-in makes a new token
// and a new row, so there is nothing to rotate, and a token planted in the
// browser before it names nothing after it. A sign-in whose answer never
// reaches the browser leaves a row that no cookie names, and that row expires.
// State of a visitor, such as a cart or a flash message, belongs in a signed
// cookie of package cookie.
//
// To sign out, the application deletes the row and calls [Sessions.End]. A row
// that is gone ends its session at the next request, so deleting the rows of a
// user signs that user out on every device.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/dmitrymomot/go-router"
)

var (
	// ErrNotFound is what Config.Find reports for a hash that names no live
	// session. The middleware then clears the cookie, and the request passes
	// as a visitor.
	ErrNotFound = errors.New("session: no such session")

	// ErrCommitted is what [Sessions.Start] and [Sessions.End] report once the
	// header of the response went out, since the cookie can no longer change.
	ErrCommitted = errors.New("session: the response is already committed")

	// ErrNoSession is what [Sessions.Renew] reports for a request that
	// carries no session, or whose session ended.
	ErrNoSession = errors.New("session: the request carries no session")
)

const (
	// DefaultCookie is the name of the session cookie over HTTP, and
	// DefaultHostCookie its name over HTTPS. The __Host- prefix makes the
	// browser refuse the cookie unless it is Secure, at Path "/" and with no
	// Domain, so neither a parent domain nor a sibling subdomain can set a
	// cookie of that name to stand in front of it.
	DefaultCookie     = "session"
	DefaultHostCookie = "__Host-session"
)

// Token is the secret of a new session and its hash. Build one with
// [NewToken].
type Token struct {
	// Secret goes in the cookie, and never in the database.
	Secret string
	// Hash goes in the database: the middleware hashes the cookie of each
	// request the same way and passes the result to Config.Find.
	Hash []byte
}

// NewToken reports a new token: 32 bytes from crypto/rand as the secret, in
// unpadded base64url, and the SHA-256 of that secret as the hash. A secret of
// 256 random bits needs no slow hash: no one can guess it.
func NewToken() Token {
	var b [32]byte
	//nolint:errcheck // crypto/rand.Read never fails; it crashes the program.
	rand.Read(b[:])
	secret := base64.RawURLEncoding.EncodeToString(b[:])
	return Token{Secret: secret, Hash: HashToken(secret)}
}

// HashToken reports the hash of the secret of a token, as the middleware
// computes it for Config.Find.
func HashToken(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// Config configures [New]. S is the session row of the application.
//
// Find is required. It reports the row whose token has hash, and
// [ErrNotFound] for a hash that names no live session: one that never
// existed, was deleted, or expired. Find checks the expiry, as a query with
// "expires_at > now()" does. Report ErrNotFound too for a session that the
// application refuses, such as one of a suspended account: the middleware
// then clears the cookie, so the browser still reaches the login page. Any
// other error stops the request and keeps the cookie, which suits a database
// that is down: a *router.HTTPError goes to the error handler as it stands,
// and anything else as a 500. Find must be safe for concurrent use.
//
// The ctx of Find and Touch is always the handler context, the C of
// [Sessions], so it reads the tenant of the request, and ctx.(C) never fails
// there:
//
//	Find: func(ctx context.Context, hash []byte) (Row, error) {
//		c := ctx.(*Context)
//		return c.Store.SessionByHash(c, hash)
//	},
//
// Find may also put another session in place of the one the cookie names: it
// calls [Sessions.Start] with a new token and that row, and returns the row.
// The middleware then carries on with that row and the cookie that Start set.
// An application that lets an admin act as another user does so when the
// cookie names an impersonation that ended: Find revokes it, starts a new
// session of the admin, and returns it. Declare the Sessions variable before
// New, so Find can refer to it.
//
// Expires, when set, reports when a row ends. The middleware then treats a
// row whose end passed as ErrNotFound, so a Find that forgets the expiry still
// ends the session.
//
// Touch, when set, runs after Find on each request that carries a session,
// to record the last use. It decides itself how often to write, as an UPDATE
// with "WHERE last_used_at < now() - interval '5 minutes'" does. Its errors
// stop the request as those of Find do.
//
// Roll, when set, runs after Touch, to move a rolling expiry forward. It
// reports the new end of the row when it moved it, and the zero time when it
// did not; the middleware then sets the cookie again with the secret the
// request carried, so the browser keeps the cookie as long as the row lives.
// Like Touch, it decides how often to write. Its errors stop the request as
// those of Find do. A handler can do the same with [Sessions.Renew].
//
// Cookie names the cookie. When it is empty, the cookie is [DefaultHostCookie]
// over HTTPS and [DefaultCookie] over HTTP, where a browser drops a Secure
// cookie, as router.Base.Scheme decides. The middleware reads the first cookie
// of the name that the request carries and no other. Under the __Host- prefix
// that cookie is the one this host set. Over HTTP, and under a name of your
// own without the prefix, a parent domain can set a cookie of the same name
// that the browser may send first; serve HTTPS, or keep the parent domain to
// hosts you trust.
//
// LegacyCookie is a temporary aid to move the sessions of an application from
// an old cookie name to Cookie, such as from "session" to the __Host- name. It
// is read only when the request carries no cookie of the current name. On a
// live session the middleware sets the same secret under the current name, for
// as long as Expires reports or until the browser closes when Expires is nil,
// and clears the old cookie; on a dead one it clears the old cookie. The old
// name stays a way in for as long as it is set, so remove it once the longest
// session that could carry it has expired.
type Config[S any] struct {
	Find         func(ctx context.Context, hash []byte) (S, error)
	Touch        func(ctx context.Context, s S) error
	Roll         func(ctx context.Context, s S) (time.Time, error)
	Expires      func(s S) time.Time
	Cookie       string
	LegacyCookie string
}

// Sessions carries the session row of type S for a router whose context type
// is C. Build one with [New]; the zero Sessions is invalid. A Sessions is safe
// for concurrent use.
type Sessions[C router.Context, S any] struct {
	cfg Config[S]
}

// New builds a [Sessions] from cfg. Name the context type and let the row type
// follow from cfg, as in session.New[*Context](cfg).
//
// New panics if Find is nil, if the Cookie or the LegacyCookie is not a valid
// cookie name, or if the two are the same.
func New[C router.Context, S any](cfg Config[S]) *Sessions[C, S] {
	if cfg.Find == nil {
		panic("session: New needs a Find function")
	}
	for _, name := range []string{cfg.Cookie, cfg.LegacyCookie} {
		//nolint:gosec // A cookie with only a name, to check that name.
		if name != "" && (&http.Cookie{Name: name}).Valid() != nil {
			panic(fmt.Sprintf("session: New cannot name a cookie %q", name))
		}
	}
	if cfg.LegacyCookie != "" && cfg.LegacyCookie == cfg.Cookie {
		panic("session: New got the same name for Cookie and LegacyCookie")
	}
	return &Sessions[C, S]{cfg: cfg}
}

// Middleware puts the session row of each request on the request context,
// where [Sessions.From] reads it. A request with no cookie passes as a
// visitor, and so does one whose cookie names no live session, which the
// middleware also clears. Every response of the scope names Cookie in Vary.
func (s *Sessions[C, S]) Middleware() router.Middleware[C] {
	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			router.AddVary(c.Response().Header(), router.HeaderCookie)

			name := s.cookieName(c)
			ck, err := c.Request().Cookie(name)
			legacy := false
			if (err != nil || ck.Value == "") && s.cfg.LegacyCookie != "" && s.cfg.LegacyCookie != name {
				if old, oerr := c.Request().Cookie(s.cfg.LegacyCookie); oerr == nil && old.Value != "" {
					ck, err, legacy = old, nil, true
				}
			}
			if err != nil || ck.Value == "" {
				return next(c)
			}
			before := c.Value(ctxKey[S]{})
			row, err := s.cfg.Find(c, HashToken(ck.Value))
			if err == nil && c.Value(ctxKey[S]{}) != before {
				// Find called Start, which set the cookie and the row of the
				// new session; writing the old ones now would undo it.
				if legacy {
					setNamedCookie(c, s.cfg.LegacyCookie, "", -1)
				}
				return next(c)
			}
			if err == nil && s.cfg.Expires != nil && !time.Now().Before(s.cfg.Expires(row)) {
				err = ErrNotFound
			}
			if errors.Is(err, ErrNotFound) {
				if legacy {
					setNamedCookie(c, s.cfg.LegacyCookie, "", -1)
				} else {
					s.setCookie(c, "", -1)
				}
				return next(c)
			}
			if err != nil {
				return stop(err, "find")
			}
			if legacy {
				var maxAge time.Duration
				if s.cfg.Expires != nil {
					maxAge = max(time.Until(s.cfg.Expires(row)), time.Second)
				}
				s.setCookie(c, ck.Value, maxAge)
				setNamedCookie(c, s.cfg.LegacyCookie, "", -1)
			}
			if s.cfg.Touch != nil {
				if err := s.cfg.Touch(c, row); err != nil {
					return stop(err, "touch")
				}
			}
			if s.cfg.Roll != nil {
				until, err := s.cfg.Roll(c, row)
				if err != nil {
					return stop(err, "roll")
				}
				if maxAge := time.Until(until); !until.IsZero() && maxAge > 0 {
					s.setCookie(c, ck.Value, max(maxAge, time.Second))
				}
			}
			setRow(c, row, ck.Value)
			return next(c)
		}
	}
}

// stop turns an error of Find or Touch into the error of the request.
func stop(err error, step string) error {
	if _, ok := errors.AsType[*router.HTTPError](err); ok {
		return err
	}
	return router.ErrInternalServerError.WithError(fmt.Errorf("session: %s: %w", step, err))
}

// Start sets the cookie of a new session: the secret of t, until expires,
// and puts row on the request context, so [Sessions.From] reports it for the
// rest of the request. The application stores t.Hash in row first. A zero
// expires makes a cookie that lasts until the browser closes. A Set-Cookie of
// the session cookie that this response already carries is replaced. The user
// that a later middleware resolved for this request stays as it was.
//
// Start reports [ErrCommitted] once the header went out, and an error for an
// expires that is not in the future, which would sign the user out at once.
// It panics if t has no secret.
func (s *Sessions[C, S]) Start(c router.Context, t Token, row S, expires time.Time) error {
	if t.Secret == "" {
		panic("session: Start needs a token from NewToken")
	}
	if c.Response().Committed {
		return ErrCommitted
	}
	maxAge, err := cookieAge("Start", expires)
	if err != nil {
		return err
	}
	s.setCookie(c, t.Secret, maxAge)
	setRow(c, row, t.Secret)
	return nil
}

// Renew sets the cookie of the session of the request again, with the same
// secret, to last until expires, so a rolling session that moved its row
// forward keeps its cookie too. A zero expires makes a cookie that lasts until
// the browser closes. The row itself is the application's to update.
//
// Renew reports [ErrNoSession] for a request with no session or one that
// [Sessions.End] ended, [ErrCommitted] once the header went out, and an error
// for an expires that is not in the future.
func (s *Sessions[C, S]) Renew(c router.Context, expires time.Time) error {
	e, ok := c.Value(ctxKey[S]{}).(*entry[S])
	if !ok || e.ended || e.secret == "" {
		return ErrNoSession
	}
	if c.Response().Committed {
		return ErrCommitted
	}
	maxAge, err := cookieAge("Renew", expires)
	if err != nil {
		return err
	}
	s.setCookie(c, e.secret, maxAge)
	return nil
}

// cookieAge reports the Max-Age of a cookie that lasts until expires: zero,
// a cookie of the browser session, for a zero expires, and at least a second
// otherwise.
func cookieAge(op string, expires time.Time) (time.Duration, error) {
	if expires.IsZero() {
		return 0, nil
	}
	maxAge := time.Until(expires)
	if maxAge <= 0 {
		return 0, fmt.Errorf("session: %s got the expiry %v, which is not in the future", op, expires)
	}
	return max(maxAge, time.Second), nil
}

// End clears the session cookie, when the request carried one or the
// response sets one, and [Sessions.From] reports false for the rest of the
// request. The application deletes the row itself, before or after, in its
// own transaction.
//
// End reports [ErrCommitted] once the header went out.
func (s *Sessions[C, S]) End(c router.Context) error {
	if c.Response().Committed {
		return ErrCommitted
	}
	if s.hasCookie(c) {
		s.setCookie(c, "", -1)
	}
	if e, ok := c.Value(ctxKey[S]{}).(*entry[S]); ok {
		e.ended = true
	}
	return nil
}

// From reports the session row that ctx carries. ok is false for a visitor,
// and after [Sessions.End].
func (s *Sessions[C, S]) From(ctx context.Context) (S, bool) {
	return From[S](ctx)
}

// cookieName reports the name of the session cookie of the request of c.
func (s *Sessions[C, S]) cookieName(c router.Context) string {
	switch {
	case s.cfg.Cookie != "":
		return s.cfg.Cookie
	case router.SchemeOf(c.Request()) == "https":
		return DefaultHostCookie
	default:
		return DefaultCookie
	}
}

// hasCookie reports whether the request carries the session cookie or the
// response already sets it.
func (s *Sessions[C, S]) hasCookie(c router.Context) bool {
	name := s.cookieName(c)
	if _, err := c.Request().Cookie(name); err == nil {
		return true
	}
	_, found := otherCookies(c.Response().Header(), name)
	return found
}

// setCookie writes the session cookie, in place of one that an earlier call
// of this request wrote.
func (s *Sessions[C, S]) setCookie(c router.Context, value string, maxAge time.Duration) {
	setNamedCookie(c, s.cookieName(c), value, maxAge)
}

// setNamedCookie writes the cookie name, in place of one that an earlier call
// of this request wrote.
func setNamedCookie(c router.Context, name, value string, maxAge time.Duration) {
	// The context of a router always carries its Base.
	b, _ := router.FromContext(c)
	h := c.Response().Header()
	kept, _ := otherCookies(h, name)
	h[router.HeaderSetCookie] = append(kept, b.NewCookie(name, value, maxAge).String())
}

// otherCookies reports the Set-Cookie lines of h for cookies other than name,
// and whether h sets name.
func otherCookies(h http.Header, name string) (kept []string, found bool) {
	prefix := name + "="
	for _, l := range h.Values(router.HeaderSetCookie) {
		if strings.HasPrefix(l, prefix) {
			found = true
			continue
		}
		kept = append(kept, l)
	}
	return kept, found
}

// setRow puts row, and the secret of its cookie, on the request context of c.
func setRow[S any](c router.Context, row S, secret string) {
	c.SetContext(context.WithValue(c.Request().Context(), ctxKey[S]{}, &entry[S]{row: row, secret: secret}))
}

// entry holds the row of a request, the secret of its cookie for Renew, and
// whether End ended it.
type entry[S any] struct {
	row    S
	secret string
	ended  bool
}

// ctxKey carries the session row of type S. Each row type has a key of its
// own.
type ctxKey[S any] struct{}

// From reports the session row of type S that ctx carries. ok is false for a
// visitor, and after [Sessions.End].
func From[S any](ctx context.Context) (S, bool) {
	e, ok := ctx.Value(ctxKey[S]{}).(*entry[S])
	if !ok || e.ended {
		var zero S
		return zero, false
	}
	return e.row, true
}
