// A student's profile and institutional identity (M1-T07a; backend:
// internal/profiles, docs/specs/profiles.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import { meQuery } from './session'
import { resizeImage } from '../api/resize-image'
import { namePartsBody, type NameParts } from './name-parts'

export interface Profile {
  /** The Latin-script name. */
  display_name: string
  /** The Arabic-script name; null: none. */
  display_name_ar: string | null
  /** The name parts; null: none stored. */
  first_name: string | null
  last_name: string | null
  first_name_ar: string | null
  last_name_ar: string | null
  /** The Latin field holds Arabic letters (a name from before the two fields): the page asks for the Latin name. */
  name_review: boolean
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

/** The four name parts and the phone (an empty phone removes it, an empty Arabic pair clears it); the header's name follows. */
export async function saveContact(qc: QueryClient, input: { names: NameParts; phone: string }) {
  const profile = await save(qc, api.put('/app/me/profile', { ...namePartsBody(input.names), phone: input.phone }))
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
