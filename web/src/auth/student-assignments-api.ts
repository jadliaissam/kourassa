// A student's assignments (M5-T02a; backend: internal/assignments,
// docs/specs/assignments.md): the open ones of a class with their own
// submission; a save is a new revision until the due date.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { uploadFile } from '../api/files'
import { calendarKey } from '../app/calendar-api'
import type { MessageKey } from '../i18n/messages'
import { events } from '../realtime/registry'

export interface MySubmittedFile {
  id: string
  name: string
  mime: string
  size: number
  url: string
}

export interface MySubmission {
  id: string
  rev: number
  text_md: string
  files: MySubmittedFile[]
  updated_at: string
}

export interface MyAssignment {
  id: string
  title: string
  max_points: number
  opens_at: string | null
  closes_at: string | null
  body_md: string
  submission: MySubmission | null
  /** The student's own extension (M5-T02c) while it runs past the due date: they save until then. */
  extension_until?: string | null
}

/** When the assignment ends for the student: its due date, or their extension when later. */
export function endsAt(a: Pick<MyAssignment, 'closes_at' | 'extension_until'>): string | null {
  if (a.closes_at === null) return null
  return a.extension_until && Date.parse(a.extension_until) > Date.parse(a.closes_at) ? a.extension_until : a.closes_at
}

export const myAssignmentsKey = (classId: string) => ['me', 'assignments', classId] as const

export const myAssignmentsQuery = (classId: string) =>
  queryOptions({
    queryKey: myAssignmentsKey(classId),
    queryFn: async ({ signal }) =>
      (await api.get<{ assignments: MyAssignment[]; server_time: string }>(`/app/me/classes/${encodeURIComponent(classId)}/assignments`, { signal })).assignments,
  })

// Live (M5-T02c): the professor extended an assignment for the student (or
// removed it): a stored event on their user: topic ({class_id,
// assignment_id, until}); the class's assignments are read again.
const offExtension = events.on('assignment.extension', (event, queryClient) => {
  const e = event.data as { class_id?: string } | undefined
  void queryClient.invalidateQueries({ queryKey: e?.class_id ? myAssignmentsKey(e.class_id) : ['me', 'assignments'] })
  // The calendar (M7-T05a): the due date for this student.
  void queryClient.invalidateQueries({ queryKey: calendarKey('student') })
})
import.meta.hot?.dispose(offExtension)

/** A file and a submission's limits (the server's). */
export const SUBMISSION_FILES_MAX = 5
export const SUBMISSION_FILE_BYTES = 10 * 1024 * 1024
export const SUBMISSION_TEXT_MAX = 50000

/** Uploads one file for an assignment (the student's own, any type). */
export const uploadSubmissionFile = (file: File) => uploadFile({ purpose: 'assignment_submission', file })

/** A 409 submission_changed: the stored submission another device saved. */
export function changedSubmission(err: unknown): MySubmission | null | undefined {
  if (!isApiError(err) || err.code !== 'submission_changed') return undefined
  return ((err.body as { submission?: MySubmission | null } | undefined)?.submission ?? null) as MySubmission | null
}

export async function saveSubmission(qc: QueryClient, classId: string, id: string, input: { rev: number; text_md: string; file_ids: string[] }) {
  const r = await api.put<{ submission: MySubmission }>(`/app/me/classes/${encodeURIComponent(classId)}/assignments/${encodeURIComponent(id)}/submission`, input)
  await qc.invalidateQueries({ queryKey: myAssignmentsKey(classId) })
  return r.submission
}

export const SUBMISSION_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_submission: 'assignments.error.submission',
  too_many_files: 'assignments.error.tooManyFiles',
  invalid_file_id: 'assignments.error.file',
  upload_missing: 'assignments.error.file',
  upload_mismatch: 'assignments.error.file',
  assignment_closed: 'assignments.error.closed',
  submission_changed: 'assignments.error.changed',
  not_found: 'assignments.error.gone',
  class_read_only: 'take.error.readOnly',
}
