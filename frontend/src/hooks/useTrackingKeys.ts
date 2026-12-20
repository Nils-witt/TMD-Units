import { useApi } from './useApi';
import { queryKeys } from '../api/queryKeys';
import { type ApiQueryResult, useApiQuery } from './useApiQuery';
import type { TrackingKey } from '../api/types';

const NO_KEYS: TrackingKey[] = [];

/** GET /api/units/{id}/tracking-keys, oldest first. */
export function useTrackingKeys(id: string): ApiQueryResult<TrackingKey[]> {
  const api = useApi();
  return useApiQuery(
    {
      queryKey: queryKeys.unitTrackingKeys(id),
      queryFn: () => api.listTrackingKeys(id),
      fresh: true,
    },
    NO_KEYS,
  );
}
