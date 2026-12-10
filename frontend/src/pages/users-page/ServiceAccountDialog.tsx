import { type FormEvent, useState } from 'react';
import { Alert, Button, Stack, TextField } from '@mui/material';
import Modal from '../../components/Modal';
import { SERVICE_NAME_PATTERN } from './serviceAccount';
import './ServiceAccountDialog.scss';

/** Asks for the name of a service account to issue tokens to; its account
 * appears in the list once one of its tokens is first used. */
export default function ServiceAccountDialog({
  open,
  onClose,
  onSubmit,
}: {
  open: boolean;
  onClose: () => void;
  onSubmit: (name: string) => void;
}) {
  const [name, setName] = useState('');
  const trimmed = name.trim();
  const invalid = trimmed !== '' && !SERVICE_NAME_PATTERN.test(trimmed);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (trimmed === '' || invalid) return;
    onSubmit(trimmed);
    setName('');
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
          its own API tokens. Its account is created when one of its tokens is first used.
        </Alert>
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
        <Stack direction="row" className="service-account-dialog__actions">
          <Button type="submit" variant="contained" disabled={trimmed === '' || invalid}>
            Next
          </Button>
        </Stack>
      </Stack>
    </Modal>
  );
}
