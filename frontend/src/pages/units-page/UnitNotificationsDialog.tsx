import {
  Chip,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import type { NotificationKind, Unit } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import { useUnitNotifications } from '../../hooks/useUnitNotifications';
import { fmtDate } from '../../lib/format';
import { changedText, notificationKindLabels } from '../../lib/notifications';
import './UnitNotificationsDialog.scss';

const kindColors: Record<NotificationKind, 'error' | 'info' | 'default'> = {
  alarm: 'error',
  mission_update: 'info',
  mission_abort: 'default',
};

/** Mounted by the modal only while it is open, so it fetches fresh each time. */
function NotificationsTable({ unit }: { unit: Unit }) {
  const { data: notifications, loading, error } = useUnitNotifications(unit.id);
  return (
    <>
      <ErrorBanner message={error} />
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Time</TableCell>
              <TableCell>Kind</TableCell>
              <TableCell>Mission</TableCell>
              <TableCell>Address</TableCell>
              <TableCell>Position</TableCell>
              <TableCell>Reference</TableCell>
              <TableCell>Received</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {notifications.map((n) => (
              <TableRow key={n.id} hover className="unit-notifications__row">
                <TableCell>{fmtDate(n.timestamp)}</TableCell>
                <TableCell>
                  <Chip
                    size="small"
                    color={kindColors[n.kind]}
                    label={notificationKindLabels[n.kind]}
                  />
                  {n.changed.length > 0 && (
                    <Typography variant="caption" color="text.secondary" component="div">
                      {changedText(n)}
                    </Typography>
                  )}
                </TableCell>
                <TableCell>
                  <strong>{n.title}</strong>
                  {n.details && (
                    <Typography variant="body2" className="unit-notifications__details">
                      {n.details}
                    </Typography>
                  )}
                </TableCell>
                <TableCell>{n.address ?? '–'}</TableCell>
                <TableCell>
                  {n.lat !== null && n.lon !== null
                    ? `${n.lat.toFixed(6)}, ${n.lon.toFixed(6)}`
                    : '–'}
                </TableCell>
                <TableCell>{n.referenceId ?? '–'}</TableCell>
                <TableCell>
                  {fmtDate(n.updatedAt)}
                  <Typography variant="caption" color="text.secondary" component="div">
                    {`by ${n.updatedBy?.username ?? 'deleted user'}`}
                  </Typography>
                </TableCell>
              </TableRow>
            ))}
            {notifications.length === 0 && (
              <TableRow>
                <TableCell colSpan={7} align="center">
                  {loading ? 'Loading…' : 'No notifications yet'}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
    </>
  );
}

/** Shows the notifications sent to a unit, newest first. */
export default function UnitNotificationsDialog({
  open,
  unit,
  onClose,
}: {
  open: boolean;
  unit: Unit | null;
  onClose: () => void;
}) {
  return (
    <Modal open={open} title={`Notifications of ${unit?.name ?? ''}`} onClose={onClose}>
      {unit && <NotificationsTable unit={unit} />}
    </Modal>
  );
}
