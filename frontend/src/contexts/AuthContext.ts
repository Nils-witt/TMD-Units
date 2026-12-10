import { createContext } from 'react';
import type { User } from '../api/types';

export interface AuthState {
  /** The signed-in account as this server knows it (GET /api/auth/me), or
   * null with no session. */
  user: User | null;
  isAuthenticated: boolean;
  /** Signed in at the provider, but this server's account is still being
   * loaded: neither signed in nor out yet. */
  loading: boolean;
  /** The current access token, read when a request is sent. Stable across
   * renders and always current, even right after a renewal. */
  getToken: () => string | null;
  /** Set when the session ended on its own (expired and could not be
   * renewed, or refused by the server), so the login page can say why.
   * Cleared by `login` and `logout`. */
  sessionMessage: string | null;
  /** Sends the browser to the OpenID provider; after signing in the user
   * comes back to `from` (an app path) via the callback route. */
  login: (from?: string | null) => Promise<void>;
  /** Finishes the sign-in on the callback route; resolves the app path the
   * user started from. */
  completeLogin: () => Promise<string | null>;
  /** Ends the session on the user's request, and at the provider if it
   * supports that. */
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
