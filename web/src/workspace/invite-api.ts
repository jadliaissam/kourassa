// The invite link page (backend: internal/invites, public routes).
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
