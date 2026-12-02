// A class's labs (M4-T01a): the list, one lab with its exercises, and the
// professor's writes. Spec: docs/specs/labs.md.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { uploadFile } from '../api/files'
import type { Formatters } from '../i18n/format'
import type { MessageKey } from '../i18n/messages'
import type { AttendanceSession, SessionStatus } from './attendance-api'
import { gradebookKey } from './grading-api'

export type LabKind = 'live' | 'normal'
export type LabState = 'draft' | 'open' | 'closed'

export const LAB_STATE_TONE: Record<LabState, 'neutral' | 'success' | 'warning'> = { draft: 'neutral', open: 'success', closed: 'warning' }

export interface LabSummary {
  id: string
  kind: LabKind
  title: string
  state: LabState
  session_id: string | null
  session_status: SessionStatus | null
  session_at: string | null
  opens_at: string | null
  closes_at: string | null
  exercises: number
  updated_at: string
  /** The lab's gradebook column (UX10-T01s: also in the list); null (or absent): not graded. */
  grade?: LabGrade | null
  /** Who started and finished, as of the list's read (UX10-T01s); null (or absent): a draft, which nobody answers. */
  progress?: LabProgress | null
}

/**
 * A lab's progress over the students expected (UX10-T01s): `exercises` are
 * the open ones (every exercise of a normal lab, the released ones of a live
 * lab); finished: an answer to each of them.
 */
export interface LabProgress {
  students: number
  exercises: number
  started: number
  finished: number
  in_progress: number
  not_started: number
}

/** A lab's material or an exercise's file (M4-T01b); url is its download route. */
export interface LabFile {
  id: string
  name: string
  mime: string
  size: number
  url: string
}

export interface LabExercise {
  id: string
  position: number
  title: string
  body_md: string
  file: LabFile | null
  released_at: string | null
  updated_at: string
}

/**
 * A graded lab's grade (M4-T07): a manual column of the gradebook over 20
 * points, in a category (null: shown, not counted), a draft until its grades
 * are published.
 */
export interface LabGrade {
  column_id: string
  category_id: string | null
  published_at: string | null
}

export interface Lab extends LabSummary {
  body_md: string
  created_at: string
  files: LabFile[]
  exercises_list: LabExercise[]
  /** The lab's gradebook column (M4-T07); null (or absent): not graded. */
  grade?: LabGrade | null
  /** A live lab's auto-release threshold (UX10-T02s), a percentage of the room; null (or absent): off. */
  auto_release_percent?: number | null
}

/** The server's limits. */
export const LAB_TITLE_MAX = 200
export const LAB_BODY_MAX = 100_000
export const LAB_EXERCISES_MAX = 50
export const LAB_FILES_MAX = 20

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
  // A graded lab's column carries its title (M4-T07).
  if (lab.grade) await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return lab
}

export async function createLab(qc: QueryClient, classId: string, input: { title: string; kind: LabKind; session_id: string | null }) {
  return stored(qc, classId, (await api.post<{ lab: Lab }>(root(classId), input)).lab)
}

/** The labs one import takes at most (M4-T08). */
export const LAB_IMPORT_MAX = 50

/** What an import copied: the files are shared with the source, not duplicated. */
export interface LabImportCounts {
  labs: number
  exercises: number
  files: number
}

/** Imports labs of another of the professor's classes as drafts of this one (M4-T08); a live lab names a session of this class. */
export async function importLabs(qc: QueryClient, classId: string, sourceClassId: string, labs: { id: string; session_id: string | null }[]) {
  const r = await api.post<{ labs: LabSummary[]; copied: LabImportCounts }>(`${root(classId)}/import`, { source_class_id: sourceClassId, labs })
  await qc.invalidateQueries({ queryKey: labsKey(classId) })
  return r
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
  // Its empty grade column went with it (M4-T07).
  await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
}

/**
 * Grades the lab /20 in a category (null: none), or moves its column there
 * (M4-T07): the gradebook gets, or keeps, one manual column for the lab.
 */
export async function setLabGrade(qc: QueryClient, classId: string, labId: string, categoryId: string | null) {
  const lab = (await api.put<{ lab: Lab }>(`${one(classId, labId)}/grade`, { category_id: categoryId })).lab
  qc.setQueryData(labKey(classId, lab.id), lab)
  await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return lab
}

/** The lab no longer graded: its column goes, only while it holds no grade (409 has_grades). */
export async function removeLabGrade(qc: QueryClient, classId: string, labId: string) {
  const lab = (await api.delete<{ lab: Lab }>(`${one(classId, labId)}/grade`)).lab
  qc.setQueryData(labKey(classId, lab.id), lab)
  await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return lab
}

export const addExercise = async (qc: QueryClient, classId: string, labId: string, e: { title: string; body_md: string }) =>
  stored(qc, classId, (await api.post<{ lab: Lab }>(`${one(classId, labId)}/exercises`, e)).lab)

export const saveExercise = async (qc: QueryClient, classId: string, labId: string, exerciseId: string, e: { title: string; body_md: string }) =>
  stored(qc, classId, (await api.put<{ lab: Lab }>(`${one(classId, labId)}/exercises/${encodeURIComponent(exerciseId)}`, e)).lab)

export const deleteExercise = async (qc: QueryClient, classId: string, labId: string, exerciseId: string) =>
  stored(qc, classId, (await api.delete<{ lab: Lab }>(`${one(classId, labId)}/exercises/${encodeURIComponent(exerciseId)}`)).lab)

export const orderExercises = async (qc: QueryClient, classId: string, labId: string, ids: string[]) =>
  stored(qc, classId, (await api.put<{ lab: Lab }>(`${one(classId, labId)}/exercises/order`, { ids })).lab)

/** Releases a live lab's exercise to its students (M4-T03); once, the same again changes nothing. */
export const releaseExercise = async (qc: QueryClient, classId: string, labId: string, exerciseId: string) =>
  stored(qc, classId, (await api.post<{ lab: Lab }>(`${one(classId, labId)}/exercises/${encodeURIComponent(exerciseId)}/release`, {})).lab)

/** Uploads file (a lab file of the active org) and adds it to the lab's materials. */
export async function attachLabFile(qc: QueryClient, classId: string, labId: string, file: File) {
  const f = await uploadFile({ purpose: 'lab_file', file })
  return stored(qc, classId, (await api.post<{ lab: Lab }>(`${one(classId, labId)}/files`, { file_id: f.id })).lab)
}

export const detachLabFile = async (qc: QueryClient, classId: string, labId: string, fileId: string) =>
  stored(qc, classId, (await api.delete<{ lab: Lab }>(`${one(classId, labId)}/files/${encodeURIComponent(fileId)}`)).lab)

/** Gives the exercise as file (uploaded first), or no file (null). */
export async function setExerciseFile(qc: QueryClient, classId: string, labId: string, exerciseId: string, file: File | null) {
  const id = file ? (await uploadFile({ purpose: 'lab_file', file })).id : null
  return stored(qc, classId, (await api.put<{ lab: Lab }>(`${one(classId, labId)}/exercises/${encodeURIComponent(exerciseId)}/file`, { file_id: id })).lab)
}

export const LAB_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'labs.error.title',
  invalid_body: 'labs.error.body',
  invalid_dates: 'labs.error.dates',
  session_required: 'labs.error.sessionRequired',
  invalid_session: 'labs.error.session',
  session_closed: 'labs.error.sessionClosed',
  session_cancelled: 'labs.error.sessionCancelled',
  lab_closed: 'labs.error.closed',
  lab_open: 'labs.error.open',
  too_many: 'labs.error.tooMany',
  invalid_file_id: 'labs.error.file',
  upload_missing: 'labs.error.file',
  upload_mismatch: 'labs.error.file',
  too_many_files: 'labs.error.tooManyFiles',
  lab_past_due: 'labs.error.pastDue',
  not_live: 'labs.error.notLive',
  invalid_until: 'labs.extension.errorUntil',
  has_grades: 'labs.grade.errorHasGrades',
  has_rattrapage: 'labs.grade.errorHasRattrapage',
  invalid_category: 'labs.grade.errorCategory',
  lab_draft: 'labs.extension.errorDraft',
  file_too_large: 'items.error.fileTooLarge',
  type_not_allowed: 'items.error.fileType',
}

/** A session as the lab forms name it: its start and its group (whole: the label of the whole class). */
export function sessionLabel(s: AttendanceSession, fmt: Formatters, whole: string): string {
  const at = s.opened_at ?? s.planned_for
  return `${at ? fmt.dateTime(at, 'short') : ''} · ${s.group_name || whole}`
}

/** One student's answer in the professor's list (M4-T02b), a cell of the grid (M4-T04). */
export interface LabSubmissionSummary {
  id: string
  exercise_id: string
  member_id: string
  name: string
  rev: number
  /** The latest revision's files, as of the last full read (a pushed revision does not carry them). */
  files: number
  updated_at: string
  /** The professor's mark (M4-T05) and the revision it was given on; null or absent: none. Cleared when rev is newer. */
  feedback?: LabMark | null
}

export type LabFeedbackStatus = 'ok' | 'redo'

/** A mark in a grid cell (M4-T05). */
export interface LabMark {
  status: LabFeedbackStatus
  rev: number
}

/** The professor's quick feedback on an answer (M4-T05); cleared: the answer has a newer revision than the one marked. */
export interface LabFeedback {
  status: LabFeedbackStatus
  comment: string
  rev: number
  cleared: boolean
  updated_at: string
}

/** A mark that still holds: given on the answer's latest revision. */
export const activeMark = (s: { rev: number; feedback?: LabMark | null }): LabMark | null => (s.feedback && s.feedback.rev === s.rev ? s.feedback : null)

export const FEEDBACK_COMMENT_MAX = 500

export interface LabRevision {
  rev: number
  text_md: string
  files: LabFile[]
  created_at: string
}

export interface LabSubmission {
  id: string
  exercise_id: string
  member_id: string
  name: string
  rev: number
  updated_at: string
  /** Newest first. */
  revisions: LabRevision[]
  /** The professor's mark (M4-T05); null or absent: none. */
  feedback?: LabFeedback | null
}

/** A row of the progress grid (M4-T04): a student expected to answer. */
export interface LabGridStudent {
  member_id: string
  name: string
  /** The lab reopened for this student until then (M4-T06), past or not; null or absent: none. */
  extension_until?: string | null
}

/** A student typing an answer to an exercise, until that instant (the `lab.drafting` push, UX10-T01s). */
export interface LabDrafting {
  lab_id: string
  exercise_id: string
  member_id: string
  until: string
}

/** A lab's reopen for a student (M4-T06), listed in the grid's rows or not. */
export interface LabGridExtension {
  member_id: string
  name: string
  until: string
}

/** The progress grid: its rows, every answer (one per student and exercise) and every reopen (M4-T06). */
export interface LabGrid {
  students: LabGridStudent[]
  submissions: LabSubmissionSummary[]
  /** An answer being typed (UX10-T01s): ephemeral, until the instant; absent: none. */
  drafting?: LabDrafting[]
  /** Every reopen, also of a student no longer listed (absent: none). */
  extensions?: LabGridExtension[]
  /** The server's figures as of the read (UX10-T01s); a live lab's median time per exercise is read from it. */
  stats?: { per_exercise: { exercise_id: string; median_seconds: number | null }[] }
}

export const labGridKey = (classId: string, labId: string) => ['classes', 'lab-submissions', classId, labId] as const

export const labSubmissionsQuery = (classId: string, labId: string) =>
  queryOptions({
    queryKey: labGridKey(classId, labId),
    queryFn: async ({ signal }) => await api.get<LabGrid>(`${one(classId, labId)}/submissions`, { signal }),
    // The channel keeps it current (lab-grid-api.ts); a reconnect reads it again.
    staleTime: Infinity,
  })

export const labSubmissionQuery = (classId: string, labId: string, submissionId: string) =>
  queryOptions({
    queryKey: ['classes', 'lab-submission', classId, labId, submissionId] as const,
    queryFn: async ({ signal }) => (await api.get<{ submission: LabSubmission }>(`${one(classId, labId)}/submissions/${encodeURIComponent(submissionId)}`, { signal })).submission,
  })

const sameMark = (a: LabMark | null, b: LabMark | null) => (a === null || b === null ? a === b : a.status === b.status && a.rev === b.rev)

/**
 * Sets one cell's mark (M4-T05; null: none), given on revision rev. The
 * other cells keep their objects (only that row re-renders); an unknown
 * submission, or the same mark, changes nothing.
 */
export function patchMark(grid: LabGrid, submissionId: string, mark: LabMark | null): LabGrid {
  const i = grid.submissions.findIndex((s) => s.id === submissionId)
  if (i < 0) return grid
  const cur = grid.submissions[i]!
  if (sameMark(cur.feedback ?? null, mark)) return grid
  const submissions = grid.submissions.slice()
  submissions[i] = { ...cur, feedback: mark }
  return { ...grid, submissions }
}

/**
 * Marks an answer (M4-T05) on the revision the professor read (rev); a
 * newer one is 409 submission_changed (the answer and the grid are then read
 * again). null removes the mark. The grid's cell is patched, the answer read again.
 */
export async function setFeedback(qc: QueryClient, classId: string, labId: string, submissionId: string, input: { status: LabFeedbackStatus; comment: string; rev: number } | null) {
  const path = `${one(classId, labId)}/submissions/${encodeURIComponent(submissionId)}/feedback`
  const detail = ['classes', 'lab-submission', classId, labId, submissionId] as const
  try {
    const { feedback } = input ? await api.put<{ feedback: LabFeedback | null }>(path, input) : await api.delete<{ feedback: LabFeedback | null }>(path)
    qc.setQueryData<LabGrid>(labGridKey(classId, labId), (g) => (g ? patchMark(g, submissionId, feedback ? { status: feedback.status, rev: feedback.rev } : null) : g))
    await qc.invalidateQueries({ queryKey: detail })
    return feedback
  } catch (err) {
    if (isApiError(err) && err.code === 'submission_changed') {
      await Promise.all([qc.invalidateQueries({ queryKey: detail }), qc.invalidateQueries({ queryKey: labGridKey(classId, labId) })])
    }
    throw err
  }
}

/**
 * Sets one student's reopen (M4-T06; null: none): their row, and the list of
 * reopens (which also holds students no longer listed). Untouched rows keep
 * their objects; an unknown student, or the same date, changes nothing.
 */
export function patchExtension(grid: LabGrid, memberId: string, until: string | null): LabGrid {
  const same = (a: string | null, b: string | null) => a === b || (a !== null && b !== null && Date.parse(a) === Date.parse(b))
  const list = grid.extensions ?? []
  const j = list.findIndex((x) => x.member_id === memberId)
  const i = grid.students.findIndex((s) => s.member_id === memberId)
  const row = i >= 0 ? grid.students[i]! : undefined
  const was = j >= 0 ? list[j]!.until : (row?.extension_until ?? null)
  if (same(was, until) || (j < 0 && !row)) return grid
  const extensions =
    until === null
      ? list.filter((x) => x.member_id !== memberId)
      : j >= 0
        ? list.map((x, k) => (k === j ? { ...x, until } : x))
        : [...list, { member_id: memberId, name: row!.name, until }]
  let students = grid.students
  if (row) {
    students = grid.students.slice()
    students[i] = { ...row, extension_until: until }
  }
  return { ...grid, students, extensions }
}

/**
 * Reopens the lab for one student until a wall-clock date of the org
 * (YYYY-MM-DDTHH:MM; M4-T06), or removes it (null). The grid's row is patched.
 */
export async function setExtension(qc: QueryClient, classId: string, labId: string, memberId: string, until: string | null) {
  const path = `${one(classId, labId)}/extensions/${encodeURIComponent(memberId)}`
  const { extension } =
    until === null ? await api.delete<{ extension: { member_id: string; until: string } | null }>(path) : await api.put<{ extension: { member_id: string; until: string } | null }>(path, { until })
  qc.setQueryData<LabGrid>(labGridKey(classId, labId), (g) => (g ? patchExtension(g, memberId, extension?.until ?? null) : g))
  return extension
}
