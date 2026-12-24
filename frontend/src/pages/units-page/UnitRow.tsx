import { Button, Chip, Stack, TableCell, TableRow, Typography } from '@mui/material';
import type { Unit } from '../../api/types';
import UnitSymbolIcon from '../../components/UnitSymbolIcon';
import { fmsStatusColor } from '../../lib/fmsStatus';
import { fmtDate, fmtSpeed } from '../../lib/format';
import { formatTacticalName } from '../../lib/tacticalName';
import UnitRequestChips from './UnitRequestChips';
import UnitStatusSelect from './UnitStatusSelect';
import './UnitRow.scss';

export default function UnitRow({
  u,
  onEdit,
  onHistory,
  onNotifications,
  onTracking,
  onDelete,
}: {
  u: Unit;
  onEdit: () => void;
  onHistory: () => void;
  onNotifications: () => void;
  onTracking: () => void;
  onDelete: () => void;
}) {
  const p = u.position;
  // Synced units have no local creator or editor; the remote's aren't mirrored.
  const byName = (username: string | undefined) =>
    username ?? (u.syncedFrom ? `sync from ${u.syncedFrom.name}` : 'deleted user');
  const tacticalName = formatTacticalName(u.tacticalName);
  const synced = u.syncedFrom !== null;
  const syncedTitle = synced
    ? `Mirrored from ${u.syncedFrom?.name}; it can only be changed there.`
    : undefined;
  return (
    <TableRow hover>
      <TableCell>
        <Stack direction="row" spacing={1.5} className="unit-row__name">
          <UnitSymbolIcon symbol={u.symbol} tacticalName={u.tacticalName} />
          <div>
            {u.name}
            {tacticalName && (
              <Typography variant="caption" color="text.secondary" component="div">
                {tacticalName}
              </Typography>
            )}
            {u.groups.length > 0 && (
              <Stack direction="row" spacing={0.5} useFlexGap className="unit-row__groups">
                {u.groups.map((g) => (
                  <Chip key={g.id} size="small" variant="outlined" label={g.name} />
                ))}
              </Stack>
            )}
            {u.syncedFrom && (
              <Chip
                size="small"
                variant="outlined"
                color="info"
                title={syncedTitle}
                label={`Synced from ${u.syncedFrom.name}`}
                className="unit-row__synced"
              />
            )}
          </div>
        </Stack>
      </TableCell>
      <TableCell>
        <Stack direction="row" spacing={1} className="unit-row__status">
          <Chip
            size="small"
            color={u.status ? fmsStatusColor(u.status.code) : 'default'}
            label={u.status ? u.status.code : '–'}
          />
          <UnitStatusSelect unit={u} disabled={synced} />
        </Stack>
        {u.status && (
          <Typography variant="caption" color="text.secondary" component="div">
            {fmtDate(u.status.timestamp)}
          </Typography>
        )}
        <UnitRequestChips unit={u} />
      </TableCell>
      <TableCell>
        {p ? (
          <>
            {p.lat.toFixed(6)}, {p.lon.toFixed(6)}
            {p.height != null && ` · ${`${p.height.toFixed(1)} m`}`}
            {p.accuracy != null && ` · ${`±${p.accuracy.toFixed(1)} m`}`}
            {p.speed != null && ` · ${`${fmtSpeed(p.speed)} km/h`}`}
            {p.course != null && ` · ${`${p.course.toFixed(0)}°`}`}
            <Typography variant="caption" color="text.secondary" component="div">
              {fmtDate(p.timestamp)}
            </Typography>
          </>
        ) : (
          <Typography variant="body2" color="text.secondary" component="span">
            No position
          </Typography>
        )}
      </TableCell>
      <TableCell>
        {fmtDate(u.updatedAt)}
        <Typography variant="caption" color="text.secondary" component="div">
          {`by ${byName(u.updatedBy?.username)}`}
        </Typography>
      </TableCell>
      <TableCell>
        {fmtDate(u.createdAt)}
        <Typography variant="caption" color="text.secondary" component="div">
          {`by ${byName(u.createdBy?.username)}`}
        </Typography>
      </TableCell>
      <TableCell className="unit-row__actions">
        <Stack direction="row" spacing={1} useFlexGap className="unit-row__action-buttons">
          <Button
            size="small"
            onClick={onEdit}
            disabled={synced}
            title={syncedTitle}
            aria-label={`Edit ${u.name}`}
          >
            Edit
          </Button>
          <Button size="small" onClick={onHistory} aria-label={`Position history of ${u.name}`}>
            History
          </Button>
          <Button size="small" onClick={onNotifications} aria-label={`Notifications of ${u.name}`}>
            Notifications
          </Button>
          <Button
            size="small"
            onClick={onTracking}
            disabled={synced}
            title={syncedTitle}
            aria-label={`Tracking apps of ${u.name}`}
          >
            Tracking
          </Button>
          <Button
            size="small"
            color="error"
            disabled={synced}
            title={syncedTitle}
            aria-label={`Delete ${u.name}`}
            onClick={onDelete}
          >
            Delete
          </Button>
        </Stack>
      </TableCell>
    </TableRow>
  );
}
