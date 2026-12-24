import {
  Paper,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TableSortLabel,
} from '@mui/material';
import type { Unit } from '../../api/types';
import type { SortDirection } from '../../lib/sort';
import UnitRow from './UnitRow';
import type { UnitSortKey } from './unitSort';

export default function UnitsListCard({
  units,
  loading,
  sortKey,
  sortDirection,
  onSort,
  onEdit,
  onHistory,
  onNotifications,
  onTracking,
  onDelete,
}: {
  units: Unit[];
  loading: boolean;
  sortKey: UnitSortKey;
  sortDirection: SortDirection;
  onSort: (key: UnitSortKey) => void;
  onEdit: (u: Unit) => void;
  onHistory: (u: Unit) => void;
  onNotifications: (u: Unit) => void;
  onTracking: (u: Unit) => void;
  onDelete: (u: Unit) => void;
}) {
  const sortCell = (key: UnitSortKey, label: string) => (
    <TableCell sortDirection={sortKey === key ? sortDirection : false}>
      <TableSortLabel
        active={sortKey === key}
        direction={sortKey === key ? sortDirection : 'asc'}
        onClick={() => onSort(key)}
      >
        {label}
      </TableSortLabel>
    </TableCell>
  );

  return (
    <TableContainer component={Paper} className="units-page__table">
      <Table size="small" stickyHeader>
        <TableHead>
          <TableRow>
            {sortCell('name', 'Name')}
            <TableCell>Status</TableCell>
            <TableCell>Position</TableCell>
            {sortCell('updatedAt', 'Updated')}
            <TableCell>Created</TableCell>
            <TableCell>Actions</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {units.map((u) => (
            <UnitRow
              key={u.id}
              u={u}
              onEdit={() => onEdit(u)}
              onHistory={() => onHistory(u)}
              onNotifications={() => onNotifications(u)}
              onTracking={() => onTracking(u)}
              onDelete={() => onDelete(u)}
            />
          ))}
          {units.length === 0 && (
            <TableRow>
              <TableCell colSpan={6} align="center">
                {loading ? 'Loading…' : 'No units found'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
