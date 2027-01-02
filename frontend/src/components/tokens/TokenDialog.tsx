import { type FormEvent, useState } from 'react';
import {
  Alert,
  Button,
  IconButton,
  MenuItem,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import type { ApiToken, CreatedApiToken, TokenOwner } from '../../api/types';
import ErrorBanner from '../ErrorBanner';
import Modal from '../Modal';
import SsoRequiredNotice from '../SsoRequiredNotice';
import { useApi } from '../../hooks/useApi';
import { useAuth } from '../../hooks/useAuth';
import { useConfirm } from '../../hooks/useConfirm';
import { useTokens } from '../../hooks/useTokens';
import { errorMessage } from '../../lib/errors';
import { fmtDate } from '../../lib/format';
import { fmtMaxLifetime } from '../../lib/tokenLifetime';
import './TokenDialog.scss';
import SymbolIcon from '../symbols/SymbolIcon';

const UNIT_SECONDS = { hours: 3600, days: 86400 } as const;
/** longest: as long as the server allows, which may be for ever. */
type TtlUnit = keyof typeof UNIT_SECONDS | 'longest';

/** tmd-kit's longest token name. */
const MAX_NAME_LENGTH = 200;
/** Without a limit of the server's. */
const DEFAULT_MAX_TTL_SECONDS = 10 * 365 * 86400;

/** Shows a just-created token's secret, which the server won't return again. */
function CreatedToken({ created }: { created: CreatedApiToken }) {
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(created.token);
      setCopied(true);
    } catch {
      setError('Could not copy to the clipboard. Select the token and copy it manually.');
    }
  };

  return (
    <Stack spacing={2}>
      <ErrorBanner message={error} />
      <Alert severity="warning">{`Token "${created.name}" was created. Copy it now; it is not shown again.`}</Alert>
      <Stack direction="row" spacing={1} className="token-dialog__token">
        <TextField
          label="Token"
          size="small"
          fullWidth
          value={created.token}
          helperText={
            created.expires_at ? `Expires ${fmtDate(created.expires_at)}` : 'Never expires'
          }
          slotProps={{ htmlInput: { readOnly: true, className: 'token-dialog__token-input' } }}
          onFocus={(e) => e.target.select()}
        />
        <Tooltip title={copied ? 'Copied' : 'Copy token'}>
          <IconButton aria-label="Copy token" onClick={() => void copy()}>
            <SymbolIcon name="content_copy" fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>
    </Stack>
  );
}

function TokensTable({
  tokens,
  loading,
  onRevoke,
}: {
  tokens: ApiToken[];
  loading: boolean;
  onRevoke: (token: ApiToken) => void;
}) {
  const date = (d: string | null, none: string) => (d ? fmtDate(d) : none);
  return (
    <TableContainer>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell>Name</TableCell>
            <TableCell>Token</TableCell>
            <TableCell>Created</TableCell>
            <TableCell>Expires</TableCell>
            <TableCell>Last used</TableCell>
            <TableCell>Actions</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {tokens.map((tok) => (
            <TableRow key={tok.id} hover>
              <TableCell>{tok.name}</TableCell>
              <TableCell className="token-dialog__hint">{tok.hint}</TableCell>
              <TableCell>{fmtDate(tok.created_at)}</TableCell>
              <TableCell>{date(tok.expires_at, 'Never')}</TableCell>
              <TableCell>{date(tok.last_used_at, 'Never used')}</TableCell>
              <TableCell>
                <Button
                  size="small"
                  color="error"
                  aria-label={`Revoke token ${tok.name}`}
                  onClick={() => onRevoke(tok)}
                >
                  Revoke
                </Button>
              </TableCell>
            </TableRow>
          ))}
          {tokens.length === 0 && (
            <TableRow>
              <TableCell colSpan={6} align="center">
                {loading ? 'Loading…' : 'No API tokens'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
}

function CreateTokenForm({
  maxLifetimeSeconds,
  onCreate,
}: {
  maxLifetimeSeconds: number | null;
  onCreate: (name: string, expiresAt: string | null) => Promise<void>;
}) {
  const [name, setName] = useState('');
  const [amount, setAmount] = useState('30');
  const [unit, setUnit] = useState<TtlUnit>('days');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const maxSeconds = maxLifetimeSeconds ?? DEFAULT_MAX_TTL_SECONDS;
  const ttlSeconds = unit === 'longest' ? 0 : Math.round(Number(amount) * UNIT_SECONDS[unit]);
  const ttlInvalid =
    unit !== 'longest' &&
    (amount.trim() === '' ||
      !Number.isFinite(ttlSeconds) ||
      ttlSeconds < 1 ||
      ttlSeconds > maxSeconds);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      // The maximum itself is left to the server: a clock that is ahead here
      // would exceed it.
      const longest = unit === 'longest' || ttlSeconds === maxLifetimeSeconds;
      const expiresAt = longest ? null : new Date(Date.now() + ttlSeconds * 1000).toISOString();
      await onCreate(name.trim(), expiresAt);
      setName('');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Stack component="form" spacing={2} onSubmit={handleSubmit}>
      <Typography variant="subtitle2">New token</Typography>
      <ErrorBanner message={error} />
      <Stack direction="row" spacing={2} useFlexGap className="token-dialog__fields">
        <TextField
          label="Name"
          size="small"
          required
          autoFocus
          helperText="E.g. the device or program using it"
          value={name}
          onChange={(e) => setName(e.target.value)}
          slotProps={{ htmlInput: { maxLength: MAX_NAME_LENGTH } }}
        />
        <TextField
          label="Valid for"
          type="number"
          size="small"
          required={unit !== 'longest'}
          disabled={unit === 'longest'}
          error={ttlInvalid}
          helperText={
            maxLifetimeSeconds === null
              ? 'Up to 10 years'
              : `Up to ${fmtMaxLifetime(maxLifetimeSeconds)}`
          }
          value={amount}
          onChange={(e) => setAmount(e.target.value)}
          slotProps={{ htmlInput: { min: 1, step: 1 } }}
          className="token-dialog__amount"
        />
        <TextField
          select
          label="Unit"
          size="small"
          value={unit}
          onChange={(e) => setUnit(e.target.value as TtlUnit)}
          className="token-dialog__unit"
        >
          <MenuItem value="hours">Hours</MenuItem>
          <MenuItem value="days">Days</MenuItem>
          <MenuItem value="longest">
            {maxLifetimeSeconds === null ? 'Never expires' : 'Maximum'}
          </MenuItem>
        </TextField>
      </Stack>
      <Stack direction="row" className="token-dialog__actions">
        <Button
          type="submit"
          variant="contained"
          disabled={submitting || ttlInvalid || !name.trim()}
        >
          Create
        </Button>
      </Stack>
    </Stack>
  );
}

/** Mounted by the modal only while it is open, so it starts fresh each time. */
function TokenManager({ owner }: { owner: TokenOwner }) {
  const api = useApi();
  const confirm = useConfirm();
  const { data: list, loading, error: loadError, reload } = useTokens(owner);
  const [created, setCreated] = useState<CreatedApiToken | null>(null);
  const [error, setError] = useState<string | null>(null);

  const onCreate = async (name: string, expiresAt: string | null) => {
    try {
      setCreated(await api.createToken(owner, { name, expires_at: expiresAt }));
    } finally {
      // Also after a refusal: the sign-in may have become too old meanwhile.
      await reload();
    }
  };

  const onRevoke = async (token: ApiToken) => {
    const ok = await confirm({
      title: 'Revoke token',
      message: `Revoke token "${token.name}"? It stops working immediately.`,
      confirmLabel: 'Revoke',
      destructive: true,
    });
    if (!ok) return;
    setError(null);
    try {
      await api.revokeToken(owner, token.id);
      if (created?.id === token.id) setCreated(null);
      await reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Stack spacing={3} className="token-dialog__content">
      <Alert severity="info">
        {owner.kind === 'self'
          ? 'An API token acts as you, with your rights, until it expires or is revoked. It stops working when your account is deleted or disabled in the directory. Tokens can only be managed after signing in, not with a token.'
          : `These tokens act as the service account service:${owner.name}, which has no administrator rights. Managing them requires membership of the administrator group (ADMIN_GROUP) at the identity provider.`}
      </Alert>
      {created && <CreatedToken key={created.id} created={created} />}
      <ErrorBanner message={error ?? loadError} />
      <TokensTable tokens={list.tokens} loading={loading} onRevoke={(tok) => void onRevoke(tok)} />
      {list.login_required ? (
        <SsoRequiredNotice reason="recent" />
      ) : (
        <CreateTokenForm maxLifetimeSeconds={list.max_lifetime_seconds} onCreate={onCreate} />
      )}
    </Stack>
  );
}

/** Lists, creates and revokes the API tokens of `owner`: the signed-in
 * user's own, or a service account's. The server refuses all of it to a client
 * certificate, so such a session gets a notice instead. */
export default function TokenDialog({
  open,
  owner,
  onClose,
}: {
  open: boolean;
  owner: TokenOwner | null;
  onClose: () => void;
}) {
  const { method } = useAuth();
  const title = owner?.kind === 'service' ? `API tokens of service:${owner.name}` : 'My API tokens';
  return (
    <Modal open={open} title={title} onClose={onClose}>
      {method === 'certificate' ? <SsoRequiredNotice /> : owner && <TokenManager owner={owner} />}
    </Modal>
  );
}
