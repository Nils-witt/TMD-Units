import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ErrorResponse, type User as OidcUser, type UserManager } from 'oidc-client-ts';
import { Alert, Box, Button, Stack } from '@mui/material';
import { ApiClient, fetchUIConfig, probeCertificate } from '../api/ApiClient.ts';
import { createUserManager, isUsable } from '../api/oidc.ts';
import type { User } from '../api/types.ts';
import { certificateMessage, hasOidcSession, type SignInMethod } from '../auth/session.ts';
import RouteFallback from '../components/RouteFallback.tsx';
import { errorMessage } from '../lib/errors.ts';
import { ROUTES } from '../routes.ts';
import { AuthContext, type AuthState } from './AuthContext.ts';

interface LoginState {
  from?: string | null;
}

/** How a renewal ended: a new token is in place, the provider refused (the
 * session is over), or it failed for a reason that may pass (offline). */
type Renewal = 'renewed' | 'refused' | 'failed';

/** The server's account for the provider subject `sub`. */
interface Account {
  sub: string;
  user: User;
}

/** Background renewal starts this long before the access token expires. */
const RENEW_BEFORE_EXPIRY_S = 60;
/** Backoff for failed background renewals: doubles from base up to max. */
const RETRY_BASE_MS = 5_000;
const RETRY_MAX_MS = 5 * 60_000;
/** setTimeout fires immediately for delays past 2^31-1 ms. */
const MAX_TIMEOUT_MS = 2 ** 31 - 1;

function ErrorScreen({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <Box className="route-fallback">
      <Stack spacing={2}>
        <Alert severity="error">{message}</Alert>
        <Button onClick={onRetry}>Try again</Button>
      </Stack>
    </Box>
  );
}

/** Loads the server's OIDC settings, then provides the session (see
 * AuthState). */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [manager, setManager] = useState<UserManager | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    fetchUIConfig()
      .then((config) => {
        if (!cancelled) setManager(createUserManager(config));
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(`The sign-in settings could not be loaded: ${errorMessage(err)}`);
      });
    return () => {
      cancelled = true;
    };
  }, [attempt]);

  const retry = () => {
    setError(null);
    setAttempt((n) => n + 1);
  };

  if (error) return <ErrorScreen message={error} onRetry={retry} />;
  if (!manager) return <RouteFallback />;
  return <SessionProvider manager={manager}>{children}</SessionProvider>;
}

function SessionProvider({ manager, children }: { manager: UserManager; children: ReactNode }) {
  const queryClient = useQueryClient();
  // undefined until the stored user has been read.
  const [oidcUser, setOidcUserState] = useState<OidcUser | null | undefined>(undefined);
  // Mirrors `oidcUser` synchronously: the API client reads the token right
  // after a renewal resolves, before React has re-rendered.
  const oidcUserRef = useRef<OidcUser | null>(null);
  const setOidcUser = useCallback((next: OidcUser | null) => {
    oidcUserRef.current = next;
    setOidcUserState(next);
  }, []);
  const [account, setAccount] = useState<Account | null>(null);
  const [accountError, setAccountError] = useState<string | null>(null);
  const [accountAttempt, setAccountAttempt] = useState(0);
  // The account the client certificate signs in, null for none, undefined
  // while the server is being asked. Only asked without an OIDC session.
  const [certificateUser, setCertificateUserState] = useState<User | null | undefined>(undefined);
  const certificateUserRef = useRef<User | null | undefined>(undefined);
  const setCertificateUser = useCallback((next: User | null | undefined) => {
    certificateUserRef.current = next;
    setCertificateUserState(next);
  }, []);
  const [sessionMessage, setSessionMessage] = useState<string | null>(null);
  const renewalInFlight = useRef<Promise<Renewal> | null>(null);

  /** Signs in with the client certificate if the server accepts it. Otherwise
   * the login page says why, or `message` if there is no certificate. */
  const tryCertificate = useCallback(
    async (message: string | null, isStale: () => boolean = () => false) => {
      let user: User | null = null;
      let shown: string | null;
      try {
        const probe = await probeCertificate();
        if (probe.status === 'accepted') user = probe.user;
        shown = certificateMessage(probe, message);
      } catch (err) {
        shown = message ?? `Could not check for a client certificate: ${errorMessage(err)}`;
      }
      if (isStale()) return;
      setSessionMessage(shown);
      setCertificateUser(user);
    },
    [setCertificateUser],
  );

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      const stored = await manager.getUser().catch(() => null);
      if (cancelled) return;
      // An unusable token must not be sent: it would win over the certificate.
      setOidcUser(hasOidcSession(stored) ? stored : null);
      // The callback page is about to complete an OIDC sign-in.
      if (hasOidcSession(stored) || window.location.pathname === ROUTES.callback) {
        setCertificateUser(null);
        return;
      }
      await tryCertificate(null, () => cancelled);
    })();
    const onLoaded = (loaded: OidcUser) => setOidcUser(loaded);
    const onUnloaded = () => setOidcUser(null);
    manager.events.addUserLoaded(onLoaded);
    manager.events.addUserUnloaded(onUnloaded);
    return () => {
      cancelled = true;
      manager.events.removeUserLoaded(onLoaded);
      manager.events.removeUserUnloaded(onUnloaded);
    };
  }, [manager, setOidcUser, setCertificateUser, tryCertificate]);

  const endSession = useCallback(async () => {
    await manager.removeUser();
    setOidcUser(null);
    setAccount(null);
    // Cached API data belongs to the user who fetched it: without this the
    // next sign-in would briefly see the previous user's data.
    queryClient.clear();
  }, [manager, queryClient, setOidcUser]);

  const getToken = useCallback(() => oidcUserRef.current?.access_token ?? null, []);

  const renew = useCallback((): Promise<Renewal> => {
    renewalInFlight.current ??= (async (): Promise<Renewal> => {
      const current = await manager.getUser();
      if (!current?.refresh_token) return 'refused';
      try {
        // With a refresh token this is a plain token request, no iframe.
        const renewed = await manager.signinSilent();
        return isUsable(renewed) ? 'renewed' : 'refused';
      } catch (err) {
        // An error answer from the provider (e.g. invalid_grant) means the
        // refresh token is no good; anything else (offline, timeout) may pass.
        return err instanceof ErrorResponse ? 'refused' : 'failed';
      }
    })().finally(() => {
      renewalInFlight.current = null;
    });
    return renewalInFlight.current;
  }, [manager]);

  const refreshSession = useCallback(async () => {
    const result = await renew();
    if (result === 'failed') throw new Error('could not reach the identity provider');
    return result === 'renewed';
  }, [renew]);

  /** Ends the OIDC session and goes on with the client certificate, or shows
   * `message` on the login page. */
  const endSessionFor = useCallback(
    (message: string) => {
      // Cleared at once, so that further failures don't end the session again.
      setOidcUser(null);
      setCertificateUser(undefined);
      void endSession().finally(() => tryCertificate(message));
    },
    [endSession, setOidcUser, setCertificateUser, tryCertificate],
  );

  const expireSession = useCallback(() => {
    // Late failures of requests from a session that already ended (logout,
    // or a previous expiry) must not announce an expiry that didn't happen.
    if (oidcUserRef.current) {
      endSessionFor('Your session has expired. Please sign in again.');
      return;
    }
    if (certificateUserRef.current) {
      setCertificateUser(null);
      queryClient.clear();
      setSessionMessage('The server no longer accepts your client certificate.');
    }
  }, [endSessionFor, queryClient, setCertificateUser]);

  const sub = hasOidcSession(oidcUser) ? oidcUser.profile.sub : null;

  // The roles and the id come from this server's account, not the token:
  // load it once per signed-in subject, not on every renewal.
  useEffect(() => {
    if (!sub) return;
    let cancelled = false;
    // Its own client: a refused token is handled here, not as an expiry.
    const api = new ApiClient({ getToken, refreshSession });
    api
      .me()
      .then((me) => {
        if (cancelled) return;
        if (me) {
          setAccount({ sub, user: me });
          return;
        }
        endSessionFor('This server did not accept your sign-in. Please contact an administrator.');
      })
      .catch((err: unknown) => {
        if (!cancelled) setAccountError(`Your account could not be loaded: ${errorMessage(err)}`);
      });
    return () => {
      cancelled = true;
    };
  }, [sub, accountAttempt, getToken, refreshSession, endSessionFor]);

  // Background refresh: renew shortly before the access token expires, so
  // requests rarely hit a 401 and an idle tab keeps its session. Failed
  // attempts are retried with backoff until the provider refuses. Timers
  // stall while the device sleeps, so waking up or coming back online
  // re-checks right away. A renewal loads a new user, which reschedules.
  useEffect(() => {
    const expiresAt = oidcUser?.expires_at;
    if (!oidcUser?.refresh_token || expiresAt === undefined) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let failures = 0;
    let stopped = false;

    const untilDue = () => Math.max(0, (expiresAt - RENEW_BEFORE_EXPIRY_S) * 1000 - Date.now());
    const schedule = (ms: number) => {
      clearTimeout(timer);
      timer = setTimeout(() => void run(), Math.min(ms, MAX_TIMEOUT_MS));
    };
    const run = async () => {
      if (untilDue() > 0 && failures === 0) {
        // A clamped or early wake-up: not due yet.
        schedule(untilDue());
        return;
      }
      const result = await renew();
      if (stopped || result === 'renewed') return;
      if (result === 'refused') {
        expireSession();
        return;
      }
      failures++;
      schedule(Math.min(RETRY_BASE_MS * 2 ** (failures - 1), RETRY_MAX_MS));
    };
    const onWake = () => {
      if (document.visibilityState !== 'visible') return;
      if (failures > 0 || untilDue() === 0) schedule(0);
    };

    schedule(untilDue());
    document.addEventListener('visibilitychange', onWake);
    window.addEventListener('online', onWake);
    return () => {
      stopped = true;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', onWake);
      window.removeEventListener('online', onWake);
    };
  }, [oidcUser, renew, expireSession]);

  const login = useCallback(
    async (from?: string | null, fresh = false) => {
      setSessionMessage(null);
      await manager.signinRedirect({
        state: { from: from ?? null } satisfies LoginState,
        ...(fresh ? { prompt: 'login' } : {}),
      });
    },
    [manager],
  );

  const completeLogin = useCallback(async () => {
    let signedIn: OidcUser;
    try {
      signedIn = await manager.signinRedirectCallback();
    } catch (err) {
      // Cancelled or failed: a certificate still signs the user in.
      await tryCertificate(null);
      throw err;
    }
    setSessionMessage(null);
    setOidcUser(signedIn);
    return (signedIn.state as LoginState | undefined)?.from ?? null;
  }, [manager, setOidcUser, tryCertificate]);

  const logout = useCallback(async () => {
    const current = await manager.getUser();
    await endSession();
    setSessionMessage(null);
    let endSessionEndpoint: string | undefined;
    try {
      endSessionEndpoint = await manager.metadataService.getEndSessionEndpoint();
    } catch {
      endSessionEndpoint = undefined;
    }
    // Without an end-session endpoint the provider session stays; signing
    // out here still forgets this tab's tokens.
    if (endSessionEndpoint) {
      await manager.signoutRedirect({ id_token_hint: current?.id_token });
    } else {
      await tryCertificate(null);
    }
  }, [manager, endSession, tryCertificate]);

  // Like on the server, a token wins over a certificate.
  const accountUser = account?.sub === sub ? account?.user : null;
  const user = (sub ? accountUser : certificateUser) ?? null;
  const loading = sub ? !user : certificateUser === undefined;
  let method: SignInMethod | null = null;
  if (user) method = sub ? 'oidc' : 'certificate';
  const value = useMemo<AuthState>(
    () => ({
      user,
      isAuthenticated: !!user,
      method,
      loading,
      getToken,
      sessionMessage,
      login,
      completeLogin,
      logout,
      refreshSession,
      expireSession,
    }),
    [
      user,
      method,
      loading,
      getToken,
      sessionMessage,
      login,
      completeLogin,
      logout,
      refreshSession,
      expireSession,
    ],
  );

  if (loading && accountError) {
    const retry = () => {
      setAccountError(null);
      setAccountAttempt((n) => n + 1);
    };
    return <ErrorScreen message={accountError} onRetry={retry} />;
  }
  // The account loads behind the children (see AuthState.loading), so the
  // callback page stays mounted until it has navigated.
  if (oidcUser === undefined) return <RouteFallback />;
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
