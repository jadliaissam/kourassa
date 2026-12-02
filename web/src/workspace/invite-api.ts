// The invite link page (backend: internal/invites, public routes).
import { api } from '../api/client'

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

export const acceptInvite = (token: string, displayName: string, displayNameAr: string, password: string) =>
  api.post<AcceptResult>('/public/invites/accept', { token, display_name: displayName, ...(displayNameAr && { display_name_ar: displayNameAr }), password })
