// Google sign-in (G-T03; contract: docs/specs/auth.md "Google sign-in").
// Imported by lazy chunks only: keep it out of the app shell.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'

export const providersQuery = queryOptions({
  queryKey: ['auth-providers'],
  queryFn: ({ signal }) => api.get<{ google: boolean }>('/public/auth/providers', { signal }),
  staleTime: Infinity,
  retry: false,
})

export interface GoogleStart {
  return_to?: string
  invite_token?: string
  join_code?: string
  locale?: string
}

/** A full-page navigation to Google (an object so tests can replace it). */
export const browser = { go: (url: string) => window.location.assign(url) }

const leave = async (path: string, body: GoogleStart) => browser.go((await api.post<{ url: string }>(path, body)).url)

export const startGoogle = (body: GoogleStart) => leave('/app/auth/google/start', body)
export const linkGoogle = () => leave('/app/me/google/link', {})
export const reauthWithGoogle = (returnTo: string) => leave('/app/me/google/reauth', { return_to: returnTo })
export const unlinkGoogle = () => api.delete<undefined>('/app/me/google')
export const setFirstPassword = (password: string) => api.post<{ sessions_ended: number }>('/app/me/password', { new_password: password })

// The invite token never travels through Google in a URL: this tab keeps it.
const INVITE_KEY = 'kourassa.invite'

export function keepInviteToken(token: string) {
  try {
    sessionStorage.setItem(INVITE_KEY, token)
  } catch {
    // storage blocked: the person opens the email's link again
  }
}

export function keptInviteToken(): string {
  try {
    return sessionStorage.getItem(INVITE_KEY) ?? ''
  } catch {
    return ''
  }
}

const ERRORS: Record<string, MessageKey> = {
  google_failed: 'google.error.failed',
  google_cancelled: 'google.error.cancelled',
  google_rate_limited: 'errors.rateLimited',
  google_unverified_email: 'google.error.unverified',
  google_no_account: 'google.error.noAccount',
  google_need_class_link: 'google.error.needClassLink',
  google_invalid_code: 'student.invalidCode',
  google_invite_pending: 'google.error.invitePending',
  google_account_changed: 'inviteAccept.error.account_changed',
  google_password_only: 'google.error.passwordOnly',
  google_account_disabled: 'inviteAccept.error.account_disabled',
  google_email_not_authoritative: 'google.error.notAuthoritative',
  google_account_mismatch: 'google.error.mismatch',
  google_email_mismatch: 'google.error.emailMismatch',
  invite_not_found: 'inviteAccept.error.not_found',
  invite_used: 'inviteAccept.error.used',
  invite_revoked: 'inviteAccept.error.revoked',
  invite_expired: 'inviteAccept.error.expired',
  invite_org_archived: 'inviteAccept.error.org_archived',
  not_a_professor: 'invite.error.not_a_professor',
  account_disabled: 'inviteAccept.error.account_disabled',
  account_changed: 'inviteAccept.error.account_changed',
}

/** The message of a redirect's `google_error` code. */
export const googleErrorKey = (code: string): MessageKey => ERRORS[code] ?? 'google.error.failed'
