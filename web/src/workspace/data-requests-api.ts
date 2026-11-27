// The professor's requests about a student's data (DR-T02; backend:
// internal/datarights/requests.go, docs/specs/data-rights.md "Staff requests
// (DR-T01s)"). A professor asks; the platform admin does it or rejects. The
// professor sees the state, never the file.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { searchable, SEARCH_MAX, type SearchResult } from '../app/search-api'
import type { MessageKey } from '../i18n/messages'
import type { StudentProfile } from './student-profile-api'

export type DataRequestKind = 'export' | 'deletion'
export type DataRequestState = 'open' | 'withdrawn' | 'rejected' | 'approved' | 'cancelled'

export const REASON_MAX = 500

export interface DataRequest {
  id: string
  kind: DataRequestKind
  state: DataRequestState
  student: { id: string; display_name: string }
  reason: string
  decision_note: string | null
  created_at: string
  decided_at: string | null
  cancelled_at: string | null
}

export interface DataRequestList {
  requests: DataRequest[]
  next: string
}

/** Every read of the professor's requests: dropped together on a decision. */
export const dataRequestsKey = ['data-requests'] as const

const listPath = (params: Record<string, string>) => `/app/data-requests?${new URLSearchParams(params)}`

export const studentDataRequestsQuery = (orgId: string, studentId: string) =>
  infiniteQueryOptions({
    queryKey: [...dataRequestsKey, orgId, 'student', studentId] as const,
    queryFn: ({ pageParam, signal }) =>
      api.get<DataRequestList>(listPath(pageParam ? { student: studentId, before: pageParam } : { student: studentId }), { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export async function createDataRequest(qc: QueryClient, studentId: string, kind: DataRequestKind, reason: string): Promise<void> {
  await api.post('/app/data-requests', { student_id: studentId, kind, reason })
  await qc.invalidateQueries({ queryKey: dataRequestsKey })
}

export async function withdrawDataRequest(qc: QueryClient, id: string): Promise<void> {
  await api.post(`/app/data-requests/${encodeURIComponent(id)}/withdraw`)
  await qc.invalidateQueries({ queryKey: dataRequestsKey })
}

/** Where the bell's "decided" item leads: one request, and the student's page when a class of the professor's has them. */
export interface LocatedRequest {
  request: DataRequest
  student: { classId: string; memberId: string } | null
}

/** How far back a request is looked for (50 a page). */
const PAGES_SEARCHED = 5

async function findRequest(id: string, signal: AbortSignal): Promise<DataRequest | null> {
  let before = ''
  for (let page = 0; page < PAGES_SEARCHED; page++) {
    const res = await api.get<DataRequestList>(listPath(before ? { limit: '50', before } : { limit: '50' }), { signal })
    const found = res.requests.find((r) => r.id === id)
    if (found) return found
    if (!res.next) return null
    before = res.next
  }
  return null
}

/**
 * A request names the student's account only, and the student's page is a
 * class member's: the search finds members by that name, and each one's profile
 * says whose account it is. None found (a project or PhD student only, a
 * member who left): null.
 */
async function findMember(orgId: string, r: DataRequest, signal: AbortSignal): Promise<LocatedRequest['student']> {
  const name = r.student.display_name
  if (!searchable(name) || [...name].length > SEARCH_MAX) return null
  try {
    const res = await api.get<SearchResult>(`/app/orgs/${encodeURIComponent(orgId)}/search?${new URLSearchParams({ q: name })}`, { signal })
    for (const hit of res.students.filter((s) => s.name === name)) {
      try {
        const profile = await api.get<StudentProfile>(`/app/classes/${encodeURIComponent(hit.class_id)}/students/${encodeURIComponent(hit.id)}/profile`, { signal })
        if (profile.member.account_id === r.student.id) return { classId: hit.class_id, memberId: hit.id }
      } catch (err) {
        // 404: that member is no longer active.
        if (!isApiError(err)) throw err
      }
    }
  } catch (err) {
    // The request itself still shows.
    if (!isApiError(err)) throw err
  }
  return null
}

export const locatedRequestQuery = (orgId: string, requestId: string) =>
  queryOptions({
    queryKey: [...dataRequestsKey, orgId, 'one', requestId] as const,
    queryFn: async ({ signal }): Promise<LocatedRequest | null> => {
      const request = await findRequest(requestId, signal)
      return request && { request, student: await findMember(orgId, request, signal) }
    },
    staleTime: 0,
    gcTime: 0,
  })

const ERRORS: Record<string, MessageKey> = {
  invalid_reason: 'dataRequests.error.reason',
  not_found: 'dataRequests.error.notFound',
  deletion_pending: 'dataRequests.error.deletionPending',
  account_not_active: 'dataRequests.error.notActive',
  request_open: 'dataRequests.error.open',
  request_closed: 'dataRequests.error.closed',
}

export const dataRequestErrorKey = (err: unknown): MessageKey => errorMessageKey(err, ERRORS)

/** The refusals that mean the list on screen is out of date. */
export const isStaleRequest = (err: unknown) => isApiError(err) && (err.code === 'request_open' || err.code === 'request_closed')
