import type { User } from '../../api/types';

const SERVICE_PREFIX = 'service:';

/** tmd-kit's service account names (tokens.ServiceOwner). */
export const SERVICE_NAME_PATTERN = /^[a-z][a-z0-9-]{0,62}$/;

/** The service account name of u, or null for any other account: a person's
 * (SSO) or an administrator never acts as one. */
export function serviceAccountName(u: User): string | null {
  if (u.sso || u.isAdmin || !u.username.startsWith(SERVICE_PREFIX)) return null;
  return u.username.slice(SERVICE_PREFIX.length);
}
