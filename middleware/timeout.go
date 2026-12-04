package middleware

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/dmitrymomot/go-router"
)

// DefaultTimeout is the deadline that [Timeout] applies.
const DefaultTimeout = 30 * time.Second

// TimeoutConfig configures [TimeoutWithConfig]. Duration is the deadline, and
// zero takes [DefaultTimeout]. Status and Message shape the answer, and they
// default to 503 with its standard text; a Status has to be a 4xx or a 5xx.
// OnTimeout answers the request itself, in place of that error; it runs only
// for a handler that returned an error after the deadline.
//
// CutIO also puts the deadline on the reads and writes of an HTTP/1
// connection, so a client that sends or reads slowly cannot hold the handler
// past it. It is off by default: with it, an answer still being written at
// the deadline is cut, such as a large download, so keep such routes outside
// a Timeout with CutIO. HTTP/2 and later requests only get the context
// deadline, since a deadline there resets the stream.
type TimeoutConfig[C router.Context] struct {
	Skip      func(c C) bool
	OnTimeout func(c C, err error) error
	Message   string
	Duration  time.Duration
	Status    int
	CutIO     bool
}

// Timeout gives the handler a context that ends after [DefaultTimeout] and
// answers 503 when the handler fails after the deadline passed.
//
// A handler that returns nil keeps its answer, even past the deadline: the
// work is done, and a 503 would tell the client to repeat it. Only an error
// returned after the deadline is replaced, since it is most likely the
// cancellation itself.
//
// It cancels the context. With CutIO it also sets the same deadline on the
// reads of the request body and the writes of the answer of an HTTP/1
// request through [http.ResponseController], so a client that sends or reads
// slowly cannot hold the handler past it: the blocked Read or Write fails
// with [os.ErrDeadlineExceeded]. The write deadline is cleared when the
// handler returns, so the error answer and the answers after it on the
// connection are not cut short; the read deadline also bounds what net/http
// reads of an unread body after the handler. A writer that cannot take a
// deadline is left as it is. [serve] sets no ReadTimeout or WriteTimeout of
// its own, so CutIO is the bound of a slow client there.
//
// It does not stop the goroutine. A handler that ignores its context and does
// no I/O runs to the end, and the answer is already out.
//
// A handler that already wrote its header keeps that answer, because there is
// nothing left to replace.
//
// Put it last, inside [Idempotency] and [MinDuration], so an answer that ran
// out of time is never stored and the floor still holds; see Order in the
// package doc.
func Timeout[C router.Context](next router.HandlerFunc[C]) router.HandlerFunc[C] {
	return TimeoutWithConfig(TimeoutConfig[C]{})(next)
}

// TimeoutWithConfig is [Timeout] with a configuration.
//
// TimeoutWithConfig panics on a negative Duration, and on a Status that is
// neither zero nor a 4xx or a 5xx.
func TimeoutWithConfig[C router.Context](cfg TimeoutConfig[C]) router.Middleware[C] {
	if cfg.Duration < 0 {
		panic("middleware: TimeoutWithConfig needs a Duration of zero or more")
	}
	if cfg.Status != 0 && (cfg.Status < 400 || cfg.Status > 599) {
		panic(fmt.Sprintf("middleware: TimeoutWithConfig got the Status %d; take a 4xx or a 5xx, "+
			"or zero for 503", cfg.Status))
	}
	cfg.Duration = cmp.Or(cfg.Duration, DefaultTimeout)
	cfg.Status = cmp.Or(cfg.Status, http.StatusServiceUnavailable)
	if cfg.Message == "" {
		cfg.Message = http.StatusText(cfg.Status)
	}

	return func(next router.HandlerFunc[C]) router.HandlerFunc[C] {
		return func(c C) error {
			if skipped(cfg.Skip, c) {
				return next(c)
			}

			req := c.Request()
			deadline := time.Now().Add(cfg.Duration)
			ctx, cancel := context.WithDeadline(req.Context(), deadline)
			defer cancel()
			cutIO := cfg.CutIO && req.ProtoMajor == 1
			if cutIO {
				defer setIODeadline(c.Response(), deadline)()
			}

			c.SetContext(ctx)
			timed := c.Request()
			// restore is the context the request gets back: its own, unless a
			// connection deadline of ours failed the handler, see below.
			restore := req.Context()
			defer func() {
				if c.Request() != timed {
					c.SetContext(restore)
					return
				}
				if restore != req.Context() {
					c.SetRequest(req.WithContext(restore))
					return
				}
				c.SetRequest(req)
			}()

			err := next(c)

			// net/http cancels the context of the request when a read of the
			// connection fails, and the failure of our own read deadline
			// counts: the read of the body by the handler, or the background
			// read net/http starts once the body is done. The client may well
			// be there, so after our deadline the router must not take it for
			// gone and skip the answer; if it did leave, the write fails.
			pastDeadline := cutIO && !time.Now().Before(deadline)
			if pastDeadline && req.Context().Err() != nil {
				restore = context.WithoutCancel(req.Context())
			}
			ioTimeout := err != nil && pastDeadline &&
				(errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.Canceled))

			if err != nil && (ioTimeout || errors.Is(ctx.Err(), context.DeadlineExceeded)) && !c.Response().Committed {
				cause := errors.Join(err, context.DeadlineExceeded)
				if cfg.OnTimeout != nil {
					return cfg.OnTimeout(c, cause)
				}
				return router.NewHTTPError(cfg.Status, cfg.Message).WithError(cause)
			}
			return err
		}
	}
}

// setIODeadline sets deadline on the reads and the writes of the connection
// under w, and returns the func that clears the write deadline. A writer that
// cannot take a deadline, or a hijacked one, is left alone.
//
// The read deadline stays: net/http reads what is left of an unread body after
// the handler, and the deadline bounds that too; it then sets the read
// deadline of the next request itself. It sets no write deadline without a
// WriteTimeout, so one left in place would fail the error answer and every
// later answer on the connection.
func setIODeadline(w http.ResponseWriter, deadline time.Time) (clear func()) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(deadline)
	if rc.SetWriteDeadline(deadline) != nil {
		return func() {}
	}
	return func() { _ = rc.SetWriteDeadline(time.Time{}) }
}
