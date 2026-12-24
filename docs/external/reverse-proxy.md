# Reverse proxy

The server speaks plain HTTP. In production, put it behind a reverse proxy
that terminates TLS, and don't expose its port anywhere else: every request
carries a bearer token or, behind an [mTLS proxy](#client-certificates-mtls),
the name of a client certificate. Coming from a release with local sign-in, see
[Upgrading](../operations/upgrading.md#to-the-oidc-only-release) for what changed.

The web UI signs in at the OpenID Connect provider itself (authorization code
flow with PKCE) and sends the provider's access tokens; the server has no
sign-in, callback or refresh routes of its own. The UI's own routes are
`/callback`, where the provider sends the browser back after sign-in, and
`/login`, where it lands after sign-out. Both are served like any other page
of the UI.

## Must

- **Terminate TLS** and redirect HTTP to HTTPS. Register the UI's
  `https://<host>/callback` as the redirect URI and `https://<host>/login` as
  the post-logout redirect URI of the `OIDC_CLIENT_ID` client with your
  provider.
- **Let the provider reach `POST /api/auth/backchannel-logout`**, if it sends
  back-channel logouts: register `https://<host>/api/auth/backchannel-logout`
  as the client's back-channel logout URI. The path needs no token.
- **Set `X-Forwarded-For`** (or `X-Real-IP`) to the client address and list
  the proxy in `TRUSTED_PROXIES`. The client is taken from the rightmost
  `X-Forwarded-For` entry that isn't a trusted proxy; the headers are ignored
  from anyone else. Without it, the logs and the audit log show the proxy.
- **Pass WebSocket upgrades on `/api/units/events` and `/api/notifications/events`**
  with a long idle timeout (e.g. 1 h). The UI, the TMD API and sync remotes keep
  the first open to follow unit changes, third-party systems the second to
  receive notifications.
- **Allow request bodies of 4 MiB** for the CSV import (`POST /api/units/csv`);
  JSON bodies are capped at 1 MiB.
- **Preserve `Host`, pass `OPTIONS` through and add no `Access-Control-*`
  headers**: the server answers CORS itself (`CORS_ALLOWED_ORIGINS`).
- **Clear `PROXY_AUTH_HEADER`** (e.g. `X-SSL-Client-CN`) in what clients send,
  if it is set: whoever gets it through signs in as anyone. Only the mTLS proxy
  sets it ([Client certificates](#client-certificates-mtls)).
- **Rate limit** (below).
- **Pass `/api/osmand` without a token** (below).
- **With `INSTANCE_ROLE`, pass `/api/replica/` through** with its
  `Authorization` header, a read timeout above 30 s (`/batches` waits for
  changes) and no authentication or response size limit of the proxy's own.
  The [caches](../operations/caches.md) sign their requests.

## Should

- Send `Strict-Transport-Security`; the server sets its own
  Content-Security-Policy but no HSTS.
- Use `GET /health` as the health check, and `GET /ready` to decide whether
  to send requests (503 while the database is unreachable or the server is
  stopping). `GET /api/health` is gone.
- Not cache `/api/`. The UI's hashed assets may be cached.

## Rate limiting

The server limits only `/api/osmand` itself ([Tracking apps](#tracking-apps)). Limit the rest by client IP on the proxy:

| Routes | Limit |
| --- | --- |
| `/ui-config`, `/api/auth/backchannel-logout` (no token needed) | Strict, e.g. 30 per minute, burst 10 |
| `POST /api/units/csv` | Moderate |
| `/api/osmand` (no token; the server limits it) | None, or generous |
| Everything else | Generous: devices report positions often, and dispatch systems send notifications in bursts |

Units that report positions from one network (e.g. a vehicle gateway) share
one IP; give that address a higher limit or exempt it.

## Tracking apps

Tracking apps report positions with `GET` or `POST /api/osmand`
([Tracking apps](../user/tracking-apps.md)). The route needs no bearer token:
the unit's tracking key in the `id` query parameter authenticates it.

- **Keep the query string out of the access log** for this path: it carries
  the key. Log `$uri`, not `$request` or `$request_uri`, or turn the access log
  off for it. The server itself logs only the path.
- **Leave its rate limiting to the server**, or limit it generously: the
  server limits unknown keys per client address and reports per key. Phones
  on one mobile network often share an address. That needs the client address,
  so set `X-Forwarded-For` and `TRUSTED_PROXIES` as above.
- Bodies are at most 64 KiB; HEAD gets a 404.

## Example (nginx)

```nginx
limit_req_zone $binary_remote_addr zone=units_auth:10m rate=30r/m;
limit_req_zone $binary_remote_addr zone=units_api:10m  rate=50r/s;
limit_req_status 429;

log_format path_only '$remote_addr [$time_local] "$request_method $uri" $status';

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl;
    http2 on;
    server_name units.example.com;
    # ssl_certificate, ssl_certificate_key ...

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    client_max_body_size 5m;

    proxy_http_version 1.1;
    proxy_set_header Host              $host;
    proxy_set_header X-Forwarded-For   $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade           $http_upgrade;
    proxy_set_header Connection        $connection_upgrade;
    proxy_set_header X-SSL-Client-CN   "";   # never from the client

    location ~ ^/(ui-config|api/auth/backchannel-logout)$ {
        limit_req zone=units_auth burst=10 nodelay;
        proxy_pass http://units:8080;
    }

    # The key is in the query string: log the path only.
    location = /api/osmand {
        access_log /var/log/nginx/units_osmand.log path_only;
        proxy_pass http://units:8080;
    }

    location ~ ^/api/(units|notifications)/events$ {
        proxy_pass http://units:8080;
        proxy_read_timeout 1h;
        proxy_send_timeout 1h;
    }

    location / {
        limit_req zone=units_api burst=200 nodelay;
        proxy_pass http://units:8080;
    }
}

server {
    listen 80;
    return 301 https://$host$request_uri;
}
```

With Traefik (as in the TMD compose stack), Traefik sets the forwarded headers
and passes WebSockets itself; add a `rateLimit` middleware (and a stricter one
on a separate router for `/ui-config` and `/api/auth/backchannel-logout`) and a `headers` middleware that clears `X-SSL-Client-CN` and sends HSTS.

## Client certificates (mTLS)

Users with a client certificate reach the server through a proxy that verifies
the certificate and names the client, the same way as at the API, the tile
server and address-serv. The web UI, opened at that proxy, signs them in with
the certificate, without the provider:

```nginx
# The CN alone. $ssl_client_s_dn starts with the most specific attribute; a
# subject that doesn't start with a plain CN names nobody.
map $ssl_client_s_dn $ssl_client_cn {
    default "";
    "~^CN=(?<cn>[^,+\x5c]+)(?:[,+]|$)" $cn;
}

server {
    listen 443 ssl;
    server_name mtls.units.example.com;
    ssl_verify_client on;
    ssl_client_certificate /etc/nginx/client-ca.pem;

    location / {
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-SSL-Client-CN $ssl_client_cn;  # always overwritten
        proxy_http_version 1.1;                           # WebSockets
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;  # the map in the example above
        proxy_read_timeout 1h;
        proxy_pass http://units:8080;
    }
}
```

The header carries the bare common name (`alice`), not the subject DN
(`CN=alice,O=Example`), which is not parsed. nginx has no variable for
the CN, hence the `map` (in the `http` block). Don't match `CN=` anywhere in
the subject: another attribute's value may contain it.

Set `PROXY_AUTH_HEADER=X-SSL-Client-CN` and this proxy's address in
`TRUSTED_PROXIES`. Every other proxy listed there must clear the header.

- The common name names an account, ignoring case, and the client may do
  everything the account may, with the administrator role as of its last
  access token. A name without an account, or that several have, gets 401.
- The first access token creates the account, so let certificate users sign in
  once with the provider. Its username is the one of that first sign-in.
- With `PROXY_AUTH_MATCH=email` the common name is compared with the accounts'
  email addresses instead. They come from access tokens (not those of
  `OIDC_READONLY_ISSUERS`), so an account is only found after a sign-in since
  the upgrade. Every address must be unique, and users should not be able to
  change their own.
- A user disabled in the directory gets 401 until they sign in with the
  provider again. This needs `AMQP_URL`; without it, revoke the certificate at
  the proxy.
- Token management doesn't accept certificates. In the web UI it asks for a
  sign-in with the provider.
- A bearer token in the request wins over the certificate, and a rejected one
  doesn't fall back to it.
- A browser sends the certificate by itself, for any site. So a write it sends
  for another site gets 401, and the WebSockets (`/api/units/events`,
  `/api/notifications/events`) open only from the server's own origin.
  `CORS_ALLOWED_ORIGINS` doesn't extend that: those apps use tokens. Pass the
  client's `Host` on unchanged, as above: the origin is compared with it.
- An open WebSocket checks every minute that the certificate's user may still
  sign in.
