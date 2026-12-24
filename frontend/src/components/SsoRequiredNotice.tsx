import { useLocation } from 'react-router';
import { Button, Paper, Typography } from '@mui/material';
import SymbolIcon from './symbols/SymbolIcon';
import ErrorBanner from './ErrorBanner';
import { useSsoSignIn } from '../hooks/useSsoSignIn';
import './SsoRequiredNotice.scss';

/** Shown instead of token management in a client certificate session: the
 * server only lets a sign-in at the provider create tokens. */
export default function SsoRequiredNotice() {
  const { pathname } = useLocation();
  const { signIn, submitting, error } = useSsoSignIn();
  return (
    <Paper className="sso-required-notice">
      <Typography variant="body2" color="text.secondary">
        You are signed in with a client certificate. Managing tokens needs a sign-in with SSO.
      </Typography>
      <Button
        variant="contained"
        disabled={submitting}
        startIcon={<SymbolIcon name="login" />}
        onClick={() => void signIn(pathname)}
      >
        {submitting ? 'Signing in…' : 'Sign in with SSO'}
      </Button>
      <ErrorBanner message={error} />
    </Paper>
  );
}
