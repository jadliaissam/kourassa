// Professor workspace: the professor's classes in the active org (backend:
// internal/classes) and the org's semesters to pick from (GET /app/years).
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import type { Year } from '../admin/years-api'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import { refreshOverview } from './overview-refresh'

export interface ClassSettings {
  title: string
  course_id: string
  semester_id: string
  join_enabled: boolean
  join_auto_approve: boolean
  projector_show_names: boolean
  default_session_minutes: number
  default_late_after_minutes: number
  qr_step_seconds: number
  grade_release: 'manual' | 'auto'
  /** The teaching minutes allocated per type to the whole class (H-T02s), 0 to 60000; null: none. */
  allocated_cours_minutes?: number | null
  allocated_td_minutes?: number | null
  allocated_tp_minutes?: number | null
}

/** The student categories a class's email switches cover, in display order (M7-T01d4). */
export const CLASS_EMAIL_CATEGORIES = ['announcements', 'grades', 'absence', 'activity', 'join_decisions'] as const
export type ClassEmailCategory = (typeof CLASS_EMAIL_CATEGORIES)[number]
/** The professor's switches for the notification emails to the class's students; all off by default. */
export type ClassEmail = Record<ClassEmailCategory, boolean>

/** A class's images after the fallback (class, then course), per slot (MD-T01s). */
export interface ClassMediaView {
  logo_url: string | null
  logo_from: 'class' | 'course' | null
  banner_url: string | null
  banner_from: 'class' | 'course' | null
}

export interface SchoolClass extends ClassSettings {
  /** The class's own logo and banner, presigned; null: none. */
  logo_url?: string | null
  banner_url?: string | null
  media?: ClassMediaView
  id: string
  course_title: string
  semester_label: string
  join_code: string
  archived_at: string | null
  /** When an archived class is deleted (archive + 1 year, M3-T19). */
  purge_at: string | null
  created_at: string
  updated_at: string
  /** Set by PUT …/email-settings only, never with the settings (M7-T01d4). */
  email: ClassEmail
  /** Unexcused absences that alert the student and the professor (M7-T07); null: off. Set by PUT …/email-settings only. */
  absence_limit: number | null
  /** The AI's grading comments' language (M9-T07). Set by PUT …/ai-settings only. */
  ai_language?: ClassAiLanguage
  /** The sweeper opens the class's planned sessions at their start (UX5-T01s, off by default). Set by PUT …/attendance-settings only. */
  attendance_auto_open?: boolean
  /** Releasing a section or chapter tells the students (UX6-T01s); on by default. */
  notify_on_release?: boolean
}

/** The languages of a class's AI comments (M9-T07), in display order. */
export const CLASS_AI_LANGUAGES = ['fr', 'ar', 'en'] as const
export type ClassAiLanguage = (typeof CLASS_AI_LANGUAGES)[number]

/** The bounds of a class's absence limit (docs/specs/attendance.md "Absence alerts"). */
export const ABSENCE_LIMIT_MIN = 1
export const ABSENCE_LIMIT_MAX = 50

/** The settings a new class starts with (ROADMAP 2.6), as the server's. */
export const CLASS_DEFAULTS: Omit<ClassSettings, 'title' | 'course_id' | 'semester_id'> = {
  join_enabled: true,
  join_auto_approve: false,
  projector_show_names: true,
  default_session_minutes: 120,
  default_late_after_minutes: 10,
  qr_step_seconds: 20,
  grade_release: 'manual',
}

export const settingsOf = (c: ClassSettings): ClassSettings => ({
  title: c.title,
  course_id: c.course_id,
  semester_id: c.semester_id,
  join_enabled: c.join_enabled,
  join_auto_approve: c.join_auto_approve,
  projector_show_names: c.projector_show_names,
  default_session_minutes: c.default_session_minutes,
  default_late_after_minutes: c.default_late_after_minutes,
  qr_step_seconds: c.qr_step_seconds,
  grade_release: c.grade_release,
  allocated_cours_minutes: c.allocated_cours_minutes ?? null,
  allocated_td_minutes: c.allocated_td_minutes ?? null,
  allocated_tp_minutes: c.allocated_tp_minutes ?? null,
})

// Under the org: switching org drops these (switchOrg keeps only 'me' queries).
export const classKeys = {
  all: ['classes'] as const,
  list: ['classes', 'list'] as const,
  detail: (id: string) => ['classes', 'detail', id] as const,
  summary: ['classes', 'summary'] as const,
}

export const classesQuery = infiniteQueryOptions({
  queryKey: classKeys.list,
  queryFn: ({ pageParam, signal }) =>
    api.get<{ classes: SchoolClass[]; next: string }>(`/app/classes${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`, { signal }),
  initialPageParam: '',
  getNextPageParam: (last) => last.next || undefined,
})

export const classQuery = (id: string) =>
  queryOptions({
    queryKey: classKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}`, { signal })).class,
  })

/** A session on a Classes list card (UX12-T03s); instants are UTC, formatted in the org zone. */
export interface ClassSummarySession {
  id: string
  status: 'planned' | 'open' | 'closed'
  starts_at: string
  ends_at: string
  room: string | null
}

/** One active class's card figures (GET /app/classes/summary). */
export interface ClassSummary {
  id: string
  students: number
  pending_requests: number
  to_grade: number
  /** The latest session of the day that has started (org zone). */
  today_session: ClassSummarySession | null
  /** The open session, else the earliest planned one not ended (may equal today_session). */
  next_session: ClassSummarySession | null
}

/** The Classes list's KPIs and card figures (UX12-T03s, docs/specs/classes.md "Classes summary"). */
export interface ClassesSummary {
  server_time: string
  week: { starts_at: string; ends_at: string }
  kpis: {
    active_classes: number
    archived_classes: number
    /** Distinct active students of the active classes. */
    students: number
    to_grade: number
    sessions_week: number
    sessions_remaining: number
  }
  semesters: { id: string; label: string; year_label: string; starts_on: string; active: number; archived: number }[]
  /** Active classes only, newest first (at most 200). */
  classes: ClassSummary[]
  /** More active classes than `classes` holds (over 200); the KPI sums cover the listed ones only. */
  truncated: boolean
}

export const classesSummaryQuery = queryOptions({
  queryKey: classKeys.summary,
  queryFn: ({ signal }) => api.get<ClassesSummary>('/app/classes/summary', { signal }),
})

/** The active org's years and semesters, newest year first. */
export const orgYearsQuery = queryOptions({
  queryKey: ['years', 'org'],
  queryFn: async ({ signal }) => (await api.get<{ years: Year[] }>('/app/years', { signal })).years,
})

async function saved(qc: QueryClient, c: SchoolClass): Promise<SchoolClass> {
  qc.setQueryData(classKeys.detail(c.id), c)
  // The Grades tab's rules show the release mode too (grading-api's key).
  void qc.invalidateQueries({ queryKey: ['classes', 'grading', c.id] })
  await qc.invalidateQueries({ queryKey: classKeys.list })
  return c
}

export const createClass = async (qc: QueryClient, input: ClassSettings) =>
  saved(qc, (await api.post<{ class: SchoolClass }>('/app/classes', input)).class)

/** A new class from an archived one (UX12-T03s): any setting given overrides the source's. */
export const reuseClass = async (qc: QueryClient, id: string, input: Partial<ClassSettings>) => {
  const c = (await api.post<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/reuse`, input)).class
  void qc.invalidateQueries({ queryKey: classKeys.summary })
  return saved(qc, c)
}

export const updateClass = async (qc: QueryClient, id: string, input: ClassSettings) => {
  const c = (await api.put<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}`, input)).class
  // The overview's hours are counted against the allocation (H-T04).
  refreshOverview(qc, id)
  return saved(qc, c)
}

/**
 * The link a student opens to join the class, with the code built in: the
 * join card's QR code and "copy link" share it. /join (public) reads the code
 * from the query; the join flow behind it is M1-T05.
 */
export const joinUrl = (code: string, origin: string = window.location.origin) => new URL(`/join?code=${encodeURIComponent(code)}`, origin).href

export const regenerateJoinCode = async (qc: QueryClient, id: string) =>
  saved(qc, (await api.post<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/join-code`)).class)

/**
 * Sets some of the class's email switches (the others keep their value); the
 * answer is the class. The caller applies it (only the latest change's answer).
 */
export const setClassEmail = async (id: string, change: Partial<ClassEmail>) =>
  (await api.put<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/email-settings`, change)).class

/**
 * Sets the class's AI comment language (M9-T07); the answer is the class.
 * The caller applies it (only the latest change's answer).
 */
export const setClassAi = async (id: string, change: { ai_language: ClassAiLanguage }) =>
  (await api.put<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/ai-settings`, change)).class

/**
 * Sets the class's absence limit (1–50, or null: off) on the same route as
 * the email switches; the answer is the class (M7-T07).
 */
export const setAbsenceLimit = async (qc: QueryClient, id: string, limit: number | null) =>
  saved(qc, (await api.put<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/email-settings`, { absence_limit: limit })).class)

/**
 * Switches the class's auto-open of planned sessions (UX5-T01s); the answer is the class,
 * put in the cache (the closing at the end of a session is always on).
 */
export const setAttendanceAutoOpen = async (qc: QueryClient, id: string, autoOpen: boolean) =>
  saved(qc, (await api.put<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/attendance-settings`, { attendance_auto_open: autoOpen })).class)

/** Archive (read-only; its open sessions close) or unarchive the class (M1-T22). */
export const setClassArchived = async (qc: QueryClient, id: string, archive: boolean) =>
  saved(qc, (await api.post<{ class: SchoolClass }>(`/app/classes/${encodeURIComponent(id)}/${archive ? 'archive' : 'unarchive'}`)).class)

const FIELD_ERRORS: Record<string, { key: MessageKey; field: keyof ClassSettings }> = {
  invalid_title: { key: 'class.error.title', field: 'title' },
  invalid_course: { key: 'class.error.course', field: 'course_id' },
  course_locked: { key: 'class.error.courseLocked', field: 'course_id' },
  invalid_semester: { key: 'class.error.semester', field: 'semester_id' },
  invalid_session_minutes: { key: 'class.error.sessionMinutes', field: 'default_session_minutes' },
  invalid_late_after_minutes: { key: 'class.error.lateAfter', field: 'default_late_after_minutes' },
  invalid_qr_step_seconds: { key: 'class.error.qrStep', field: 'qr_step_seconds' },
  invalid_allocated_cours_minutes: { key: 'class.error.hours', field: 'allocated_cours_minutes' },
  invalid_allocated_td_minutes: { key: 'class.error.hours', field: 'allocated_td_minutes' },
  invalid_allocated_tp_minutes: { key: 'class.error.hours', field: 'allocated_tp_minutes' },
}

/** The message for a failed save, with the field it belongs to (null: the whole form). */
export function classError(err: unknown): { key: MessageKey; field: keyof ClassSettings | null } | null {
  if (!err) return null
  if (isApiError(err) && err.code === 'class_read_only') return { key: 'class.error.readOnly', field: null }
  const known = isApiError(err) ? FIELD_ERRORS[err.code] : undefined
  return known ?? { key: errorMessageKey(err), field: null }
}
