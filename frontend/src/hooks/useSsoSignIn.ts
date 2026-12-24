import { useCallback, useState } from 'react';
import { useAuth } from './useAuth';
import { errorMessage } from '../lib/errors';

export interface SsoSignIn {
  /** Leaves the page for the OpenID provider, to come back to `from`. */
  signIn: (from: string | null) => Promise<void>;
  submitting: boolean;
  error: string | null;
  clearError: () => void;
}

/** Starts the sign-in at the OpenID provider and keeps why it failed. */
export function useSsoSignIn(): SsoSignIn {
  const { login } = useAuth();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const signIn = useCallback(
    async (from: string | null) => {
      setError(null);
      setSubmitting(true);
      try {
        // Leaves the page on success.
        await login(from);
      } catch (err) {
        setError(`Sign-in failed: ${errorMessage(err)}`);
        setSubmitting(false);
      }
    },
    [login],
  );
  const clearError = useCallback(() => setError(null), []);

  return { signIn, submitting, error, clearError };
}
