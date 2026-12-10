import { useApi } from './useApi';
import { queryKeys } from '../api/queryKeys';
import { useApiQuery } from './useApiQuery';
import type { InstanceInfo } from '../api/types';
import { APP_NAME } from '../lib/appName';

const NO_INSTANCE: InstanceInfo = {};

/** The configured instance name (GET /api/instance), falling back to the
 * product name when none is set or it hasn't loaded yet. */
export function useInstanceName(): string {
  const api = useApi();
  const { data } = useApiQuery(
    { queryKey: queryKeys.instance, queryFn: () => api.getInstance() },
    NO_INSTANCE,
  );
  return data.name || APP_NAME;
}
