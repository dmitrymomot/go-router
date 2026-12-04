# Changelog

All notable changes to this module are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Before v1, a minor release may break the API; each break is listed below with the way to migrate.

## [Unreleased]

## [0.12.0] - 2026-12-04

### Added

- **Package `openapi`** (experimental): an OpenAPI 3.1 document from `Routes()`, the `openapi.Operation` each route carries as `Meta`, and its request and response types, read as `Bind` reads them (`param`, `query`, `header`, `cookie`, `form`, JSON). Path classes become schemas (`{id:int}` an integer, `{id:uuid}` a uuid), structs become shared components, and `openapi.Handler` serves the document. Generic types get valid component names (`Page_Item`), self-encoding types (uuids, `netip.Addr`, `json.RawMessage`) the schema of what they encode to, and `Options.Host` picks the routes of one host. It needs no dependency, so it lives in the module.
- **Package `hub`**: a pub/sub hub in the process for `sse` and `ws` (rooms, broadcast), with a buffer per subscriber and a slow-consumer `Policy`: `DropNewest` (default), `DropOldest` or `Disconnect`. `Subscription.C` feeds `sse.Serve` directly.
- **`RequestIDConfig.TraceParent`** reads a W3C `traceparent` header and puts its trace id on the logger as `trace_id`, beside a `request_id` that stays unique per request; `TraceIDAsRequestID` (off by default) uses the trace id as the request id when the client sent none. `middleware.ParseTraceParent` reads the header.
- **Package `signedurl`**: links that expire and cannot be changed, for downloads, email confirmation and unsubscribe. `Signer.Sign` covers the HTTP method (GET, which HEAD also opens; `SignMethod` for another, `AnyMethod` to leave it out), the escaped path and the query, and the host with `BindHost`, which a multi-tenant app on subdomains must set; `Signer.Verify` reports `ErrInvalid` or `ErrExpired`, and `signedurl.Require` answers 403. HMAC-SHA256 through `cookie.Codec`, with the same key rotation.
- **Package `webhook`**: `webhook.Verify` checks the signature of an incoming webhook over the raw body before the handler, and puts the body back for `Bind`. Presets `Stripe`, `GitHub` and `Standard` (Standard Webhooks: Svix, Clerk, Resend, ...), and `HMAC` for any other scheme; timestamps are checked against a 5-minute tolerance; several secrets allow a rotation. It does not deduplicate: it records the event id (`X-GitHub-Delivery`, the Stripe event `id`, `webhook-id`, or `HMAC.IDHeader`), which `webhook.EventID` reports and `webhook.EventIDSource` feeds to `middleware.Idempotency`, so a retry of an event runs once; a replay too where the id is signed (Stripe, Standard), but not for GitHub or `HMAC.IDHeader`, whose id header is unsigned.
- **`middleware.CacheControl`**: public or private, `max-age`, `s-maxage`, `stale-while-revalidate`, `stale-if-error`, `immutable` and the rest, set before the handler, which can override it. Error answers go out without it.
- **Package `upload`**: `upload.Open` and `OpenAll` check each file of a multipart form against a size cap and a list of types sniffed from the content (`image/*` wildcards), and answer 413 or 415 naming the field.
- **`Base.SetLogger(l)`** sets the logger of the request, and **`Base.AddLogAttrs(attrs...)`** adds attributes to it, built only when something logs, which `Base.Logger()` reports and the router logs a failure of the request with. **`middleware.RequestID` puts `request_id` on it**, so the lines a handler writes through `c.Logger()` and the router's `request failed` line correlate with the access line; `RequestIDConfig.DisableLogger` turns that off.
- **`middleware.RateLimitQuotaStore`**, a store that can charge more than one unit and report the quota (`AllowN`, `RateLimitQuota`); the memory store implements it. With it, **`RateLimitConfig.Cost`** weighs an expensive route and **`RateLimitConfig.Headers`** sends the IETF draft `RateLimit` and `RateLimit-Policy` headers (named by `Policy`).
- **`middleware.HeaderIdempotentReplayed`**: a replayed answer of `Idempotency` carries `Idempotent-Replayed: true`.
- **The `cookie` bind tag** and **`Base.BindCookie[T]()`**: `Bind` fills a field tagged `cookie:"name"` from the cookies of the request, with the split option and `default`, and a JSON body cannot set such a field.
- **`session.Sessions.Renew(c, expires)`** sets the cookie of the session of the request again with the same secret and a new lifetime, so a rolling session keeps its cookie as long as its row. `Renew` reports the new `session.ErrNoSession` for a request with no session.
- **`session.Config.Roll`**, the rolling counterpart of `Touch`: it reports the new end of the row when it moved it, and the middleware re-sets the cookie until then. `Touch` could move the row forward, but the cookie kept the `Max-Age` of `Start`, so the browser dropped a session the database still held.
- **`session.Config.LegacyCookie`**, a temporary aid to move sessions from an old cookie name (such as `session`) to the current one (such as `__Host-session`): read only when the current cookie is absent, it is moved to the current name and cleared. Remove it once the longest session has expired.
- **`router.AssumeHTTPS(ctx)` and `middleware.AssumeHTTPS`** make `SchemeOf` report https whatever the connection and headers say, for an application that only serves HTTPS behind a proxy that ends TLS. The Secure flag and `__Host-` prefix of the session and CSRF cookies, and HSTS, then no longer hinge on the RealIP trust configuration.
- **`middleware.RedirectHTTPS`** sends a plain-HTTP request to the same URL over https (308 by default), with `Skip` for health checks and an optional `Host`.
- **RealIP warns once** when a peer on a private, link-local or shared address that it does not trust sends forwarding headers: most often a load balancer missing from `Trust`, which silently makes the scheme http and keys `RateLimit` and `Idempotency` on the balancer.
- **Contrib modules** under `contrib/`, each its own Go module so the router keeps no dependencies: `contrib/redisstore` (a Redis `RateLimitQuotaStore` and `IdempotencyStore` that several instances share, with atomic Lua scripts and the Redis clock, a short claim lock (`LockTTL`) so a crash frees a key in minutes, and `FailOpen` for when Redis is down), `contrib/prometheus` (a request counter, duration and size histograms by method, route pattern and status, through `Router.Observe`), and `contrib/otel` (a server-span middleware that continues the caller's trace and puts `trace_id` on the logger, plus an `Observer` for the HTTP semantic-convention metrics). They are tagged on their own (`contrib/redisstore/v0.12.0`, ...) and require router v0.12.0.

### Documentation

- **`SECURITY.md`**: how to report a vulnerability privately.
- **`docs/`**: a production checklist, a guide to running behind a proxy or a CDN, the session + user + CSRF stack, and a stability proposal for v1. The README links them.
- **CI** compares the compiled-in Cloudflare and Fastly ranges with the published lists every week (`.github/workflows/trust-ranges.yml`).

### Fixed

- **An error that is `context.Canceled` on a live request is a 500, not an empty 200.** Since v0.10, the router took any error that wraps `context.Canceled` for a client that went away and skipped the error handler, so a handler that failed on a context the server canceled (an errgroup sibling, a `singleflight` caller, a pool that closed at shutdown, a query on a job context) answered `200` with no body and logged at debug as 499. Only the context of the request now says the client left. On a live request such an error reaches the error handler as `ErrInternalServerError` wrapping it, and is logged at error. An `HTTPError` or a `StatusCoder` in the error keeps its status. `Render`, `RenderStream` and `sse.Writer.SendComponent` make a canceled failure of a live request a 500 too.

- **A panic in a `serve.Config.Background` job no longer kills the process.** `Run` recovers it into a `*serve.JobPanicError` (with the job name, the value and the stack, logged at error as `serve: job panicked`), and the job fails as if it returned that error: the server stops and drains the requests in flight.
- **`middleware.Timeout` can bound a slow client.** It only cancels the context, so a handler blocked in a read of the body or a write of the answer stays there for as long as the client wishes, holding a goroutine and a `Throttle` slot, and `serve` sets no `ReadTimeout` or `WriteTimeout`. The new `TimeoutConfig.CutIO` also sets the deadline on an HTTP/1 connection through `http.ResponseController`, so the blocked `Read` or `Write` fails with `os.ErrDeadlineExceeded` and the request is answered with the timeout status. It is off by default, because it also cuts an answer still being written at the deadline, such as a large download; HTTP/2 requests keep the context deadline only, since a deadline there resets the stream.

- **An outer `BodyLimit` can be raised by an inner one.** `r.Use(BodyLimit(1<<20))` plus a bigger `BodyLimit` on an upload route always answered 413, because the outer one refused a long `Content-Length` before the inner one ran and its cap stayed on the body. The innermost `BodyLimit` now decides: its cap replaces the outer ones, and the `Content-Length` check runs once every middleware of the route ran, still before the handler. A cap the handler sets itself with `SetBodyLimit` stacks as before.
- **A `CSRFConfig.CookieMaxAge` under a second** rounds up to one second; it truncated to 0, which made a cookie of the browser session.

### Changed

- **Behavior: `CSRFTokenFrom` refreshes the CSRF cookie** the request carried, with the same token, so the cookie of a user who keeps loading forms no longer lapses `CookieMaxAge` after it was issued. A page that renders the token now carries a `Set-Cookie`.
- **Behavior: of nested `BodyLimit`s the inner one wins** (see Fixed). A route that relied on an outer `BodyLimit` to cap a bigger inner one gets the inner cap.
- **`router.ClientGone(r, err)` reads only the context of `r`**; `err` is kept for compatibility and ignored. `middleware.Logger` therefore logs a canceled error of a live client at `ServerErrorLevel` with its real status, not at `CanceledLevel` as 499. `StatusOf` still reports 499 for a bare `context.Canceled`.

## [0.11.0] - 2026-11-24

### Added

- **`serve` logs each stage of a stop** to `Config.Logger`, or to `slog.Default()`: `serve: stopping` (with the drain delay), `serve: draining`, `serve: drained` (with the time it took), `serve: stopping jobs`, `serve: job stopped` for each job, and `serve: jobs stopped`. While jobs are left, `serve: waiting for jobs` names them every `serve.JobWaitReport` (2 s). A drain that fails and jobs that miss the timeout log at warn. Every line carries `server`.
- **`serve.Config.Name`** labels the server in those lines; an empty `Name` takes the address.

### Changed

- **Breaking: `serve.Config.Background` is `[]serve.Job`**, so a slow job has a name in the logs and in the timeout error, which now lists the jobs left (`serve: the background jobs did not stop in 20s: relay`). Migrate `Background: []func(context.Context) error{work}` to `Background: []serve.Job{{Name: "work", Run: work}}`. A job with no `Run` is an error, as a nil function was.

## [0.10.0] - 2026-11-11

### Added

- **`router.ClientGone(r, err)`** reports whether a failure is a client that went away: `err` is `context.Canceled`, or the context of the request is canceled. A deadline does not count.
- **`middleware.LoggerConfig.CanceledLevel`**, the level of a request whose client went away. It defaults to debug.

### Fixed

- **A client that leaves during a render is no longer a 500** ([#43](https://github.com/dmitrymomot/go-router/issues/43)). `Render`, `RenderStream` and `sse.Writer.SendComponent` keep a failure of a canceled request out of `ErrInternalServerError` and make it `context.Canceled`, even when the component lost the cause, so `StatusOf` reports 499. The router skips the error handler for any request whose context is canceled, not only for an error that is `context.Canceled`, so a handler that renders no longer fails on the dead request and logs ERROR. The router logs such a failure at debug with status 499, and `middleware.Logger` logs it at `CanceledLevel` with status 499 in place of `ServerErrorLevel`. A handler that answered in full and returned nil keeps its status.

### Changed

- **The error handler no longer answers a request whose context is canceled**, a bare `HTTPError` such as the 429 of `Throttle` included. Nothing is written to a client that went away.
- **CI** builds with Go 1.27.4, which carries 12 security fixes to the standard library and the toolchain. The `go` directive stays at 1.27.0.
- **Benchmarks** compare against chi v5.5.0 and echo v5.4.4.

## [0.9.0] - 2026-11-11

### Added

- **Package `ws`**, the server side of WebSocket (RFC 6455) with the standard library alone. `ws.Accept(c, opts...)` answers the handshake and returns a `*ws.Conn`, or a `router.HTTPError` the error handler answers: 405, 426 for a request that asks no upgrade or another version than 13, 400 for a bad `Sec-WebSocket-Key`, 403 for a foreign `Origin`. Only the host of the request may open a connection from a browser, unless `ws.Origins(...)` lists more origins, with `path.Match` wildcards or `"*"`. `ws.Subprotocols(...)` picks the first subprotocol of the server that the client offers. `Conn.Read(ctx)` reports whole messages, with fragments joined, pings answered while a message arrives, text checked for UTF-8 and every frame rule enforced with the close code it calls for: 1002, 1007, or 1009 past `ws.ReadLimit` (32 KiB by default). `Conn.Write` and `Conn.WriteJSON` are safe from many goroutines and bounded by `ws.WriteTimeout`. `ws.ReadTimeout` drops a connection on which no frame arrives in time, and `ws.Heartbeat(d)` one that answers no ping. `Conn.Close(code, reason)` runs the close handshake; a client's close reaches `Read` as a `*ws.CloseError`. When the drain of `serve.Run` starts, every open connection gets a close frame with 1012 (service restart), and a handler that returns with its connection open closes it with 1001. There is no permessage-deflate. The package passes the Autobahn test suite (cases 1 to 10; 12 and 13 cover compression), which `ws/autobahn_test.go` describes how to run.
- **The `wschat` example**, the chat room of `_examples/chat` over WebSocket: a static page under a strict CSP, JSON both ways, a heartbeat, and a reconnect when the drain closes the socket with 1012.

### Changed

- **CI** builds with Go 1.27.3, which fixes GO-2026-6809 in `crypto/x509`. On 1.27.2, govulncheck failed through `middleware/decompress.go`.

## [0.8.1] - 2026-10-20

### Fixed

- **`router.Version`** reads `0.8.1`. It had said `0.3.0` since that release, v0.8.0 included.

### Changed

- **CI** skips its jobs on a pull request that changes no Go code, `go.mod`, `go.sum`, workflow, `justfile` or golangci config. The skipped jobs count as passing, so such a pull request still merges.

## [0.8.0] - 2026-10-20

### Added

- **`user.Require(signedIn, cfg)`**, the refusal of `Users.Require` for an application that keeps its user elsewhere, such as on a field of its context type: a login redirect with `next`, or a 401 with a challenge. `Users.Require` now calls it.
- **`user.Next(c, cfg)`** reads the `NextParam` of the login page from the query, and reports it only when `router.IsLocalURL` accepts it. Its doc shows how an OAuth login keeps the value in its state cookie.
- **`middleware.ErrKeyMissing` and `middleware.ErrKeyInvalid`**, the causes the 401 of `KeyAuth` now wraps, so `OnReject` answers each failure its own way with `errors.Is`. The response is the same as before.
- **`SecureConfig.CSPNonceContext`**, a function that gets the nonce of `CSPWithNonce` once per request and returns the request context the handler sees. Pass `templ.WithNonce` and `templ.GetNonce` reads the nonce, with no bridge middleware and no dependency of the router on templ. It panics without `CSPWithNonce`.
- **`pagination.CheckLimit(field, n, max)`**, the size check of `Page` and `Cursor`, for a request struct with query keys of its own. A `max` above `MaxPerPage` reads as `MaxPerPage`, as `Limit` does.

### Changed

- **The docs of `session.Config.Find`** now state that its `ctx` is always the handler context, so `ctx.(C)` never fails, and that `Find` may call `Start` to put another session in place of the one the cookie names, such as the admin session after an impersonation ends.

## [0.7.0] - 2026-10-20

### Added

- **Package `user`**. `user.New(load)` takes the one function that knows who the user is, `func(c C) (T, error)`, which reads the session, an API key or any field of the application context and returns your own user type, or `user.ErrUnknown` for a visitor. The `*user.Users[C, T]` it returns binds both types once: `Middleware()` puts the user on the request context and lets a visitor pass, `From(ctx)` reads it in a handler, a component or any derived context (the package function `user.From[T]` does the same where the value is out of reach), and `Require(RequireConfig{...})` refuses a visitor. Require answers 401 with `WWW-Authenticate: Bearer`, or the `Challenge` you set; with a `LoginURL` it sends a client that prefers HTML there with a 303 and the path of a GET in `next`, the prefix of a mount included, for `c.LocalRedirect` after the login; a `LoginURL` on another host, such as the apex of a multi-tenant app, gets the absolute URL of the request in `next`, whose host the login checks before it redirects; and still answers a client that prefers JSON with a 401. The package does not check membership in a tenant. `user.NewContext` puts a user on the context of a job.
- **Package `session`**, for the session of a signed-in user whose row the application keeps. `session.NewToken()` makes a token of 32 random bytes and its SHA-256: the secret goes in the cookie and only the hash in the database. `session.HashToken(secret)` hashes a secret the same way. `session.New[C](session.Config[S]{Find, Touch, Expires, Cookie})` returns a `*session.Sessions[C, S]`. Its `Middleware()` hashes the cookie of each request, asks `Find` for the row, runs the optional `Touch` to record the use, and puts the row on the request context, where `From(ctx)` reads it; a cookie whose row is gone, or whose `Expires` passed, is cleared, and the request passes as a visitor. `Start(c, token, row, expires)` sets the cookie after the application inserts the row and puts the row on the context, and `End(c)` clears the cookie after the application deletes the row; both report `session.ErrCommitted` once the header went out. A session exists only after a sign-in, so there is nothing to rotate and a token planted before it names nothing after it. Deleting the rows of a user signs that user out on every device. The cookie is `__Host-session` over HTTPS, so no other host can set one that stands in front of it, and `session` over HTTP. The state of a visitor, such as a cart, belongs in a signed cookie of package `cookie`.

### Changed

- **The `tenants` example** signs in with packages `tenant`, `session` and `user` in place of a cookie it signed by hand. A sign-in inserts a session row under the hash of a new token and ends the session the browser held, and a sign-out deletes the row, so a copy of the cookie signs nobody in.

## [0.6.0] - 2026-10-18

### Added

- **`serve.Config.Background`**, functions that run beside the server, such as a queue worker. They start once the server listens, with a context that keeps the values of ctx and answers `serve.Draining`. On a stop, the HTTP drain runs first; then Run cancels their context and waits for them within `ShutdownTimeout`. A function that fails while the server runs stops the server, and `Run` reports its error as it stands. `RunAll` stops the functions of each server after the drain of that server.
- **`serve.Stopping`**, a channel that closes when the server begins to stop, right before `OnDrain` and the `DrainDelay`, while the server still answers. Under `RunAll` it closes for every server at once, so the readiness probe of a private server turns 503 the moment the public one begins to stop. `serve.Draining` still closes later, when the drain itself starts.
- **Package `health`**, adapted from `ops/health` of `dmitrymomot/forge`. `health.Mount(r, cfg)` registers a liveness probe at `/livez` and a readiness probe at `/readyz`, and `health.Handler(cfg)` serves both from a private server under `serve.RunAll`. Readiness runs every `health.Check` at once, each under its own timeout (`DefaultTimeout` is 2s), answers 503 when a critical one fails and 200 as "degraded" when only a `NonCritical` one does, and answers 503 as "stopping" once `serve.Stopping` closes, which replaces the drain gate of forge. A check that ignores its context or panics still answers on time. The JSON report leaves out the error of a check unless `ExposeErrors` is set.
- **Package `tenant`**, adapted from `web/tenant` of `dmitrymomot/forge`. `tenant.Middleware[C](lookup)` reads the id from the route parameter `tenant`, as in `{tenant}.example.com`, turns it into your own tenant type through `lookup func(ctx, id) (T, error)`, and puts it on the request context, where `tenant.From[T](ctx)` reads it in a handler, a component or any derived context. `MiddlewareWithConfig` takes sources in order: `FromParam` for a host or path parameter, `FromHost` for a custom domain, `FromHeader`, `FromCookie` and `FromFunc` over the application context, and names the header of each in `Vary`. A Lookup reports `tenant.ErrUnknown` to pass to the next source; a request no source resolves is refused with `router.ErrNotFound` through `OnReject`, unless `Optional` is set. `tenant.NewContext` puts a tenant on the context of a job.
- **Package `pagination`**, adapted from `web/pagination` of `dmitrymomot/forge`. There is no parse function: embed `pagination.Page` (`page` and `per_page`) or `pagination.Cursor` (`after` and `limit`) in the request struct, and `Bind` fills it, with defaults of page 1 and 20 rows. The promoted `Validate` refuses a page below 1, a size outside 1 to `MaxPerPage` (100) and an offset past int32 with a 422 that names the query key. `Limit(max)` and `Offset(max)` report int32 values for SQL that keep in step under the cap of the endpoint and stay in range for any value.
- **Package `useragent`**, ported from `web/useragent` of `dmitrymomot/forge` with its test corpus. `Parse(s)` and `ParseHeaders(h)` report the browser, the operating system, the device and the bot, and `ParseHeaders` takes the real values from the Sec-CH-UA Client Hints that a Chromium browser sends beside its frozen string. `useragent.Of(c)` parses the headers of the request once and keeps the result through `c.Set`, so a middleware and the handler share it. `ParseRequest` of forge gives way to `Of`. A brand list item that does not start with a quoted brand, such as `Brave;v="1"`, is now ignored, where forge named the browser "1".
- **`middleware.LoadShed` and `LoadShedWithConfig`**, adapted from `resilience/loadshed` of `dmitrymomot/forge`. The middleware reads the pressure on the server from the requests in flight against `MaxInFlight`, an average latency against `TargetLatency`, and a `Pressure` gauge of your own, takes the highest, and above `Threshold` (0.8) turns away a growing share of requests at random, up to all but `Floor` (5%) at saturation. A request turned away gets `router.ErrServiceUnavailable` with a Retry-After, through `OnReject`. A gauge that panics or reports NaN counts as idle. The clock and the random source of forge are not part of the API.
- **Edge presets for RealIP**, from `web/clientip` of `dmitrymomot/forge`, as settings of `TrustSet` and `RealIPConfig` rather than a package of their own, so `c.ClientIP()` follows them everywhere. `TrustCloudflare` and `TrustFastly` trust the ranges each CDN published on 2026-10-17, and the constants `HeaderCFConnectingIP`, `HeaderFastlyClientIP`, `HeaderCloudFrontViewerAddress` (whose port RealIP drops, for IPv6 too), `HeaderTrueClientIP` (Akamai), `HeaderXAzureClientIP` (Azure Front Door) and `HeaderXEnvoyExternalAddress` name the header each edge writes. `TrustSharedNet` trusts 100.64.0.0/10, and `RealIPConfig.SkipPrivate` makes `Leftmost` take the first public address. The single-header, trusted-range and hop-count strategies of forge were already `Headers`, `TrustSet` and `Hops`.
- **`middleware.IPFilter` and `IPFilterWithConfig`**, adapted from `web/ipfilter` of `dmitrymomot/forge`. `Allow` and `Deny` take `[]netip.Prefix`, deny wins, and a non-empty `Allow` refuses every other client, including a peer with no IP address. The client is `ClientAddr(c)`, so RealIP and its `TrustSet` decide it. A refusal is `router.ErrForbidden` through `OnReject`. An invalid prefix panics at the call; forge parsed strings and panicked inside `New`.
- **A typed Content-Security-Policy and a nonce for `middleware.Secure`**, from `web/secheaders` of `dmitrymomot/forge`. `SecureConfig.CSP` takes a `*middleware.CSPPolicy`, with the source constants `CSPSelf`, `CSPNone`, `CSPUnsafeInline`, `CSPUnsafeEval`, `CSPStrictDynamic`, `CSPData` and `CSPBlob`, checked and rendered once at the call: a source with a space, a comma or a semicolon, and a keyword without its quotes, panic there. `SecureConfig.CSPWithNonce` mints 16 random bytes for each request, adds them to `script-src` and `style-src`, and `middleware.CSPNonce(ctx)` reads them in a handler or a templ component. The plain `ContentSecurityPolicy` string stays, and setting both panics. The rest of secheaders was already `Secure`.
- **JA4 TLS fingerprints**, from `web/fingerprint/tlsprint` of `dmitrymomot/forge`. `serve.Config.CaptureJA4` wraps the listener of an HTTPS server, reads the ClientHello of each connection before the handshake does, and computes its JA4, which `serve.JA4(ctx)` reads in any context of the request. Behind a CDN that ends TLS, `RealIPConfig.JA4Header` and `JA3Header`, with `HeaderCloudFrontViewerJA4Fingerprint` and `HeaderCFJA3Hash`, take the fingerprint the edge reports when the peer is in the same `TrustSet` that decides `c.ClientIP()`, and `serve.JA3(ctx)` reads the JA3. A test pins the example of the FoxIO spec. The forge `Fingerprinter`, its collectors and `RequestTLS` are not ported.
- **`useragent.AcceptCH` and `AcceptCHWithConfig`**, from the `AcceptCH` of `web/fingerprint` in `dmitrymomot/forge`. The middleware asks the browser for the high-entropy Client Hints that `ParseHeaders` reads, `DefaultClientHints`, through Accept-CH, and adds them to Vary. `AcceptCHConfig.Hints` names others, and `Critical` sends them in Critical-CH too, so the first navigation carries them. The `HeaderSecCHUA…` constants name the hints.

## [0.5.0] - 2026-10-15

### Added

- **Package `i18n`**, ported from the i18n engine of `dmitrymomot/forge`. It ships no messages, no locale list and no plural or format rules: the application loads its catalogs with `i18n.New(defaultLocale, i18n.WithMessages(fsys))`, laid out as `{tag}/{namespace}.json`. It covers lookup with a fallback from tag to base language to the default locale, plurals by CLDR category, declared keys checked at startup, a hook for missing keys, and locale formats for numbers, percents, `i18n.Money` and dates, with a U+00A0 no-break space beside a currency symbol or percent sign where the locale spaces them, as CLDR does. A plural rule and a format resolve by tag, then base language, so `pt-PT` can override `pt`. `New` reports `ErrUnusedRule` for a rule or format wired for a region with no catalog when its base language has a catalog and no entry, such as `WithPlural("uk-UA", ...)` or `WithFormat("uk-UA", ...)` beside a `uk` catalog alone.
- **`i18n.Middleware` and `i18n.MiddlewareWithConfig`** resolve the locale of a request from the sources you list, in order: a route parameter, the context of the application through `FromFunc`, a cookie, the query, a header and `Accept-Language`. They set `Content-Language` and `Vary`, and `i18n.T(c, ...)` then works in a handler and in a component that renders with the handler context. `Bundle.WithLocale` does the same for a job outside a request.
- **`Bundle.Has` and `i18n.RedirectToLocale`** put the locale in the path: `r.ParamClass("locale", bundle.Has)` makes `/{lang:locale}` match only the locales the catalogs define, and a request for `/` goes to the locale of the visitor.
- **Package `i18n/cldr`** holds CLDR 48 plural rules for 69 languages, every official EU language among them, and format specs for 65 locales, one for each language of every EU member state among them. An application wires them with `WithPlural` and `WithFormat`, and nothing applies them by default. Tests check every rule and spec against tables generated from CLDR 48.

## [0.4.0] - 2026-10-14

This release follows a review of every package against chi, echo and the stdlib. It closes a forged-address hole in RealIP, a dotfile leak in `static` and a text/plain path into `BindJSON`, adds problem details, body decoders, richer binding, conditional GETs and nine middleware, and gives every middleware option one name per concept. Most breaks fail to compile or panic at registration. The first eleven change behavior silently, so read them before you bump the version.

### Breaking changes

Ordered by risk, the silent ones first.

1. **RealIP trusts only the loopback by default.** A nil `RealIPConfig.Trust` used to trust the private and link-local ranges too, so a client on the server's private network could forge its address through `X-Forwarded-For`. Behind a load balancer in a private range, the headers are now ignored and every request looks like it comes from the balancer, which also merges every client into one rate-limit and idempotency key. Migrate: set `Trust: middleware.NewTrustSet()`, or a set that names the balancer, or `Hops` for a chain of known length.
2. **A trailing slash no longer reaches a route without one.** With `RedirectTrailingSlash` off, `GET /users/` and `/users//` answered 200 from `/users`, and `GET //` from `/`; they now get 404, or 405 when another route takes the path. A catch-all still takes such a path and its value still leaves the slash out (`Base.TrailingSlash` reports it). With the option on, a path with a dot segment such as `/x/../`, which gets no redirect, is a 404 where it was a 200. Migrate: turn on `RedirectTrailingSlash` for the old leniency with a redirect.
3. **CSRF masks its token and sets its cookie lazily.** `CSRFTokenFrom` returns the token under a fresh random pad on every call, so a page differs on every render and BREACH cannot learn it; the check unmasks it and still takes the bare token the cookie holds. A safe request that never calls `CSRFTokenFrom` gets no `Set-Cookie` and no `Vary: Cookie`. The value under `CSRFTokenKey` is no longer a string. Migrate: read the token only through `CSRFTokenFrom`, and never compare it with the cookie.
4. **The context keys of RequestID and CSRF carry a `middleware.` prefix.** `RequestIDKey` is `"middleware.request_id"` and `CSRFTokenKey` is `"middleware.csrf_token"`, so an application value under `request_id` no longer clobbers them. Code that looked either up by the literal key now finds nothing. Migrate: call `RequestIDFrom` and `CSRFTokenFrom`.
5. **Secure sends `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy`, both `same-origin`.** A site that serves images, scripts or fonts to other origins, or whose OAuth or payment popup talks back through `window.opener`, breaks under the defaults. Migrate: set `CrossOriginResourcePolicy: "cross-origin"` or `CrossOriginOpenerPolicy: "same-origin-allow-popups"`, or set either to `middleware.SecureOmit` to drop it.
6. **`static` refuses dotfiles in every backend and hides precompressed siblings.** `Config.Dotfiles` was ignored for `Config.FS`, so `os.DirFS("site")` served `.env`; a dot segment is now a 404 there too unless `Dotfiles` is set. An FS set serves `name.br` or `name.gz` in place of `name` to a client that accepts the encoding, and a direct request for the sibling of an existing `name` is a 404.
7. **Gzip leaves compressed media alone.** Images, video, audio, fonts, archives, PDF and `application/octet-stream` go out unencoded by default. Migrate: set `GzipConfig.ExcludeContentTypes` to a list of your own; a non-nil list replaces `DefaultGzipExcludeContentTypes`.
8. **BindJSON answers 415 for a Content-Type that is not JSON.** A cross-site form can send `text/plain` without a preflight, so a `BindJSON` that decoded any body let it drive a JSON endpoint that trusts a cookie. A request with no Content-Type is still decoded. `Bind` and `BindJSON` also answer 415 for a JSON type whose charset is not UTF-8. Migrate: send `application/json` or a `+json` type.
9. **Decompress answers 415 for an encoding it cannot expand.** A body in an encoding other than gzip, deflate or identity, or in stacked encodings such as `gzip, gzip`, used to reach the handler still compressed; it is now refused with 415 and `Accept-Encoding: gzip, deflate`. A deflate body is now expanded.
10. **KeyAuth validates only the first key it finds.** It called the Validator for every key the sources yielded, up to eight a request. A request whose first key is wrong is now refused even when a later header value or source holds a good one.
11. **A struct that Bind cannot fill fails every Bind.** A tagged field of a type its source cannot fill (a chan, a func, a map with non-string keys, a slice of structs, a struct in a header or the path), a `,split` option on a field that is not a slice, and a `default` that does not parse as its field make every Bind of that type answer 500 with a cause that names the field, where the field used to be skipped or to fail only when a value arrived. Migrate: fix the field the log names.
12. **`Handle` refuses a method that is not an RFC 9110 token.** `"GET "` used to register a dead route and corrupt `Allow`; it now panics, and so does a standard method in the wrong case such as `"get"`, with a message that suggests the uppercase one.
13. **A pattern or a scope prefix with an empty segment panics.** `"/a//b"` is refused by the route methods, `Route`, `Mount`, `MountHandler` and `ValidatePattern`.
14. **RateLimit takes `OnReject func(c C, err error) error` and sets `Retry-After` before it runs.** `RateLimitConfig.OnDeny(c, id, retryAfter)` is `OnReject`, whose error is the 429 wrapping a `*RateLimitError` that carries the client and its wait (read it with `errors.As`). Migrate: return `err`, or an answer of your own, from the hook.
15. **Every middleware option takes one name per concept.** Byte caps are `MaxBytes`, entry lifetimes are `MaxAge`, rejection hooks are `OnReject func(c C, err error) error`, and switches read as `Disable…`. The table below lists every rename.
16. **`router.Context` gains `ClientIP() string`.** A context that embeds `Base` gets it; one that declares its own `ClientIP` with another signature no longer satisfies `Context`.

#### Renamed

| Old | New |
|---|---|
| `BodyLimitConfig.Limit` | `MaxBytes` |
| `DecompressConfig.MaxDecompressedSize` | `MaxBytes` |
| `IdempotencyConfig.MaxBody`, `DefaultIdempotencyMaxBody` | `MaxBytes`, `DefaultIdempotencyMaxBytes` |
| `IdempotencyMemoryStoreConfig.ExpiresIn`, `DefaultIdempotencyExpiry` | `MaxAge`, `DefaultIdempotencyMaxAge` |
| `RateLimitMemoryStoreConfig.ExpiresIn`, `DefaultRateLimitExpiry` | `MaxAge`, `DefaultRateLimitMaxAge` |
| `KeyAuthConfig.OnError` | `OnReject` |
| `KeyAuthConfig.ContinueOnIgnoredError` | `ContinueOnNilReject` |
| `RateLimitConfig.OnDeny func(c, id, retryAfter)` | `OnReject func(c C, err error) error` |
| `RequestIDConfig.IgnoreInbound` | `DisableInbound` |
| `RealIPConfig.DropProto` | `DisableForwardedProto` |
| `RequestIDKey` value `"request_id"` | `"middleware.request_id"` |
| `CSRFTokenKey` value `"csrf_token"` | `"middleware.csrf_token"` |

### Added

Router:

- `ProblemErrorHandler` and `Problem`, an RFC 9457 problem details answer as `application/problem+json`: field errors under `errors`, other Details under `details`, and the cause only when exposed. Also `MIMEApplicationProblemJSON` and `HeaderLastModified`.
- `ResetForError(h)`, which a custom error handler calls first to drop the cache, length, encoding and file-name headers of the handler that failed.
- `Router.Decoder(mediaType, d)` and `BodyDecoder`, so `Bind` accepts a body type such as XML; JSON, the form types and multipart stay built in.
- Binding: `,split` for a comma list and a `default:"…"` tag in the path, the query, the headers and a form, and, in the query and a form, dotted keys for a nested struct and bracket keys for a `map[string]V`.
- `Base.LocalRedirect` and `IsLocalURL`, a redirect that refuses a target off the site with a 400.
- `Base.CheckETag`, `ETagOf` and `ETagMatch`, a quote-aware weak `If-None-Match` comparison that answers 304 to a GET or HEAD. The `ETag` middleware uses the same matcher.
- `Base.TrailingSlash`, which tells a catch-all whether the path ended with a slash.
- `Base.ClientIP`, the host of `RemoteAddr`, without allocating; `middleware.ClientIP` delegates to it.

middleware:

- `ETag` and `ETagWithConfig`, conditional GET for dynamic answers up to 1 MiB. A HEAD passes through with the handler's own headers.
- `NoCache` and `NoCacheWithConfig`.
- `Throttle` and `ThrottleWithConfig`, a concurrency cap with a backlog, 429 or 503, and `Retry-After`.
- `Heartbeat(path)`, a probe that answers before the log and the limits, on a path with no route.
- `StripSlashes` and `MethodOverride`, which wrap the router as an `http.Handler`. `MethodOverride` reads `_method` from the first 64 KiB of a URL-encoded body and puts the body back, so the router's body limits still apply.
- `Deprecation`, the RFC 9745 `Deprecation`, RFC 8594 `Sunset` and `Link rel=deprecation` headers.
- `AllowContentType`, 415 for a body type outside a list.
- `CrossOrigin` and `CrossOriginWithConfig`, a token-less guard on `http.CrossOriginProtection`.
- `RealIPConfig.Hops`, the client a known number of proxies from the right. The peer must still be in `Trust`, which is `NewTrustSet()` when nil, and the first named header that is present decides: a chain shorter than `Hops` is untrusted.
- `GzipConfig.ExcludeContentTypes` and `DefaultGzipExcludeContentTypes`, and deflate negotiated by q-value. There is no zstd or brotli, since Go 1.27 has no stdlib encoder for either.
- `SecureConfig.CrossOriginOpenerPolicy`, `CrossOriginEmbedderPolicy`, `CrossOriginResourcePolicy` and `PermissionsPolicy`.
- `CORSConfig.AllowPrivateNetwork`.
- `RateLimitError{Client, RetryAfter}`.
- Package `middleware/profiler`, whose `Handler()` serves pprof and expvar under `MountHandler`.

Other packages:

- `cookie.NewEncryptedCodec(key, previous...)` and `cookie.KeyLen`: AES-256-GCM cookies that bind the name and expiry, rotate keys, and carry flashes.
- `static` serves the precompressed `.br` or `.gz` sibling of a file in an FS set, br first, with `Vary` and an ETag that names the encoding.
- `serve.Draining(ctx)`, a channel that closes when the drain starts, for a long-lived handler to end on, and `serve.DefaultIdleTimeout`. `Run` cancels no request context, so an ordinary request in flight finishes with a live context.
- `sse.WriteTimeout`, `sse.DefaultWriteTimeout` (30 s), `sse.ErrClosed` and `Writer.Close`.
- routertest: `Expect.JSON` and `Expect.JSONPath`, which compare JSON by value and list every path that differs, `Event.Retry`, and `ReadEvents(tb, srv, target, n)` for the first events of a stream that never ends.

### Changed

- `Blob`, `String`, `HTML`, `JSON`, `Stream`, `NoContent`, `Attachment`, `Inline`, `Render` and `RenderStream` return `ErrInternalServerError` for a status outside 100 to 999, where net/http panicked.
- The message of a field that does not parse is a fixed phrase such as `is not a valid integer`, in every Bind method and in `QueryAs`, `FormAs` and `QueryAllAs`; the parse error stays in the cause.
- A conflict or duplicate panic names the existing route and the file and line of both registrations.
- Idempotency keys a client by its network by default, an IPv6 /64 with NAT64 unwrapped, as RateLimit does.
- The rate-limit memory store caps each shard at an even share of `MaxEntries`, so a shard can fill before the store does.
- `serve` defaults `IdleTimeout` to 120 s, and a negative value means none. Request contexts carry the values of the `Run` context.
- An `sse.Writer` is safe for concurrent use, `sse.Open` honours `Heartbeat` and `Close`, and each write gets its own deadline instead of the stream clearing it.
- `sse.Serve` ends with its `Close` event when the drain of `serve.Run` starts, and the heartbeat of `sse.Open` stops on it.
- Accept and Accept-Encoding q values follow one strict RFC 9110 rule in content negotiation, `Gzip` and `static`: a malformed or out-of-range q, or one with more than three decimals, refuses its entry.
- The `middleware` Order list places the new middleware, and the docs of `SchemeOf`, `RealIP`, `Secure` and `CSRF` say that the scheme is only as trusted as RealIP makes it.
- The package overview of `router` moved to `doc.go` and covers routing, errors, binding, responses, middleware, testing and serving. The README maps the common calls of chi and echo.
- `_examples/chat` no longer closes the room from `OnDrain`, since `sse.Serve` now ends its streams when the drain starts.

### Fixed

- A client on the server's private network could forge its address through RealIP's default trust.
- The heartbeat of `sse.Open` stops when the handler returns without `Writer.Close`, so it no longer writes while the router answers an error or resets a pooled context.
- `static` served dotfiles such as `.env` from `os.DirFS` through `Config.FS`.
- An error answer kept the `Cache-Control`, `ETag`, `Last-Modified`, `Content-Disposition`, `Content-Encoding` and `Content-Length` of the handler that failed; every error handler, and the bare 500, now drops them and sets `nosniff`.
- A field error no longer echoes the raw input, a Go type name or the text of `UnmarshalText`, and a long JSON member name is cut.
- `"GET "` can no longer register a dead route or corrupt `Allow`.
- A graceful shutdown with an open SSE stream ran into the shutdown timeout, because net/http never cancels request contexts, and a stalled SSE client could pin its handler forever.
- Timeout answered 503 to a handler that returned nil just past the deadline, after its side effect had happened, so Idempotency ran it again; the handler's answer now stands.
- `TrustedOrigins` and `AllowOrigins` match an origin written with its default port or in mixed case.
- htmx `Redirect`, `Location`, `PushURL` and `ReplaceURL` percent-encode non-ASCII bytes instead of failing with a 500.
- The decompress coding type no longer clashes with the gzip encoding type.
- Examples: the tenants session is bound to its workspace and checks membership, the chat user cookie is signed, and the restapi key stays out of the log.

### Performance

Measured on an Apple M3 Max against v0.3.0. [benchmarks/README.md](benchmarks/README.md) has the router comparison and the scope benchmarks of this release.

- A 404 under one of 1000 parameterized scopes: 5172 → 259 ns. A miss with 1000 scopes and none covering the path: 9890 → 181 ns. Registering 1000 scopes: 252 ms and 489 MiB → 5.6 ms and 4.9 MiB, since a new scope compiles its own subtree.
- A CORS preflight: 3 → 1 allocation; a 405: 5 → 2 allocations. Pooled static match: 42.9 → 38.2 ns; one parameter: 95 → 84 ns.
- `Bind` of a mixed struct: 1673 → 849 ns and 13 → 8 allocations; `Bind` of JSON: 10 → 7 allocations; `BindQuery` and `BindForm`: 13 to 14% faster.
- `Base.JSON` and the error handlers encode into a pooled buffer: 200 items take 359 B/op instead of 16.8 KB, and 5 allocations instead of 6.
- Gzip no longer copies a large write into its sniff buffer: a 1 MiB write takes 1.9 KiB/op instead of 1277 KiB, and a 4 KiB body is 9% faster with 82% fewer bytes.
- The rate-limit memory store, full: a new client 1047 → 120 ns; a returning client 134 → 54 ns. KeyAuth makes one Validator call where it made up to eight.
- `static.New` streams each file into the hasher instead of reading it whole.

## [0.3.0] - 2026-09-22

v0.3.0 is a rework after a full audit: it closes several security holes, moves the add-ons out of the root package, and gives the API one shape per concept. Most breaks fail to compile. The first nine change behavior silently, so read them before you bump the version.

### Breaking changes

Ordered by risk, the silent ones first.

1. **Bind fills only the fields that carry the tag of its source.** `BindForm`, `BindQuery`, `BindPath` and `BindHeader` used to fall back to the `json` tag and to the Go field name, so a form field `isadmin=on` set an untagged `IsAdmin`. Each now binds only fields tagged `form`, `query`, `param` or `header`, matched by name (`header` by its canonical name). `Bind` reads the body when the request has one (a length or a chunked stream; a Content-Type alone is not a body), then the path, the query and the headers, each by its tag; a URL value wins over a body value for a field tagged for both. `BindJSON` keeps the json/v2 rules, except that a field tagged `query`, `param`, `header` or `form` and not `json` never takes a JSON member, in `Bind` and in `BindJSON`. Migrate: tag every field you bind from a form, the query, the path or a header.
2. **`XAs` refuses an absent or empty value.** `QueryAs`, `FormAs` and `ParseValue` answered the zero value and nil for an absent or empty value of a non-string type; they now report 400 (`missing query parameter "page"`), and `ParseValue` reports an error. `FormAs[string]` replaces `FormRequired`. Migrate: use `QueryAsDefault`, `FormAsDefault` or `ParamAsDefault` for an optional value.
3. **A route's errors go to the error handler of the scopes that registered it.** The handler used to be picked by the request path. Now a matched route goes to the nearest scope in its own lineage with a handler, a `Group` included, then its host scope, then the router. A 404 or 405 goes to the handler that the routes of the most specific prefix scope covering the path get; a Host scope under a prefix counts as a prefix scope on its host, and a host-wide 404 goes to the host scope at the root prefix. A router mounted at `/` no longer answers the parent's errors and 404s, a parent route under a mount prefix keeps the parent's handler, and a `Group` handler covers its own routes only. Any scope may now set a handler; a second handler for one host pattern panics.
4. **CSRF names its cookie `__Host-csrf` over HTTPS and checks the token's form.** Over HTTP it stays `_csrf`, and `CookieName` overrides both. A cookie that is not 43 base64url characters counts as absent, so a planted value gets a new token. Each client gets a new token once after the upgrade. `Sec-Fetch-Site: same-site` goes on to the token check only for a `__Host-` cookie over HTTPS; any other same-site request still gets 403.
5. **Idempotency keys belong to one client and fingerprint the whole request.** The default `Client` is `ClientIP`, the default fingerprint hashes method, path, query, media type and the raw body (a JSON body included), and the memory store holds 65536 keys. A non-form body over `MaxBody` gets 413 (`ErrIdempotencyBodyTooLarge`), so the fingerprint always covers the whole body. `IdempotencyFormFingerprint` is gone.
6. **RateLimit keys an IPv6 client by its /64, and a full store evicts.** A client behind the NAT64 prefix `64:ff9b::/96` is keyed by its IPv4 address. A full memory store evicts the entry that expires first instead of answering 429 to every new client.
7. **A `static` directory set refuses dotfiles.** A path segment that starts with a dot is a 404 unless `Config.Dotfiles` is set. `New` refuses `Dir` with `Build` or `MaxAge`, and `Fallback` without `SPA`.
8. **Form bodies are read for every method.** The router parses a URL-encoded body itself, so a QUERY or DELETE form binds, where net/http read one only for POST, PUT and PATCH.
9. **RequestID ignores an inbound id that is not 1-128 characters of `[A-Za-z0-9._-]`** and generates one instead.
10. **Signed cookies and flashes moved to package `cookie`, and the router holds no codec.** `Router.CookieCodec`, `ErrNoCookieCodec`, `CookieCodec`, `NewCookieCodec`, `Flash` and the `Base` methods `SetSignedCookie`, `SignedCookie`, `AddFlash` and `Flashes` are gone. Keep a `*cookie.Codec` from `cookie.NewCodec` in your context struct and call `cc.Set(c, ck)`, `cc.Get(c, name)`, `cc.AddFlash(c, f)` and `cc.Flashes(c)`. `Set` returns `cookie.ErrTooLarge` over 4096 bytes. `Encode` takes an explicit expiry, and the codec has no `MaxAge`. `Base.Cookie`, `NewCookie`, `SetCookie` and `ClearCookie` stay.
11. **htmx moved to package `htmx`.** `c.HX()` is `htmx.NewResponse(c)`, `c.HTMX()` is `htmx.RequestOf(c.Request())`, `c.WantsPartial()` is `htmx.WantsPartial(c)`, `c.RenderPartial(...)` is `htmx.RenderPartial(c, ...)`, `router.HTMXPartial` is `htmx.Partial`, and the constants drop their prefix (`htmx.HeaderRequest`, `htmx.SwapInnerHTML`). `IsHTMX` and `IsBoosted` are gone. The chain-end methods `Render`, `RenderStream`, `HTML`, `String`, `JSON` and `NoContent` are gone: check `Err()`, then answer through the context. A header value with a control or non-ASCII byte now fails the chain, and `Redirect("")` and `Location("")` fail.
12. **Server-sent events moved to package `sse`.** `c.SSE(...)` is `sse.Open(c, ...)`, `router.ServeSSE` is `sse.Serve`, and every name drops its `SSE` prefix (`sse.Writer`, `sse.Heartbeat`, `sse.JSON`, `sse.NewStream`). `Base.LastEventID` is `Writer.LastEventID`.
13. **Fewer accessors on Base.** Gone: `QueryOK`, `QueryDefault`, `QueryAsOK`, `ParamOK`, `FormDefault`, `FormRequired`, `ParseValueDefault` (use `cmp.Or` or `XAsDefault`), `Header` (use `Request().Header`), `ResponseWriter` (use `Response()`), `IsTLS` (use `Scheme()`), `Stringf` and `JSONPretty`. `FormAsDefault` is new. `File`, `AttachmentFile` and `InlineFile` take an `fs.FS` first, and the OS-path `File` and `FileFS` are gone; wrap a directory in `os.OpenRoot(dir)` and pass its `FS()`. Every Bind method takes a struct or a pointer to one, and any other type answers 500.
14. **Errors take one shape per concept.** `NewHTTPError(status, message)` takes one message, `""` for the status text. `PanicError(v, stackSize)` replaces `PanicErrorSize`; a negative size keeps no stack. `TextErrorHandler(expose)` and `JSONErrorHandler(expose)` replace `DefaultErrorHandler` and `ErrorHandler(exposeCause)`; `ErrorBody` gains `Cause`. `PanicValue.Error()` no longer carries the stack, which the failure log adds as a `stack` attribute. `Router.Redirect(pattern, status, target)` and `RedirectHost(pattern, status, target)` take the status before the target.
15. **The router surface is smaller.** `Route` needs a prefix; use `Group` for none. `MountRouter` and `HostRouter` are gone: `MountHandler` and `HostHandler` take any `*Router`. A bare `*` segment and `{*}` no longer parse; `{name...}` is the only catch-all. `Observe` takes the router's context type and refuses nil. `InlineParamBudget` and `Route.Params` are gone. `Use` panics on a mounted router, and `MaxBodyBytes`, `MaxMultipartMemory`, `Logger`, `JSONOptions`, `HandleOPTIONS`, `RedirectTrailingSlash` and `Observe` panic on a scope. A host wildcard is accepted only in the first label.
16. **`Response.Before` is gone.** Only three middlewares used it, and every response paid for it. Set a header before you write, or wrap `Response.ResponseWriter` to act on the first write. KeyAuth now sets `WWW-Authenticate` where it refuses a request, so a 401 that an `OnError` writes itself has to set its own challenge. MinDuration holds the first write through a writer wrapper, and a hijack now waits for the floor too. `Base` shrinks from 296 to 272 bytes, so an unpooled request allocates 288 bytes where it allocated 320.
17. **middleware: one shape for every config.** Every `XConfig` is generic (`GzipConfig[C]`) and every callback takes `C`, `Skip` included. `CSRFConfig.TokenSources` is `Sources`. `RateLimitConfig.KeyFunc` and `IdempotencyConfig.Scope` are `Client func(c C) string`, which can no longer refuse a request. `NewMemoryStore` is `NewRateLimitMemoryStore`, `DefaultMemoryStoreMaxEntries` is `DefaultRateLimitMaxEntries`, and the stores lose their type parameter. `ClientIP`, `ClientAddr`, `CSRFTokenFrom` and `RequestIDFrom` take a `router.Context`. Zero means the default everywhere, and a negative or out-of-range value panics at the constructor: a negative `MaxDecompressedSize` no longer lifts the cap, whose default is now `router.DefaultMaxBodyBytes`. `RecoverConfig.DisableStack` is gone; use a negative `StackSize`.
18. **serve takes certificates in Config.** `Option`, `CertFiles`, `CertPEM`, `CertFS` and `Server.Options` are gone; set `Config.Certificates` from `tls.LoadX509KeyPair` or `tls.X509KeyPair`. `Run` and `RunAll` build the server before they return nil for a context already done, so `OnServer` runs and a TLS config without a certificate is reported.
19. **routertest reports through the test.** `AssertEvents` and `AssertGolden` are `Expect.Events` and `Expect.Golden`. `Requests(tb, routes, fill)` takes a tb and fails the test when `Expand` refuses a value. `SignedCookie(tb, res, cc, name)`, `Flashes(tb, res, cc)` and `FlashCookie(tb, cc, flashes...)` take the codec, and `WithCookieCodec` is gone. `Client.Follow` fails the test when the answer does not redirect. `AssertHEADMatchesGET` is gone.

### Fixed

- A typed nil `*HTTPError` no longer panics in `Unwrap`, `StatusOf` or `HTTPErrorOf`, and `HTTPError.Is` matches only a direct `*HTTPError` target.
- An exposing error handler no longer sends the panic stack to the client.
- `Response.FlushError` reports a failed flush to `http.NewResponseController`, which `Flush` dropped. A 1xx, 204 or 304 goes out with no body and no Content-Length instead of a logged 500.
- A 404 under a template prefix such as `/r/{env}-{name}/{id}` binds every parameter.
- The trailing-slash redirect no longer runs `path.Clean`, which sent `/x/../` to `/`, another route; a path with a dot segment gets no redirect.
- Every setter takes the lock that orders setup against the first request.
- Gzip drops `Accept-Ranges`, gives a compressed answer its own ETag (`"abc"` becomes `"abc-gzip"`, and a 304 carries the tag the client holds), strips the suffix from `If-None-Match` and `If-Match` before the handler, and honors `Cache-Control: no-transform`; a 413 from Decompress closes the connection.
- A router mounted twice into one parent keeps each mount's error handler, and registering many `With` or `Meta` routes stays linear.
- `RedirectTrailingSlash` leaves a catch-all route alone, so a mounted `http.FileServer` no longer loops on a directory.
- A typed nil `*HTTPError` in a joined error no longer hides a real one after it.
- `AttachmentFile` and `InlineFile` set `Content-Disposition` only for a file that will be sent.
- Spilled multipart files are removed when the router finishes the request, not when its context ends; `routertest.NewContext` removes them when the test ends.
- A cyclic `Unwrap` no longer hangs the SSE flush check.
- `static` and the router read `Accept` with one parser, so a malformed `q` refuses the range in both.

### Changed

- htmx, SSE, cookies and flashes live in the packages `htmx`, `sse` and `cookie`; the root package imports none of them.
- `router.go` is split by concern into `scope.go`, `mount.go`, `compile.go`, `fallback.go`, `dispatch.go` and `routes.go`.
- `just test` runs each module once under `-race` and holds coverage at 95%; `cover` and `fuzz-smoke` are gone.

## [0.2.0] - 2026-09-22

v0.2.0 breaks the API in several places. Read [Upgrading from v0.1](#upgrading-from-v01) before you bump the version: most breaks fail to compile, but the first two change behavior silently.

### Breaking changes

Ordered by risk, the silent ones first.

1. **A bare-word constraint names a parameter class.** A constraint made only of letters, digits and `_` used to compile as a regular expression that matched that word alone, so `{id:uuid}` matched the path `/x/uuid` and nothing else. It now names a class: `{id:int}`, `{t:slug}` and `{id:uuid}` admit digits, a slug or a canonical UUID. Any other bare word, such as `{v:v1}` or `{id:123}`, panics at the call that registers it. The rule also covers the patterns of `Host`, `Hosts`, `HostHandler` and `HostRouter`, and the prefixes of `Route`, `Mount` and `MountHandler`. `ValidatePattern` now reports a bare word no class could have, one that starts with a digit or `_`. `Mount` panics when a parent and a mounted router register the same host pattern text and one of its classes resolves to a different declaration in each.
2. **RealIP keeps the scheme of a trusted proxy.** `RealIP` and `RealIPWithConfig` keep the `X-Forwarded-Proto` of a trusted peer, a loopback, private or link-local one under bare `RealIP` included, where v0.1 deleted it unless `Headers` named it. `Base.Scheme`, `SchemeOf`, the `Secure` flag of the CSRF, flash and `NewCookie` cookies, and HSTS now follow the proxy. The kept value is reduced to one lowercase `http` or `https`: the entry the trusted peer wrote last, or the first entry under `Leftmost`; any other value is deleted, where v0.1 passed a named header through verbatim (`HTTPS, http`). Under `Leftmost`, which vouches for every peer, the header is kept from any peer, an untrusted one included. `RealIPWithConfig` panics when `Headers` names `X-Forwarded-Proto`, in any letter case. `RealIPConfig` gains `DropProto`, so a positional `RealIPConfig{...}` literal no longer compiles.
3. **Every error handler returns an error, and the router guards and logs around it.** `ErrorHandlerFunc[C]` is now `func(c C, err error) error`, and `DefaultErrorHandler` returns `error`. For every handler the router skips a committed response and a `context.Canceled` error, sends a bare 500 when the handler fails before it writes anything (it used to leave an empty 200), and logs the failure with the status that went out: 5xx at Error, and at Warn a 4xx other than a bare `HTTPError` with no cause. A custom handler used to be called for a committed response and was never logged; an app that logs inside its handler now logs twice. `DefaultErrorHandler` and `ErrorHandler(exposeCause)` become plain writers: called directly, they neither log nor skip a committed response. `StatusOf`, and so `ResolveStatus`, report 499 instead of 500 for `context.Canceled`, so a `>= 500` check no longer counts a client that went away. `middleware.Logger` answers the error itself through `HandleError` before it logs, so it logs the status and size the handler wrote; the answer is committed there, so Logger goes outside `Timeout` and any middleware that replaces an error after `next`. Parameter 404s and Bind 400s carry a cause, so each one now logs a Warn line.
4. **htmx 2 is no longer supported.** `HTMXWantsPartial`, `HTMXPartial`, `Base.WantsPartial`, `RenderPartial` and `middleware.HTMXRedirect` read `HX-Request` and `HX-Request-Type` only, and vary on those two: the `Vary` list changes from `Hx-Request, Hx-Boosted, Hx-History-Restore-Request` to `Hx-Request, Hx-Request-Type`. An htmx 2 boosted link or history restore, which sends no `HX-Request-Type`, now gets the fragment and has its redirect turned into `HX-Redirect`. `HTMXRedirect` keeps the 3xx of an htmx 4 full request (a boost, a history restore, `hx-select`, a body target) and turns a partial one even when it is boosted. `HTMXRequest.Target` now holds htmx 4's `tag#id`, such as `ul#user-list`, not a bare id. `HTMXRequest` drops `Prompt`, `Trigger` and `TriggerName` and gains `RequestType` and `Source`, so a positional `HTMXRequest{...}` literal no longer compiles. `routertest.HTMX()` also sends `Hx-Request-Type: partial`. The removed names are listed under [Removed](#removed).
5. **One cookie codec for the whole router.** `Router.CookieCodec(cc)` sets the codec that signed cookies and flashes use, and the methods drop their codec argument: `AddFlash(cc, f)` becomes `AddFlash(f)`, `Flashes(cc)` becomes `Flashes()`, `SetSignedCookie(cc, ck)` becomes `SetSignedCookie(ck) error`, and `SignedCookie(cc, name) ([]byte, error)` becomes `SignedCookie(name) (string, error)`. Without a codec, `AddFlash`, `SetSignedCookie` and `SignedCookie` report `ErrNoCookieCodec`, which answers 500, and `Flashes` returns nil even when the request carries a valid `_flash` cookie; that includes every `NewBase` and `routertest.NewContext` context. `Mount` panics on a sub-router that set a codec (`the mounted router carries a cookie codec`). `NewCookieCodec(key)` becomes `NewCookieCodec(key, previous ...[]byte)`: every call still compiles, but a function value typed `func([]byte) *CookieCodec` does not. On the wire, a flash added and read back in the same request, when the request carried no `_flash` cookie, no longer sends a `Max-Age=0` `_flash` line; that line could delete a flash another tab's redirect had set.
6. **`Base.Cookie` returns the value.** `Cookie(name) (*http.Cookie, error)` becomes `Cookie(name) string`, which is `""` when the cookie is missing or empty. `Cookie` and `SetCookie` move to `cookie.go`, which changes nothing for callers.
7. **BodyLimit replaces the router's body cap.** `middleware.BodyLimit` now sets the cap of the Bind methods and form readers through `SetBodyLimit`, so it raises `Router.MaxBodyBytes` as well as lowering it; before, the smaller of the two won. `BodyLimit(0)` still means `DefaultMaxBodyBytes`, which now also replaces `MaxBodyBytes` on those routes. Behind `Decompress`, the cap now bounds the expanded body that Bind reads, where `MaxBodyBytes` applied before. `BodyLimit` no longer copies the request or calls `SetRequest`: it wraps `Body` in place, so a middleware in front that kept the original `*http.Request` sees the capped body.
8. **A path parameter that does not parse answers 404.** `ParamAs` reports `ErrNotFound` (404 `Not Found`, with the parse error only in the cause) where it reported 400, and `ErrInternalServerError` for a name the route does not have. `BindPath` reports `ErrNotFound` with no Details where it reported 400 `invalid request` with Details; `FieldErrorsOf` still finds the fields in the cause. In `_examples/restapi`, a PUT or DELETE with a bad id now answers 404 before the auth middleware runs, where it answered 401.
9. **Bind reports its errors differently.**
   - A Validator error that is or wraps an `*HTTPError` or a `StatusCoder` keeps its status, message and Details; it always became a stock 422 before. Bind may return that wrapper unchanged, so a Bind error is no longer always a bare `*HTTPError` by type.
   - BindJSON with a member of the wrong type, a rejected value, or an unknown member (under `RejectUnknownMembers`) answers 400 `invalid request` with one `FieldError` at the JSON path, such as `events[3].amount`, and a fixed message: `has the wrong JSON type`, `is not a valid value` or `is not a known field`. The message used to carry the json/v2 text. A syntax error answers exactly `malformed JSON body`, and a root of the wrong type answers `the request body has the wrong JSON type`. The decoder error stays in `Err`.
   - A pointer that fails to parse stays nil, where it pointed at a zero value: in `*T` fields of `BindForm`, `BindQuery`, `BindPath` and `BindHeader`, and in `ParseValue[*T]`, `QueryAs[*T]`, `ParamAs[*T]` and `FormAs[*T]` on error. Bind returns the partly bound value along with its error.
   - Booleans accept `on` and `off` in any letter case, as a checkbox sends them, everywhere a scalar is parsed: every Bind tag, `FormAs`, `QueryAs`, `QueryAllAs`, `ParamAs`, their `Default` and `OK` forms, and `ParseValue`. JSON is untouched. A request that sent `on` used to get a 400.
   - A malformed query string no longer fails the form readers with 400 `malformed form body`. When the router parses the form itself, it leaves `http.Request.Form` nil afterwards, and net/http rebuilds it on the next `ParseForm` or `FormValue`.
10. **Route metadata is a list, and scopes inherit it.** `Route.Meta` changes from `any` to `[]any`, so `Route` is no longer comparable with `==`. `Router.Meta(v any)` becomes `Meta(v ...any)`; one-value calls still compile, but `Meta()` and `Meta(nil)` panic, where `Meta(nil)` registered nothing or cleared the value of a scope that `Meta` returned. A `Route`, `Group`, `With` or `Host` opened inside a Meta scope, and a router mounted into one, now inherit its values, and `Meta` on a Meta scope adds a value instead of replacing it. `Meta` after serving panics with `cannot change the route metadata after the router started serving`.
11. **The `Context` interface gains three methods, and `SetRequest` refuses a context derived from the Base.** `Context` gains `SetContext(ctx)`, `SetBodyLimit(n)` and `RouteMeta() []any`, in the order `SetRequest, SetContext, SetBodyLimit, Response, …, RoutePattern, RouteMeta, RouteHost`. A context type that embeds `Base` gets them for free, but one that declares its own member of that name with another signature no longer satisfies `Context`. `SetRequest` panics when the request's context is the Base or derives from it, as in `c.SetRequest(c.Request().WithContext(context.WithValue(c, k, v)))`; that code used to end in a fatal stack overflow on the first `Value`, `Done`, `Err` or `Deadline` lookup that missed.
12. **routertest: the Assert methods are gone.** `(*Response).AssertStatus`, `AssertBody` and `AssertHeader` are removed in favor of `Expect`. `Expect(t).Body` and `Header` report a miss with `Errorf` and let the test go on, where `AssertBody` and `AssertHeader` stopped it with `Fatalf`. Without `WithRequest` or `WithTarget`, `NewContext` builds its request on `tb.Context()` instead of `context.Background()`, so a handler that outlives the test sees a canceled context, and a fake `testing.TB` whose embedded TB is nil must implement `Context()`. `Serve`, `Do` and `Get` now fill `Response.Request`, which was nil.
13. **serve: two new Config fields and an earlier TLS check.** `Config` gains `DrainDelay` and `OnDrain`, so a positional `Config{...}` literal no longer compiles. `Run` reports a TLS config with no certificate (no `Certificates`, `GetCertificate` or `GetConfigForClient`) before it listens, after `OnServer`, so `OnListen` no longer runs in that case, and the error changes from net/http's `open : no such file or directory` to `serve: the TLS config has no certificate; ...`. Two messages no longer name Run: `serve: Run needs a handler` becomes `serve: the server needs a handler`, and `serve: Run needs Config.Addr or Config.Listener` becomes `serve: the server needs Config.Addr or Config.Listener`.
14. **`SetRouteForTest` is gone.** Package router no longer exports a function that only a test calls. Build the context with `routertest.NewContext(t, newCtx, routertest.WithPattern(pattern), routertest.WithParams(params))`, which fills the route and its parameters the same way.

### Added

Routing and URLs:

- Parameter classes: the built-in `{id:int}`, `{t:slug}` and `{id:uuid}` (the canonical 8-4-4-4-12 form in either case), and `Router.ParamClass(name, match)` for classes of your own. A value outside the class does not match the route.
- `Expand` and `MustExpand` fill a route or host pattern with escaped values, and refuse a value that would not route back to the same parameters, a path that would start with `//`, and a path that would hold a `.` or `..` segment, which a browser resolves to another path.
- `Router.Redirect(pattern, target, status)`, a GET and HEAD route that redirects with the route's values and keeps the request query after the target's own pairs, so `Query().Get` reads the target's value. A value that would build a `//` or dot-segment Location answers 404, and a target that starts with `//` or holds a dot segment of its own panics at the call.
- `Router.RedirectHost(pattern, target, status)` sends every request for a host to another, keeping the scheme, port, path and query, and owns that host: a route there panics. A request that already names the target gets 404 instead of a loop, so `RedirectHost("*", apex, ...)` also answers load-balancer probes on unknown hosts with a redirect.
- `Base.RouteMeta()` and `MetaAs[T](c)` read route metadata while the route answers. `unsafe.Sizeof(Base{})` shrinks from 304 to 296 bytes.

Requests and binding:

- `Base.SetContext(ctx)` replaces the request context and keeps the cached query and host, in place of `SetRequest(Request().WithContext(ctx))`. `middleware.Timeout` uses it.
- `Base.SetBodyLimit(n)`, the body cap of one request, above or below `MaxBodyBytes`.
- `Base.FormRequired(name)`, a form field that must not be empty.
- `FieldErrorsOf(err)` reads the fields an error names, through `errors.Join` and `%w`.

Errors:

- `HandleError(c, err)` answers an error now, so a middleware reads the final status and size.
- `HTTPErrorOf(err)`, the `*HTTPError` the client is answered with.
- `JSONErrorHandler[C]` and `ErrorBody{Status, Message, Details}`, a JSON answer that keeps the cause out of the body.

htmx 4:

- `Base.WantsPartial()` and `Base.RenderPartial(status, partial, page)` pick a fragment or the whole page by `HX-Request-Type`.
- `HTMXRequest.RequestType`, `Source`, `TargetID()` and `SourceID()`, and the headers `HeaderHXRequestType` and `HeaderHXSource`.

Cookies and flashes:

- `Router.CookieCodec(cc)`, one codec for signed cookies and flashes, and `ErrNoCookieCodec`.
- `NewCookieCodec(key, previous...)` signs with `key` and also verifies with each previous key, for key rotation. A `CookieCodec` may now be copied; a copy shares the keys. The wire format is unchanged, so v0.1 cookies still verify with the same key.
- `Base.NewCookie(name, value, maxAge)`, a cookie with safe defaults whose `Secure` follows `Scheme()`, and `Base.ClearCookie(name)`.

Responses:

- `Response.Capture(limit)` records an answer as it goes out and returns `Recorded{Header, Body, Status, Truncated}`.
- `HeaderIdempotencyKey` and `HeaderSetCookie`.

middleware:

- `ClientAddr[C](c)`, the peer address as a `netip.Addr`, and `RealIPConfig.DropProto`.
- `ParseForm` and `ParseFormWithConfig`, which answer 400 or 413 for a form that does not parse before the handler runs.
- `MinDuration(d)` and `MinDurationWithConfig(MinDurationConfig{Skip, Duration})`, a response-time floor against account enumeration. They hold every answer of the covered routes until `d` has passed since the middleware ran: error answers, a panic's 500, an empty 200 and a streamed first `Flush` included. The hold ends early when the request context found at entry ends, and an inner `Timeout` does not shorten it. They panic when `d <= 0`.
- `Idempotency(store)` and `IdempotencyWithConfig(IdempotencyConfig{Skip, Store, Scope, Fingerprint, Sources, MaxBody, Wait, Required})` run an unsafe request once per `Idempotency-Key` and replay its answer. A key reused for a different request (another method, path or form body) answers 422 `ErrIdempotencyKeyReused`, whether the first request is done or still running; a repeat of one still running waits up to `Wait`, then answers 409 `ErrIdempotencyInProgress`. Also `IdempotencyStore` (`Claim`, `Complete`, `Release`), `IdempotencyEntry`, `NewIdempotencyMemoryStore` and `NewIdempotencyMemoryStoreWithConfig(IdempotencyMemoryStoreConfig{ExpiresIn, MaxEntries})`, `IdempotencyFormFingerprint`, the errors `ErrIdempotencyKeyRequired` (400), `ErrIdempotencyKeyReused` (422), `ErrIdempotencyInProgress` (409) and `ErrIdempotencyTooLarge` (409), and the constants `DefaultIdempotencyFormField`, `DefaultIdempotencyMaxBody`, `DefaultIdempotencyWait`, `DefaultIdempotencyExpiry`, `DefaultIdempotencyMaxEntries` and `MaxIdempotencyKeyLength`. The default fingerprint covers the method, the path and the form body, but not the query, the host, a JSON body, or file contents beyond field, name, size and type; a JSON API sets `Fingerprint` (see `ExampleIdempotencyFormFingerprint`).
- The package doc has an Order section with one canonical middleware order, and every middleware doc links to it.

routertest:

- `Client` (`NewClient`, `Do`, `Get`, `Follow`, `Cookie`, `SetCookie`) keeps the cookies of every answer as a browser does, and sends a Secure cookie only over https.
- `Response.Expect(t)` with the chainable checks `Status`, `Body`, `Contains`, `NotContains`, `Header`, `ContentType`, `Redirect` and `FieldErrors`, which name the request on a miss.
- `Response.ErrorBody()` decodes a `JSONErrorHandler` answer.
- `Recorded(rec)` wraps an `httptest.ResponseRecorder` as a `Response`. A `Response` from `Serve` carries the request it answered, so `Location` resolves a relative redirect against that request.
- The request options `Context(ctx)` and `RemoteAddr(addr)`, and the context option `WithTarget(method, target, opts...)`.
- `Requests(routes, fill)` yields one request per route with every parameter filled in; built-in classes get valid values.
- `WithCookieCodec(cc)`, `SignedCookie(res, name)`, `Flashes(res)` and `FlashCookie(cc, flashes...)`.

serve:

- `Config.DrainDelay` and `Config.OnDrain`. When ctx ends, Run calls `OnDrain`, keeps answering for `DrainDelay` with keep-alives on, then drains within `ShutdownTimeout`. A negative `DrainDelay` is an error. A server whose serving fails closes at once, with no `OnDrain` and no delay.
- `Server{Handler, Config, Options}` and `RunAll(ctx, servers...)`. RunAll checks every server and opens every listener before any serves. One server stopping stops all of them, in the order given, and each error is prefixed `serve: server N: ` and unwraps to the cause. The package doc now reads "runs HTTP servers".

### Fixed

- `SetRequest` with a request context derived from the Base panics at the call instead of crashing the process with a stack overflow that no recover catches.
- Behind a proxy that ends TLS, `RealIP` no longer drops the scheme, so the CSRF cookie keeps `Secure` and HSTS goes out.
- `middleware.Logger` logs the status and size the error handler wrote. A plain error that the handler mapped to 423 used to be logged as a 500 with 0 bytes.
- A custom error handler no longer writes over a committed response, and its failures are logged.
- A handler that reads an oversized body itself and returns the `*http.MaxBytesError` answers 413 instead of 500, whatever the middleware order.
- A form POST whose query string is malformed binds its body instead of answering 400. For a multipart form, the files spilled to disk in that case are removed with the request again.
- A 413 behind a wrapped writer, such as Gzip, closes the connection again, and a body that BodyLimit cuts off closes the connection too.
- One upload route can raise the body cap above `Router.MaxBodyBytes` with `BodyLimit`.
- A Validator error keeps its own status instead of a stock 422, so a handler no longer validates twice to answer 409.
- `middleware.HTMXRedirect` answers the error of a partial request itself, through `HandleError`, so a redirect that the error handler writes, such as one to a sign-in page, reaches htmx as `HX-Redirect` instead of a 3xx that fetch follows and swaps into the target. That commits the answer, so a middleware that replaces an error after `next` goes inside HTMXRedirect, as `Timeout`, `BodyLimit` and `Decompress` already do in the documented order.
- The JSON decoder text, which names Go types and changes between runs, no longer reaches the client.
- Examples: `_examples/restapi` no longer sends `err.Error()` to the client, so a 500 does not leak its cause nor a `StatusCoder` its text. Its middleware follows the canonical order, so a 429 from `RateLimit` carries CORS headers and a panic gets the request line of `Logger`. The README and a comment there no longer claim that `Mount` refuses a sub-router with an error handler; it refuses `MaxBodyBytes` and a cookie codec. `_examples/chat` closes the room from `OnDrain`, where a goroutine on `ctx.Done` raced `Shutdown`.

### Removed

- htmx 2 only: `HeaderHXPrompt`, `HeaderHXTriggerName`, `HeaderHXTriggerAfterSwap`, `HeaderHXTriggerAfterSettle`, the `HTMXRequest` fields `Prompt`, `Trigger` and `TriggerName`, the `HXResponse` methods `TriggerAfterSwap`, `TriggerAfterSettle`, `TriggerEventsAfterSwap` and `TriggerEventsAfterSettle`, and `HXLocation.Handler`. `HeaderHXTrigger` stays as a response header.
- routertest: `(*Response).AssertStatus`, `AssertBody` and `AssertHeader`.
- `SetRouteForTest`. `routertest.NewContext` with `WithPattern` and `WithParams` replaces it.

### Known limits

- With the json v1 legacy options (`jsonv1.DefaultOptionsV1()` through `JSONOptions`), a mistyped member gives a `*jsonv1.UnmarshalTypeError`, so BindJSON answers `malformed JSON body` with no field.
- A JSON member whose key is the empty string is reported as `the request body has the wrong JSON type`, with no field.
- `Expand` cannot see a class that a router declares with `ParamClass`, so it admits any value for one. It checks the built-in classes and regular expressions.
- `IdempotencyStore.Complete` and `Release` take only the key, so a run that outlives `ExpiresIn` can complete or release a later claim of the same key.
- Idempotency records the header after every `Response.Before` callback ran, those of the middleware in front included. A cookie that an outer callback sets only on the first request is therefore replayed, and a handler cookie with the name of one that the middleware in front sets for the repeat is dropped on replay.
- The Idempotency 409 sends no `Retry-After`, and a memory store full of running keys answers 500 rather than 503.
- The longest stop of `RunAll` is the sum of `DrainDelay + ShutdownTimeout` over all servers, so the orchestrator's grace period has to cover it. The `serve: server N: ` prefix covers only the first line of a joined error.

### Notes on the history

These notes correct commit messages that a history rewrite would otherwise have to fix. They matter for `git bisect` and for reading `git log`.

- Commits 1cfd1be through a04c954 fail `go test .`: `TestExpandCacheStaysBounded` fills the shared Expand cache before `TestExpandStaysAtTwoAllocations` runs. 80db408 fixes it, so `git bisect skip` that range.
- Commits 58b020b through bab365f pass build and vet but not `just check`. 2d22f7e (the `IdempotencyEntry` field order for betteralign) and f19886e (gofumpt on the test stubs) make the tree green again; neither changes behavior.
- These commits break the API or the wire without a `!` in their subject: 4e2613c (the variadic `NewCookieCodec`) and 1cc7655 (no `Max-Age=0` flash line on a request without the cookie). Both are listed above.
- The body of 706f1d3 leaves out that `Leftmost` keeps the scheme of an untrusted peer, and the body of b91b29e leaves out that Bind may return a wrapper around the Validator's `HTTPError`. Both are listed above.
- 80a6a11 is typed `docs(router)` but also adds the test `TestBindFormReturnsWhatDecoded`. af106fa both names the JSON member that does not fit and keeps the decoder text out of the message. The body of 3681184 says `QueryAllAs[*T]` now returns nil on error, but it already did.
- The body of e74cd0e says a panic had "no log line of its own" under the old restapi order. The router's error pipeline still logged it; what was missing was the request line of `Logger`.
- 58c3724 adds `routertest.Recorded` and also makes a served `Response` keep its request.

### Upgrading from v0.1

Each break below has a before and after, and a grep that finds the code to look at. Run the greps from the root of your module; most of them also match code that needs no change, so read each hit.

#### Parameter classes

Keep `{id:int}`, `{t:slug}` and `{id:uuid}` where you meant the class. A literal becomes a static segment or a non-capturing group, and a class of your own is declared on the root before the first pattern that uses it.

```go
// Before: matched only the literal path /api/v1/users.
r.GET("/api/{v:v1}/users", listUsers)
r.GET("/r/{code:shortid}", resolve)

// After
r.GET("/api/{v:(?:v1)}/users", listUsers)
r.ParamClass("shortid", func(v string) bool { return len(v) == 8 })
r.GET("/r/{code:shortid}", resolve)
```

```sh
grep -rnE '\{[A-Za-z_][A-Za-z0-9_]*:[A-Za-z0-9_]+\}' --include='*.go' .
```

For a mounted router and its parent that both register one host pattern, declare the class once, on the parent.

#### RealIP and X-Forwarded-Proto

Remove `X-Forwarded-Proto` from `Headers`; a trusted peer's scheme is kept without it. To take the scheme from the connection alone, as v0.1 did, set `DropProto`. Do the same under `Leftmost` wherever the scheme must not come from the chain.

```go
// Before
middleware.RealIPWithConfig[C](middleware.RealIPConfig{
	Headers: []string{router.HeaderXForwardedFor, router.HeaderXForwardedProto},
})

// After: the scheme of a trusted proxy
middleware.RealIPWithConfig[C](middleware.RealIPConfig{
	Headers: []string{router.HeaderXForwardedFor},
})

// After: the v0.1 behavior
middleware.RealIPWithConfig[C](middleware.RealIPConfig{
	Headers:   []string{router.HeaderXForwardedFor},
	DropProto: true,
})
```

```sh
grep -rnE 'HeaderXForwardedProto|X-Forwarded-Proto|RealIPConfig\{' --include='*.go' .
```

Behind a TLS proxy, code that read the raw header as a fallback can use `c.Scheme() == "https"` alone. Code that parsed the raw list now reads one value.

#### Error handlers

Return the write, and delete the `//nolint:errcheck` comments. Delete any logging inside the handler, because the router now logs the failure; a handler that only observed failures moves to `Router.Observe`.

```go
// Before
r.ErrorHandler(func(c *Ctx, err error) {
	c.Logger().Error("request failed", "err", err)
	c.JSON(router.StatusOf(err), body(err)) //nolint:errcheck
})

// After
r.ErrorHandler(func(c *Ctx, err error) error {
	return c.JSON(router.StatusOf(err), body(err))
})
```

A handler that falls back to the default writes `return router.DefaultErrorHandler(c, err)`. Code that called `DefaultErrorHandler` or `ErrorHandler(exposeCause)` directly and relied on the log or the committed guard calls `router.HandleError(c, err)`. Match 499 where a `>= 500` check has to keep counting client disconnects. Put `middleware.Logger` outside `Timeout` and any middleware that replaces an error on the way out; see Order in the middleware package doc. To silence the Warn lines, pass `Router.Logger` a `slog.Logger` whose handler filters by level.

```sh
grep -rnE '\.ErrorHandler\(|DefaultErrorHandler|StatusOf\(|ResolveStatus\(' --include='*.go' .
```

#### htmx 4

Move the page to htmx 4 (`htmx.org@4.x`), which sends `HX-Request-Type: full` for a boost and a history restore; to stay on htmx 2, stay on go-router v0.1. Then replace the removed names:

```go
// Before
_, id, _ := strings.Cut(c.HTMX().Target, "#") // or c.HTMX().Target == "user-list"
who := c.HTMX().Trigger                         // or c.Request().Header.Get(router.HeaderHXTrigger)
name := c.HTMX().TriggerName
answer := c.HTMX().Prompt
c.HX().TriggerAfterSwap("saved")
c.HX().LocationWith(router.HXLocation{Path: "/next", Handler: "onDone"})

// After
id := c.HTMX().TargetID()
who := c.HTMX().SourceID()
name := c.FormValue("name")                     // send it as a value: name/value on the element, or hx-vals
answer := c.Request().Header.Get("Hx-Prompt")   // with the htmx 4 prompt extension; otherwise a form field
c.HX().Trigger("saved")                         // htmx 4 fires HX-Trigger after the swap
c.HX().LocationWith(router.HXLocation{Path: "/next"}) // handle the swap with hx-on::after:swap
```

`TriggerEventsAfterSwap` and `TriggerEventsAfterSettle` become `TriggerEvents`. Write `HTMXRequest{...}` literals with field names. Tests and cache configs that pin the old `Vary` list expect `Hx-Request, Hx-Request-Type`. Where a client-side navigation is still wanted for a full request, answer `c.HX().Redirect(url)`. A test that needs a full request adds `routertest.Header(router.HeaderHXRequestType, "full")` to `routertest.HTMX()`.

```sh
grep -rnE 'HeaderHXPrompt|HeaderHXTriggerName|HeaderHXTriggerAfter|HTMX\(\)\.(Target|Trigger|TriggerName|Prompt)\b|\.TriggerName|\.Prompt\b|TriggerAfterSwap|TriggerAfterSettle|TriggerEventsAfter|Handler:|HeaderHXBoosted|HeaderHXHistoryRestoreRequest|Hx-Boosted|Hx-History-Restore-Request|HTMXRequest\{' --include='*.go' .
```

#### The router cookie codec

Set the codec once where the router is built, then drop the codec arguments. `SetSignedCookie` now returns an error.

```go
// Before
cc := router.NewCookieCodec(key)
c.SetSignedCookie(cc, &http.Cookie{Name: "sid", Value: id})
raw, err := c.SignedCookie(cc, "sid")
id := string(raw)
if err := c.AddFlash(cc, router.Flash{Kind: "success", Message: "saved"}); err != nil {
	return err
}
flashes := c.Flashes(cc)

// After
r.CookieCodec(router.NewCookieCodec(key))

if err := c.SetSignedCookie(&http.Cookie{Name: "sid", Value: id}); err != nil {
	return err
}
id, err := c.SignedCookie("sid")
if err := c.AddFlash(router.Flash{Kind: "success", Message: "saved"}); err != nil {
	return err
}
flashes := c.Flashes()
```

A handler that treats every `SignedCookie` error as signed out checks `errors.Is(err, router.ErrNoCookieCodec)` first. In tests, pass `routertest.WithCookieCodec(cc)` to `NewContext`. Set the codec on the parent of a mounted router; a router given to `MountRouter` or `HostRouter` calls `sub.CookieCodec(cc)` itself. A function value of `NewCookieCodec` becomes `func(k []byte) *router.CookieCodec { return router.NewCookieCodec(k) }`. A test that expected a `Max-Age=0` `_flash` line after an add and a read in one request now expects no `_flash` line.

```sh
grep -rnE '\.AddFlash\(|\.Flashes\(|SignedCookie\(|NewCookieCodec' --include='*.go' .
```

#### Base.Cookie

```go
// Before
ck, err := c.Cookie("sid")
if err != nil || ck.Value == "" {
	return router.ErrUnauthorized
}
use(ck.Value)

// After
v := c.Cookie("sid")
if v == "" {
	return router.ErrUnauthorized
}
use(v)
```

Code that needs the `*http.Cookie` or `http.ErrNoCookie` calls `c.Request().Cookie(name)`, which has the old shape. A request cookie carries only a name and a value, so nothing is lost.

```sh
grep -rn '\.Cookie(' --include='*.go' .
```

#### BodyLimit

Set `BodyLimit` to the cap Bind should enforce on the routes it covers, or drop a global `BodyLimit` and keep `r.MaxBodyBytes` as the default. `BodyLimit(0)` now also replaces `MaxBodyBytes`, so pass the router's own value where that matters. Behind `Decompress`, set `BodyLimit` to the largest expanded body the route accepts. Read the raw body before `BodyLimit` if a middleware needs it uncapped.

```go
// Before: Bind read at most 1 MiB, the smaller cap.
r.MaxBodyBytes(1 << 20)
r.Use(middleware.BodyLimit[C](10 << 20))

// After: the same code lets Bind read 10 MiB. Keep 1 MiB as the default and raise it on one route.
r.MaxBodyBytes(1 << 20)
r.With(middleware.BodyLimit[C](10 << 20)).POST("/uploads", upload)
```

```sh
grep -rnE 'BodyLimit|MaxBodyBytes' --include='*.go' .
```

#### ParamAs and BindPath

A malformed path value now answers 404, and a name the route does not have answers 500. Where a client must still see 400, map it yourself:

```go
// Before: a malformed id answered 400.
id, err := c.ParamAs[int64]("id")
if err != nil {
	return err
}

// After: the same code answers 404. For a 400:
id, err := c.ParamAs[int64]("id")
if errors.Is(err, router.ErrNotFound) {
	return router.ErrBadRequest.WithMessage("the id is not a number")
}
if err != nil {
	return err
}
```

Read a parameter the route may lack with `c.ParamOK(name)` or `c.ParamAsDefault(name, def)`. The fields of a `BindPath` error are in the cause: `router.FieldErrorsOf(err)`.

```sh
grep -rnE 'ParamAs|BindPath' --include='*.go' .
```

#### Bind

A Validator that relied on the stock 422 returns it itself. A type assertion on the Bind error becomes `errors.AsType` or `StatusOf`, and message matching becomes `FieldErrorsOf`.

```go
// Before
func (u *User) Validate() error {
	if taken(u.Name) {
		return router.ErrConflict // answered 422
	}
	return nil
}
if he, ok := err.(*router.HTTPError); ok && strings.Contains(he.Message, "cannot unmarshal") { … }

// After
func (u *User) Validate() error {
	if taken(u.Name) {
		return router.ErrUnprocessableEntity.WithError(router.ErrConflict) // keeps the 422; return ErrConflict for a 409
	}
	return nil
}
if he, ok := errors.AsType[*router.HTTPError](err); ok { … }
for _, fe := range router.FieldErrorsOf(err) { … } // fe.Field is the JSON path, such as events[3].amount
```

The parser text of a syntax error stays in `Err`: `errors.AsType[*jsontext.SyntacticError](err)`, or `router.ErrorHandler[C](true)` in development. Check a `*T` value for nil after a Bind or `ParseValue` error before you dereference it. For strict `strconv` booleans that refuse `on` and `off`, use a named type that implements `encoding.TextUnmarshaler`. Code that reads `req.Form` directly after a router form read calls `req.ParseForm()` first, or uses `req.FormValue`.

```sh
grep -rnE 'err\.\(\*router\.HTTPError\)|malformed JSON body|cannot unmarshal|func \(.*\) Validate\(\) error' --include='*.go' .
```

#### Route metadata

```go
// Before
if rt.Meta == perm { … }
r.Meta(nil).GET("/health", health)

// After
if slices.Contains(rt.Meta, perm) { … }
last := rt.Meta[len(rt.Meta)-1]                  // the nearest value
p, ok := router.MetaAs[Permission](c)            // the same, while the route answers
r.GET("/health", health)                         // outside the Meta scope
```

Compare whole `Route` values with `reflect.DeepEqual`. A method value stored as `func(any) *Router[C]` becomes `func(...any) *Router[C]`. Register a route outside a Meta scope when it must not carry the outer value.

```sh
grep -rnE '\.Meta\(nil\)|\.Meta\(\)|\.Meta ==|\.Meta !=|Meta\(func|func\(any\) \*router\.Router' --include='*.go' .
```

#### The Context interface and SetContext

A context type that declares its own `SetContext`, `SetBodyLimit` or `RouteMeta` with another signature renames it. Replace the `SetRequest(WithContext(...))` dance with `SetContext`, and derive the new context from the request context, never from `c`:

```go
// Before
c.SetRequest(c.Request().WithContext(context.WithValue(c.Request().Context(), key, v)))
c.SetRequest(c.Request().WithContext(context.WithValue(c, key, v))) // now panics

// After
c.SetContext(context.WithValue(c.Request().Context(), key, v))
```

```sh
grep -rnE 'SetRequest\(.*WithContext|func \(.*\) (SetContext|SetBodyLimit|RouteMeta)\(' --include='*.go' .
```

#### routertest

```go
// Before
res.AssertStatus(t, http.StatusOK)
res.AssertBody(t, "ok")
res.AssertHeader(t, "Content-Type", "text/plain")

// After
res.Expect(t).
	Status(http.StatusOK).
	Body("ok").
	Header("Content-Type", "text/plain")
```

`Body` and `Header` no longer stop the test, so put `Status` first when later lines depend on it. Where a handler must keep a context that never ends, pass `routertest.WithRequest(routertest.Request(http.MethodGet, "/"))` or `routertest.WithTarget(method, target, routertest.Context(context.Background()))` to `NewContext`.

```sh
grep -rnE '\.Assert(Status|Body|Header)\(|routertest\.NewContext\(' --include='*.go' .
```

#### serve

Build `Config` with named fields. Provide a TLS certificate through `TLSConfig`, a `Cert*` option or `OnServer`; code that filled `srv.TLSConfig` from `OnListen` moves into `OnServer`. Check a Run error for nil rather than matching its text.

```sh
grep -rnE 'serve\.Config\{[^}N]|OnListen|Run needs' --include='*.go' .
```

A public and a private server can now run as one `serve.RunAll` call, the public one first with `DrainDelay` and `OnDrain`, so the private one keeps answering probes through the public drain.

## [0.1.0] - 2026-09-02

The first release. See the [v0.1.0 tag](https://github.com/dmitrymomot/go-router/releases/tag/v0.1.0).

[Unreleased]: https://github.com/dmitrymomot/go-router/compare/v0.12.0...HEAD
[0.12.0]: https://github.com/dmitrymomot/go-router/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/dmitrymomot/go-router/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/dmitrymomot/go-router/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/dmitrymomot/go-router/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/dmitrymomot/go-router/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/dmitrymomot/go-router/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/dmitrymomot/go-router/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/dmitrymomot/go-router/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/dmitrymomot/go-router/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/dmitrymomot/go-router/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/dmitrymomot/go-router/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/dmitrymomot/go-router/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/dmitrymomot/go-router/releases/tag/v0.1.0
