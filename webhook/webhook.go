// Package webhook verifies the signature of an incoming webhook before the
// handler runs: an HMAC over the raw body, with a timestamp checked against a
// tolerance where the sender signs one, and the body kept so the handler can
// still Bind it.
//
//	r.With(webhook.Verify[*Context](webhook.Stripe(os.Getenv("STRIPE_WEBHOOK_SECRET")))).
//		POST("/webhooks/stripe", stripeEvent)
//
// Presets cover the common schemes: [Stripe], [GitHub] and [Standard]
// (Standard Webhooks, as Svix, Clerk, Resend and others send). [HMAC] builds
// any other scheme that signs the body, or a timestamp and the body, with
// HMAC-SHA256. Each takes several secrets, so a secret rotates without a
// failed delivery: list the new one and the old one until the sender stops
// using the old.
//
// # Replays and retries
//
// A valid signature does not make a delivery new: a sender retries one it
// thinks failed, and someone who captured a delivery can send it again within
// the tolerance (or at any time, for a scheme that signs no timestamp, such
// as GitHub's). Verify does not deduplicate, but it records the id of the
// event, which [EventID] reports and [EventIDSource] hands to
// middleware.Idempotency, so each event runs once:
//
//	r.With(
//		webhook.Verify[*Context](webhook.Stripe(secret)),
//		middleware.IdempotencyWithConfig(middleware.IdempotencyConfig[*Context]{
//			Store:   store, // redisstore.NewIdempotency in production
//			Sources: []middleware.TokenSource{webhook.EventIDSource},
//			Client:  func(*Context) string { return "stripe" },
//		}),
//	).POST("/webhooks/stripe", stripeEvent)
//
// A Client of its own keeps the keys apart from those of other senders and
// of browsers; the address of a sender changes between retries. A repeat of
// an event that succeeded gets the stored answer again, and one of an event
// that failed runs again, as the sender expects.
//
// This stops a replay only where the signature covers the id: the Stripe id
// is in the signed body, and Standard signs webhook-id. GitHub, and an [HMAC]
// with IDHeader, sign the body alone, so whoever captured a delivery can send
// it again under a new id. There it stops the retries of the sender, not a
// replay; deduplicate on an id inside the body where one exists.
package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dmitrymomot/go-router"
)

// DefaultMaxBytes is the largest body [Verify] reads when Config.MaxBytes is
// zero.
const DefaultMaxBytes int64 = 1 << 20

// DefaultTolerance is how far the timestamp of a signed delivery may be from
// the clock of the server, either way, for a scheme that signs one.
const DefaultTolerance = 5 * time.Minute

var (
	// ErrMissingSignature reports a delivery without the signature header,
	// or without the timestamp a scheme needs.
	ErrMissingSignature = errors.New("webhook: the signature is missing")

	// ErrInvalidSignature reports a signature that no secret verifies.
	ErrInvalidSignature = errors.New("webhook: the signature does not verify")

	// ErrStale reports a delivery whose signed timestamp is outside the
	// tolerance: a replay, or a clock far off.
	ErrStale = errors.New("webhook: the signed timestamp is outside the tolerance")
)

// Verifier checks the signature of a delivery: the headers, the raw body and
// the time of the server. It reports nil for a good one, and one of the
// errors of this package otherwise.
type Verifier interface {
	Verify(h http.Header, body []byte, now time.Time) error
}

// VerifierFunc is a function that is a [Verifier].
type VerifierFunc func(h http.Header, body []byte, now time.Time) error

// Verify calls f.
func (f VerifierFunc) Verify(h http.Header, body []byte, now time.Time) error { return f(h, body, now) }

// Config configures [VerifyWithConfig]. Verifier is required. MaxBytes caps
// the body it reads to check, [DefaultMaxBytes] when zero.
type Config struct {
	Verifier Verifier
	MaxBytes int64
}

// Verify reads the body, checks it with v, and refuses a delivery that fails
// with a 401 (a 413 for a body over [DefaultMaxBytes]). The body is put back,
// so the handler binds it as usual. The cause of the 401 is logged, and the
// sender learns only that the signature failed.
func Verify[C router.Context](v Verifier) router.Middleware[C] {
	return VerifyWithConfig[C](Config{Verifier: v})
}

// VerifyWithConfig is [Verify] with a configuration.
//
// VerifyWithConfig panics on a nil Verifier and a negative MaxBytes.
func VerifyWithConfig[C router.Context](cfg Config) router.Middleware[C] {
	if cfg.Verifier == nil {
		panic("webhook: Verify needs a Verifier")
	}
	if cfg.MaxBytes < 0 {
		panic("webhook: VerifyWithConfig needs a MaxBytes of zero or more")
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = DefaultMaxBytes
	}
	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			req := c.Request()
			if req.ContentLength > cfg.MaxBytes {
				return router.ErrPayloadTooLarge.WithMessage("the webhook body is limited to %d bytes", cfg.MaxBytes)
			}
			var body []byte
			if req.Body != nil {
				var err error
				body, err = io.ReadAll(http.MaxBytesReader(c.Response(), req.Body, cfg.MaxBytes))
				if mbe, ok := errors.AsType[*http.MaxBytesError](err); ok {
					return router.ErrPayloadTooLarge.WithMessage("the webhook body is limited to %d bytes", mbe.Limit).WithError(err)
				}
				if err != nil {
					return router.ErrBadRequest.WithMessage("could not read the webhook body").WithError(err)
				}
			}
			if err := cfg.Verifier.Verify(req.Header, body, time.Now()); err != nil {
				return router.ErrUnauthorized.WithMessage("invalid webhook signature").WithError(err)
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.ContentLength = int64(len(body))
			if ider, ok := cfg.Verifier.(EventIDer); ok {
				if id := ider.EventID(req.Header, body); id != "" {
					c.Set(EventIDKey, id)
				}
			}
			return next(c)
		}
	}
}

// EventIDKey is the key under which [Verify] stores the id of the event.
const EventIDKey = "webhook.event_id"

// EventIDer is a [Verifier] that also knows the id of the event of a
// delivery, which stays the same across the retries of the sender. The
// presets are; [HMAC] is when IDHeader is set.
type EventIDer interface {
	EventID(h http.Header, body []byte) string
}

// EventID reports the id of the event that [Verify] verified, or "" when the
// scheme carries none or Verify did not run.
func EventID(c router.Context) string {
	id, _ := c.Value(EventIDKey).(string)
	return id
}

// EventIDSource reports the id of the event as an idempotency key, for the
// Sources of middleware.IdempotencyConfig. It is a middleware.TokenSource.
func EventIDSource(c router.Context) []string {
	if id := EventID(c); id != "" {
		return []string{id}
	}
	return nil
}

// withID adds an event id to a Verifier.
type withID struct {
	Verifier
	id func(h http.Header, body []byte) string
}

func (w withID) EventID(h http.Header, body []byte) string { return w.id(h, body) }

// Encoding is how a signature is written in its header.
type Encoding int

// The encodings of a signature.
const (
	Hex Encoding = iota
	Base64
)

// HMAC is a scheme that signs with HMAC-SHA256: the body alone, or, with a
// TimestampHeader, the timestamp, a dot and the body, as many senders do.
//
// Header names the header of the signature, and Prefix a text before it in
// that header, such as "sha256=". Encoding says how the signature is written.
// TimestampHeader names the header of the signing time in Unix seconds;
// Tolerance bounds how far it may be from now, [DefaultTolerance] when zero.
// Secrets are tried in order. IDHeader, when set, names the header of the
// event id, which [EventID] then reports. The signature does not cover that
// header unless the sender signs it some other way, so an id from it tells
// retries apart, not replays.
type HMAC struct {
	IDHeader        string
	Header          string
	Prefix          string
	TimestampHeader string
	Secrets         [][]byte
	Tolerance       time.Duration
	Encoding        Encoding
}

// EventID reports the IDHeader of the delivery.
func (s HMAC) EventID(h http.Header, _ []byte) string {
	if s.IDHeader == "" {
		return ""
	}
	return strings.TrimSpace(h.Get(s.IDHeader))
}

// Verify checks the delivery.
func (s HMAC) Verify(h http.Header, body []byte, now time.Time) error {
	sigText, ok := strings.CutPrefix(strings.TrimSpace(h.Get(s.Header)), s.Prefix)
	if !ok || sigText == "" {
		return ErrMissingSignature
	}
	var sig []byte
	var err error
	if s.Encoding == Base64 {
		sig, err = base64.StdEncoding.DecodeString(sigText)
	} else {
		sig, err = hex.DecodeString(sigText)
	}
	if err != nil {
		return ErrInvalidSignature
	}
	var prefix string
	if s.TimestampHeader != "" {
		ts := strings.TrimSpace(h.Get(s.TimestampHeader))
		if ts == "" {
			return ErrMissingSignature
		}
		if err := checkTimestamp(ts, now, s.Tolerance); err != nil {
			return err
		}
		prefix = ts + "."
	}
	for _, secret := range s.Secrets {
		if hmac.Equal(sig, sum(secret, prefix, body)) {
			return nil
		}
	}
	return ErrInvalidSignature
}

// GitHub verifies the X-Hub-Signature-256 header of GitHub, an HMAC-SHA256 of
// the body in hex after "sha256=". GitHub signs no timestamp, so a delivery
// can be replayed at any time. The event id is X-GitHub-Delivery, which the
// signature does not cover: deduplicating on it stops the redeliveries of
// GitHub, but not a replay by whoever captured a delivery and changes it.
//
// GitHub panics without a secret.
func GitHub(secrets ...string) Verifier {
	return HMAC{
		Header: "X-Hub-Signature-256", Prefix: "sha256=", IDHeader: "X-GitHub-Delivery",
		Secrets: secretBytes("GitHub", secrets),
	}
}

// Stripe verifies the Stripe-Signature header: t=<unix>,v1=<hex>[,v1=...],
// an HMAC-SHA256 of "<t>.<body>" with the endpoint secret (whsec_...), and a
// timestamp within [DefaultTolerance]. Any v1 that matches passes, as Stripe
// sends one per secret while a secret rolls. The event id is the "id" of the
// JSON body, such as evt_123.
//
// Stripe panics without a secret.
func Stripe(secrets ...string) Verifier {
	keys := secretBytes("Stripe", secrets)
	return withID{id: jsonID, Verifier: VerifierFunc(func(h http.Header, body []byte, now time.Time) error {
		header := h.Get("Stripe-Signature")
		if header == "" {
			return ErrMissingSignature
		}
		var ts string
		var sigs [][]byte
		for part := range strings.SplitSeq(header, ",") {
			k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch k {
			case "t":
				ts = v
			case "v1":
				if b, err := hex.DecodeString(v); err == nil {
					sigs = append(sigs, b)
				}
			}
		}
		if ts == "" || len(sigs) == 0 {
			return ErrMissingSignature
		}
		if err := checkTimestamp(ts, now, DefaultTolerance); err != nil {
			return err
		}
		for _, secret := range keys {
			want := sum(secret, ts+".", body)
			for _, sig := range sigs {
				if hmac.Equal(sig, want) {
					return nil
				}
			}
		}
		return ErrInvalidSignature
	})}
}

// jsonID reports the top-level "id" string of a JSON body.
func jsonID(_ http.Header, body []byte) string {
	var event struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &event) != nil {
		return ""
	}
	return event.ID
}

// Standard verifies a delivery of the Standard Webhooks specification
// (standardwebhooks.com): the headers webhook-id, webhook-timestamp and
// webhook-signature, which lists "v1,<base64>" signatures separated by
// spaces, each an HMAC-SHA256 of "<id>.<timestamp>.<body>". A secret is
// "whsec_" and the base64 of the key, as the senders hand it out; a secret
// without that prefix is taken as base64 alone. The event id is webhook-id.
//
// Standard panics without a secret, or on one that is not base64.
func Standard(secrets ...string) Verifier {
	if len(secrets) == 0 {
		panic("webhook: Standard needs a secret")
	}
	keys := make([][]byte, len(secrets))
	for i, s := range secrets {
		k, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "whsec_"))
		if err != nil || len(k) == 0 {
			panic(fmt.Sprintf("webhook: Standard secret %d is not whsec_ and base64", i))
		}
		keys[i] = k
	}
	return withID{id: headerID("Webhook-Id"), Verifier: VerifierFunc(func(h http.Header, body []byte, now time.Time) error {
		id, ts, header := h.Get("Webhook-Id"), h.Get("Webhook-Timestamp"), h.Get("Webhook-Signature")
		if id == "" || ts == "" || header == "" {
			return ErrMissingSignature
		}
		if err := checkTimestamp(ts, now, DefaultTolerance); err != nil {
			return err
		}
		prefix := id + "." + ts + "."
		for _, key := range keys {
			want := sum(key, prefix, body)
			for sig := range strings.FieldsSeq(header) {
				v, b64, ok := strings.Cut(sig, ",")
				if !ok || v != "v1" {
					continue
				}
				got, err := base64.StdEncoding.DecodeString(b64)
				if err == nil && hmac.Equal(got, want) {
					return nil
				}
			}
		}
		return ErrInvalidSignature
	})}
}

func headerID(name string) func(http.Header, []byte) string {
	return func(h http.Header, _ []byte) string { return strings.TrimSpace(h.Get(name)) }
}

func sum(secret []byte, prefix string, body []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(prefix))
	mac.Write(body)
	return mac.Sum(nil)
}

func checkTimestamp(ts string, now time.Time, tolerance time.Duration) error {
	if tolerance <= 0 {
		tolerance = DefaultTolerance
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return ErrInvalidSignature
	}
	if d := now.Sub(time.Unix(sec, 0)); d > tolerance || d < -tolerance {
		return ErrStale
	}
	return nil
}

func secretBytes(scheme string, secrets []string) [][]byte {
	if len(secrets) == 0 {
		panic("webhook: " + scheme + " needs a secret")
	}
	out := make([][]byte, len(secrets))
	for i, s := range secrets {
		if s == "" {
			panic("webhook: " + scheme + " got an empty secret")
		}
		out[i] = []byte(s)
	}
	return out
}
