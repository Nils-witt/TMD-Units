# Security Policy

## Supported versions

Fixes go into the latest release only. Upgrade to it before reporting, if you can.

| Version | Supported |
| --- | --- |
| Latest `v2.x` release | Yes |
| Older releases | No |
| `main` | Best effort (not a release) |

## Reporting a vulnerability

Report it privately. Don't open a public issue, pull request or discussion.

1. Open the repository's [Security tab](https://github.com/Nils-witt/TMD-Units/security) and choose **Report a vulnerability**. This is [GitHub's private vulnerability reporting](https://github.com/Nils-witt/TMD-Units/security/advisories/new).
2. Describe:
   - the affected version or commit
   - how it is deployed (behind which reverse proxy, with OIDC, trusted applications' tokens, API tokens or RS256 API keys)
   - the steps to reproduce it
   - what an attacker gains
3. A proof of concept helps. Test only against your own deployment, never against someone else's instance or data.

You can expect:

- An acknowledgement within 7 days.
- An assessment, and either a fix plan or the reason it is not treated as a vulnerability.
- Updates in the advisory until it is resolved.
- A fix released as a new version, then the advisory published. You are credited in it unless you ask not to be.

Please keep the report confidential until the advisory is published.

## Scope

In scope is this repository: the units server (`cmd/units`) with its embedded web UI, the Docker image `ghcr.io/nils-witt/tmd-units` and the release binaries. That includes, for example:

- authentication and authorization: OIDC tokens, trusted applications' tokens, API tokens, RS256 API keys, service accounts, the admin group
- changing a unit's status or position, or sending alarms, without the permission
- sync between instances: forging a signed sync, or a remote instance writing beyond the mirrored units
- the WebSocket at `/api/units/events`, CSV import and export
- cross-site scripting in the web UI, and data leaking through errors, logs or the audit log

Out of scope:

- Issues that need a misconfigured deployment, such as forwarded headers trusted from any peer. See [the reverse proxy guide](docs/external/reverse-proxy.md) for the required setup.
- Vulnerabilities in dependencies without a way to reach them through the server. Dependabot and `govulncheck` cover those.
- Denial of service by volume. Rate limiting is the reverse proxy's job.
- The rest of the TMD stack: the other TMD services, which have their own repositories: the API (TMD-API), the SPA (TMD-SPA), tmd-kit (TMD-Kit), the tile server (TMD-Tiles), address-serv (TMD-Address) and address-collectors. Report to the repository concerned. If you are unsure which one, report here.
