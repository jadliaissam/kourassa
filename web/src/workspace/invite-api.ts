// The invite link page (backend: internal/invites, public routes).
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { namePartsBody, type NameParts } from '../auth/name-parts'

export interface InviteLink {
  org_name: string
  org_logo_url?: string | null
  org_banner_url?: string | null
  email: string
  locale: 'fr' | 'ar'
  expires_at: string
  has_account: boolean
}

export interface AcceptResult {
  /** signed_in: a new account was created and its session started; sign_in: an existing professor signs in. */
  result: 'signed_in' | 'sign_in'
  org_id: string
}

export const lookupInvite = (token: string) => api.post<{ invite: InviteLink }>('/public/invites/lookup', { token }).then((r) => r.invite)

/** `names` is null for an address that already has an account (it keeps its names). */
export const acceptInvite = (token: string, names: NameParts | null, password: string) =>
  api.post<AcceptResult>('/public/invites/accept', { token, ...(names && namePartsBody(names, true)), password })

/** An open invitation of the signed-in professor's address (backend: internal/invites/mine.go). */
export interface MyInvite {
  id: string
  org_id: string
  org_name: string
  expires_at: string
}

export const myInvitesQuery = queryOptions({
  queryKey: ['me', 'invites'],
  queryFn: async ({ signal }) => (await api.get<{ invites: MyInvite[] }>('/app/me/invites', { signal })).invites,
})

/** Joins the invite's org; the caller then switches to it. */
export const acceptMyInvite = (id: string) => api.post<{ org_id: string }>(`/app/me/invites/${id}/accept`, {})
