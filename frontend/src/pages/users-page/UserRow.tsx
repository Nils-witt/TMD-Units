import { Button, Chip, Stack, TableCell, TableRow } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { User } from '../../api/types';
import { fmtDate } from '../../lib/format';
import { serviceAccountName } from './serviceAccount';
import './UserRow.scss';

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
  const { t, i18n } = useTranslation();
  const serviceName = serviceAccountName(u);
  return (
    <TableRow hover>
      <TableCell>
        {u.username}
        {self ? ` (${t('userRow.you')})` : ''}
      </TableCell>
      <TableCell>
        <Stack direction="row" spacing={0.5} useFlexGap className="user-row__chips">
          {u.sso && <Chip size="small" color="info" variant="outlined" label={t('userRow.sso')} />}
        </Stack>
      </TableCell>
      <TableCell>
        {u.isAdmin ? (
          <Chip size="small" color="primary" label={t('userRow.admin')} />
        ) : (
          t('userRow.user')
        )}
      </TableCell>
      <TableCell>
        <Stack direction="row" spacing={0.5} useFlexGap className="user-row__chips">
          {u.groups.map((g) => (
            <Chip key={g.id} size="small" variant="outlined" label={g.name} />
          ))}
        </Stack>
      </TableCell>
      <TableCell>{fmtDate(u.createdAt, i18n.language)}</TableCell>
      <TableCell className="user-row__actions">
        <Stack direction="row" spacing={1} useFlexGap className="user-row__action-buttons">
          <Button
            size="small"
            onClick={onEdit}
            aria-label={t('userRow.editAria', { name: u.username })}
          >
            {t('common.edit')}
          </Button>
          {serviceName != null && (
            <Button
              size="small"
              onClick={() => onTokens(serviceName)}
              aria-label={t('userRow.createTokenAria', { name: u.username })}
            >
              {t('userRow.createToken')}
            </Button>
          )}
          <Button
            size="small"
            onClick={onApiKeys}
            aria-label={t('userRow.apiKeysAria', { name: u.username })}
          >
            {t('userRow.apiKeys')}
          </Button>
          <Button
            size="small"
            color="error"
            disabled={self}
            title={self ? t('userRow.cantDeleteSelf') : undefined}
            aria-label={t('userRow.deleteAria', { name: u.username })}
            onClick={onDelete}
          >
            {t('common.delete')}
          </Button>
        </Stack>
      </TableCell>
    </TableRow>
  );
}
