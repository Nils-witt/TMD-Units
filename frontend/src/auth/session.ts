import type { User as OidcUser } from 'oidc-client-ts';
import type { CertificateProbe } from '../api/ApiClient';
import { isUsable } from '../api/oidc';

/** How the user is signed in: at the OpenID provider, or by the client
 * certificate that the browser presents to the reverse proxy by itself. */
export type SignInMethod = 'oidc' | 'certificate';

/** Whether a stored user is still a session. An expired token is one if it can
 * be renewed: the first request gets a 401 and renews it. */
export function hasOidcSession(user: OidcUser | null | undefined): user is OidcUser {
  return !!user && (!!user.refresh_token || isUsable(user));
}

/** What the login page says after `probe` found no usable certificate, or
 * `fallback` if there simply is none. */
export function certificateMessage(
  probe: CertificateProbe,
  fallback: string | null = null,
): string | null {
  switch (probe.status) {
    case 'accepted':
      return null;
    case 'unknown':
      return 'Your client certificate matches no account on this server. Sign in with SSO instead: the first sign-in creates your account.';
    case 'none':
      return fallback;
  }
}
