// Admin console: academic years and semesters of one org. Server side:
// backend/internal/academic.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

/** Dates are calendar days (YYYY-MM-DD), not instants. */
export interface Semester {
  id: string
  year_id: string
  label: string
  starts_on: string
  ends_on: string
}

export interface Year {
  id: string
  label: string
  starts_on: string
  ends_on: string
  semesters: Semester[]
}

/** What every create and update sends. */
export interface Period {
  label: string
  starts_on: string
  ends_on: string
}

const base = (orgId: string) => `/app/admin/orgs/${encodeURIComponent(orgId)}/years`

export const yearKeys = {
  list: (orgId: string) => ['admin', 'years', orgId] as const,
}

/** Every year of the org (newest first) with its semesters; the year and semester pages read from it too. */
export const yearsQuery = (orgId: string) =>
  queryOptions({
    queryKey: yearKeys.list(orgId),
    queryFn: async ({ signal }) => (await api.get<{ years: Year[] }>(base(orgId), { signal })).years,
  })

async function after<T>(queryClient: QueryClient, orgId: string, p: Promise<T>): Promise<T> {
  const out = await p
  await queryClient.invalidateQueries({ queryKey: yearKeys.list(orgId) })
  return out
}

export const createYear = (qc: QueryClient, orgId: string, p: Period) =>
  after(qc, orgId, api.post<{ year: Year }>(base(orgId), p).then((r) => r.year))

export const updateYear = (qc: QueryClient, orgId: string, yearId: string, p: Period) =>
  after(qc, orgId, api.put<{ year: Year }>(`${base(orgId)}/${encodeURIComponent(yearId)}`, p).then((r) => r.year))

/**
 * Deletes, then returns `finish`, which drops the item from the cache and
 * refetches in the background. The caller navigates away first and calls
 * `finish` after, so the deleted item's page never re-renders as "not found".
 */
async function afterDelete(queryClient: QueryClient, orgId: string, p: Promise<unknown>, drop: (years: Year[]) => Year[]) {
  await p
  return () => {
    queryClient.setQueryData<Year[]>(yearKeys.list(orgId), (old) => (old ? drop(old) : old))
    void queryClient.invalidateQueries({ queryKey: yearKeys.list(orgId) })
  }
}

export const deleteYear = (qc: QueryClient, orgId: string, yearId: string) =>
  afterDelete(qc, orgId, api.delete<undefined>(`${base(orgId)}/${encodeURIComponent(yearId)}`), (ys) => ys.filter((y) => y.id !== yearId))

const semBase = (orgId: string, yearId: string) => `${base(orgId)}/${encodeURIComponent(yearId)}/semesters`

export const createSemester = (qc: QueryClient, orgId: string, yearId: string, p: Period) =>
  after(qc, orgId, api.post<{ semester: Semester }>(semBase(orgId, yearId), p).then((r) => r.semester))

export const updateSemester = (qc: QueryClient, orgId: string, yearId: string, semesterId: string, p: Period) =>
  after(qc, orgId, api.put<{ semester: Semester }>(`${semBase(orgId, yearId)}/${encodeURIComponent(semesterId)}`, p).then((r) => r.semester))

export const deleteSemester = (qc: QueryClient, orgId: string, yearId: string, semesterId: string) =>
  afterDelete(qc, orgId, api.delete<undefined>(`${semBase(orgId, yearId)}/${encodeURIComponent(semesterId)}`), (ys) =>
    ys.map((y) => (y.id === yearId ? { ...y, semesters: y.semesters.filter((s) => s.id !== semesterId) } : y)),
  )

export type PeriodField = 'label' | 'dates'

const ERRORS: Record<string, [PeriodField | null, MessageKey]> = {
  invalid_label: ['label', 'period.error.invalid_label'],
  invalid_dates: ['dates', 'period.error.invalid_dates'],
  period_too_long: ['dates', 'period.error.period_too_long'],
  year_overlap: ['dates', 'period.error.year_overlap'],
  semester_overlap: ['dates', 'period.error.semester_overlap'],
  semester_outside_year: ['dates', 'period.error.semester_outside_year'],
  semesters_outside_year: ['dates', 'period.error.semesters_outside_year'],
  year_has_semesters: [null, 'period.error.year_has_semesters'],
}

/** Where a failed save or delete is shown: under the label, under the dates, or as a message. */
export function periodError(err: unknown): { field: PeriodField | null; key: MessageKey } | null {
  if (!err) return null
  const known = isApiError(err) ? ERRORS[err.code] : undefined
  return known ? { field: known[0], key: known[1] } : { field: null, key: errorMessageKey(err) }
}
