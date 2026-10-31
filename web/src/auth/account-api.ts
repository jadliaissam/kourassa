// Account and security (M1-T07b; backend: internal/auth/account.go): the
// password change and the language and theme saved on the account.
import type { QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { meQuery, type Account } from './session'

/** Changes the password; the account's other sessions end. */
export const changePassword = (current: string, next: string) =>
  api.post<{ sessions_ended: number }>('/app/me/password', { current_password: current, new_password: next })

/** Saves the language and/or theme on the account and updates the cached account. */
export async function savePreferences(qc: QueryClient, prefs: Partial<Pick<Account, 'locale' | 'theme'>>): Promise<Account> {
  const { account } = await api.put<{ account: Account }>('/app/me/preferences', prefs)
  qc.setQueryData(meQuery.queryKey, account)
  return account
}
