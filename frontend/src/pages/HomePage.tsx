import { Paper, Typography } from '@mui/material';
import { useAuth } from '../hooks/useAuth';
import './HomePage.scss';

export default function HomePage() {
  const { user } = useAuth();
  return (
    <Paper className="home-page">
      <Typography variant="h5" component="h1" gutterBottom>
        {`Welcome, ${user?.username}`}
      </Typography>
      <Typography variant="body2" color="text.secondary">
        You are logged in.
      </Typography>
    </Paper>
  );
}
