# Behind a proxy

A typical deployment: the client speaks HTTPS to a load balancer, which ends TLS and forwards plain HTTP to the service on a private address.

```go
r.Use(
	middleware.Heartbeat[*Context]("/healthz"),
	middleware.RealIPWithConfig(middleware.RealIPConfig[*Context]{
		Trust:   middleware.NewTrustSet(),               // the private ranges the balancer sits in
		Headers: []string{router.HeaderXForwardedFor},   // what it writes
	}),
	middleware.AssumeHTTPS[*Context],                   // this service only ever serves HTTPS
	middleware.RequestID[*Context],
	middleware.Logger[*Context],
	middleware.Recover[*Context],
)
```

What each step does:

- **RealIP** keeps the forwarding headers of a trusted peer and deletes everyone else's, so a client cannot claim an address or a scheme. With `Trust` left nil, only the loopback is trusted, which is right for nginx on the same machine and wrong for a balancer on `10.x`.
- **The client address** is the nearest untrusted hop of `X-Forwarded-For`. For a fixed chain of proxies, `Hops` counts from the right instead.
- **The scheme**: a trusted peer's `X-Forwarded-Proto` is kept. `AssumeHTTPS` makes the question moot for an HTTPS-only service; leave it out if the same process also serves plain HTTP to browsers, and use `RedirectHTTPS` instead if the proxy does not redirect.

## Behind a CDN

The edge writes the client into a header of its own and overwrites what the client sent, so trust its ranges and read that header:

```go
middleware.RealIPWithConfig(middleware.RealIPConfig[*Context]{
	Trust:   middleware.NewTrustSet(middleware.TrustCloudflare()),
	Headers: []string{middleware.HeaderCFConnectingIP},
})
```

The Cloudflare and Fastly ranges are compiled in; a weekly CI job compares them with the published lists, and the changelog notes an update.

## How to check

- Log `c.Scheme()` and `c.ClientIP()` once from a real request.
- Look at the `Set-Cookie` of a login: `__Host-session; Secure` means the scheme is right.
- Watch for the RealIP warning at startup traffic: `dropped the forwarding headers of an untrusted peer on a private network`.
