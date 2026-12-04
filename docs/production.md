# Production checklist

Most of what goes wrong in a deployment of go-router fails silently: the scheme reads `http`, a cookie loses `Secure`, every client shares one rate-limit bucket. Go through this list for each new service.

## 1. The proxy in front

- [ ] **RealIP trusts your proxy.** `middleware.RealIP` trusts only the loopback by default. Behind a load balancer on a private address, set `Trust: middleware.NewTrustSet()` (private, link-local and loopback ranges), or a set that names the balancer. Since v0.12, RealIP logs one WARN (`dropped the forwarding headers of an untrusted peer on a private network`) when it sees the usual misconfiguration.
- [ ] **RealIP reads the right header.** `RealIPConfig.Headers` is empty by default, so no address header is read. Name the one your proxy writes: `X-Forwarded-For`, `X-Real-Ip`, `Forwarded`, or an edge header such as `CF-Connecting-IP` with `TrustCloudflare()`.
- [ ] **The scheme is right.** Check that `c.Scheme()` reports `https` in production (log it once, or look at the cookie names below). An HTTPS-only service can pin it with `middleware.AssumeHTTPS`, so cookies and HSTS no longer depend on the proxy headers.
- [ ] **Plain HTTP is redirected**, by the proxy or by `middleware.RedirectHTTPS` (skip the health check path).

Without these, `RateLimit` and `Idempotency` key every client as the balancer, the session cookie is `session` without `Secure` instead of `__Host-session`, CSRF refuses same-site requests, and `Secure` sends no HSTS.

## 2. Cookies

- [ ] Over HTTPS the session cookie is `__Host-session` and the CSRF cookie `__Host-csrf`, both `Secure`. If you see `session` or `_csrf`, the scheme is wrong (see 1).
- [ ] Moving from a custom cookie name to the `__Host-` default: set `session.Config.LegacyCookie` for one session lifetime, then remove it.
- [ ] Rolling sessions re-issue the cookie: use `session.Config.Roll` or `Sessions.Renew` when your `Touch` moves `expires_at`.
- [ ] Keys of `cookie.Codec` come from the environment, never from the repository, and you rotate them by adding the new key first.

## 3. Limits

- [ ] **Body size.** `Router.MaxBodyBytes` sets the default (4 MiB); raise it on an upload route with `middleware.BodyLimit`. Since v0.12 the innermost `BodyLimit` wins, so a global `r.Use(BodyLimit(...))` plus a bigger one on the route works too.
- [ ] **Timeouts.** `serve` sets `ReadHeaderTimeout` and `IdleTimeout`, and no `ReadTimeout` or `WriteTimeout`, so streams are not cut. Bound every other route with `middleware.Timeout`, and set its `CutIO` (new in v0.12) so a slow client cannot hold a handler in a read of the body or a write of the answer; keep SSE, WebSocket and large downloads outside a Timeout with `CutIO`.
- [ ] **Concurrency.** `middleware.Throttle` or `LoadShed` in front of expensive routes.
- [ ] **Rate limits** per client (`RateLimit`), and per account on login and password reset. With more than one instance, the memory store counts per instance: use a shared store.

## 4. Shutdown

- [ ] `serve.Run` with a context canceled on SIGTERM.
- [ ] `DrainDelay` at least as long as your balancer takes to stop sending traffic after the readiness probe fails (`health` turns 503 at the start of the stop).
- [ ] `ShutdownTimeout` below the grace period of your orchestrator.
- [ ] Background workers in `serve.Config.Background`, so they stop after the drain. A panic in one now stops the server cleanly instead of crashing it.

## 5. Errors and logs

- [ ] One error handler per API surface (`JSONErrorHandler` or `ProblemErrorHandler`), with `exposeCause` off in production.
- [ ] `RequestID` before `Logger`, so the access line, the lines handlers write through `c.Logger()` and the router's `request failed` line share `request_id`.
- [ ] Domain errors implement `StatusCoder` instead of being mapped in the error handler.
- [ ] Alert on `level=ERROR msg="router: request failed"`: since v0.12 an error that wraps `context.Canceled` on a live request is a 500 there, not a silent empty 200.

## 6. Headers

- [ ] `middleware.Secure` with HSTS (sent over https only) and a CSP; `CSPNonce` for inline scripts.
- [ ] `CSRF` on every browser form route, or `CrossOrigin` for a token-less app.
- [ ] `CORS` only on API routes, with explicit origins.
