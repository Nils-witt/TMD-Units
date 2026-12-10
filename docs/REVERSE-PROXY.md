# Reverse proxy

The server speaks plain HTTP. In production, put it behind a reverse proxy
that terminates TLS, and don't expose its port anywhere else: every request
carries a bearer token. Coming from a release with local sign-in, see
[UPGRADING.md](UPGRADING.md#to-the-oidc-only-release) for what changed.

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
- **Pass WebSocket upgrades on `/api/units/events`** with a long idle timeout
  (e.g. 1 h). The UI, the TMD API and sync remotes keep it open to follow unit
  changes.
- **Allow request bodies of 4 MiB** for the CSV import (`POST /api/units/csv`);
  JSON bodies are capped at 1 MiB.
- **Preserve `Host`, pass `OPTIONS` through and add no `Access-Control-*`
  headers**: the server answers CORS itself (`CORS_ALLOWED_ORIGINS`).
- **Rate limit** (below).

## Should

- Send `Strict-Transport-Security`; the server sets its own
  Content-Security-Policy but no HSTS.
- Use `GET /health` as the health check, and `GET /ready` to decide whether
  to send requests (503 while the database is unreachable or the server is
  stopping). `GET /api/health` still answers but is deprecated.
- Not cache `/api/`. The UI's hashed assets may be cached.

## Rate limiting

The server has no rate limiting of its own. Limit by client IP on the proxy:

| Routes | Limit |
| --- | --- |
| `/ui-config`, `/api/auth/backchannel-logout` (no token needed) | Strict, e.g. 30 per minute, burst 10 |
| `POST /api/units/csv` | Moderate |
| Everything else | Generous: devices report positions often, and dispatch systems send alarms in bursts |

Units that report positions from one network (e.g. a vehicle gateway) share
one IP; give that address a higher limit or exempt it.

## Example (nginx)

```nginx
limit_req_zone $binary_remote_addr zone=units_auth:10m rate=30r/m;
limit_req_zone $binary_remote_addr zone=units_api:10m  rate=50r/s;
limit_req_status 429;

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

    location ~ ^/(ui-config|api/auth/backchannel-logout)$ {
        limit_req zone=units_auth burst=10 nodelay;
        proxy_pass http://units:8080;
    }

    location = /api/units/events {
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
on a separate router for `/ui-config` and `/api/auth/backchannel-logout`) and a `headers` middleware for HSTS.
