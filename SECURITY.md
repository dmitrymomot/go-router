# Security policy

## Supported versions

go-router is before v1. Only the latest minor release gets security fixes; a fix lands in a new patch or minor release, and the [changelog](CHANGELOG.md) says so under **Security** or **Fixed**.

| Version | Supported |
| --- | --- |
| latest minor (0.x) | yes |
| older | no: upgrade |

## Reporting a vulnerability

Report it privately through GitHub: open the repository's **Security** tab and choose **Report a vulnerability** ([direct link](https://github.com/dmitrymomot/go-router/security/advisories/new)). Do not open a public issue or pull request for it.

Include what you can of:

- the package and the version or commit,
- what an attacker controls and what they gain,
- a minimal program or test that shows it.

You should get an answer within 7 days. Once a fix is ready, it is released together with a GitHub security advisory that credits you, unless you ask not to be named.

## Scope

In scope: every package of this module, including how its defaults behave in a deployment the documentation describes (see [the production checklist](docs/production.md)).

Out of scope: a weakness that needs a configuration the documentation warns against, such as trusting `X-Forwarded-*` from any peer with `RealIPConfig.Leftmost`, and bugs in the Go standard library, which go to the [Go security policy](https://go.dev/security/policy).
