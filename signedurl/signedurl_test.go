package signedurl_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/routertest"
	"github.com/dmitrymomot/go-router/signedurl"
)

var (
	key    = []byte(strings.Repeat("k", 32))
	oldKey = []byte(strings.Repeat("o", 32))
)

func verify(s *signedurl.Signer, target string) error {
	return s.Verify(httptest.NewRequest(http.MethodGet, target, nil))
}

func TestSignAndVerify(t *testing.T) {
	s := signedurl.New(key)
	u, err := s.Sign("/files/a%20b.pdf?user=7&v=2", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "/files/a%20b.pdf?user=7&v=2&sig=") {
		t.Fatalf("Sign = %q, want the link with sig last", u)
	}
	if err := verify(s, u); err != nil {
		t.Errorf("Verify(%q) = %v, want nil", u, err)
	}

	// Parameters in another order still verify.
	parsed, _ := url.Parse(u)
	q := parsed.Query()
	reordered := "/files/a%20b.pdf?sig=" + url.QueryEscape(q.Get("sig")) + "&v=2&user=7"
	if err := verify(s, reordered); err != nil {
		t.Errorf("reordered = %v, want nil", err)
	}

	for name, target := range map[string]string{
		"changed value":  strings.Replace(u, "user=7", "user=8", 1),
		"added param":    u + "&admin=1",
		"dropped param":  strings.Replace(u, "v=2&", "", 1),
		"other path":     strings.Replace(u, "a%20b.pdf", "c.pdf", 1),
		"no signature":   "/files/a%20b.pdf?user=7&v=2",
		"two signatures": u + "&sig=x",
	} {
		if err := verify(s, target); !errors.Is(err, signedurl.ErrInvalid) {
			t.Errorf("%s: Verify = %v, want ErrInvalid", name, err)
		}
	}
	if err := verify(signedurl.New(oldKey), u); !errors.Is(err, signedurl.ErrInvalid) {
		t.Errorf("another key: Verify = %v, want ErrInvalid", err)
	}
}

func TestExpiredAndRotation(t *testing.T) {
	old := signedurl.New(oldKey)
	expired, _ := old.Sign("/a", time.Now().Add(-time.Second))
	live, _ := old.Sign("/a", time.Now().Add(time.Hour))

	rotated := signedurl.New(key, oldKey)
	if err := verify(rotated, expired); !errors.Is(err, signedurl.ErrExpired) {
		t.Errorf("expired = %v, want ErrExpired", err)
	}
	if err := verify(rotated, live); err != nil {
		t.Errorf("a link of the previous key = %v, want nil", err)
	}
}

func TestBindHostAndParam(t *testing.T) {
	s := signedurl.New(key)
	s.BindHost = true
	s.Param = "signature"
	if _, err := s.Sign("/a", time.Now().Add(time.Hour)); err == nil {
		t.Error("Sign of a path with BindHost = nil error, want one")
	}
	if _, err := s.Sign("://bad", time.Now()); err == nil {
		t.Error("Sign of a bad URL = nil error, want one")
	}
	u, err := s.Sign("https://a.example.com/x", time.Now().Add(time.Hour))
	if err != nil || !strings.Contains(u, "?signature=") {
		t.Fatalf("Sign = %q, %v", u, err)
	}
	if err := verify(s, u); err != nil {
		t.Errorf("same host = %v, want nil", err)
	}
	if err := verify(s, strings.Replace(u, "a.example.com", "b.example.com", 1)); !errors.Is(err, signedurl.ErrInvalid) {
		t.Errorf("other host = %v, want ErrInvalid", err)
	}
}

type appContext struct{ router.Base }

func TestRequire(t *testing.T) {
	s := signedurl.New(key)
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.With(signedurl.Require[*appContext](s)).GET("/d/{name}", func(c *appContext) error {
		return c.String(http.StatusOK, c.Param("name"))
	})
	good, _ := s.Sign("/d/report", time.Now().Add(time.Hour))
	expired, _ := s.Sign("/d/report", time.Now().Add(-time.Hour))

	routertest.Get(r, good).Expect(t).Status(http.StatusOK).Body("report")
	routertest.Get(r, expired).Expect(t).Status(http.StatusForbidden).Contains("expired")
	routertest.Get(r, "/d/report").Expect(t).Status(http.StatusForbidden).Contains("invalid link")

	defer func() {
		if recover() == nil {
			t.Error("Require(nil) did not panic")
		}
	}()
	signedurl.Require[*appContext](nil)
}

func TestMethodIsBound(t *testing.T) {
	s := signedurl.New(key)
	exp := time.Now().Add(time.Hour)
	get, _ := s.Sign("/files/a", exp)
	for method, want := range map[string]error{
		http.MethodGet: nil, http.MethodHead: nil, http.MethodPost: signedurl.ErrInvalid, http.MethodDelete: signedurl.ErrInvalid,
	} {
		if err := s.Verify(httptest.NewRequest(method, get, nil)); !errors.Is(err, want) {
			t.Errorf("%s of a GET link = %v, want %v", method, err, want)
		}
	}
	post, _ := s.SignMethod(http.MethodPost, "/unsubscribe?u=1", exp)
	if err := s.Verify(httptest.NewRequest(http.MethodPost, post, nil)); err != nil {
		t.Errorf("POST of a POST link = %v", err)
	}
	if err := s.Verify(httptest.NewRequest(http.MethodGet, post, nil)); !errors.Is(err, signedurl.ErrInvalid) {
		t.Errorf("GET of a POST link = %v, want ErrInvalid", err)
	}

	anyMethod := signedurl.New(key)
	anyMethod.AnyMethod = true
	link, _ := anyMethod.Sign("/files/a", exp)
	if err := anyMethod.Verify(httptest.NewRequest(http.MethodPost, link, nil)); err != nil {
		t.Errorf("AnyMethod: POST = %v", err)
	}
}
