import { Chip, Stack, Typography } from '@mui/material';
import { useState } from 'react';
import type { Unit } from '../../api/types';
import { useApi } from '../../hooks/useApi';
import { useConfirm } from '../../hooks/useConfirm';
import { errorMessage } from '../../lib/errors';
import { fmsStatusLabels } from '../../lib/fmsStatus';
import { fmtDate } from '../../lib/format';

/** The unit's pending FMS 0, 5 and 9 requests, which leave its status alone.
 * Clicking one acknowledges it; the unit event stream then brings the change
 * into the list. A synced unit's is acknowledged at its remote. */
export default function UnitRequestChips({ unit }: { unit: Unit }) {
  const api = useApi();
  const confirm = useConfirm();
  const [busy, setBusy] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const pending = unit.requests.filter((r) => r.acknowledgedAt === null);
  if (pending.length === 0) return null;

  const acknowledge = async (code: number) => {
    const ok = await confirm({
      title: 'Acknowledge request',
      message: `Acknowledge status ${code} (${fmsStatusLabels[code]}) of ${unit.name}?`,
      confirmLabel: 'Acknowledge',
    });
    if (!ok) return;
    setBusy(code);
    setError(null);
    try {
      await api.acknowledgeUnitStatusRequest(unit.id, code);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <Stack direction="row" spacing={0.5} useFlexGap className="unit-row__requests">
        {pending.map((r) => (
          <Chip
            key={r.code}
            size="small"
            color={r.code === 0 ? 'error' : 'warning'}
            variant={r.code === 0 ? 'filled' : 'outlined'}
            label={`Request ${r.code}`}
            title={`${fmsStatusLabels[r.code]}, ${fmtDate(r.timestamp)}. Click to acknowledge.`}
            aria-label={`Acknowledge status ${r.code} of ${unit.name}`}
            disabled={busy !== null}
            onClick={() => void acknowledge(r.code)}
          />
        ))}
      </Stack>
      {error && (
        <Typography variant="caption" color="error" component="div">
          {error}
        </Typography>
      )}
    </>
  );
}
