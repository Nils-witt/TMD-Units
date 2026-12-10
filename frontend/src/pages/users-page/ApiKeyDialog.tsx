import { type FormEvent, useState } from 'react';
import {
  Alert,
  Button,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material';
import type { ApiKey, CreateApiKeyInput, User } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import { useApi } from '../../hooks/useApi';
import { useConfirm } from '../../hooks/useConfirm';
import { useUserApiKeys } from '../../hooks/useUserApiKeys';
import { errorMessage } from '../../lib/errors';
import { fmtDate } from '../../lib/format';
import './ApiKeyDialog.scss';

/** Matches the server's auth.MaxAPIKeyNameLength. */
const MAX_NAME_LENGTH = 64;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function ApiKeysTable({
  keys,
  loading,
  onDelete,
}: {
  keys: ApiKey[];
  loading: boolean;
  onDelete: (key: ApiKey) => void;
}) {
  return (
    <TableContainer>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell>Name</TableCell>
            <TableCell>Key ID</TableCell>
            <TableCell>Created</TableCell>
            <TableCell>Last used</TableCell>
            <TableCell>Actions</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {keys.map((k) => (
            <TableRow key={k.id} hover>
              <TableCell>{k.name}</TableCell>
              <TableCell className="api-key-dialog__mono">{k.id}</TableCell>
              <TableCell>{fmtDate(k.createdAt)}</TableCell>
              <TableCell>{k.lastUsedAt ? fmtDate(k.lastUsedAt) : 'Never'}</TableCell>
              <TableCell>
                <Button
                  size="small"
                  color="error"
                  aria-label={`Delete API key ${k.name}`}
                  onClick={() => onDelete(k)}
                >
                  Delete
                </Button>
              </TableCell>
            </TableRow>
          ))}
          {keys.length === 0 && (
            <TableRow>
              <TableCell colSpan={5} align="center">
                {loading ? 'Loading…' : 'No API keys'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
}

function CreateApiKeyForm({ onCreate }: { onCreate: (input: CreateApiKeyInput) => Promise<void> }) {
  const [id, setId] = useState('');
  const [name, setName] = useState('');
  const [publicKeyPem, setPublicKeyPem] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const idInvalid = id.trim() !== '' && !UUID_PATTERN.test(id.trim());

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await onCreate({ id: id.trim(), name: name.trim(), publicKeyPem: publicKeyPem.trim() });
      setId('');
      setName('');
      setPublicKeyPem('');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Stack component="form" spacing={2} onSubmit={handleSubmit}>
      <Typography variant="subtitle2">New API key</Typography>
      <ErrorBanner message={error} />
      <Stack direction="row" spacing={2} useFlexGap className="api-key-dialog__fields">
        <TextField
          label="Name"
          size="small"
          required
          helperText="E.g. the instance using it"
          value={name}
          onChange={(e) => setName(e.target.value)}
          slotProps={{ htmlInput: { maxLength: MAX_NAME_LENGTH } }}
        />
        <TextField
          label="Key ID"
          size="small"
          required
          error={idInvalid}
          helperText="A UUID; for another instance, its server UUID"
          value={id}
          onChange={(e) => setId(e.target.value)}
          className="api-key-dialog__id"
          slotProps={{ htmlInput: { className: 'api-key-dialog__mono' } }}
        />
      </Stack>
      <TextField
        label="Public key (PEM)"
        size="small"
        required
        multiline
        minRows={4}
        placeholder="-----BEGIN PUBLIC KEY-----"
        helperText="RSA, at least 2048 bits"
        value={publicKeyPem}
        onChange={(e) => setPublicKeyPem(e.target.value)}
        slotProps={{ htmlInput: { className: 'api-key-dialog__mono' } }}
      />
      <Stack direction="row" className="api-key-dialog__actions">
        <Button
          type="submit"
          variant="contained"
          disabled={submitting || idInvalid || !id.trim() || !name.trim() || !publicKeyPem.trim()}
        >
          Create
        </Button>
      </Stack>
    </Stack>
  );
}

/** Mounted by the modal only while it is open, so it starts fresh each time. */
function ApiKeyManager({ user }: { user: User }) {
  const api = useApi();
  const confirm = useConfirm();
  const { data: keys, loading, error: loadError, reload } = useUserApiKeys(user.id);
  const [error, setError] = useState<string | null>(null);

  const onCreate = async (input: CreateApiKeyInput) => {
    await api.createUserApiKey(user.id, input);
    await reload();
  };

  const onDelete = async (key: ApiKey) => {
    const ok = await confirm({
      title: 'Delete API key',
      message: `Delete API key "${key.name}"? It stops working immediately.`,
      confirmLabel: 'Delete',
      destructive: true,
    });
    if (!ok) return;
    setError(null);
    try {
      await api.deleteUserApiKey(user.id, key.id);
      await reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Stack spacing={3} className="api-key-dialog__content">
      <Alert severity="info">{`An API key lets another program act as ${user.username} by signing its own short-lived tokens with a private key; only the public key is stored here. To let another instance of this app sync units from here, register its server UUID and public key (on its Sync page) for a user who may read units.`}</Alert>
      <ErrorBanner message={error ?? loadError} />
      <ApiKeysTable keys={keys} loading={loading} onDelete={(k) => void onDelete(k)} />
      <CreateApiKeyForm onCreate={onCreate} />
    </Stack>
  );
}

/** Lists, registers and deletes the public keys that act as `user`. */
export default function ApiKeyDialog({
  open,
  user,
  onClose,
}: {
  open: boolean;
  user: User | null;
  onClose: () => void;
}) {
  return (
    <Modal open={open} title={`API keys of ${user?.username ?? ''}`} onClose={onClose}>
      {user && <ApiKeyManager user={user} />}
    </Modal>
  );
}
