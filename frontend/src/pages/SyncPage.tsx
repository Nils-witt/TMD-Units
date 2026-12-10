import { useEffect, useState } from 'react';
import {
  Box,
  Button,
  Chip,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import type { SyncRemote, SyncRemoteInput } from '../api/types';
import ErrorBanner from '../components/ErrorBanner';
import { useApi } from '../hooks/useApi';
import { useConfirm } from '../hooks/useConfirm';
import { useSyncRemotes } from '../hooks/useSync';
import { errorMessage } from '../lib/errors';
import { fmtDate } from '../lib/format';
import SyncIdentityCard from './sync-page/SyncIdentityCard';
import SyncLogsDialog from './sync-page/SyncLogsDialog';
import SyncRemoteDialog from './sync-page/SyncRemoteDialog';
import './sync-page/SyncPage.scss';
import SymbolIcon from '../components/symbols/SymbolIcon';

/** How often the remotes' sync status is refreshed while the page is open. */
const STATUS_REFRESH_MS = 10_000;

function StatusChip({ remote }: { remote: SyncRemote }) {
  if (!remote.enabled) {
    return <Chip size="small" variant="outlined" label="Disabled" />;
  }
  if (remote.lastSyncStatus === 'ok') {
    return <Chip size="small" color="success" variant="outlined" label="OK" />;
  }
  if (remote.lastSyncStatus === 'error') {
    return (
      <Chip
        size="small"
        color="error"
        variant="outlined"
        title={remote.lastSyncError}
        label="Error"
      />
    );
  }
  return <Chip size="small" variant="outlined" label="Pending" />;
}

/** Other instances whose units are mirrored here, and this instance's
 * identity for letting it sync from them. */
export default function SyncPage() {
  const api = useApi();
  const confirm = useConfirm();
  const { data: remotes, loading, error: loadError, reload } = useSyncRemotes();
  // The edited remote stays set while the dialog closes, so its form doesn't
  // flip to "new remote" during the exit animation.
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<SyncRemote | null>(null);
  const [logsOpen, setLogsOpen] = useState(false);
  const [logsRemote, setLogsRemote] = useState<SyncRemote | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const id = window.setInterval(() => void reload(), STATUS_REFRESH_MS);
    return () => window.clearInterval(id);
  }, [reload]);

  const openDialog = (remote: SyncRemote | null) => {
    setEditing(remote);
    setDialogOpen(true);
  };

  const onSubmit = async (input: SyncRemoteInput) => {
    if (editing) {
      await api.updateSyncRemote(editing.id, input);
    } else {
      await api.createSyncRemote(input);
    }
    await reload();
  };

  const run = async (action: () => Promise<void>) => {
    setError(null);
    try {
      await action();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const onTrigger = (remote: SyncRemote) =>
    run(async () => {
      await api.triggerSyncRemote(remote.id);
      // The status changes once the sync is done, usually within a moment.
      window.setTimeout(() => void reload(), 1500);
    });

  const onDelete = async (remote: SyncRemote) => {
    const ok = await confirm({
      title: 'Delete sync remote',
      message: `Delete sync remote "${remote.name}"? Its units stay here as local units.`,
      confirmLabel: 'Delete',
      destructive: true,
    });
    if (!ok) return;
    await run(async () => {
      await api.deleteSyncRemote(remote.id);
      await reload();
    });
  };

  return (
    <Box className="sync-page">
      <SyncIdentityCard />
      <div className="sync-page__toolbar">
        <Typography variant="h6" component="h2">
          Sync remotes
        </Typography>
        <Button
          variant="contained"
          startIcon={<SymbolIcon name="add" />}
          onClick={() => openDialog(null)}
        >
          Add remote
        </Button>
      </div>
      <Typography variant="body2" color="text.secondary">
        {
          'Units of these instances are mirrored here and follow their changes live. Mirrored units can only be changed on their instance; deleting a remote keeps its units as local ones.'
        }
      </Typography>
      <ErrorBanner message={error ?? loadError} />
      <TableContainer component={Paper}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Name</TableCell>
              <TableCell>URL</TableCell>
              <TableCell>Full sync</TableCell>
              <TableCell>Status</TableCell>
              <TableCell>Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {remotes.map((r) => (
              <TableRow key={r.id} hover>
                <TableCell>{r.name}</TableCell>
                <TableCell className="sync-page__mono">{r.baseUrl}</TableCell>
                <TableCell>
                  {r.pollIntervalSec === 1
                    ? `every ${r.pollIntervalSec} second`
                    : `every ${r.pollIntervalSec} seconds`}
                </TableCell>
                <TableCell>
                  <StatusChip remote={r} />
                  {r.lastSyncAt && (
                    <Typography variant="caption" color="text.secondary" component="div">
                      {fmtDate(r.lastSyncAt)}
                    </Typography>
                  )}
                  {r.enabled && r.lastSyncStatus === 'error' && (
                    <Typography variant="caption" color="error" component="div">
                      {r.lastSyncError}
                    </Typography>
                  )}
                </TableCell>
                <TableCell>
                  <Stack direction="row" spacing={1} useFlexGap className="sync-page__actions">
                    <Button
                      size="small"
                      disabled={!r.enabled}
                      aria-label={`Sync ${r.name} now`}
                      onClick={() => void onTrigger(r)}
                    >
                      Sync now
                    </Button>
                    <Button
                      size="small"
                      aria-label={`Sync log of ${r.name}`}
                      onClick={() => {
                        setLogsRemote(r);
                        setLogsOpen(true);
                      }}
                    >
                      Log
                    </Button>
                    <Button
                      size="small"
                      aria-label={`Edit ${r.name}`}
                      onClick={() => openDialog(r)}
                    >
                      Edit
                    </Button>
                    <Button
                      size="small"
                      color="error"
                      aria-label={`Delete ${r.name}`}
                      onClick={() => void onDelete(r)}
                    >
                      Delete
                    </Button>
                  </Stack>
                </TableCell>
              </TableRow>
            ))}
            {remotes.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} align="center">
                  {loading ? 'Loading…' : 'No sync remotes'}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <SyncRemoteDialog
        open={dialogOpen}
        remote={editing}
        onClose={() => setDialogOpen(false)}
        onSubmit={onSubmit}
      />
      <SyncLogsDialog open={logsOpen} remote={logsRemote} onClose={() => setLogsOpen(false)} />
    </Box>
  );
}
