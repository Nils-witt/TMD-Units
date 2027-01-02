import { useApi } from './useApi';
import { queryKeys } from '../api/queryKeys';
import { type ApiQueryResult, useApiQuery } from './useApiQuery';
import type { ApiTokenList, TokenOwner } from '../api/types';

const NO_TOKENS: ApiTokenList = {
  tokens: [],
  max_lifetime_seconds: null,
  login_required: false,
};

/** The owner's API tokens: GET /api/tokens, or for a service account
 * GET /api/service-accounts/{name}/tokens (members of ADMIN_GROUP only). */
export function useTokens(owner: TokenOwner): ApiQueryResult<ApiTokenList> {
  const api = useApi();
  return useApiQuery(
    {
      queryKey: queryKeys.tokens(owner.kind === 'self' ? null : owner.name),
      queryFn: () => api.listTokens(owner),
      fresh: true,
    },
    NO_TOKENS,
  );
}
