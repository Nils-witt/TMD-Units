import { useMemo, useState } from 'react';
import { Box, Button, TextField } from '@mui/material';
import type { TokenOwner, User } from '../api/types';
import ErrorBanner from '../components/ErrorBanner';
import TokenDialog from '../components/tokens/TokenDialog';
import { useApi } from '../hooks/useApi';
import { useAuth } from '../hooks/useAuth';
import { useConfirm } from '../hooks/useConfirm';
import { useUsers } from '../hooks/useUsers';
import { errorMessage } from '../lib/errors';
import type { SortDirection } from '../lib/sort';
import ApiKeyDialog from './users-page/ApiKeyDialog';
import ServiceAccountDialog from './users-page/ServiceAccountDialog';
import UserDialog, { type UserFormValues } from './users-page/UserDialog';
import UsersListCard from './users-page/UsersListCard';
import { filterUsers, sortUsers, type UserSortKey } from './users-page/userSort';
import './users-page/UsersToolbar.scss';

export default function UsersPage() {
  const api = useApi();
  const confirm = useConfirm();
  const { users, loading, error: loadError, reloadUsers } = useUsers();
  const { user: currentUser } = useAuth();

  const [search, setSearch] = useState('');
  const [sortKey, setSortKey] = useState<UserSortKey>('username');
  const [sortDirection, setSortDirection] = useState<SortDirection>('asc');
  // The edited user stays set while the dialog closes, so its form keeps
  // its content during the exit animation.
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<User | null>(null);
  const [tokenDialogOpen, setTokenDialogOpen] = useState(false);
  const [tokenOwner, setTokenOwner] = useState<TokenOwner | null>(null);
  const [serviceDialogOpen, setServiceDialogOpen] = useState(false);
  const [apiKeyDialogOpen, setApiKeyDialogOpen] = useState(false);
  const [apiKeyUser, setApiKeyUser] = useState<User | null>(null);
  const [error, setError] = useState<string | null>(null);

  const visibleUsers = useMemo(
    () => sortUsers(filterUsers(users, search), sortKey, sortDirection),
    [users, search, sortKey, sortDirection],
  );

  const onSort = (key: UserSortKey) => {
    if (key === sortKey) {
      setSortDirection((d) => (d === 'asc' ? 'desc' : 'asc'));
    } else {
      setSortKey(key);
      // Newest first is the useful default for dates.
      setSortDirection(key === 'createdAt' ? 'desc' : 'asc');
    }
  };

  const openDialog = (user: User) => {
    setEditingUser(user);
    setDialogOpen(true);
  };

  const onSubmit = async ({ isAdmin }: UserFormValues) => {
    if (!editingUser) return;
    await api.updateUser(editingUser.id, { isAdmin });
    await reloadUsers();
  };

  const openTokenDialog = (serviceName: string) => {
    setServiceDialogOpen(false);
    setTokenOwner({ kind: 'service', name: serviceName });
    setTokenDialogOpen(true);
  };

  const onNewServiceAccount = async (serviceName: string, notificationsOnly: boolean) => {
    if (notificationsOnly) {
      await api.createNotificationReceiver(serviceName);
      void reloadUsers();
    }
    openTokenDialog(serviceName);
  };

  const closeTokenDialog = () => {
    setTokenDialogOpen(false);
    // A service account appears once one of its tokens is first used.
    void reloadUsers();
  };

  const openApiKeyDialog = (user: User) => {
    setApiKeyUser(user);
    setApiKeyDialogOpen(true);
  };

  const onDelete = async (u: User) => {
    const ok = await confirm({
      title: 'Delete user',
      message: `Delete user "${u.username}"? Their sessions end immediately.`,
      confirmLabel: 'Delete',
      destructive: true,
    });
    if (!ok) return;
    setError(null);
    try {
      await api.deleteUser(u.id);
      await reloadUsers();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Box>
      <div className="users-toolbar">
        <TextField
          label="Search users"
          size="small"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <Button variant="outlined" onClick={() => setServiceDialogOpen(true)}>
          New service account
        </Button>
      </div>
      <ErrorBanner message={error ?? loadError} />
      <UsersListCard
        users={visibleUsers}
        loading={loading}
        currentUserId={currentUser?.id}
        sortKey={sortKey}
        sortDirection={sortDirection}
        onSort={onSort}
        onEdit={openDialog}
        onTokens={openTokenDialog}
        onApiKeys={openApiKeyDialog}
        onDelete={(u) => void onDelete(u)}
      />
      <UserDialog
        open={dialogOpen}
        user={editingUser}
        self={editingUser != null && editingUser.id === currentUser?.id}
        onClose={() => setDialogOpen(false)}
        onSubmit={onSubmit}
      />
      <ServiceAccountDialog
        open={serviceDialogOpen}
        onClose={() => setServiceDialogOpen(false)}
        onSubmit={onNewServiceAccount}
      />
      <TokenDialog open={tokenDialogOpen} owner={tokenOwner} onClose={closeTokenDialog} />
      <ApiKeyDialog
        open={apiKeyDialogOpen}
        user={apiKeyUser}
        onClose={() => setApiKeyDialogOpen(false)}
      />
    </Box>
  );
}
