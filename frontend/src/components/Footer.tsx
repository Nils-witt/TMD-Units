import { Box, Typography } from '@mui/material';
import { useBuildInfo } from '../hooks/useBuildInfo';
import './Footer.scss';

export default function Footer() {
  const buildInfo = useBuildInfo();
  return (
    <Box component="footer" className="footer">
      <Typography variant="caption" color="text.secondary">
        &copy; 2026 Nils Witt &middot; Unit Management
        {buildInfo && <> &middot; {buildInfo}</>}
      </Typography>
    </Box>
  );
}
