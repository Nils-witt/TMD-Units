import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ErrorResponse, type User as OidcUser, type UserManager } from 'oidc-client-ts';
import { Alert, Box, Button, Stack } from '@mui/material';
import { ApiClient, fetchUIConfig } from '../api/ApiClient.ts';
import { createUserManager, isUsable } from '../api/oidc.ts';
import type { User } from '../api/types.ts';
import RouteFallback from '../components/RouteFallback.tsx';
import { errorMessage } from '../lib/errors.ts';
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
  const { t } = useTranslation();
  return (
    <Box className="route-fallback">
      <Stack spacing={2}>
        <Alert severity="error">{message}</Alert>
        <Button onClick={onRetry}>{t('common.retry')}</Button>
      </Stack>
    </Box>
  );
}

/** Loads the server's OIDC settings, then provides the session (see
 * AuthState). */
export function AuthProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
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
        if (!cancelled) setError(t('auth.configFailed', { error: errorMessage(err) }));
      });
    return () => {
      cancelled = true;
    };
  }, [attempt, t]);

  const retry = () => {
    setError(null);
    setAttempt((n) => n + 1);
  };

  if (error) return <ErrorScreen message={error} onRetry={retry} />;
  if (!manager) return <RouteFallback />;
  return <SessionProvider manager={manager}>{children}</SessionProvider>;
}

function SessionProvider({ manager, children }: { manager: UserManager; children: ReactNode }) {
  const { t } = useTranslation();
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
  const [sessionMessage, setSessionMessage] = useState<string | null>(null);
  const renewalInFlight = useRef<Promise<Renewal> | null>(null);

  useEffect(() => {
    let cancelled = false;
    manager
      .getUser()
      .then((stored) => {
        if (!cancelled) setOidcUser(stored);
      })
      .catch(() => {
        if (!cancelled) setOidcUser(null);
      });
    const onLoaded = (loaded: OidcUser) => setOidcUser(loaded);
    const onUnloaded = () => setOidcUser(null);
    manager.events.addUserLoaded(onLoaded);
    manager.events.addUserUnloaded(onUnloaded);
    return () => {
      cancelled = true;
      manager.events.removeUserLoaded(onLoaded);
      manager.events.removeUserUnloaded(onUnloaded);
    };
  }, [manager, setOidcUser]);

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

  const expireSession = useCallback(() => {
    // Late failures of requests from a session that already ended (logout,
    // or a previous expiry) must not announce an expiry that didn't happen.
    if (!oidcUserRef.current) return;
    void endSession();
    setSessionMessage(t('auth.sessionExpired'));
  }, [endSession, t]);

  // An expired token is still a session if it can be renewed: the first
  // request gets a 401 and renews it.
  const usable = isUsable(oidcUser ?? null) || !!oidcUser?.refresh_token;
  const sub = oidcUser && usable ? oidcUser.profile.sub : null;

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
        void endSession();
        setSessionMessage(t('auth.rejected'));
      })
      .catch((err: unknown) => {
        if (!cancelled) setAccountError(t('auth.accountFailed', { error: errorMessage(err) }));
      });
    return () => {
      cancelled = true;
    };
  }, [sub, accountAttempt, getToken, refreshSession, endSession, t]);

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
    async (from?: string | null) => {
      setSessionMessage(null);
      await manager.signinRedirect({ state: { from: from ?? null } satisfies LoginState });
    },
    [manager],
  );

  const completeLogin = useCallback(async () => {
    const signedIn = await manager.signinRedirectCallback();
    setSessionMessage(null);
    setOidcUser(signedIn);
    return (signedIn.state as LoginState | undefined)?.from ?? null;
  }, [manager, setOidcUser]);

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
    }
  }, [manager, endSession]);

  const user = sub && account?.sub === sub ? account.user : null;
  const loading = !!sub && !user;
  const value = useMemo<AuthState>(
    () => ({
      user,
      isAuthenticated: !!user,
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
