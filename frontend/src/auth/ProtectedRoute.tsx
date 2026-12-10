import { Navigate, Outlet, useLocation } from 'react-router';
import RouteFallback from '../components/RouteFallback';
import { useAuth } from '../hooks/useAuth';
import { ROUTES } from '../routes';

export default function ProtectedRoute() {
  const { isAuthenticated, loading } = useAuth();
  const location = useLocation();

  if (loading) return <RouteFallback />;
  if (!isAuthenticated) {
    return <Navigate to={ROUTES.login} replace state={{ from: location.pathname }} />;
  }

  return <Outlet />;
}
