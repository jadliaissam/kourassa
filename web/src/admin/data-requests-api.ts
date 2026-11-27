// Admin console: a student's data rights and the professors' requests (DR-T02;
// backend: internal/datarights/staff.go, docs/specs/data-rights.md "Staff
// requests (DR-T01s)"). There is no "approve": downloading the export or
// scheduling the deletion approves the open request of that kind.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError, postDownload } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { reauthenticate } from '../auth/impersonation-api'
import type { MessageKey } from '../i18n/messages'
import type { DataRequest, DataRequestState } from '../workspace/data-requests-api'
import type { StudentStatus } from './student-merge-api'

export const REQUEST_FILTERS = ['open', 'approved', 'rejected', 'withdrawn', 'cancelled', 'all'] as const
export type RequestFilter = DataRequestState | 'all'

export const NOTE_MAX = 500

export interface AdminDataRequest extends Omit<DataRequest, 'student'> {
  student: { id: string; display_name: string; email: string; status: StudentStatus }
  requester: { id: string; display_name: string; email: string }
}

export interface StudentDataRights {
  student: {
    id: string
    display_name: string
    email: string
    status: StudentStatus
    /** The purge date of a pending deletion. */
    deletion_at: string | null
    deletion_by: 'student' | 'staff' | null
  }
  /** The open requests (at most one per kind). */
  requests: AdminDataRequest[]
}

const orgPath = (orgId: string) => `/app/admin/orgs/${encodeURIComponent(orgId)}`
const studentPath = (orgId: string, studentId: string) => `${orgPath(orgId)}/students/${encodeURIComponent(studentId)}`

export const orgDataRequestsQuery = (orgId: string, filter: RequestFilter) =>
  infiniteQueryOptions({
    queryKey: ['admin', 'data-requests', orgId, filter] as const,
    queryFn: ({ pageParam, signal }) => {
      const q = new URLSearchParams()
      if (filter !== 'all') q.set('state', filter)
      if (pageParam) q.set('before', pageParam)
      const query = q.toString()
      return api.get<{ requests: AdminDataRequest[]; next: string }>(`${orgPath(orgId)}/data-requests${query ? `?${query}` : ''}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    staleTime: 0,
  })

export const studentDataRightsQuery = (orgId: string, studentId: string) =>
  queryOptions({
    queryKey: ['admin', 'data-rights', orgId, studentId] as const,
    queryFn: ({ signal }) => api.get<StudentDataRights>(`${studentPath(orgId, studentId)}/data-rights`, { signal }),
    staleTime: 0,
    retry: (count, err) => !(isApiError(err) && err.status === 404) && count < 2,
  })

/** Reads again what an action (or a refusal) may have changed. */
export function refreshDataRights(qc: QueryClient, orgId: string) {
  return Promise.all(
    [
      ['admin', 'data-requests', orgId],
      ['admin', 'data-rights', orgId],
      // The look-up shows each account's status.
      ['admin', 'student-merge', orgId, 'search'],
    ].map((queryKey) => qc.invalidateQueries({ queryKey })),
  )
}

/**
 * Confirms the admin's password (re-authentication, spent by the export; a
 * refused one does not spend it), then saves the student's export: a POST, so
 * the file is read whole and handed to the browser.
 */
export async function downloadStudentExport(orgId: string, studentId: string, password: string): Promise<void> {
  await reauthenticate(password)
  const { blob, filename } = await postDownload(`${studentPath(orgId, studentId)}/export`)
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename || 'kourassa-export.zip'
  a.click()
  URL.revokeObjectURL(url)
}

export async function scheduleStudentDeletion(orgId: string, studentId: string, password: string) {
  await reauthenticate(password)
  return api.post<{ deletion_at: string; previous: 'active' | 'self' }>(`${studentPath(orgId, studentId)}/deletion`)
}

/** `active`: the account is back. `pending_deletion`: the student's own deletion, which the staff had taken over, stays. */
export const cancelStudentDeletion = (orgId: string, studentId: string) =>
  api.delete<{ status: 'active' | 'pending_deletion'; deletion_by: 'student' | null }>(`${studentPath(orgId, studentId)}/deletion`)

export const rejectDataRequest = (orgId: string, requestId: string, note: string) =>
  api.post<{ request: AdminDataRequest }>(`${orgPath(orgId)}/data-requests/${encodeURIComponent(requestId)}/reject`, note ? { note } : {})

const ERRORS: Record<string, MessageKey> = {
  wrong_password: 'adminData.error.wrongPassword',
  reauth_required: 'adminData.error.reauth',
  reauth_locked: 'adminData.error.locked',
  not_found: 'adminData.error.notFound',
  account_not_active: 'adminData.error.notActive',
  deletion_scheduled: 'adminData.error.scheduled',
  deletion_due: 'adminData.error.due',
  no_deletion: 'adminData.error.noDeletion',
  not_staff_deletion: 'adminData.error.notStaff',
  request_closed: 'adminData.error.closed',
  invalid_note: 'adminData.error.note',
}

export const adminDataErrorKey = (err: unknown): MessageKey => errorMessageKey(err, ERRORS)

/** True when the refusal says the screen's state is out of date. */
export const isStaleState = (err: unknown) => isApiError(err) && (err.status === 404 || err.status === 409)
