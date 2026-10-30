// Admin console: professor invites of one org. Server side: backend/internal/invites.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export type InviteStatus = 'pending' | 'expired' | 'accepted' | 'revoked'
export type InviteFilter = 'open' | 'all'

export interface Invite {
  id: string
  email: string
  locale: 'fr' | 'ar'
  status: InviteStatus
  expires_at: string
  created_at: string
  accepted_at: string | null
  revoked_at: string | null
}

const base = (orgId: string) => `/app/admin/orgs/${encodeURIComponent(orgId)}/invites`

export const inviteKeys = {
  all: (orgId: string) => ['admin', 'invites', orgId] as const,
  list: (orgId: string, filter: InviteFilter) => ['admin', 'invites', orgId, filter] as const,
}

export const invitesQuery = (orgId: string, filter: InviteFilter) =>
  queryOptions({
    queryKey: inviteKeys.list(orgId, filter),
    queryFn: async ({ signal }) => (await api.get<{ invites: Invite[] }>(`${base(orgId)}?status=${filter}`, { signal })).invites,
  })

/** Refetches the lists after an action, even a failed one (a row may have changed in another tab). */
async function after<T>(qc: QueryClient, orgId: string, p: Promise<T>): Promise<T> {
  try {
    return await p
  } finally {
    await qc.invalidateQueries({ queryKey: inviteKeys.all(orgId) })
  }
}

export const createInvite = (qc: QueryClient, orgId: string, email: string, locale: 'fr' | 'ar') =>
  after(qc, orgId, api.post<{ invite: Invite }>(base(orgId), { email, locale }).then((r) => r.invite))

export const resendInvite = (qc: QueryClient, orgId: string, id: string) =>
  after(qc, orgId, api.post<{ invite: Invite }>(`${base(orgId)}/${encodeURIComponent(id)}/resend`).then((r) => r.invite))

export const revokeInvite = (qc: QueryClient, orgId: string, id: string) =>
  after(qc, orgId, api.post<{ invite: Invite }>(`${base(orgId)}/${encodeURIComponent(id)}/revoke`).then((r) => r.invite))

const ERRORS: Record<string, MessageKey> = {
  invalid_email: 'invite.error.invalid_email',
  already_member: 'invite.error.already_member',
  not_a_professor: 'invite.error.not_a_professor',
  invite_pending: 'invite.error.invite_pending',
  invite_closed: 'invite.error.invite_closed',
  org_archived: 'invite.error.org_archived',
}

/** The message for a failed invite action; `field` marks errors about the address. */
export function inviteError(err: unknown): { key: MessageKey; field: boolean } | null {
  if (!err) return null
  const known = isApiError(err) ? ERRORS[err.code] : undefined
  if (known) return { key: known, field: isApiError(err) && ['invalid_email', 'already_member', 'not_a_professor', 'invite_pending'].includes(err.code) }
  return { key: errorMessageKey(err), field: false }
}
