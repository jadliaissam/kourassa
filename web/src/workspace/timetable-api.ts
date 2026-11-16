// A class's weekly timetable (M7-T06; backend: internal/attendance/timetable.go):
// the slots, in the org's zone, that generate the planned sessions of the
// next 14 days. Spec: docs/specs/attendance.md ("Timetable (M7-T06)").
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import { attendanceKeys } from '../attendance/session-event'

export interface TimetableSlot {
  id: string
  /** null: the whole class. */
  group_id: string | null
  /** ISO: 1 Monday … 7 Sunday. */
  weekday: number
  /** Wall-clock `HH:MM` in the org's zone. */
  starts_local: string
  minutes: number
  /** '' = none. */
  room: string
  /** `YYYY-MM-DD`. */
  active_from: string
  /** null: open-ended. */
  active_to: string | null
}

/** A create (weekday and starts_local required) or an update (only the fields that changed). */
export interface SlotInput {
  group_id?: string | null
  weekday?: number
  starts_local?: string
  minutes?: number
  room?: string
  active_from?: string
  active_to?: string | null
}

/** The server's limit per class (409 too_many_slots beyond). */
export const MAX_SLOTS = 50
/** A room's limit, in characters. */
export const MAX_ROOM = 60

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/timetable/slots`

/** Under 'classes': an org switch drops it. */
export const timetableKey = (classId: string) => ['classes', 'timetable', classId] as const

export const timetableQuery = (classId: string) =>
  queryOptions({
    queryKey: timetableKey(classId),
    queryFn: async ({ signal }) => api.get<{ slots: TimetableSlot[]; timezone: string }>(base(classId), { signal }),
  })

// A save changes the slots and the class's planned sessions: both are read again.
const refresh = (qc: QueryClient, classId: string) =>
  Promise.all([qc.invalidateQueries({ queryKey: timetableKey(classId) }), qc.invalidateQueries({ queryKey: attendanceKeys.current(classId) })])

export async function createSlot(qc: QueryClient, classId: string, input: SlotInput) {
  const res = await api.post<{ slot: TimetableSlot; created: number }>(base(classId), input)
  await refresh(qc, classId)
  return { ...res, removed: 0 }
}

// A slot deleted elsewhere (another tab, another device) answers 404: the
// list is read again so it disappears, and the error is shown.
async function goneRefresh<T>(qc: QueryClient, classId: string, call: Promise<T>): Promise<T> {
  try {
    return await call
  } catch (err) {
    if (isApiError(err) && err.code === 'not_found') await refresh(qc, classId)
    throw err
  }
}

export async function updateSlot(qc: QueryClient, classId: string, slotId: string, input: SlotInput) {
  const res = await goneRefresh(qc, classId, api.put<{ slot: TimetableSlot; created: number; removed: number }>(`${base(classId)}/${encodeURIComponent(slotId)}`, input))
  await refresh(qc, classId)
  return res
}

export async function deleteSlot(qc: QueryClient, classId: string, slotId: string) {
  await goneRefresh(qc, classId, api.delete(`${base(classId)}/${encodeURIComponent(slotId)}`))
  await refresh(qc, classId)
}

export type SlotField = 'weekday' | 'starts_local' | 'minutes' | 'group_id' | 'room' | 'active_from' | 'active_to'

const ERRORS: Record<string, { key: MessageKey; field: SlotField | null }> = {
  invalid_weekday: { key: 'timetable.error.weekday', field: 'weekday' },
  invalid_starts_local: { key: 'timetable.error.startsLocal', field: 'starts_local' },
  invalid_minutes: { key: 'attendance.error.minutes', field: 'minutes' },
  invalid_group: { key: 'attendance.error.group', field: 'group_id' },
  invalid_room: { key: 'timetable.error.room', field: 'room' },
  invalid_active_from: { key: 'timetable.error.activeFrom', field: 'active_from' },
  invalid_active_to: { key: 'timetable.error.activeTo', field: 'active_to' },
  too_many_slots: { key: 'timetable.error.tooMany', field: null },
  class_read_only: { key: 'class.error.readOnly', field: null },
  not_found: { key: 'timetable.error.gone', field: null },
}

/** The message (and the field it belongs to) for a slot save's or delete's error; read_only_impersonation and the rest through errorMessageKey. */
export function slotError(err: unknown): { key: MessageKey; field: SlotField | null } | null {
  if (!err) return null
  const known = isApiError(err) ? ERRORS[err.code] : undefined
  return known ?? { key: errorMessageKey(err), field: null }
}

/** The end of a slot, `HH:MM` (wrapping past midnight). */
export function slotEnd(slot: Pick<TimetableSlot, 'starts_local' | 'minutes'>): string {
  const [h, m] = slot.starts_local.split(':').map(Number) as [number, number]
  const end = (h * 60 + m + slot.minutes) % 1440
  return `${String(Math.floor(end / 60)).padStart(2, '0')}:${String(end % 60).padStart(2, '0')}`
}
