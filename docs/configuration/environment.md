# Environment variables

The server reads its configuration from environment variables, and from a `.env` file in the working directory if there is one (real environment variables take precedence). The `Config` struct in [`internal/config`](https://github.com/Nils-witt/TMD-Units/tree/main/internal/config) defines them, and the server refuses to start when a value is missing or invalid. [`.env.example`](https://github.com/Nils-witt/TMD-Units/blob/main/.env.example) lists every variable; a test keeps it and the table below in step with `Config`.

At startup the server logs every variable it reads, one `config` record each at level `info`, with its value or the default that applies. Secrets are masked: passwords in URLs, and variables named `*_SECRET`, `*_TOKEN`, `*_PASSWORD` or `*_KEY`, show at most their last five characters.

Variables of earlier versions that are no longer read (`ADDR`, `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `SESSION_TTL`, `COOKIE_SECURE`, `JWT_SECRET`, `OIDC_ISSUER_URL`, `OIDC_CLIENT_SECRET`, `OIDC_REDIRECT_URL`, `OIDC_DISPLAY_NAME`, `OIDC_ADMIN_GROUP`, `OIDC_EXTRA_SCOPES`, `OIDC_ACCESS_TOKEN_AUDIENCE`, `OIDC_ACCESS_TOKEN_ISSUERS`) are logged as a warning at startup, with what replaced them.

Set `INSTANCE_NAME` to label the deployment (e.g. `Kreis Nord`); it replaces the product name in the header. The browser tab title names the page and the application, as in every TMD UI: `Units - Units - TMD`.

The map style is a runtime setting ([Settings](../runtime/settings.md)).

To let other web apps (such as [MapExplorer](https://github.com/Nils-witt/MapExplorer)) use the API from the browser, set `CORS_ALLOWED_ORIGINS` to their origins, comma-separated (e.g. `https://maps.example.com,http://localhost:5173`). The API then answers CORS requests from them; everyone else stays same-origin only. (The WebSockets don't check the origin of a client with a token.) Write each origin as the browser sends it: scheme and host, a port only if it's not the default. Wildcards are rejected. Those apps authenticate with bearer tokens only (credentialed requests aren't allowed), typically access tokens from their own sign-in: list their issuers in `OIDC_TRUSTED_ISSUERS` or `OIDC_READONLY_ISSUERS` to accept those tokens. Client certificates work only on the server's own origin.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its addresses (comma-separated IPs or CIDRs, e.g. `10.0.0.0/8,::1`) so logs show the real client IP. For requests from those addresses the client is taken from `X-Forwarded-For` (the rightmost entry that isn't a trusted proxy) or `X-Real-IP`; the headers are ignored from anyone else, so they can't be spoofed.

The unit position history is kept forever unless `POSITION_HISTORY_RETENTION` is set to a duration (e.g. `720h` for 30 days); older positions are then deleted hourly, except each unit's newest one.

| Variable | Default | Description |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Listen address |
| `DATABASE_URL` | required | PostgreSQL connection string, e.g. `postgres://app:app@localhost:5432/app?sslmode=disable` |
| `INSTANCE_NAME` | empty | Deployment name in the header |
| `LOG_LEVEL` | `info` | Minimum log level: `debug`, `info`, `warn` or `error` |
| `LOG_FORMAT` | `json` | Log output format: `json` or `text` |
| `KEYS_DIR` | `./data/keys` | Server UUID and RSA key pair for sync |
| `TRUSTED_PROXIES` | empty | IPs/CIDRs of reverse proxies whose `X-Forwarded-For`/`X-Real-IP` name the client, and from which `PROXY_AUTH_HEADER` is accepted |
| `PROXY_AUTH_HEADER` | empty (off) | Header in which an mTLS proxy names a verified client by its certificate's common name (the CN alone, not the subject DN), e.g. `X-SSL-Client-CN`; such requests act as the account it names. Requires `TRUSTED_PROXIES` ([Client certificates](../external/reverse-proxy.md#client-certificates-mtls)) |
| `PROXY_AUTH_MATCH` | `username` | What that name is compared with, ignoring case: `username` or `email` |
| `CORS_ALLOWED_ORIGINS` | empty (same-origin only) | Origins of other web apps allowed to call the API |
| `AUDIT_LOG_RETENTION` | `0` | How long audit log entries are kept, e.g. `2160h`; `0` keeps them forever |
| `POSITION_HISTORY_RETENTION` | `0` | How long positions are kept, `0` forever; each unit's newest one always stays |
| `OIDC_ISSUER` | required | The OpenID Connect provider (issuer URL) the web UI signs in at |
| `OIDC_CLIENT_ID` | required | The public client the web UI signs in with. Also the audience of back-channel logout tokens |
| `OIDC_AUDIENCE` | the value of `OIDC_CLIENT_ID` | The one audience the access tokens of `OIDC_ISSUER` and `OIDC_TRUSTED_ISSUERS` must carry |
| `OIDC_SCOPES` | `openid profile email offline_access` | Space-separated scopes the web UI asks for |
| `OIDC_GROUPS_CLAIM` | `groups` | Claim the group membership and `ADMIN_GROUP` are read from |
| `OIDC_TRUSTED_ISSUERS` | empty | Comma-separated issuers of other applications whose access tokens (for `OIDC_AUDIENCE`) get full access |
| `OIDC_READONLY_ISSUERS` | empty | Comma-separated issuers whose access tokens, for any audience, may only make GET and HEAD requests, never on admin routes. In the TMD stack, Universam's (the SPA's) |
| `OIDC_DISCOVERY_TIMEOUT` | `15s` | How long the discovery of every issuer at startup may take |
| `OIDC_MAX_TOKEN_LIFETIME` | `24h` | Access tokens valid for longer are refused, as a logout that revokes them would be forgotten too early |
| `OIDC_CACHE_DIR` | empty (`KEYS_DIR`/oidc on a cache) | Keeps the discovery documents and signing keys, so the server starts while the provider cannot be reached. Whoever can write there can forge tokens |
| `ADMIN_GROUP` | empty | Group whose members are administrators |
| `TOKEN_MAX_LIFETIME` | `8760h` | How long an API token may be valid (a year), and is without an expiry. `0` allows tokens that never expire |
| `TOKEN_LOGIN_MAX_AGE` | `15m` | How recently a user must have signed in at the provider (`auth_time`) to issue an API token. `0` does not ask, for a provider that does not say |
| `RATE_LIMIT_AUTH_FAILURES_PER_MINUTE` | `60` | Different credentials of one client address (an IPv6 /64) that may be rejected in a minute, per instance, before it gets 429. Credentials accepted within the last hour still work. Behind a reverse proxy it needs `TRUSTED_PROXIES`. `0` disables |
| `OIDC_LOGOUT_RETENTION` | `48h` | How long a logout is remembered; at least 5 minutes longer than `OIDC_MAX_TOKEN_LIFETIME` and the API's `OFFLINE_PASS_TTL` (the server checks the first only) |
| `AMQP_LOGOUT_EXCHANGE` | `oidc.logout` | Fanout exchange the back-channel logouts are shared on |
| `AMQP_LOGOUT_QUEUE` | `oidc.logout.units` | This service's queue on it, shared by its instances |
| `AMQP_URL` | empty (off) | RabbitMQ for service discovery, sharing back-channel logouts and shutting out disabled users (tokens and client certificates) |
| `SERVICE_DISCOVERY_SECRET` | empty (off) | Secret shared by the TMD services, at least 32 bytes |
| `SERVICE_URL` | empty | URL the other services reach this server at, e.g. `http://units:8080` |
| `SERVICE_TOKEN_CLIENTS` | `api` | Services that get an API token over service discovery |
| `SERVICE_TOKEN_TTL` | `168h` | Lifetime of those tokens (at least `1h`) |
| `SERVICE_ANNOUNCE_INTERVAL` | `1m` | How often the server announces itself |
| `INSTANCE_ROLE` | empty | `cloud` or `cache`, in a stack with [read-only caches](../operations/caches.md) |
| `INSTANCE_KEYS_DIR` | empty | The API's `KEYS_DIR`, mounted read-only. Required with a role |
| `INSTANCE_API_URL` | empty | Where this server reaches the API of its own stack, e.g. `http://api:8080`. Required with a role |
| `CLOUD_URL` | empty | The origin of the cloud's units server. Required on a cache, like the next two |
| `CLOUD_SERVER_ID` | empty | The server ID the cloud's API logs at startup |
| `CLOUD_PUBLIC_KEY_FILE` | empty | A PEM file with the public key the cloud's API logs at startup |
| `REPLICA_ALLOW_HTTP` | `false` | Lets a cache follow `http://` URLs, for development: the data crosses the network readable |

Behind a reverse proxy, see [Reverse proxy](../external/reverse-proxy.md) for `TRUSTED_PROXIES` and what the proxy must do.
