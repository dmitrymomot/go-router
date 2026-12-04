module github.com/dmitrymomot/go-router/contrib/redisstore

go 1.27.0

require (
	github.com/alicebob/miniredis/v2 v2.41.0
	github.com/dmitrymomot/go-router v0.11.0
	github.com/redis/go-redis/v9 v9.24.1
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/yuin/gopher-lua v1.1.1 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

// Until the release that brings RateLimitQuotaStore, build against the
// module in this repository.
replace github.com/dmitrymomot/go-router => ../..
