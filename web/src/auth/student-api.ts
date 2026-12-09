// Student accounts (backend: internal/auth/students.go, docs/specs/auth.md):
// signup from a class's join code, email verification by code or link.
import type { QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { afterSignOut, meQuery, switchIdentity, type Account } from './session'

/** What a join code opens, as the signup page shows it. */
export interface JoinClass {
  class_title: string
  org_name: string
  professor_name: string
  org_logo_url?: string | null
  /** The class's banner, else its course's, else the org's (MD-T01s). */
  banner_url?: string | null
}

export const joinClassQuery = (code: string) => ({
  queryKey: ['join-class', code] as const,
  queryFn: async () => (await api.post<{ class: JoinClass }>('/public/classes/lookup', { code })).class,
  retry: false,
  staleTime: 60_000,
})

export interface SignupInput {
  code: string
  /** The Latin first and last name (required). */
  first_name: string
  last_name: string
  /** The Arabic pair (both or neither); left out when none. */
  first_name_ar?: string
  last_name_ar?: string
  email: string
  password: string
  locale: 'fr' | 'ar'
}

/** Creates the account (signed in, not verified yet). */
export async function signup(qc: QueryClient, input: SignupInput): Promise<Account> {
  await afterSignOut()
  const { account } = await api.post<{ account: Account }>('/public/students/signup', input)
  switchIdentity(qc, account)
  return account
}

/** Confirms the signed-in account's address with the emailed code. */
export async function verifyCode(qc: QueryClient, code: string): Promise<Account> {
  const { account } = await api.post<{ account: Account }>('/app/me/email/verify', { code })
  qc.setQueryData(meQuery.queryKey, account)
  return account
}

/** Confirms an address from the emailed link (with or without a session). */
export async function verifyLink(qc: QueryClient, token: string): Promise<void> {
  await api.post('/public/email/verify', { token })
  await qc.invalidateQueries({ queryKey: meQuery.queryKey })
}

/** Sends a new code and link (at most one a minute). */
export async function resendCode(): Promise<void> {
  await api.post('/app/me/email/resend')
}
