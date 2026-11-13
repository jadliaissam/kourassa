// A class's labs (M4-T01a): the list, one lab with its exercises, and the
// professor's writes. Spec: docs/specs/labs.md.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { Formatters } from '../i18n/format'
import type { MessageKey } from '../i18n/messages'
import type { AttendanceSession } from './attendance-api'

export type LabKind = 'live' | 'normal'
export type LabState = 'draft' | 'open' | 'closed'

export const LAB_STATE_TONE: Record<LabState, 'neutral' | 'success' | 'warning'> = { draft: 'neutral', open: 'success', closed: 'warning' }

export interface LabSummary {
  id: string
  kind: LabKind
  title: string
  state: LabState
  session_id: string | null
  session_status: 'planned' | 'open' | 'closed' | null
  session_at: string | null
  opens_at: string | null
  closes_at: string | null
  exercises: number
  updated_at: string
}

export interface LabExercise {
  id: string
  position: number
  title: string
  body_md: string
  released_at: string | null
  updated_at: string
}

export interface Lab extends LabSummary {
  body_md: string
  created_at: string
  exercises_list: LabExercise[]
}

/** The server's limits. */
export const LAB_TITLE_MAX = 200
export const LAB_BODY_MAX = 100_000
export const LAB_EXERCISES_MAX = 50

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/labs`
const one = (classId: string, labId: string) => `${root(classId)}/${encodeURIComponent(labId)}`

export const labsKey = (classId: string) => ['classes', 'labs', classId] as const
export const labKey = (classId: string, labId: string) => ['classes', 'lab', classId, labId] as const

export const labsQuery = (classId: string) =>
  queryOptions({
    queryKey: labsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ labs: LabSummary[] }>(root(classId), { signal })).labs,
  })

export const labQuery = (classId: string, labId: string) =>
  queryOptions({
    queryKey: labKey(classId, labId),
    queryFn: async ({ signal }) => (await api.get<{ lab: Lab }>(one(classId, labId), { signal })).lab,
  })

async function stored(qc: QueryClient, classId: string, lab: Lab) {
  qc.setQueryData(labKey(classId, lab.id), lab)
  await qc.invalidateQueries({ queryKey: labsKey(classId) })
  return lab
}

export async function createLab(qc: QueryClient, classId: string, input: { title: string; kind: LabKind; session_id: string | null }) {
  return stored(qc, classId, (await api.post<{ lab: Lab }>(root(classId), input)).lab)
}

/** A lab's settings as the server takes them: a normal lab's dates in the org's wall clock (YYYY-MM-DDTHH:MM), '' when not set. */
export interface LabSettings {
  title: string
  body_md: string
  session_id: string | null
  opens_at: string
  closes_at: string
}

export const saveLab = async (qc: QueryClient, classId: string, labId: string, s: LabSettings) =>
  stored(qc, classId, (await api.put<{ lab: Lab }>(one(classId, labId), s)).lab)

export const setLabState = async (qc: QueryClient, classId: string, labId: string, to: 'open' | 'close') =>
  stored(qc, classId, (await api.post<{ lab: Lab }>(`${one(classId, labId)}/${to}`, {})).lab)

export async function deleteLab(qc: QueryClient, classId: string, labId: string) {
  await api.delete(one(classId, labId))
  qc.removeQueries({ queryKey: labKey(classId, labId) })
  await qc.invalidateQueries({ queryKey: labsKey(classId) })
}

export const addExercise = async (qc: QueryClient, classId: string, labId: string, e: { title: string; body_md: string }) =>
  stored(qc, classId, (await api.post<{ lab: Lab }>(`${one(classId, labId)}/exercises`, e)).lab)

export const saveExercise = async (qc: QueryClient, classId: string, labId: string, exerciseId: string, e: { title: string; body_md: string }) =>
  stored(qc, classId, (await api.put<{ lab: Lab }>(`${one(classId, labId)}/exercises/${encodeURIComponent(exerciseId)}`, e)).lab)

export const deleteExercise = async (qc: QueryClient, classId: string, labId: string, exerciseId: string) =>
  stored(qc, classId, (await api.delete<{ lab: Lab }>(`${one(classId, labId)}/exercises/${encodeURIComponent(exerciseId)}`)).lab)

export const orderExercises = async (qc: QueryClient, classId: string, labId: string, ids: string[]) =>
  stored(qc, classId, (await api.put<{ lab: Lab }>(`${one(classId, labId)}/exercises/order`, { ids })).lab)

export const LAB_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'labs.error.title',
  invalid_body: 'labs.error.body',
  invalid_dates: 'labs.error.dates',
  session_required: 'labs.error.sessionRequired',
  invalid_session: 'labs.error.session',
  session_closed: 'labs.error.sessionClosed',
  lab_closed: 'labs.error.closed',
  lab_open: 'labs.error.open',
  too_many: 'labs.error.tooMany',
}

/** A session as the lab forms name it: its start and its group (whole: the label of the whole class). */
export function sessionLabel(s: AttendanceSession, fmt: Formatters, whole: string): string {
  const at = s.opened_at ?? s.planned_for
  return `${at ? fmt.dateTime(at, 'short') : ''} · ${s.group_name || whole}`
}
