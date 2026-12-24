import { useEffect, useState } from 'react';
import { Alert, AlertTitle, Snackbar } from '@mui/material';
import { useQueryClient } from '@tanstack/react-query';
import { queryKeys } from '../api/queryKeys';
import type { NotificationKind, Unit, UnitNotification } from '../api/types';
import { onNotification } from '../lib/notificationEvents';
import { changedText, nextAnnounced, notificationKindLabels } from '../lib/notifications';

/** An abort is grey: neither an alarm nor just information. */
const alertProps: Record<NotificationKind, object> = {
  alarm: { severity: 'error' },
  mission_update: { severity: 'info' },
  mission_abort: { severity: 'info', sx: { bgcolor: 'grey.700', color: 'common.white' } },
};

/** Announces notifications pushed over the unit event stream while a page
 * that follows it (units list, map) is open. Shows one until closed. */
export default function NotificationSnackbar() {
  const [shown, setShown] = useState<UnitNotification | null>(null);
  const queryClient = useQueryClient();
  // Only follows the stream the open page opened; it doesn't open its own.
  useEffect(
    () => onNotification((incoming) => setShown((current) => nextAnnounced(current, incoming))),
    [],
  );

  if (!shown) return null;
  const units = queryClient.getQueryData<Unit[]>(queryKeys.units) ?? [];
  const unitName = units.find((u) => u.id === shown.unitId)?.name ?? '';
  const changed = changedText(shown);
  return (
    <Snackbar
      open
      anchorOrigin={{ vertical: 'top', horizontal: 'center' }}
      onClose={(_, reason) => reason !== 'clickaway' && setShown(null)}
    >
      <Alert variant="filled" onClose={() => setShown(null)} {...alertProps[shown.kind]}>
        <AlertTitle>{`${notificationKindLabels[shown.kind]} for ${unitName}`}</AlertTitle>
        {shown.title ?? shown.referenceId}
        {shown.address && <div>{shown.address}</div>}
        {changed && <div>{changed}</div>}
        {shown.kind === 'mission_abort' && shown.details && <div>{shown.details}</div>}
      </Alert>
    </Snackbar>
  );
}
