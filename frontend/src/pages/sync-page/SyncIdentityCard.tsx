import { useState } from 'react';
import { IconButton, Paper, Stack, TextField, Tooltip, Typography } from '@mui/material';
import ErrorBanner from '../../components/ErrorBanner';
import { useSyncIdentity } from '../../hooks/useSync';
import SymbolIcon from '../../components/symbols/SymbolIcon';

function CopyField({
  label,
  value,
  multiline,
}: {
  label: string;
  value: string;
  multiline?: boolean;
}) {
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setError(null);
    } catch {
      setError('Could not copy to the clipboard. Select the text and copy it manually.');
    }
  };

  return (
    <Stack spacing={1}>
      <ErrorBanner message={error} />
      <Stack direction="row" spacing={1} className="sync-page__copy-field">
        <TextField
          label={label}
          size="small"
          fullWidth
          multiline={multiline}
          value={value}
          slotProps={{ htmlInput: { readOnly: true, className: 'sync-page__mono' } }}
          onFocus={(e) => e.target.select()}
        />
        <Tooltip title={copied ? 'Copied' : 'Copy'}>
          <span>
            <IconButton aria-label={`Copy ${label}`} disabled={!value} onClick={() => void copy()}>
              <SymbolIcon name="content_copy" fontSize="small" />
            </IconButton>
          </span>
        </Tooltip>
      </Stack>
    </Stack>
  );
}

/** This instance's server UUID and public key, which other instances register
 * as an API key to let it sync from them. */
export default function SyncIdentityCard() {
  const { data: identity, error } = useSyncIdentity();
  return (
    <Paper className="sync-page__identity">
      <Typography variant="h6" component="h2">
        This instance
      </Typography>
      <Typography variant="body2" color="text.secondary">
        {
          'To sync units from another instance, an administrator there registers this server UUID and public key as an API key (Users → API keys) for a user who may read units. Then add that instance below.'
        }
      </Typography>
      <ErrorBanner message={error} />
      <CopyField label="Server UUID" value={identity.serverUuid} />
      <CopyField label="Public key" value={identity.publicKeyPem.trim()} multiline />
    </Paper>
  );
}
