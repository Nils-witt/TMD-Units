import { useState } from 'react';
import { Box, Button, MenuItem, TextField, Typography } from '@mui/material';
import { AUDIT_ACTIONS, type AuditAction } from '../api/types';
import ErrorBanner from '../components/ErrorBanner';
import { auditActionLabels } from '../lib/auditLog';
import { useAuditLog } from '../hooks/useAuditLog';
import AuditLogListCard from './audit-log-page/AuditLogListCard';
import './users-page/UsersToolbar.scss';
import './audit-log-page/AuditLogPage.scss';
import SymbolIcon from '../components/symbols/SymbolIcon';

const ALL = 'all';

/** Who signed in and who changed what, newest first. */
export default function AuditLogPage() {
  const [action, setAction] = useState<AuditAction | null>(null);
  const { entries, loading, error, hasMore, loadingMore, loadMore, reload } = useAuditLog(action);

  return (
    <Box>
      <div className="users-toolbar">
        <TextField
          select
          label="Action"
          size="small"
          className="audit-log-page__filter"
          value={action ?? ALL}
          onChange={(e) =>
            setAction(e.target.value === ALL ? null : (e.target.value as AuditAction))
          }
        >
          <MenuItem value={ALL}>All actions</MenuItem>
          {AUDIT_ACTIONS.map((a) => (
            <MenuItem key={a} value={a}>
              {auditActionLabels[a]}
            </MenuItem>
          ))}
        </TextField>
        <Typography variant="body2" color="text.secondary" className="audit-log-page__notice">
          {"Position updates are not listed here; see a unit's position history."}
        </Typography>
        <Button startIcon={<SymbolIcon name="refresh" />} onClick={reload} disabled={loading}>
          Refresh
        </Button>
      </div>
      <ErrorBanner message={error} />
      <AuditLogListCard entries={entries} loading={loading} />
      {hasMore && (
        <Box className="audit-log-page__more">
          <Button variant="outlined" onClick={loadMore} disabled={loadingMore}>
            {loadingMore ? 'Loading…' : 'Load older entries'}
          </Button>
        </Box>
      )}
    </Box>
  );
}
