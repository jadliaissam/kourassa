// Admin console: merging duplicate student accounts of one org (M10-T07b;
// spec docs/specs/student-merge.md). Server side: backend/internal/studentmerge.
import { queryOptions } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { reauthenticate } from '../auth/impersonation-api'
import type { MessageKey } from '../i18n/messages'

export type StudentStatus = 'active' | 'disabled' | 'pending_deletion'

/** One look-up result (`GET /app/admin/orgs/{id}/students?q=`). */
export interface StudentHit {
  id: string
  display_name: string
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name?: string | null
  email: string
  status: StudentStatus
  institutional_id: string | null
  created_at: string
  last_seen_at: string | null
  /** Memberships of the account. */
  classes: number
}

/** An account as the preview shows it. */
export interface MergeAccount {
  id: string
  display_name: string
  alt_name?: string | null
  email: string
  status: StudentStatus
  institutional_id: string | null
  institutional_email: string | null
  created_at: string
  last_seen_at: string | null
}

export const COUNT_KINDS = [
  'memberships',
  'attendance',
  'participation',
  'justifications',
  'attempts',
  'grades',
  'submissions',
  'lab_answers',
  'chat_messages',
  'notifications',
  'files',
] as const
export type CountKind = (typeof COUNT_KINDS)[number]
export type MergeCounts = Record<CountKind, number>

export interface MergeClass {
  id: string
  title: string
  status: string
}

/** A join request (pending or rejected, holding no record) the merge deletes; `side` says whose. */
export interface DroppedRequest {
  class_id: string
  title: string
  side: 'keep' | 'absorb'
}

/** A class where both accounts are members and the merge cannot run. */
export interface MergeConflict {
  class_id: string
  title: string
  keep_status: string
  absorb_status: string
}

export interface MergePreview {
  keep: MergeAccount
  absorb: MergeAccount
  classes: MergeClass[]
  counts: MergeCounts
  dropped_requests: DroppedRequest[]
  conflicts: MergeConflict[]
}

export interface MergeResult {
  kept_id: string
  counts: MergeCounts
  /** The absorbed account's addresses, now login emails of the kept one. */
  login_emails?: string[]
}

const base = (orgId: string) => `/app/admin/orgs/${encodeURIComponent(orgId)}`

export const MIN_QUERY = 2

export const studentSearchQuery = (orgId: string, q: string) =>
  queryOptions({
    queryKey: ['admin', 'student-merge', orgId, 'search', q] as const,
    queryFn: async ({ signal }) =>
      (await api.get<{ students: StudentHit[] }>(`${base(orgId)}/students?q=${encodeURIComponent(q)}`, { signal })).students,
    enabled: q.length >= MIN_QUERY,
  })

/**
 * A read, sent as a POST. Never cached: the preview must reflect the data as
 * it is now. It reads only, so it keeps the app's retry of network errors and
 * 5xx (a dropped connection must not leave the admin on an error).
 */
export const mergePreviewQuery = (orgId: string, keepId: string, absorbId: string) =>
  queryOptions({
    queryKey: ['admin', 'student-merge', orgId, 'preview', keepId, absorbId] as const,
    queryFn: ({ signal }) =>
      api.post<MergePreview>(`${base(orgId)}/student-merges/preview`, { keep_id: keepId, absorb_id: absorbId }, { signal }),
    staleTime: 0,
    gcTime: 0,
  })

/**
 * Confirms the admin's password (re-authentication, spent by the merge; a
 * refused merge does not spend it), then merges. Irreversible.
 */
export async function mergeStudents(orgId: string, password: string | null, keepId: string, absorbId: string): Promise<MergeResult> {
  // null: no password on the account, the session was confirmed with Google.
  if (password !== null) await reauthenticate(password)
  return api.post<MergeResult>(`${base(orgId)}/student-merges`, { keep_id: keepId, absorb_id: absorbId })
}

const ERRORS: Record<string, MessageKey> = {
  wrong_password: 'merge.error.wrongPassword',
  reauth_required: 'merge.error.reauth',
  same_account: 'merge.error.sameAccount',
  invalid_ids: 'merge.error.notFound',
  not_found: 'merge.error.notFound',
  account_not_active: 'merge.error.notActive',
  pending_deletion: 'merge.error.pendingDeletion',
  merge_conflict: 'merge.error.conflict',
  merge_busy: 'merge.error.busy',
  invalid_query: 'merge.error.invalidQuery',
}

/** The message for a failed look-up, preview or merge. */
export const mergeErrorKey = (err: unknown): MessageKey => errorMessageKey(err, ERRORS)

/** True when the merge was refused because the accounts now share a class (the preview is stale). */
export const isMergeConflict = (err: unknown) => isApiError(err) && err.code === 'merge_conflict'
