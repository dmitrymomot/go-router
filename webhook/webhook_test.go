package webhook_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/webhook"
)

func mac(secret []byte, msg string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

const body = `{"type":"invoice.paid"}`

func TestGitHub(t *testing.T) {
	v := webhook.GitHub("new", "old")
	h := http.Header{}
	now := time.Now()
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrMissingSignature) {
		t.Errorf("no header = %v", err)
	}
	h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac([]byte("old"), body)))
	if err := v.Verify(h, []byte(body), now); err != nil {
		t.Errorf("the old secret = %v, want nil", err)
	}
	if err := v.Verify(h, []byte(body+" "), now); !errors.Is(err, webhook.ErrInvalidSignature) {
		t.Errorf("a changed body = %v", err)
	}
	h.Set("X-Hub-Signature-256", "sha256=zz")
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrInvalidSignature) {
		t.Errorf("bad hex = %v", err)
	}
}

func TestStripe(t *testing.T) {
	v := webhook.Stripe("whsec_test")
	now := time.Unix(1_800_000_000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := hex.EncodeToString(mac([]byte("whsec_test"), ts+"."+body))
	h := http.Header{}
	h.Set("Stripe-Signature", "t="+ts+",v1=deadbeef,v1="+good+",v0=x")
	if err := v.Verify(h, []byte(body), now); err != nil {
		t.Errorf("good = %v", err)
	}
	if err := v.Verify(h, []byte(body), now.Add(6*time.Minute)); !errors.Is(err, webhook.ErrStale) {
		t.Errorf("late = %v, want ErrStale", err)
	}
	h.Set("Stripe-Signature", "t="+ts+",v1=deadbeef")
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrInvalidSignature) {
		t.Errorf("wrong = %v", err)
	}
	for _, header := range []string{"", "t=" + ts, "v1=" + good} {
		h.Set("Stripe-Signature", header)
		if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrMissingSignature) {
			t.Errorf("%q = %v, want ErrMissingSignature", header, err)
		}
	}
	h.Set("Stripe-Signature", "t=abc,v1="+good)
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrInvalidSignature) {
		t.Errorf("bad timestamp = %v", err)
	}
}

func TestStandard(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	secret := "whsec_" + base64.StdEncoding.EncodeToString(key)
	v := webhook.Standard(secret)
	now := time.Unix(1_800_000_000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := base64.StdEncoding.EncodeToString(mac(key, "msg_1."+ts+"."+body))
	h := http.Header{}
	h.Set("webhook-id", "msg_1")
	h.Set("webhook-timestamp", ts)
	h.Set("webhook-signature", "v1,AAAA v2,x v1,"+sig)
	if err := v.Verify(h, []byte(body), now); err != nil {
		t.Errorf("good = %v", err)
	}
	h.Set("webhook-id", "msg_2")
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrInvalidSignature) {
		t.Errorf("another id = %v", err)
	}
	h.Del("webhook-id")
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrMissingSignature) {
		t.Errorf("no id = %v", err)
	}
	// A secret without the prefix is plain base64.
	if err := webhook.Standard(base64.StdEncoding.EncodeToString(key)).Verify(h, nil, now); err == nil {
		t.Error("Standard without a webhook-id verified")
	}
}

func TestHMACWithTimestampAndBase64(t *testing.T) {
	v := webhook.HMAC{Header: "X-Sig", TimestampHeader: "X-Ts", Secrets: [][]byte{[]byte("s")}, Encoding: webhook.Base64, Tolerance: time.Minute}
	now := time.Unix(1_800_000_000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	h := http.Header{}
	h.Set("X-Sig", base64.StdEncoding.EncodeToString(mac([]byte("s"), ts+"."+body)))
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrMissingSignature) {
		t.Errorf("no timestamp = %v", err)
	}
	h.Set("X-Ts", ts)
	if err := v.Verify(h, []byte(body), now); err != nil {
		t.Errorf("good = %v", err)
	}
	if err := v.Verify(h, []byte(body), now.Add(-2*time.Minute)); !errors.Is(err, webhook.ErrStale) {
		t.Errorf("early = %v", err)
	}
	h.Set("X-Sig", "!!!")
	if err := v.Verify(h, []byte(body), now); !errors.Is(err, webhook.ErrInvalidSignature) {
		t.Errorf("bad base64 = %v", err)
	}
}

type appContext struct{ router.Base }

func TestVerifyMiddlewareKeepsTheBody(t *testing.T) {
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.With(webhook.VerifyWithConfig[*appContext](webhook.Config{Verifier: webhook.GitHub("s"), MaxBytes: 64})).
		POST("/hook", func(c *appContext) error {
			in, err := c.BindJSON[map[string]string]()
			if err != nil {
				return err
			}
			return c.String(http.StatusOK, in["type"])
		})

	post := func(b, sig string, cl int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/hook", strings.NewReader(b))
		req.Header.Set(router.HeaderContentType, router.MIMEApplicationJSON)
		req.Header.Set("X-Hub-Signature-256", sig)
		if cl != 0 {
			req.ContentLength = cl
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	good := "sha256=" + hex.EncodeToString(mac([]byte("s"), body))
	if rec := post(body, good, 0); rec.Code != http.StatusOK || rec.Body.String() != "invoice.paid" {
		t.Errorf("good = %d %q", rec.Code, rec.Body.String())
	}
	if rec := post(body, "sha256=00", 0); rec.Code != http.StatusUnauthorized {
		t.Errorf("bad = %d, want 401", rec.Code)
	}
	long := strings.Repeat("x", 100)
	if rec := post(long, good, 0); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("long Content-Length = %d, want 413", rec.Code)
	}
	if rec := post(long, good, -1); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("long unknown length = %d, want 413", rec.Code)
	}
}

func TestPanics(t *testing.T) {
	for name, f := range map[string]func(){
		"nil verifier": func() { webhook.Verify[*appContext](nil) },
		"negative max": func() {
			webhook.VerifyWithConfig[*appContext](webhook.Config{Verifier: webhook.GitHub("s"), MaxBytes: -1})
		},
		"no github secret": func() { webhook.GitHub() },
		"empty secret":     func() { webhook.Stripe("") },
		"no standard":      func() { webhook.Standard() },
		"bad standard":     func() { webhook.Standard("whsec_!!") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			f()
		}()
	}
}
