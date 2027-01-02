import { createContext } from 'react';
import type { User } from '../api/types';
import type { SignInMethod } from '../auth/session';

export interface AuthState {
  /** The signed-in account as this server knows it (GET /api/auth/me), or
   * null with no session. */
  user: User | null;
  isAuthenticated: boolean;
  /** How the user is signed in, or null with no session. */
  method: SignInMethod | null;
  /** Signed in at the provider, but this server's account is still being
   * loaded, or the server is being asked whether a client certificate signs
   * the user in: neither signed in nor out yet. */
  loading: boolean;
  /** The current access token, read when a request is sent; null in a session
   * by client certificate, whose requests need none. Stable across renders and always current, even right after a renewal. */
  getToken: () => string | null;
  /** Set when the session ended on its own (expired and could not be
   * renewed, or refused by the server), so the login page can say why.
   * Cleared by `login` and `logout`. */
  sessionMessage: string | null;
  /** Sends the browser to the OpenID provider; after signing in the user
   * comes back to `from` (an app path) via the callback route. With `fresh`
   * the provider asks for the credentials even if its own session is still
   * good: what the server wants to have seen recently to issue a token. */
  login: (from?: string | null, fresh?: boolean) => Promise<void>;
  /** Finishes the sign-in on the callback route; resolves the app path the
   * user started from. */
  completeLogin: () => Promise<string | null>;
  /** Ends the OIDC session on the user's request, and at the provider if it
   * supports that. The user goes on with the client certificate, if any. */
  logout: () => Promise<void>;
  /** Renews the access token with the refresh token. Concurrent calls share
   * one renewal. Resolves false if there is nothing to renew with or the
   * provider refused; rejects on a transient failure (offline), which
   * leaves the session alone. Stable across renders. */
  refreshSession: () => Promise<boolean>;
  /** Ends a session the server no longer accepts and remembers why in
   * `sessionMessage`. Does nothing if there is no session. Stable across
   * renders. */
  expireSession: () => void;
}

export const AuthContext = createContext<AuthState | null>(null);
