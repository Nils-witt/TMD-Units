# Sign-in and tokens

How people and programs authenticate at the units server. The variables are in [Environment variables](environment.md).

## Users and sign-in

Everyone signs in at the OpenID Connect provider (Keycloak, Authentik, Entra ID, Dex, …); the server has no passwords of its own. The web UI signs in itself (authorization code flow with PKCE, [oidc-client-ts](https://github.com/authts/oidc-client-ts)), reading the provider and client from the public `GET /ui-config`, and sends the access token with every request. Register `OIDC_CLIENT_ID` at the provider as a **public** client (no secret) with:

- the redirect URI `https://<host>/callback` and the post-logout redirect URI `https://<host>/login`;
- the scopes in `OIDC_SCOPES` (default `openid profile email offline_access`); `offline_access` gets the refresh token the UI renews its tokens with;
- access tokens that are JWTs with the client ID in `aud` (or set `OIDC_AUDIENCE` to what they carry), ideally with the groups claim (`OIDC_GROUPS_CLAIM`);
- the back-channel logout URI `https://<host>/api/auth/backchannel-logout`, if the provider supports it.

The UI's Content-Security-Policy allows it to connect to the provider's origins (discovery, token and userinfo endpoints).

A token's subject (`sub`) resolves to an account, created on first use and named after the `preferred_username` claim (or the email, or the subject). Anyone who can sign in at the provider gets an account, so restrict access to the client at the provider if needed. Accounts of earlier versions with a password, but not linked to the provider, can no longer sign in; administrators can delete them.

Groups are synced from the provider: each access token that carries the `OIDC_GROUPS_CLAIM` claim (default `groups`) makes the user a member of exactly those groups, creating groups seen for the first time; a token without the claim leaves them alone. Groups are kept after their last member leaves. Administrators see them on the read-only **Groups** page and as chips on the **Users** page. Some providers only send groups when asked for them: add `groups` to `OIDC_SCOPES` (Dex), or a groups mapper to the client (Keycloak).

Set `ADMIN_GROUP` to a group name: its members get the administrator role, and everyone else signing in through the provider loses it. The Users page then locks the role of provider accounts. Without `ADMIN_GROUP` the server logs a warning, and only existing administrators can grant the role. Administrators manage accounts on the **Users** page: grant or revoke the administrator role (where `ADMIN_GROUP` doesn't decide it), manage service accounts' API tokens and delete accounts. They can't remove their own role or delete their own account.

## Client certificates

Behind a reverse proxy that verifies client certificates, a request without a token acts as the account the certificate names (`PROXY_AUTH_HEADER`, `PROXY_AUTH_MATCH`), and the web UI signs in with it by itself when there is no session of the provider. Such a session shows **Sign in with SSO** instead of **Logout** in the account menu; managing API tokens needs that sign-in. After a logout from the provider the UI goes on with the certificate. The setup and the rules are in [Reverse proxy](../external/reverse-proxy.md#client-certificates-mtls).

## API tokens

Signed-in users issue themselves API tokens (`tmd_units_api_…`) under **API tokens** in the account menu, or at `/api/tokens`, for devices and scripts: a token acts as its user, with a name and an expiry of the user's choice (or none). Members of `ADMIN_GROUP` (from the access token's groups claim) issue tokens to service accounts on the **Users** page (**New service account**), or at `/api/service-accounts/{name}/tokens`: a service account `service:<name>` is another program, acting as an account without administrator rights that is created on the first use of one of its tokens. A service account created with **Only receive notifications** is a notification receiver: its tokens open only the [stream of notifications](../user/notifications.md#receiving-notifications-in-other-systems), and everything else answers 403. Tokens are managed only after a sign-in at the provider, never with a token. The server keeps only their hashes; a token is shown once, when it is created.

A user's tokens stop working when their account is deleted, or, with `AMQP_URL` set, when the identity provider's sync reports the user disabled or deleted (tmd-kit's userbus, fanout exchange `tmd.users`, queue `tmd.users.units`). The token routes and their storage come from tmd-kit's `tokens`, the same in every TMD service. Tokens issued by earlier versions (signed with `JWT_SECRET`) no longer work; see [Upgrading](../operations/upgrading.md).

## Access tokens of other applications

Other applications' users can call the API with their own access tokens, as `Authorization: Bearer <access token>` (or as the WebSocket subprotocol token):

- `OIDC_TRUSTED_ISSUERS`: comma-separated issuers whose access tokens get full access, if they carry `OIDC_AUDIENCE` (by default the client ID).
- `OIDC_READONLY_ISSUERS`: comma-separated issuers whose access tokens, for any audience, may only make GET and HEAD requests, and never reach the administrator routes. In the TMD stack, Universam's (the SPA's) issuer.

Every issuer is discovered at startup (`/.well-known/openid-configuration`, within `OIDC_DISCOVERY_TIMEOUT`). A token must name one of them in `iss`, be signed with one of that issuer's published keys (its JWKS), and be unexpired. It must also carry `scope` and `azp` (or `client_id`), which Authentik sends since 2025.10, and `iat`, and be valid for `OIDC_MAX_TOKEN_LIFETIME` (24 hours) at most. ID tokens are rejected, and so are opaque (non-JWT) access tokens.

Accounts are keyed by `sub` alone, not by issuer, so the same subject arriving from any of these issuers is one account. **Only trust issuers that share one subject namespace** (e.g. the same identity provider reachable under several issuer URLs): any trusted issuer can act as any account whose `sub` it can put into a token. If several accounts are already linked to the same subject, the oldest one is used. A verified token is reused for up to a minute before it is checked again.

## Back-channel logout

When a user's session at the provider ends, the provider can post a logout token to `POST /api/auth/backchannel-logout` (OpenID Connect Back-Channel Logout 1.0). The server then refuses that user's (or that provider session's) access tokens issued before it, remembers the logout for `OIDC_LOGOUT_RETENTION` (longer than `OIDC_MAX_TOKEN_LIFETIME` and the API's `OFFLINE_PASS_TTL`) and, with `AMQP_URL` set, shares it with the other TMD services over the fanout exchange `AMQP_LOGOUT_EXCHANGE` (default `oidc.logout`, tmd-kit `logoutbus`), and applies theirs. Open unit event streams are not closed; they end when they reconnect with the refused token.
