import { useApi } from './useApi';
import { queryKeys } from '../api/queryKeys';
import { type ApiQueryResult, useApiQuery } from './useApiQuery';
import type { UnitNotification } from '../api/types';

const NO_NOTIFICATIONS: UnitNotification[] = [];

/** GET /api/units/{id}/notifications, newest first; refetched when the unit
 * event stream reports one for the unit. Disabled while `id` is null. */
export function useUnitNotifications(id: string | null): ApiQueryResult<UnitNotification[]> {
  const api = useApi();
  return useApiQuery(
    {
      queryKey: queryKeys.unitNotifications(id ?? ''),
      queryFn: () => api.listUnitNotifications(id!),
      enabled: id != null,
      fresh: true,
    },
    NO_NOTIFICATIONS,
  );
}
