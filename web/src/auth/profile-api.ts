// A student's profile and institutional identity (M1-T07a; backend:
// internal/profiles, docs/specs/profiles.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import { meQuery } from './session'
import { resizeImage } from '../api/resize-image'

export interface Profile {
  display_name: string
  email: string
  phone: string | null
  photo_file_id: string | null
  institutional_id: string | null
  institutional_id_confirmed: boolean
  /** Set once verified; pending_email awaits its code. */
  institutional_email: string | null
  pending_email: string | null
  /** An open request to change a confirmed ID (null new id: removal). */
  review: { new_institutional_id: string | null; created_at: string } | null
  /** The IANA time zone of the student's institution (M7-T09): their dates are read and written in it. */
  timezone: string
}

export const profileKey = ['me', 'profile'] as const

export const profileQuery = queryOptions({
  queryKey: profileKey,
  queryFn: async ({ signal }) => (await api.get<{ profile: Profile }>('/app/me/profile', { signal })).profile,
})

async function save(qc: QueryClient, p: Promise<{ profile: Profile }>): Promise<Profile> {
  const { profile } = await p
  qc.setQueryData(profileKey, profile)
  return profile
}

/** Name and phone (an empty phone removes it); the header's name follows. */
export async function saveContact(qc: QueryClient, input: { display_name: string; phone: string }) {
  const profile = await save(qc, api.put('/app/me/profile', input))
  await qc.invalidateQueries({ queryKey: meQuery.queryKey })
  return profile
}

/** Resizes the image in the browser (256 px, ROADMAP 2.4), uploads it and sets it. */
export async function savePhoto(qc: QueryClient, file: File) {
  const small = await resizeImage(file, 256)
  const uploaded = await uploadFile({ purpose: 'profile_photo', file: small })
  return save(qc, api.put('/app/me/photo', { file_id: uploaded.id }))
}

export const removePhoto = (qc: QueryClient) => save(qc, api.delete('/app/me/photo'))

/** Saves the ID; a confirmed one opens a review instead (profile.review). */
export const saveInstitutionalId = (qc: QueryClient, institutional_id: string) =>
  save(qc, api.put('/app/me/institutional-id', { institutional_id }))

/** Sends a code to the address (pending_email until verified). */
export const sendInstitutionalCode = (qc: QueryClient, email: string) => save(qc, api.post('/app/me/institutional-email', { email }))

export const verifyInstitutionalEmail = (qc: QueryClient, code: string) =>
  save(qc, api.post('/app/me/institutional-email/verify', { code }))

export const removeInstitutionalEmail = (qc: QueryClient) => save(qc, api.delete('/app/me/institutional-email'))

/** Stops the pending code; a verified address stays. */
export const cancelInstitutionalCode = (qc: QueryClient) => save(qc, api.delete('/app/me/institutional-email/pending'))

/**
 * Asks for the account's deletion (M1-T23b): a re-authentication with the
 * password, then the request with the email typed. The server ends every
 * session; the caller forgets this one.
 */
export async function requestDeletion(password: string, confirm: string): Promise<{ deletion_at: string }> {
  await api.post<undefined>('/app/auth/reauth', { password })
  return api.post<{ deletion_at: string }>('/app/me/deletion', { confirm: confirm.trim() })
}
