import { type FormEvent, useState } from 'react';
import { Alert, Button, Checkbox, FormControlLabel, Stack, TextField } from '@mui/material';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import { errorMessage } from '../../lib/errors';
import { SERVICE_NAME_PATTERN } from './serviceAccount';
import './ServiceAccountDialog.scss';

/** Asks for the name of a service account to issue tokens to. The account of
 * a notification receiver is created right away, any other's when one of its tokens
 * is first used. */
export default function ServiceAccountDialog({
  open,
  onClose,
  onSubmit,
}: {
  open: boolean;
  onClose: () => void;
  onSubmit: (name: string, notificationsOnly: boolean) => Promise<void>;
}) {
  const [name, setName] = useState('');
  const [notificationsOnly, setNotificationsOnly] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const trimmed = name.trim();
  const invalid = trimmed !== '' && !SERVICE_NAME_PATTERN.test(trimmed);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (trimmed === '' || invalid) return;
    setError(null);
    setSubmitting(true);
    try {
      await onSubmit(trimmed, notificationsOnly);
      setName('');
      setNotificationsOnly(false);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal open={open} title="New service account" onClose={onClose}>
      <Stack
        component="form"
        spacing={2}
        onSubmit={handleSubmit}
        className="service-account-dialog__content"
      >
        <Alert severity="info">
          A service account is a program (another service or a script) that calls this server with
          its own API tokens. With full access it may read and change units like any user.
        </Alert>
        <ErrorBanner message={error} />
        <TextField
          label="Name"
          size="small"
          required
          autoFocus
          error={invalid}
          helperText="A lowercase letter, then lowercase letters, digits and dashes (at most 63); the account is service:<name>"
          value={name}
          onChange={(e) => setName(e.target.value)}
          slotProps={{ htmlInput: { spellCheck: false, autoCapitalize: 'none' } }}
        />
        <FormControlLabel
          control={
            <Checkbox
              checked={notificationsOnly}
              onChange={(e) => setNotificationsOnly(e.target.checked)}
            />
          }
          label="Only receive notifications (third-party system, over the WebSocket /api/notifications/events)"
        />
        <Stack direction="row" className="service-account-dialog__actions">
          <Button
            type="submit"
            variant="contained"
            disabled={submitting || trimmed === '' || invalid}
          >
            Next
          </Button>
        </Stack>
      </Stack>
    </Modal>
  );
}
