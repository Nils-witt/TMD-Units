import {
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import type { Unit } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import { useUnitAlarms } from '../../hooks/useUnitAlarms';
import { fmtDate } from '../../lib/format';
import './UnitAlarmsDialog.scss';

/** Mounted by the modal only while it is open, so it fetches fresh each time. */
function AlarmsTable({ unit }: { unit: Unit }) {
  const { data: alarms, loading, error } = useUnitAlarms(unit.id);
  return (
    <>
      <ErrorBanner message={error} />
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Raised</TableCell>
              <TableCell>Alarm</TableCell>
              <TableCell>Address</TableCell>
              <TableCell>Position</TableCell>
              <TableCell>Reference</TableCell>
              <TableCell>Received</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {alarms.map((a) => (
              <TableRow key={a.id} hover className="unit-alarms__row">
                <TableCell>{fmtDate(a.timestamp)}</TableCell>
                <TableCell>
                  <strong>{a.title}</strong>
                  {a.details && (
                    <Typography variant="body2" className="unit-alarms__details">
                      {a.details}
                    </Typography>
                  )}
                </TableCell>
                <TableCell>{a.address ?? '–'}</TableCell>
                <TableCell>
                  {a.lat.toFixed(6)}, {a.lon.toFixed(6)}
                </TableCell>
                <TableCell>{a.referenceId ?? '–'}</TableCell>
                <TableCell>
                  {fmtDate(a.updatedAt)}
                  <Typography variant="caption" color="text.secondary" component="div">
                    {`by ${a.updatedBy?.username ?? 'deleted user'}`}
                  </Typography>
                </TableCell>
              </TableRow>
            ))}
            {alarms.length === 0 && (
              <TableRow>
                <TableCell colSpan={6} align="center">
                  {loading ? 'Loading…' : 'No alarms yet'}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
    </>
  );
}

/** Shows the alarms sent to a unit, newest first. */
export default function UnitAlarmsDialog({
  open,
  unit,
  onClose,
}: {
  open: boolean;
  unit: Unit | null;
  onClose: () => void;
}) {
  return (
    <Modal open={open} title={`Alarms of ${unit?.name ?? ''}`} onClose={onClose}>
      {unit && <AlarmsTable unit={unit} />}
    </Modal>
  );
}
