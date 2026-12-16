// Login addresses of a professor's or a student's account (spec
// docs/specs/auth.md "Login emails"). The admin changes the primary address
// and sends reset links (never for a Google account), and adds login emails:
// each signs in with its own password, set from a link mailed to it. The
// account's owner changes a login email's password or removes it; the
// primary address is never removable. Server side: backend/internal/auth.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export interface LoginEmail {
  id: string
  email: string
  /** True once a password was set from the mailed link. */
  verified: boolean
  has_password: boolean
  created_at: string
  verified_at: string | null
  /** From an official list: signs in only once the account accepts it. */
  pending: boolean
}

export interface LoginAccount {
  id: string
  kind: 'professor' | 'student'
  org_id: string | null
  email: string
  email_verified: boolean
  status: 'active' | 'disabled' | 'pending_deletion'
  google_linked: boolean
  has_password: boolean
}

export interface AccountLogins {
  account: LoginAccount
  emails: LoginEmail[]
}

export interface MyLogins {
  primary: string
  google_linked: boolean
  emails: LoginEmail[]
}

/** The most login emails per account (auth.MaxLoginEmails). */
export const MAX_LOGIN_EMAILS = 5

const base = (accountId: string) => `/app/admin/accounts/${encodeURIComponent(accountId)}`

export const loginKeys = {
  account: (id: string) => ['admin', 'logins', id] as const,
  mine: ['me', 'emails'] as const,
}

export const accountLoginsQuery = (accountId: string) =>
  queryOptions({
    queryKey: loginKeys.account(accountId),
    queryFn: ({ signal }) => api.get<AccountLogins>(`${base(accountId)}/logins`, { signal }),
  })

async function settle(qc: QueryClient, accountId: string, data?: AccountLogins) {
  if (data) qc.setQueryData(loginKeys.account(accountId), data)
  await qc.invalidateQueries({ queryKey: loginKeys.account(accountId) })
  // The professor directory shows the primary address.
  await qc.invalidateQueries({ queryKey: ['admin', 'professors'] })
}

/** Changes the primary address (not a Google account): every session ends; sendReset mails a link to the new address. */
export async function changePrimaryEmail(qc: QueryClient, accountId: string, email: string, sendReset: boolean) {
  const data = await api.put<AccountLogins>(`${base(accountId)}/email`, { email, send_reset: sendReset })
  await settle(qc, accountId, data)
  return data
}

/** Mails a reset link to the primary address (not a Google account; one a minute). */
export const sendPrimaryReset = (accountId: string) => api.post<undefined>(`${base(accountId)}/password-reset`)

export async function addLoginEmail(qc: QueryClient, accountId: string, email: string) {
  const data = await api.post<AccountLogins>(`${base(accountId)}/emails`, { email })
  await settle(qc, accountId, data)
  return data
}

export async function removeLoginEmail(qc: QueryClient, accountId: string, emailId: string) {
  const data = await api.delete<AccountLogins>(`${base(accountId)}/emails/${encodeURIComponent(emailId)}`)
  await settle(qc, accountId, data)
  return data
}

/** Mails the login email its link again: to set its first password, or to reset it. */
export const sendLoginEmailLink = (accountId: string, emailId: string) =>
  api.post<undefined>(`${base(accountId)}/emails/${encodeURIComponent(emailId)}/password-reset`)

export const myEmailsQuery = () =>
  queryOptions({
    queryKey: loginKeys.mine,
    queryFn: ({ signal }) => api.get<MyLogins>('/app/me/emails', { signal }),
  })

/** The owner changes a login email's password; that address's other sessions end. */
export const changeMyEmailPassword = (emailId: string, current: string, next: string) =>
  api.post<{ sessions_ended: number }>(`/app/me/emails/${encodeURIComponent(emailId)}/password`, {
    current_password: current,
    new_password: next,
  })

/** The owner accepts a login email from an official list: it signs in from now on. */
export async function acceptMyEmail(qc: QueryClient, emailId: string) {
  await api.post<undefined>(`/app/me/emails/${encodeURIComponent(emailId)}/accept`)
  await qc.invalidateQueries({ queryKey: loginKeys.mine })
}

export async function removeMyEmail(qc: QueryClient, emailId: string) {
  await api.delete<undefined>(`/app/me/emails/${encodeURIComponent(emailId)}`)
  await qc.invalidateQueries({ queryKey: loginKeys.mine })
}

const ERRORS: Record<string, MessageKey> = {
  invalid_email: 'logins.error.invalidEmail',
  email_taken: 'logins.error.taken',
  same_email: 'logins.error.same',
  google_account: 'logins.error.google',
  account_disabled: 'logins.error.disabled',
  too_many_emails: 'logins.error.tooMany',
  not_found: 'logins.error.notFound',
  wrong_password: 'account.password.wrong',
  invalid_password: 'account.password.invalid',
  reauth_locked: 'account.password.locked',
  password_changed: 'account.password.changedElsewhere',
  password_not_set: 'logins.error.passwordNotSet',
  email_pending: 'logins.error.pending',
}

export const loginsErrorKey = (err: unknown): MessageKey => errorMessageKey(err, ERRORS)
