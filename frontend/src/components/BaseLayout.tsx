import { Link, NavLink, Outlet, useLocation } from 'react-router';
import {
  Alert,
  AppBar,
  Box,
  Button,
  Container,
  IconButton,
  Menu,
  MenuItem,
  Snackbar,
  Toolbar,
  Tooltip,
  Typography,
} from '@mui/material';
import NotificationSnackbar from './NotificationSnackbar.tsx';
import Footer from './Footer.tsx';
import TokenDialog from './tokens/TokenDialog.tsx';
import type { TokenOwner } from '../api/types.ts';
import { useAuth } from '../hooks/useAuth.ts';
import { useInstanceName } from '../hooks/useInstanceName.ts';
import { useSsoSignIn } from '../hooks/useSsoSignIn.ts';
import './BaseLayout.scss';
import { useState, type MouseEvent } from 'react';
import { ROUTES } from '../routes.ts';
import SymbolIcon from './symbols/SymbolIcon';

const SELF_TOKENS: TokenOwner = { kind: 'self' };

export default function BaseLayout() {
  const instanceName = useInstanceName();
  const { user, method, logout } = useAuth();
  const { signIn, error: signInError, clearError } = useSsoSignIn();
  const { pathname } = useLocation();
  const [anchorElNav, setAnchorElNav] = useState<null | HTMLElement>(null);
  const [anchorElUser, setAnchorElUser] = useState<null | HTMLElement>(null);
  const [tokensOpen, setTokensOpen] = useState(false);

  const tabs: { to: string; label: string }[] = [
    { to: ROUTES.home, label: 'Home' },
    { to: ROUTES.units, label: 'Units' },
    { to: ROUTES.map, label: 'Map' },
    ...(user?.isAdmin
      ? [
          { to: ROUTES.users, label: 'Users' },
          { to: ROUTES.groups, label: 'Groups' },
          { to: ROUTES.auditLog, label: 'Audit log' },
          { to: ROUTES.sync, label: 'Sync' },
          { to: ROUTES.settings, label: 'Settings' },
        ]
      : []),
  ];

  const handleOpenNavMenu = (event: MouseEvent<HTMLElement>) => {
    setAnchorElNav(event.currentTarget);
  };
  const handleOpenUserMenu = (event: MouseEvent<HTMLElement>) => {
    setAnchorElUser(event.currentTarget);
  };

  const handleCloseNavMenu = () => {
    setAnchorElNav(null);
  };

  const handleCloseUserMenu = () => {
    setAnchorElUser(null);
  };

  const handleOpenTokens = () => {
    handleCloseUserMenu();
    setTokensOpen(true);
  };

  const handleLogout = () => {
    handleCloseUserMenu();
    void logout();
  };

  const handleSsoSignIn = () => {
    handleCloseUserMenu();
    void signIn(pathname);
  };

  return (
    <Box className="base-layout">
      <AppBar position="static" className="base-layout__app-bar">
        <Container maxWidth="xl">
          <Toolbar disableGutters>
            <Box className="base-layout__nav-toggle">
              <IconButton
                size="large"
                aria-label="Open navigation menu"
                aria-controls="nav-menu"
                aria-haspopup="true"
                onClick={handleOpenNavMenu}
                color="inherit"
              >
                <SymbolIcon name="menu" />
              </IconButton>
              <Menu
                id="nav-menu"
                anchorEl={anchorElNav}
                anchorOrigin={{
                  vertical: 'bottom',
                  horizontal: 'left',
                }}
                transformOrigin={{
                  vertical: 'top',
                  horizontal: 'left',
                }}
                open={Boolean(anchorElNav)}
                onClose={handleCloseNavMenu}
              >
                {tabs.map((tab) => (
                  <MenuItem
                    key={tab.to}
                    component={NavLink}
                    to={tab.to}
                    end
                    onClick={handleCloseNavMenu}
                  >
                    {tab.label}
                  </MenuItem>
                ))}
              </Menu>
            </Box>

            <Typography
              variant="h6"
              noWrap
              component={Link}
              to={ROUTES.home}
              className="base-layout__brand"
            >
              {instanceName}
            </Typography>

            <Box className="base-layout__nav">
              {tabs.map((tab) => (
                <Button
                  key={tab.to}
                  component={NavLink}
                  to={tab.to}
                  end
                  className="base-layout__nav-link"
                >
                  {tab.label}
                </Button>
              ))}
            </Box>
            <Box className="base-layout__actions">
              <Tooltip title="Account">
                <Button
                  onClick={handleOpenUserMenu}
                  aria-controls="user-menu"
                  aria-haspopup="true"
                  color="inherit"
                  className="base-layout__user-button"
                >
                  {user?.username}
                </Button>
              </Tooltip>
              <Menu
                id="user-menu"
                anchorEl={anchorElUser}
                anchorOrigin={{
                  vertical: 'bottom',
                  horizontal: 'right',
                }}
                transformOrigin={{
                  vertical: 'top',
                  horizontal: 'right',
                }}
                open={Boolean(anchorElUser)}
                onClose={handleCloseUserMenu}
              >
                <MenuItem onClick={handleOpenTokens}>API tokens</MenuItem>
                {/* Logging out of a certificate session would only sign in again. */}
                {method === 'certificate' ? (
                  <MenuItem onClick={handleSsoSignIn}>Sign in with SSO</MenuItem>
                ) : (
                  <MenuItem onClick={handleLogout}>Logout</MenuItem>
                )}
              </Menu>
            </Box>
          </Toolbar>
        </Container>
      </AppBar>

      <Container maxWidth={false} className="base-layout__content">
        <Outlet />
      </Container>
      <TokenDialog open={tokensOpen} owner={SELF_TOKENS} onClose={() => setTokensOpen(false)} />
      <NotificationSnackbar />
      <Snackbar open={signInError !== null} onClose={clearError}>
        <Alert severity="error" onClose={clearError}>
          {signInError}
        </Alert>
      </Snackbar>
      <Footer />
    </Box>
  );
}
