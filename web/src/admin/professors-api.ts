// Admin console: the professor directory and the audit log (backend:
// internal/professors, and auth's admin reset).
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export type ProfessorStatus = 'active' | 'disabled' | 'pending_deletion'
export type ProfessorFilter = 'all' | 'active' | 'disabled'

export interface Professor {
  id: string
  email: string
  display_name: string
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name?: string | null
  status: ProfessorStatus
  last_seen_at: string | null
  created_at: string
}

export interface Membership {
  org_id: string
  org_name: string
  org_archived: boolean
  status: 'active' | 'disabled'
  since: string
  /** The org's IANA zone (M7-T09): the row's dates are shown in it. */
  org_timezone: string
}

export interface PendingInvite {
  id: string
  org_id: string
  org_name: string
  expires_at: string
  expired: boolean
  /** The org's IANA zone (M7-T09): the row's dates are shown in it. */
  org_timezone: string
}

export interface ProfessorDetail {
  professor: Professor
  orgs: Membership[]
  invites: PendingInvite[]
}

export interface AuditEntry {
  id: string
  at: string
  action: string
  org_id: string | null
  org_name: string | null
  /** The row's org IANA zone (M7-T09); null for a row without an org (the console's zone). */
  org_timezone: string | null
  actor_id: string | null
  actor_email: string | null
  actor_name: string | null
  impersonator_id: string | null
  target_type: string | null
  target_id: string | null
  meta: Record<string, unknown>
}

export interface AuditFilters {
  org?: string
  actor?: string
  action?: string
  /** RFC 3339 instants. */
  from?: string
  to?: string
}

const qs = (params: Record<string, string | undefined>) =>
  Object.entries(params)
    .filter(([, v]) => v)
    .map(([k, v]) => `${k}=${encodeURIComponent(v!)}`)
    .join('&')

export const professorKeys = {
  all: ['admin', 'professors'] as const,
  list: (q: string, status: ProfessorFilter) => ['admin', 'professors', 'list', q, status] as const,
  detail: (id: string) => ['admin', 'professors', 'detail', id] as const,
}

export const professorsQuery = (q: string, status: ProfessorFilter) =>
  infiniteQueryOptions({
    queryKey: professorKeys.list(q, status),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ professors: Professor[]; next: string }>(`/app/admin/professors?${qs({ q, status, cursor: pageParam })}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const professorQuery = (id: string) =>
  queryOptions({
    queryKey: professorKeys.detail(id),
    queryFn: ({ signal }) => api.get<ProfessorDetail>(`/app/admin/professors/${encodeURIComponent(id)}`, { signal }),
  })

export async function setProfessorActive(qc: QueryClient, id: string, active: boolean): Promise<Professor> {
  const { professor } = await api.post<{ professor: Professor }>(`/app/admin/professors/${encodeURIComponent(id)}/${active ? 'reactivate' : 'deactivate'}`)
  await qc.invalidateQueries({ queryKey: professorKeys.all })
  return professor
}

export const sendProfessorReset = (id: string) => api.post<undefined>(`/app/admin/professors/${encodeURIComponent(id)}/password-reset`)

export const auditQuery = (f: AuditFilters) =>
  infiniteQueryOptions({
    queryKey: ['admin', 'audit', f],
    queryFn: ({ pageParam, signal }) =>
      api.get<{ entries: AuditEntry[]; next: string }>(`/app/admin/audit?${qs({ ...f, cursor: pageParam })}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
