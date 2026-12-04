package middleware_test

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/middleware"
)

// These tests run a real server, because a deadline lives on the connection
// and a recorder has none. Each one bounds the wait for the handler, so a
// regression fails rather than hangs.

const socketTimeout = 100 * time.Millisecond

// slowServer serves h under Timeout and reports the error of each handler.
func slowServer(t *testing.T, cfg middleware.TimeoutConfig[*appContext], h router.HandlerFunc[*appContext]) (*httptest.Server, <-chan error) {
	t.Helper()
	done := make(chan error, 1)
	r := newRouter()
	r.Use(middleware.TimeoutWithConfig(cfg))
	r.POST("/", func(c *appContext) error {
		err := h(c)
		done <- err
		return err
	})
	r.GET("/", func(c *appContext) error {
		err := h(c)
		done <- err
		return err
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, done
}

func waitHandler(t *testing.T, done <-chan error, within time.Duration) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(within):
		t.Fatalf("the handler is still blocked %v after a %v timeout", within, socketTimeout)
		return nil
	}
}

// A client that sends its headers and then the body a byte at a time, or not
// at all, cannot hold the handler past the deadline.
func TestTimeoutUnblocksASlowBody(t *testing.T) {
	srv, done := slowServer(t, middleware.TimeoutConfig[*appContext]{Duration: socketTimeout, CutIO: true},
		func(c *appContext) error {
			_, err := io.ReadAll(c.Request().Body)
			return err
		})

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nab"); err != nil {
		t.Fatal(err)
	}

	err = waitHandler(t, done, 2*time.Second)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the read failed with %v, want os.ErrDeadlineExceeded", err)
	}
	// The error answer still goes out, after the deadline was cleared.
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read the answer: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", res.StatusCode)
	}
}

// A client that stops reading cannot hold the handler in a Write past the
// deadline.
func TestTimeoutUnblocksASlowReader(t *testing.T) {
	chunk := []byte(strings.Repeat("x", 64<<10))
	srv, done := slowServer(t, middleware.TimeoutConfig[*appContext]{Duration: socketTimeout, CutIO: true},
		func(c *appContext) error {
			c.Response().WriteHeader(http.StatusOK)
			for range 4096 { // 256 MiB, far more than the socket buffers hold
				if _, err := c.Response().Write(chunk); err != nil {
					return err
				}
			}
			return nil
		})

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	// Never read.

	err = waitHandler(t, done, 5*time.Second)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the write failed with %v, want os.ErrDeadlineExceeded", err)
	}
}

// A request that finishes in time leaves no deadline on the connection, so a
// second request on it, after the first deadline passed, still works.
func TestTimeoutClearsTheDeadlineForTheNextRequest(t *testing.T) {
	srv, done := slowServer(t, middleware.TimeoutConfig[*appContext]{Duration: socketTimeout, CutIO: true},
		func(c *appContext) error { return c.String(http.StatusOK, "ok") })

	client := srv.Client()
	for i := range 2 {
		res, err := client.Get(srv.URL)
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("request %d: status = %d, want 200", i, res.StatusCode)
		}
		<-done
		time.Sleep(2 * socketTimeout)
	}
}

// Without CutIO the connection keeps no deadline, as before v0.12.
func TestTimeoutWithoutCutIOLeavesTheBodyAlone(t *testing.T) {
	srv, done := slowServer(t, middleware.TimeoutConfig[*appContext]{Duration: socketTimeout},
		func(c *appContext) error {
			_, err := io.ReadAll(c.Request().Body)
			return err
		})

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\n\r\nab"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * socketTimeout)
	if _, err := io.WriteString(conn, "cd"); err != nil {
		t.Fatal(err)
	}
	if err := waitHandler(t, done, 2*time.Second); err != nil {
		t.Errorf("the read failed with %v, want the whole body", err)
	}
}

// A handler that outlives the deadline and returns the cancellation gets the
// timeout answer, although the read deadline of CutIO fired the background
// read of net/http and canceled the request context meanwhile.
func TestTimeoutCutIOLateErrorIsA503(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		srv, done := slowServer(t, middleware.TimeoutConfig[*appContext]{Duration: socketTimeout, CutIO: true},
			func(c *appContext) error {
				time.Sleep(3 * socketTimeout)
				return c.Err()
			})
		client := srv.Client()
		if h2 {
			srv = h2Server(t, srv)
			client = srv.Client()
		}
		res, err := client.Get(srv.URL)
		if err != nil {
			t.Fatalf("h2=%v: %v", h2, err)
		}
		_ = res.Body.Close()
		<-done
		if res.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("h2=%v: status = %d, want 503", h2, res.StatusCode)
		}
	}
}

// A handler that answers late keeps its answer on HTTP/2: CutIO puts no
// deadline on a stream, which would reset it.
func TestTimeoutCutIOLeavesHTTP2Alone(t *testing.T) {
	srv, done := slowServer(t, middleware.TimeoutConfig[*appContext]{Duration: socketTimeout, CutIO: true},
		func(c *appContext) error {
			time.Sleep(2 * socketTimeout)
			return c.String(http.StatusOK, "late")
		})
	srv = h2Server(t, srv)
	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	<-done
	if res.ProtoMajor != 2 || res.StatusCode != http.StatusOK || string(body) != "late" {
		t.Errorf("HTTP/%d %d %q, want HTTP/2 200 late", res.ProtoMajor, res.StatusCode, body)
	}
}

// h2Server serves the handler of srv over TLS with HTTP/2 instead.
func h2Server(t *testing.T, srv *httptest.Server) *httptest.Server {
	t.Helper()
	h := srv.Config.Handler
	srv.Close()
	s := httptest.NewUnstartedServer(h)
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}
