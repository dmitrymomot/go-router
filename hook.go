package router

import (
	"encoding/json/v2"
	"net/url"
	"strings"

	"github.com/dmitrymomot/go-router/internal/routerhook"
)

// The hooks give the packages of this module what the public API of a Base
// does not expose: routertest sets the route of a context built outside a
// router and removes its spilled multipart parts, sse reads the JSON options
// of the router and stops a heartbeat when the handler returns, and middleware
// caps a body on the writer net/http created.
func init() {
	routerhook.SetRoute = func(b any, pattern string, names, vals []string) {
		b.(*Base).setTestRoute(pattern, names, vals)
	}
	routerhook.FillPattern = fillPattern
	routerhook.JSONOptions = func(b any, opts []json.Options) []json.Options {
		return b.(*Base).jsonOptions(opts)
	}
	routerhook.InnermostWriter = innermostWriter
	routerhook.RemoveSpilledParts = func(b any) { b.(*Base).removeSpilledParts() }
	routerhook.ReplaceBodyLimit = func(b any, n int64) { b.(*Base).replaceBodyLimit(n) }
	routerhook.DeferBodyCheck = func(b any, check func() error) bool {
		base := b.(*Base)
		if base.ropts == nil {
			return false
		}
		base.deferrals().bodyCheck = check
		return true
	}
	routerhook.OnHandlerDone = func(b any, f func()) {
		d := b.(*Base).deferrals()
		d.onDone = append(d.onDone, f)
	}
}

// setTestRoute gives b a route pattern and its parameters, as routing a
// request would. names and vals pair up by index. An empty pattern leaves b
// with no route.
func (b *Base) setTestRoute(pattern string, names, vals []string) {
	var rec *routeRecord
	if pattern != "" {
		rec = &routeRecord{pattern: pattern}
	}
	b.needsCleanup = true
	b.setRoute(rec, names, vals)
}

// fillPattern writes pattern with each parameter set to what value reports,
// through the same parts that Expand writes, and checks nothing.
func fillPattern(pattern string, host bool, value func(name, constraint string) string) (string, []string) {
	var (
		b     strings.Builder
		pairs []string
	)
	// Only a host starts with a wildcard label, and it has no name, so value
	// sees it as "*".
	if rest, ok := strings.CutPrefix(pattern, "*"); ok && host {
		v := value("*", "")
		pairs = append(pairs, "*", v)
		b.WriteString(v)
		pattern = rest
	}
	for _, p := range parseURLTemplate(pattern) {
		if p.name == "" {
			b.WriteString(p.lit)
			continue
		}
		v := value(p.name, p.constraint)
		pairs = append(pairs, p.name, v)
		switch {
		case host:
			b.WriteString(v)
		case p.rest:
			b.WriteString(escapeRest(v))
		default:
			b.WriteString(url.PathEscape(v))
		}
	}
	return b.String(), pairs
}
