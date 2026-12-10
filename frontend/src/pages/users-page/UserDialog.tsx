import { type FormEvent, useState } from 'react';
import { Button, FormControlLabel, Stack, Switch } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { User } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import { errorMessage } from '../../lib/errors';
import './UserDialog.scss';

export interface UserFormValues {
  isAdmin: boolean;
}

/** Mounted by the modal only while it is open, so it starts fresh each time. */
function UserForm({
  user,
  self,
  onClose,
  onSubmit,
}: {
  user: User;
  self: boolean;
  onClose: () => void;
  onSubmit: (values: UserFormValues) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [isAdmin, setIsAdmin] = useState(user.isAdmin);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const adminManaged = user.adminManaged;

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await onSubmit({ isAdmin });
      onClose();
    } catch (err) {
      setError(errorMessage(err));
      setSubmitting(false);
    }
  };

  return (
    <Stack component="form" spacing={3} className="user-dialog__form" onSubmit={handleSubmit}>
      <ErrorBanner message={error} />
      <FormControlLabel
        control={
          <Switch
            checked={isAdmin}
            disabled={self || adminManaged}
            onChange={(e) => setIsAdmin(e.target.checked)}
          />
        }
        label={
          adminManaged
            ? t('userDialog.isAdminManaged')
            : self
              ? t('userDialog.isAdminSelf')
              : t('userDialog.isAdmin')
        }
      />
      <Stack direction="row" spacing={1} className="user-dialog__actions">
        <Button onClick={onClose} disabled={submitting}>
          {t('common.cancel')}
        </Button>
        <Button type="submit" variant="contained" disabled={submitting}>
          {t('common.save')}
        </Button>
      </Stack>
    </Stack>
  );
}

/** Edits a user's administrator role. Accounts come from the OpenID
 * provider, so there is no form to create one. */
export default function UserDialog({
  open,
  user,
  self,
  onClose,
  onSubmit,
}: {
  open: boolean;
  user: User | null;
  self: boolean;
  onClose: () => void;
  onSubmit: (values: UserFormValues) => Promise<void>;
}) {
  const { t } = useTranslation();
  return (
    <Modal
      open={open && user != null}
      title={user ? t('userDialog.editTitle', { name: user.username }) : ''}
      onClose={onClose}
    >
      {user && <UserForm user={user} self={self} onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
