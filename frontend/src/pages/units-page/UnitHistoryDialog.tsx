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
import { useUnitPositions } from '../../hooks/useUnitPositions';
import { fmtDate, fmtSpeed } from '../../lib/format';

/** Mounted by the modal only while it is open, so it fetches fresh each time. */
function HistoryTable({ unit }: { unit: Unit }) {
  const { data: history, loading, error } = useUnitPositions(unit.id);
  return (
    <>
      <ErrorBanner message={error} />
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Measured</TableCell>
              <TableCell>Position</TableCell>
              <TableCell>Height</TableCell>
              <TableCell>Accuracy</TableCell>
              <TableCell>Speed</TableCell>
              <TableCell>Course</TableCell>
              <TableCell>Recorded</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {history.map((p, i) => (
              <TableRow key={`${p.recordedAt}-${i}`} hover>
                <TableCell>{fmtDate(p.timestamp)}</TableCell>
                <TableCell>
                  {p.lat.toFixed(6)}, {p.lon.toFixed(6)}
                </TableCell>
                <TableCell>{p.height != null ? `${p.height.toFixed(1)} m` : '–'}</TableCell>
                <TableCell>{p.accuracy != null ? `±${p.accuracy.toFixed(1)} m` : '–'}</TableCell>
                <TableCell>{p.speed != null ? `${fmtSpeed(p.speed)} km/h` : '–'}</TableCell>
                <TableCell>{p.course != null ? `${p.course.toFixed(0)}°` : '–'}</TableCell>
                <TableCell>
                  {fmtDate(p.recordedAt)}
                  <Typography variant="caption" color="text.secondary" component="div">
                    {`by ${p.recordedBy?.username ?? 'deleted user'}`}
                  </Typography>
                </TableCell>
              </TableRow>
            ))}
            {history.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} align="center">
                  {loading ? 'Loading…' : 'No positions recorded yet'}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
    </>
  );
}

/** Shows a unit's position history, newest measurement first. */
export default function UnitHistoryDialog({
  open,
  unit,
  onClose,
}: {
  open: boolean;
  unit: Unit | null;
  onClose: () => void;
}) {
  return (
    <Modal open={open} title={`Position history of ${unit?.name ?? ''}`} onClose={onClose}>
      {unit && <HistoryTable unit={unit} />}
    </Modal>
  );
}
