import { useLocation } from 'react-router';
import { Button, Paper, Typography } from '@mui/material';
import SymbolIcon from './symbols/SymbolIcon';
import ErrorBanner from './ErrorBanner';
import { useSsoSignIn } from '../hooks/useSsoSignIn';
import './SsoRequiredNotice.scss';

/** Shown instead of what only a sign-in at the provider may do: managing
 * tokens in a client certificate session, and with `reason` "recent" creating
 * one when that sign-in is too long ago for the server. */
export default function SsoRequiredNotice({
  reason = 'certificate',
}: {
  reason?: 'certificate' | 'recent';
}) {
  const { pathname } = useLocation();
  const { signIn, submitting, error } = useSsoSignIn();
  const recent = reason === 'recent';
  return (
    <Paper className="sso-required-notice">
      <Typography variant="body2" color="text.secondary">
        {recent
          ? 'Your sign-in is too long ago to create a token. Sign in again, then create it.'
          : 'You are signed in with a client certificate. Managing tokens needs a sign-in with SSO.'}
      </Typography>
      <Button
        variant="contained"
        disabled={submitting}
        startIcon={<SymbolIcon name="login" />}
        onClick={() => void signIn(pathname, recent)}
      >
        {submitting ? 'Signing in…' : recent ? 'Sign in again' : 'Sign in with SSO'}
      </Button>
      <ErrorBanner message={error} />
    </Paper>
  );
}
