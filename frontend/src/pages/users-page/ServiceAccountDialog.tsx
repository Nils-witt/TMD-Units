import { type FormEvent, useState } from 'react';
import { Alert, Button, Stack, TextField } from '@mui/material';
import { useTranslation } from 'react-i18next';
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
  const { t } = useTranslation();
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
    <Modal open={open} title={t('serviceAccount.title')} onClose={onClose}>
      <Stack
        component="form"
        spacing={2}
        onSubmit={handleSubmit}
        className="service-account-dialog__content"
      >
        <Alert severity="info">{t('serviceAccount.info')}</Alert>
        <TextField
          label={t('serviceAccount.nameLabel')}
          size="small"
          required
          autoFocus
          error={invalid}
          helperText={t('serviceAccount.nameHint')}
          value={name}
          onChange={(e) => setName(e.target.value)}
          slotProps={{ htmlInput: { spellCheck: false, autoCapitalize: 'none' } }}
        />
        <Stack direction="row" className="service-account-dialog__actions">
          <Button type="submit" variant="contained" disabled={trimmed === '' || invalid}>
            {t('common.next')}
          </Button>
        </Stack>
      </Stack>
    </Modal>
  );
}
