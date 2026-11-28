// Read-only impersonation (backend: internal/auth/impersonation.go; spec
// docs/specs/impersonation.md). Start swaps the session cookie for the
// impersonation's; stop swaps the admin's own session back.
import type { QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { switchIdentity, type Account } from './session'

export interface StartImpersonation {
  account_id: string
  org_id: string
  reason: string
}

/** The admin confirms their password; it is fresh for 5 minutes and spent by the next start. */
export const reauthenticate = (password: string) => api.post<undefined>('/app/auth/reauth', { password })

/** Re-authenticates, then starts; resolves to the impersonated account (`impersonator_id` set). */
export async function startImpersonation(qc: QueryClient, password: string | null, body: StartImpersonation): Promise<Account> {
  // null: no password on the account, the session was confirmed with Google.
  if (password !== null) await reauthenticate(password)
  const { account } = await api.post<{ account: Account }>('/app/admin/impersonations', body)
  switchIdentity(qc, account)
  return account
}

/** Ends the impersonation; resolves to the admin's account, or null when their own session is gone too. */
export async function stopImpersonation(qc: QueryClient): Promise<Account | null> {
  const res = await api.post<{ account: Account } | undefined>('/app/auth/impersonation/stop')
  if (!res) {
    switchIdentity(qc, null)
    return null
  }
  switchIdentity(qc, res.account)
  return res.account
}
