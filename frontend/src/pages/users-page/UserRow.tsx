import { Button, Chip, Stack, TableCell, TableRow } from '@mui/material';
import type { User } from '../../api/types';
import { fmtDate } from '../../lib/format';
import { serviceAccountName } from './serviceAccount';
import './UserRow.scss';

function UserRole({ u }: { u: User }) {
  if (u.notificationsOnly)
    return <Chip size="small" color="warning" label="Notification receiver" />;
  if (u.isAdmin) return <Chip size="small" color="primary" label="Administrator" />;
  return 'User';
}

export default function UserRow({
  u,
  self,
  onEdit,
  onTokens,
  onApiKeys,
  onDelete,
}: {
  u: User;
  self: boolean;
  onEdit: () => void;
  onTokens: (serviceName: string) => void;
  onApiKeys: () => void;
  onDelete: () => void;
}) {
  const serviceName = serviceAccountName(u);
  return (
    <TableRow hover>
      <TableCell>
        {u.username}
        {self ? ' (you)' : ''}
      </TableCell>
      <TableCell>
        <Stack direction="row" spacing={0.5} useFlexGap className="user-row__chips">
          {u.sso && <Chip size="small" color="info" variant="outlined" label="SSO" />}
        </Stack>
      </TableCell>
      <TableCell>
        <UserRole u={u} />
      </TableCell>
      <TableCell>
        <Stack direction="row" spacing={0.5} useFlexGap className="user-row__chips">
          {u.groups.map((g) => (
            <Chip key={g.id} size="small" variant="outlined" label={g.name} />
          ))}
        </Stack>
      </TableCell>
      <TableCell>{fmtDate(u.createdAt)}</TableCell>
      <TableCell className="user-row__actions">
        <Stack direction="row" spacing={1} useFlexGap className="user-row__action-buttons">
          <Button size="small" onClick={onEdit} aria-label={`Edit ${u.username}`}>
            Edit
          </Button>
          {serviceName != null && (
            <Button
              size="small"
              onClick={() => onTokens(serviceName)}
              aria-label={`Manage API tokens of ${u.username}`}
            >
              API tokens
            </Button>
          )}
          <Button size="small" onClick={onApiKeys} aria-label={`Manage API keys of ${u.username}`}>
            API keys
          </Button>
          <Button
            size="small"
            color="error"
            disabled={self}
            title={self ? "You can't delete your own account" : undefined}
            aria-label={`Delete ${u.username}`}
            onClick={onDelete}
          >
            Delete
          </Button>
        </Stack>
      </TableCell>
    </TableRow>
  );
}
