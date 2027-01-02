import { useCallback, useState } from 'react';
import { useAuth } from './useAuth';
import { errorMessage } from '../lib/errors';

export interface SsoSignIn {
  /** Leaves the page for the OpenID provider, to come back to `from`; with
   * `fresh` it asks for the credentials again. */
  signIn: (from: string | null, fresh?: boolean) => Promise<void>;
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
    async (from: string | null, fresh = false) => {
      setError(null);
      setSubmitting(true);
      try {
        // Leaves the page on success.
        await login(from, fresh);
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
