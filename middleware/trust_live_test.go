//go:build liveranges

// This test fetches the ranges that Cloudflare and Fastly publish and fails
// when they differ from the ones compiled in. The scheduled workflow
// trust-ranges runs it every week; run it by hand with
//
//	go test -tags liveranges -run TestPublishedEdgeRanges ./middleware
package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func fetch(t *testing.T, url string) []byte {
	t.Helper()
	client := &http.Client{Timeout: 30 * time.Second}
	res, err := client.Get(url)
	if err != nil {
		t.Fatalf("fetch %s: %v", url, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("fetch %s: %s", url, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return body
}

func comparePrefixes(t *testing.T, edge string, compiled []netip.Prefix, published []string) {
	t.Helper()
	have := make([]string, len(compiled))
	for i, p := range compiled {
		have[i] = p.String()
	}
	var want []string
	for _, s := range published {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			t.Fatalf("%s publishes %q, which is no prefix: %v", edge, s, err)
		}
		want = append(want, p.Masked().String())
	}
	slices.Sort(have)
	slices.Sort(want)
	if slices.Equal(have, want) {
		return
	}
	var added, removed []string
	for _, w := range want {
		if !slices.Contains(have, w) {
			added = append(added, w)
		}
	}
	for _, h := range have {
		if !slices.Contains(want, h) {
			removed = append(removed, h)
		}
	}
	t.Errorf("the %s ranges in trust.go are out of date:\n  published, not compiled in: %v\n  compiled in, no longer published: %v",
		edge, added, removed)
}

func TestPublishedEdgeRanges(t *testing.T) {
	t.Run("cloudflare", func(t *testing.T) {
		v4 := strings.Split(string(fetch(t, "https://www.cloudflare.com/ips-v4")), "\n")
		v6 := strings.Split(string(fetch(t, "https://www.cloudflare.com/ips-v6")), "\n")
		comparePrefixes(t, "Cloudflare", cloudflareRanges, append(v4, v6...))
	})
	t.Run("fastly", func(t *testing.T) {
		var list struct {
			Addresses     []string `json:"addresses"`
			IPv6Addresses []string `json:"ipv6_addresses"`
		}
		if err := json.Unmarshal(fetch(t, "https://api.fastly.com/public-ip-list"), &list); err != nil {
			t.Fatalf("decode the Fastly list: %v", err)
		}
		comparePrefixes(t, "Fastly", fastlyRanges, append(list.Addresses, list.IPv6Addresses...))
	})
}
