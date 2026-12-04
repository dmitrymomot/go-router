# Stability and the road to v1

**Status: proposal.** This page proposes what v1 freezes. Nothing here changes the code yet.

go-router shipped eight minor releases with breaking changes between 2026-10-14 and 2026-11-24. That pace suits a young API, but every production service on it pays for each break. v1 should freeze the parts that have settled and say plainly which have not.

## Proposed v1 scope

| Tier | Packages | Promise from v1 |
| --- | --- | --- |
| **Stable** | `router` (core: routing, `Base`, binding, errors, render, redirect, cookies), `middleware`, `serve`, `routertest`, `cookie`, `health`, `static` | No breaking change before v2. Deprecations live at least one minor release. |
| **Stable, small** | `htmx`, `pagination`, `useragent` | Same promise; they are small and changed little. |
| **Experimental** | `ws`, `session`, `user`, `tenant`, `sse`, `i18n` | May break in a minor release, with a changelog entry and a migration note. Each graduates once it went two minor releases without a break. |

Behavior changes count as breaking when they change what a client receives for the same request (status, headers, cookies) or what a handler observes.

## Until v1

- Each release keeps listing breaks under **Changed** with **Breaking:** and the migration.
- A behavior change that cannot be avoided comes with a switch to the old behavior for one minor release where it is cheap, or comes as an opt-in, as `TimeoutConfig.CutIO` does.
- Marking a package experimental: one line at the top of its package doc, `// Experimental: this package may change in a minor release; see docs/stability.md.`

## Open questions

- Is `sse` settled enough for the stable tier? Its API has not broken since it shipped.
- Should `i18n` move to its own module, so its CLDR data does not weigh on every importer?
