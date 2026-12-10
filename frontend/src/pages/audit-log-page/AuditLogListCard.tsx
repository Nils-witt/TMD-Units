import {
  Chip,
  Paper,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import type { AuditLogEntry } from '../../api/types';
import {
  auditActionLabels,
  auditFieldLabels,
  auditMethodLabels,
  auditTargetTypeLabels,
} from '../../lib/auditLog';
import { fmtDate } from '../../lib/format';
import './AuditLogPage.scss';

type ChipColor = 'default' | 'success' | 'error' | 'info' | 'warning';

function actionColor(action: AuditLogEntry['action']): ChipColor {
  if (action === 'auth.login_failed') return 'error';
  if (action.endsWith('.delete') || action === 'token.revoke') return 'warning';
  if (action.endsWith('.create')) return 'success';
  if (action.endsWith('.update')) return 'info';
  return 'default';
}

/** A one-line summary of the entry's action-specific details. */
function describeDetails(e: AuditLogEntry): string {
  const d = e.details;
  const parts: string[] = [];
  if (typeof d.method === 'string') {
    parts.push(auditMethodLabels[d.method] ?? d.method);
  }
  if (typeof d.isAdmin === 'boolean') {
    parts.push(d.isAdmin ? 'Administrator' : 'Not an administrator');
  }
  if (d.passwordChanged === true) parts.push('Password changed');
  if (typeof d.baseUrl === 'string') parts.push(d.baseUrl);
  if (typeof d.enabled === 'boolean') {
    parts.push(d.enabled ? 'enabled' : 'disabled');
  }
  if (typeof d.username === 'string') {
    parts.push(`for ${d.username}`);
  }
  if (typeof d.expiresAt === 'string') {
    parts.push(`expires ${fmtDate(d.expiresAt)}`);
  }
  if (typeof d.title === 'string') parts.push(d.title);
  if (typeof d.referenceId === 'string') {
    parts.push(`Reference ${d.referenceId}`);
  }
  if (Array.isArray(d.changed)) {
    const fields = d.changed.map((f) => auditFieldLabels[String(f)] ?? String(f));
    parts.push(`Changed: ${fields.join(', ')}`);
  }
  return parts.join(' · ');
}

export default function AuditLogListCard({
  entries,
  loading,
}: {
  entries: AuditLogEntry[];
  loading: boolean;
}) {
  return (
    <TableContainer component={Paper}>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell>Time</TableCell>
            <TableCell>User</TableCell>
            <TableCell>Action</TableCell>
            <TableCell>Target</TableCell>
            <TableCell>Details</TableCell>
            <TableCell>IP address</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {entries.map((e) => (
            <TableRow key={e.id} hover>
              <TableCell className="audit-log-row__nowrap">{fmtDate(e.createdAt)}</TableCell>
              <TableCell>
                {e.actorName || '–'}
                {e.actorName && !e.actor && e.action !== 'auth.login_failed' && (
                  <Typography component="span" variant="body2" color="text.secondary">
                    {' '}
                    (deleted)
                  </Typography>
                )}
              </TableCell>
              <TableCell>
                <Chip
                  size="small"
                  variant="outlined"
                  color={actionColor(e.action)}
                  label={auditActionLabels[e.action] ?? e.action}
                />
              </TableCell>
              <TableCell>
                {e.targetType ? (
                  <>
                    <Typography component="span" variant="body2" color="text.secondary">
                      {auditTargetTypeLabels[e.targetType]}{' '}
                    </Typography>
                    {e.targetName || `#${e.targetId}`}
                  </>
                ) : (
                  '–'
                )}
              </TableCell>
              <TableCell>{describeDetails(e) || '–'}</TableCell>
              <TableCell className="audit-log-row__nowrap">{e.remoteAddr || '–'}</TableCell>
            </TableRow>
          ))}
          {entries.length === 0 && (
            <TableRow>
              <TableCell colSpan={6} align="center">
                {loading ? 'Loading…' : 'No entries found'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
