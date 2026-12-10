import { useState } from 'react';
import { Navigate, useLocation } from 'react-router-dom';
import { Alert, Box, Button, Container, Paper, Typography } from '@mui/material';
import LoginIcon from '@mui/icons-material/Login';
import { useTranslation } from 'react-i18next';
import { useAuth } from '../hooks/useAuth';
import { useInstanceName } from '../hooks/useInstanceName';
import Footer from '../components/Footer';
import LanguageSwitcher from '../components/LanguageSwitcher';
import RouteFallback from '../components/RouteFallback';
import { errorMessage } from '../lib/errors';
import './LoginPage.scss';
import { ROUTES } from '../routes';

export default function LoginPage() {
  const { t } = useTranslation();
  const auth = useAuth();
  const routerLocation = useLocation();
  const from = (routerLocation.state as { from?: string } | null)?.from ?? null;
  const instanceName = useInstanceName();

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Why the last session ended stays until the next sign-in attempt, which
  // clears it.
  const shownError = error ?? auth.sessionMessage;

  if (auth.loading) return <RouteFallback />;
  // Opening /login with a live session (bookmark, back button) goes home.
  if (auth.isAuthenticated) return <Navigate to={from ?? ROUTES.home} replace />;

  const handleSignIn = async () => {
    setError(null);
    setSubmitting(true);
    try {
      // Leaves the page on success.
      await auth.login(from);
    } catch (err) {
      setError(t('login.loginFailed', { error: errorMessage(err) }));
      setSubmitting(false);
    }
  };

  return (
    <Box className="login-page">
      <Box className="login-page__language-switcher">
        <LanguageSwitcher />
      </Box>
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
            startIcon={<LoginIcon />}
            onClick={() => void handleSignIn()}
          >
            {submitting ? t('login.signingIn') : t('login.signIn')}
          </Button>
          {shownError && <Alert severity="error">{shownError}</Alert>}
        </Paper>
      </Container>
      <Footer />
    </Box>
  );
}
