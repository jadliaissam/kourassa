// Professor workspace: the orgs the professor belongs to and the session's
// active org (backend: internal/auth/orgs.go).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { meQuery, type Account } from '../auth/session'

export interface MyOrg {
  id: string
  name: string
  slug: string
  timezone: string
  logo_url?: string | null
}

export const myOrgsQuery = queryOptions({
  queryKey: ['me', 'orgs'],
  queryFn: async ({ signal }) => (await api.get<{ orgs: MyOrg[] }>('/app/me/orgs', { signal })).orgs,
})

/**
 * Makes orgId the session's active org (the server checks the membership:
 * 404 otherwise). Data cached under the previous org is dropped, since the
 * next requests run in the new org's scope.
 */
export async function switchOrg(queryClient: QueryClient, orgId: string): Promise<Account> {
  const { account } = await api.post<{ account: Account }>('/app/me/active-org', { org_id: orgId })
  queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== 'me' })
  queryClient.setQueryData(meQuery.queryKey, account)
  void queryClient.invalidateQueries({ queryKey: myOrgsQuery.queryKey })
  return account
}
