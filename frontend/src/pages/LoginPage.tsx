import { Navigate, useLocation } from 'react-router';
import { Alert, Box, Button, Container, Paper, Typography } from '@mui/material';
import { useAuth } from '../hooks/useAuth';
import { useInstanceName } from '../hooks/useInstanceName';
import { useSsoSignIn } from '../hooks/useSsoSignIn';
import Footer from '../components/Footer';
import RouteFallback from '../components/RouteFallback';
import './LoginPage.scss';
import { ROUTES } from '../routes';
import SymbolIcon from '../components/symbols/SymbolIcon';

export default function LoginPage() {
  const auth = useAuth();
  const routerLocation = useLocation();
  const from = (routerLocation.state as { from?: string } | null)?.from ?? null;
  const instanceName = useInstanceName();

  const { signIn, submitting, error } = useSsoSignIn();

  // Why the last session ended stays until the next sign-in attempt, which
  // clears it.
  const shownError = error ?? auth.sessionMessage;

  if (auth.loading) return <RouteFallback />;
  // Opening /login with a live session (bookmark, back button) goes home.
  if (auth.isAuthenticated) return <Navigate to={from ?? ROUTES.home} replace />;

  return (
    <Box className="login-page">
      <Container maxWidth="xs" disableGutters>
        <Paper elevation={3}>
          <Typography variant="h5" component="h1" gutterBottom sx={{ textAlign: 'center' }}>
            {instanceName}
          </Typography>
          <Button
            type="button"
            variant="contained"
            fullWidth
            autoFocus
            disabled={submitting}
            startIcon={<SymbolIcon name="login" />}
            onClick={() => void signIn(from)}
          >
            {submitting ? 'Signing in…' : 'Sign in with SSO'}
          </Button>
          {shownError && <Alert severity="error">{shownError}</Alert>}
        </Paper>
      </Container>
      <Footer />
    </Box>
  );
}
