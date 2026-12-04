package session_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
	"github.com/dmitrymomot/go-router/routertest"
	"github.com/dmitrymomot/go-router/session"
)

func sessionCookie(t *testing.T, res *routertest.Response, name string) *http.Cookie {
	t.Helper()
	for _, ck := range res.Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

func TestRenewSetsTheSameSecretWithANewExpiry(t *testing.T) {
	tab := newTable()
	tok := session.NewToken()
	tab.insert("ada", tok.Hash)
	sessions := session.New[*appContext](session.Config[Row]{Find: tab.find})
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Use(sessions.Middleware())
	var got error
	r.GET("/renew", func(c *appContext) error {
		got = sessions.Renew(c, time.Now().Add(48*time.Hour))
		return c.NoContent(http.StatusNoContent)
	})

	res := routertest.Get(r, "/renew", routertest.Cookie(&http.Cookie{Name: session.DefaultCookie, Value: tok.Secret}))
	if got != nil {
		t.Fatalf("Renew = %v, want nil", got)
	}
	ck := sessionCookie(t, res, session.DefaultCookie)
	if ck == nil || ck.Value != tok.Secret || ck.MaxAge < 47*3600 {
		t.Fatalf("Set-Cookie = %v, want the same secret for about 48h", res.Cookies())
	}

	// No session: nothing to renew.
	res = routertest.Get(r, "/renew")
	if !errors.Is(got, session.ErrNoSession) || len(res.Cookies()) != 0 {
		t.Errorf("Renew = %v with %v, want ErrNoSession and no cookie", got, res.Cookies())
	}
}

func TestRenewRefusesAPastExpiryAndACommittedAnswer(t *testing.T) {
	tab := newTable()
	tok := session.NewToken()
	tab.insert("ada", tok.Hash)
	sessions := session.New[*appContext](session.Config[Row]{Find: tab.find})
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Use(sessions.Middleware())
	var past, committed, zero error
	r.GET("/", func(c *appContext) error {
		past = sessions.Renew(c, time.Now().Add(-time.Second))
		zero = sessions.Renew(c, time.Time{})
		err := c.NoContent(http.StatusNoContent)
		committed = sessions.Renew(c, time.Now().Add(time.Hour))
		return err
	})
	res := routertest.Get(r, "/", routertest.Cookie(&http.Cookie{Name: session.DefaultCookie, Value: tok.Secret}))
	if past == nil {
		t.Error("Renew with a past expiry = nil, want an error")
	}
	if zero != nil {
		t.Errorf("Renew with a zero expiry = %v, want nil", zero)
	}
	if ck := sessionCookie(t, res, session.DefaultCookie); ck == nil || ck.MaxAge != 0 {
		t.Errorf("Set-Cookie = %v, want a browser-session cookie", res.Cookies())
	}
	if !errors.Is(committed, session.ErrCommitted) {
		t.Errorf("Renew after the header = %v, want ErrCommitted", committed)
	}
}

func TestRenewAfterEnd(t *testing.T) {
	tab := newTable()
	tok := session.NewToken()
	tab.insert("ada", tok.Hash)
	sessions := session.New[*appContext](session.Config[Row]{Find: tab.find})
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Use(sessions.Middleware())
	var got error
	r.GET("/", func(c *appContext) error {
		_ = sessions.End(c)
		got = sessions.Renew(c, time.Now().Add(time.Hour))
		return c.NoContent(http.StatusNoContent)
	})
	routertest.Get(r, "/", routertest.Cookie(&http.Cookie{Name: session.DefaultCookie, Value: tok.Secret}))
	if !errors.Is(got, session.ErrNoSession) {
		t.Errorf("Renew after End = %v, want ErrNoSession", got)
	}
}

func TestRollMovesTheCookieWithTheRow(t *testing.T) {
	tab := newTable()
	tok := session.NewToken()
	tab.insert("ada", tok.Hash)
	var until time.Time
	rollErr := error(nil)
	r := app(tab, session.New[*appContext](session.Config[Row]{
		Find: tab.find,
		Roll: func(context.Context, Row) (time.Time, error) { return until, rollErr },
	}))
	send := routertest.Cookie(&http.Cookie{Name: session.DefaultCookie, Value: tok.Secret})

	// Not moved: no cookie.
	res := routertest.Get(r, "/show", send)
	res.Expect(t).Body("ada")
	if len(res.Cookies()) != 0 {
		t.Errorf("Set-Cookie = %v, want none when Roll did not move the row", res.Cookies())
	}

	until = time.Now().Add(30 * 24 * time.Hour)
	res = routertest.Get(r, "/show", send)
	res.Expect(t).Body("ada")
	if ck := sessionCookie(t, res, session.DefaultCookie); ck == nil || ck.Value != tok.Secret || ck.MaxAge < 29*24*3600 {
		t.Errorf("Set-Cookie = %v, want the same secret for 30 days", res.Cookies())
	}

	rollErr = errors.New("db down")
	routertest.Get(r, "/show", send).Expect(t).Status(http.StatusInternalServerError)
}

func TestLegacyCookieMovesToTheNewName(t *testing.T) {
	tab := newTable()
	tok := session.NewToken()
	tab.insert("ada", tok.Hash)
	end := time.Now().Add(time.Hour)
	r := app(tab, session.New[*appContext](session.Config[Row]{
		Find:         tab.find,
		Expires:      func(Row) time.Time { return end },
		LegacyCookie: "sid",
	}))
	https := routertest.Header("X-Forwarded-Proto", "https")

	res := routertest.Get(r, "/show", https, routertest.Cookie(&http.Cookie{Name: "sid", Value: tok.Secret}))
	res.Expect(t).Body("ada")
	moved := sessionCookie(t, res, session.DefaultHostCookie)
	if moved == nil || moved.Value != tok.Secret || moved.MaxAge <= 0 || moved.MaxAge > 3600 {
		t.Errorf("Set-Cookie = %v, want the secret under %s until the row ends", res.Cookies(), session.DefaultHostCookie)
	}
	if old := sessionCookie(t, res, "sid"); old == nil || old.MaxAge >= 0 {
		t.Errorf("Set-Cookie = %v, want the legacy cookie cleared", res.Cookies())
	}

	// The current cookie wins, and the legacy one is not read.
	other := session.NewToken()
	res = routertest.Get(r, "/show", https,
		routertest.Cookie(&http.Cookie{Name: session.DefaultHostCookie, Value: tok.Secret}),
		routertest.Cookie(&http.Cookie{Name: "sid", Value: other.Secret}))
	res.Expect(t).Body("ada")
	if len(res.Cookies()) != 0 {
		t.Errorf("Set-Cookie = %v, want none", res.Cookies())
	}

	// A dead legacy session clears the legacy cookie only.
	res = routertest.Get(r, "/show", https, routertest.Cookie(&http.Cookie{Name: "sid", Value: other.Secret}))
	res.Expect(t).Body("none")
	if ck := res.Cookies(); len(ck) != 1 || ck[0].Name != "sid" || ck[0].MaxAge >= 0 {
		t.Errorf("Set-Cookie = %v, want only the legacy cookie cleared", ck)
	}
}

func TestLegacyCookieWithoutExpiresIsABrowserSessionCookie(t *testing.T) {
	tab := newTable()
	tok := session.NewToken()
	tab.insert("ada", tok.Hash)
	r := app(tab, session.New[*appContext](session.Config[Row]{Find: tab.find, Cookie: "app", LegacyCookie: "sid"}))
	res := routertest.Get(r, "/show", routertest.Cookie(&http.Cookie{Name: "sid", Value: tok.Secret}))
	res.Expect(t).Body("ada")
	if ck := sessionCookie(t, res, "app"); ck == nil || ck.MaxAge != 0 {
		t.Errorf("Set-Cookie = %v, want a browser-session cookie app", res.Cookies())
	}
}

func TestLegacyCookiePanics(t *testing.T) {
	find := func(context.Context, []byte) (Row, error) { return Row{}, nil }
	mustPanic(t, "same name", func() {
		session.New[*appContext](session.Config[Row]{Find: find, Cookie: "sid", LegacyCookie: "sid"})
	})
	mustPanic(t, "cannot name a cookie", func() {
		session.New[*appContext](session.Config[Row]{Find: find, LegacyCookie: "bad name"})
	})
}

// AssumeHTTPS gives the session cookie its __Host- name and Secure flag even
// when no proxy header says https.
func TestAssumeHTTPSGivesTheHostCookie(t *testing.T) {
	tab := newTable()
	sessions := session.New[*appContext](session.Config[Row]{Find: tab.find})
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Use(middleware.AssumeHTTPS[*appContext])
	r.Use(sessions.Middleware())
	r.POST("/login", func(c *appContext) error {
		tok := session.NewToken()
		if err := sessions.Start(c, tok, tab.insert("ada", tok.Hash), time.Now().Add(time.Hour)); err != nil {
			return err
		}
		return c.NoContent(http.StatusNoContent)
	})
	res := routertest.Do(r, http.MethodPost, "/login")
	if ck := sessionCookie(t, res, session.DefaultHostCookie); ck == nil || !ck.Secure {
		t.Errorf("Set-Cookie = %v, want a Secure %s", res.Cookies(), session.DefaultHostCookie)
	}
}

// A session that Find starts in place of the one the cookie names keeps its
// cookie and its row: Roll and the legacy rename must not write the old ones
// back over them.
func TestFindStartKeepsItsCookieUnderRollAndLegacy(t *testing.T) {
	tab := newTable()
	ended := session.NewToken()
	var sessions *session.Sessions[*appContext, Row]
	var rolled bool
	sessions = session.New[*appContext](session.Config[Row]{
		LegacyCookie: "old_sid",
		Roll: func(context.Context, Row) (time.Time, error) {
			rolled = true
			return time.Now().Add(time.Hour), nil
		},
		Find: func(ctx context.Context, hash []byte) (Row, error) {
			c := ctx.(*appContext)
			tok := session.NewToken()
			row := tab.insert("admin", tok.Hash)
			//nolint:contextcheck // c is ctx itself, the handler context.
			if err := sessions.Start(c, tok, row, time.Now().Add(time.Hour)); err != nil {
				return Row{}, err
			}
			return row, nil
		},
	})
	r := app(tab, sessions)
	for _, name := range []string{session.DefaultCookie, "old_sid"} {
		rolled = false
		res := routertest.Get(r, "/show", routertest.Cookie(&http.Cookie{Name: name, Value: ended.Secret}))
		res.Expect(t).Body("admin")
		var mains int
		for _, ck := range res.Cookies() {
			if ck.Name == session.DefaultCookie {
				mains++
				if ck.Value == ended.Secret || ck.MaxAge <= 0 {
					t.Errorf("%s: session cookie = %v, want the new session", name, ck)
				}
			}
		}
		if mains != 1 || rolled {
			t.Errorf("%s: %d session cookies, rolled %v; want one and no roll", name, mains, rolled)
		}
		if old := sessionCookie(t, res, "old_sid"); name == "old_sid" && (old == nil || old.MaxAge >= 0) {
			t.Errorf("the legacy cookie = %v, want it deleted", old)
		}
	}
}
