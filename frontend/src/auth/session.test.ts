import { describe, expect, it } from 'vitest';
import { User as OidcUser } from 'oidc-client-ts';
import type { User } from '../api/types';
import { certificateMessage, hasOidcSession } from './session';

const user = (expiresIn: number, refreshToken?: string) =>
  new OidcUser({
    access_token: 'at',
    token_type: 'Bearer',
    refresh_token: refreshToken,
    profile: { sub: 'sub-1', iss: 'https://idp.example', aud: 'units', exp: 0, iat: 0 },
    expires_at: Math.floor(Date.now() / 1000) + expiresIn,
  });

describe('hasOidcSession', () => {
  it('needs a token that is valid or can be renewed', () => {
    expect(hasOidcSession(user(300))).toBe(true);
    expect(hasOidcSession(user(-10, 'rt'))).toBe(true);
    expect(hasOidcSession(user(-10))).toBe(false);
    expect(hasOidcSession(null)).toBe(false);
    expect(hasOidcSession(undefined)).toBe(false);
  });
});

describe('certificateMessage', () => {
  it('explains a certificate without an account, else keeps the fallback', () => {
    const accepted = { status: 'accepted', user: { username: 'ada' } as User } as const;
    expect(certificateMessage({ status: 'unknown' }, 'expired')).toContain('matches no account');
    expect(certificateMessage({ status: 'none' }, 'expired')).toBe('expired');
    expect(certificateMessage({ status: 'none' })).toBeNull();
    expect(certificateMessage(accepted, 'expired')).toBeNull();
  });
});
