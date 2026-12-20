import { type FormEvent, useState } from 'react';
import {
  Alert,
  Button,
  IconButton,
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
import type { CreatedTrackingKey, TrackingKey, Unit } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import SymbolIcon from '../../components/symbols/SymbolIcon';
import { useApi } from '../../hooks/useApi';
import { useConfirm } from '../../hooks/useConfirm';
import { useTrackingKeys } from '../../hooks/useTrackingKeys';
import { errorMessage } from '../../lib/errors';
import { fmtDate } from '../../lib/format';
import './UnitTrackingDialog.scss';

/** The server's longest label (domain.MaxTrackingKeyLabelLength). */
const MAX_LABEL_LENGTH = 100;

/** A read-only value with a copy button, for typing into a phone app. */
function CopyField({
  label,
  value,
  helperText,
}: {
  label: string;
  value: string;
  helperText?: string;
}) {
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
    } catch {
      setError('Could not copy to the clipboard. Select the text and copy it manually.');
    }
  };

  return (
    <Stack spacing={1}>
      <ErrorBanner message={error} />
      <Stack direction="row" spacing={1} className="unit-tracking__copy-field">
        <TextField
          label={label}
          size="small"
          fullWidth
          value={value}
          helperText={helperText}
          slotProps={{ htmlInput: { readOnly: true, className: 'unit-tracking__mono' } }}
          onFocus={(e) => e.target.select()}
        />
        <Tooltip title={copied ? 'Copied' : `Copy ${label.toLowerCase()}`}>
          <IconButton aria-label={`Copy ${label.toLowerCase()}`} onClick={() => void copy()}>
            <SymbolIcon name="content_copy" fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>
    </Stack>
  );
}

function KeysTable({
  keys,
  loading,
  onDelete,
}: {
  keys: TrackingKey[];
  loading: boolean;
  onDelete: (key: TrackingKey) => void;
}) {
  return (
    <TableContainer>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell>Label</TableCell>
            <TableCell>Created</TableCell>
            <TableCell>Last report</TableCell>
            <TableCell>Actions</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {keys.map((k) => (
            <TableRow key={k.id} hover>
              <TableCell>{k.label || '–'}</TableCell>
              <TableCell>
                {fmtDate(k.createdAt)}
                <Typography variant="caption" color="text.secondary" component="div">
                  {`by ${k.createdBy ?? 'deleted user'}`}
                </Typography>
              </TableCell>
              <TableCell>{k.lastUsedAt ? fmtDate(k.lastUsedAt) : 'Never'}</TableCell>
              <TableCell>
                <Button
                  size="small"
                  color="error"
                  aria-label={`Delete tracking key ${k.label || k.id}`}
                  onClick={() => onDelete(k)}
                >
                  Delete
                </Button>
              </TableCell>
            </TableRow>
          ))}
          {keys.length === 0 && (
            <TableRow>
              <TableCell colSpan={4} align="center">
                {loading ? 'Loading…' : 'No tracking apps yet'}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
}

function CreateKeyForm({ onCreate }: { onCreate: (label: string) => Promise<void> }) {
  const [label, setLabel] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await onCreate(label.trim());
      setLabel('');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Stack component="form" spacing={2} onSubmit={handleSubmit}>
      <Typography variant="subtitle2">New key</Typography>
      <ErrorBanner message={error} />
      <Stack direction="row" spacing={2} useFlexGap className="unit-tracking__form">
        <TextField
          label="Label"
          size="small"
          helperText="E.g. the phone it is used on"
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          slotProps={{ htmlInput: { maxLength: MAX_LABEL_LENGTH } }}
        />
        <Button type="submit" variant="contained" disabled={submitting}>
          Create
        </Button>
      </Stack>
    </Stack>
  );
}

/** Mounted by the modal only while it is open, so it starts fresh each time. */
function TrackingManager({ unit }: { unit: Unit }) {
  const api = useApi();
  const confirm = useConfirm();
  const { data: keys, loading, error: loadError, reload } = useTrackingKeys(unit.id);
  const [created, setCreated] = useState<CreatedTrackingKey | null>(null);
  const [error, setError] = useState<string | null>(null);
  const serverUrl = `${window.location.origin}/api/osmand`;

  const onCreate = async (label: string) => {
    setCreated(await api.createTrackingKey(unit.id, label));
    await reload();
  };

  const onDelete = async (key: TrackingKey) => {
    const ok = await confirm({
      title: 'Delete tracking key',
      message: `Delete the key${key.label ? ` "${key.label}"` : ''}? The app using it can no longer report the position of ${unit.name}.`,
      confirmLabel: 'Delete',
      destructive: true,
    });
    if (!ok) return;
    setError(null);
    try {
      await api.deleteTrackingKey(unit.id, key.id);
      if (created?.id === key.id) setCreated(null);
      await reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Stack spacing={3} className="unit-tracking__content">
      <Alert severity="info">
        A tracking app that speaks the OsmAnd protocol, such as Traccar Client, reports this
        unit&apos;s position with a key. Enter the server URL and the key as the device identifier.
        Reports act as the user who created the key; the app&apos;s extra values (battery, charging,
        …) become the unit&apos;s attributes starting with &quot;osmand.&quot;.
      </Alert>
      <CopyField label="Server URL" value={serverUrl} />
      {created && (
        <Stack spacing={2} key={created.id}>
          <Alert severity="warning">
            The key was created. Copy it into the app now; it is not shown again.
          </Alert>
          <CopyField label="Device identifier" value={created.key} />
        </Stack>
      )}
      <ErrorBanner message={error ?? loadError} />
      <KeysTable keys={keys} loading={loading} onDelete={(k) => void onDelete(k)} />
      <CreateKeyForm onCreate={onCreate} />
    </Stack>
  );
}

/** Lists, creates and deletes the keys tracking apps report a unit's position with. */
export default function UnitTrackingDialog({
  open,
  unit,
  onClose,
}: {
  open: boolean;
  unit: Unit | null;
  onClose: () => void;
}) {
  return (
    <Modal open={open} title={`Tracking apps of ${unit?.name ?? ''}`} onClose={onClose}>
      {unit && <TrackingManager unit={unit} />}
    </Modal>
  );
}
