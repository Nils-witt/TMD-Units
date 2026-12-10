import {
  Chip,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
} from '@mui/material';
import type { Group } from '../../api/types';
import { fmtDate } from '../../lib/format';
import '../users-page/UserRow.scss';

export default function GroupsListCard({ groups, loading }: { groups: Group[]; loading: boolean }) {
  return (
    <TableContainer component={Paper}>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell>Name</TableCell>
            <TableCell>Members</TableCell>
            <TableCell>Units</TableCell>
            <TableCell>First seen</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {groups.map((g) => (
            <TableRow key={g.id} hover>
              <TableCell>{g.name}</TableCell>
              <TableCell>
                {g.members.length === 0 ? (
                  'No members'
                ) : (
                  <Stack direction="row" spacing={0.5} useFlexGap className="user-row__chips">
                    {g.members.map((m) => (
                      <Chip key={m.id} size="small" variant="outlined" label={m.username} />
                    ))}
                  </Stack>
                )}
              </TableCell>
              <TableCell>
                {g.units.length === 0 ? (
                  'No units'
                ) : (
                  <Stack direction="row" spacing={0.5} useFlexGap className="user-row__chips">
                    {g.units.map((u) => (
                      <Chip key={u.id} size="small" variant="outlined" label={u.name} />
                    ))}
                  </Stack>
                )}
              </TableCell>
              <TableCell>{fmtDate(g.createdAt)}</TableCell>
            </TableRow>
          ))}
          {groups.length === 0 && (
            <TableRow>
              <TableCell colSpan={4} align="center">
                {loading ? 'Loading…' : 'No groups found'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
