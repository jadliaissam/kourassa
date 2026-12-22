// A class's gradebook (M3-T13, M3-T14; backend: internal/grading,
// docs/specs/gradebook.md): students × columns, each cell on 20, the
// category averages and the final grade computed by the server. Manual
// columns take typed grades; any cell takes an override with its reason.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { assignmentKey } from './assignments-api'
import { gradebookKey, type GradingRules } from './grading-api'
import { numberOf } from './questions-api'

export type CellStatus = 'graded' | 'excused' | 'missing' | 'pending'

export interface BookCell {
  status: CellStatus
  /** What the cell counts for, on 20: its grade, 0 when missing, null when pending or excused. */
  value: number | null
  /** A manual cell's entry, in the column's points. */
  points?: number
  /** A professor's override decides the cell; `raw` is what it would be without it (on 20; absent: nothing yet). */
  overridden?: boolean
  raw?: number
  reason?: string
  /** On a column that has a rattrapage, for a student with a rattrapage grade: what the cell counts for instead of `value` (the class's rule applied to the two), on 20. */
  counts?: number
  /** A pending cell whose work is handed in and waits for the professor's grade (a submitted assignment, an essay or code answer): left out of the averages until graded. */
  to_grade?: boolean
  /** Counted but one of the category's lowest: left out of its average and the final (drop-lowest). */
  dropped?: boolean
  /** A presentation column's cell of a student assigned to none of its presentations (PR-T05): pending, counted in nothing, hidden from the student. */
  outside?: boolean
}

export interface BookColumn {
  id: string
  kind: 'quiz' | 'manual'
  title: string
  /** A rattrapage column carries the category of the column it replaces, and follows it. */
  category_id: string | null
  /** The column this one is the rattrapage of (M3-T15); null for an ordinary column. */
  replaces_id: string | null
  max_points: number
  state: 'scheduled' | 'open' | 'closed'
  /** A manual column: the instant from which its empty cells count as 0. */
  closes_at: string | null
  /** When the column's grades were published (M3-T16); null: a draft, students see nothing of it. */
  published_at: string | null
  /** When the column was added to the gradebook as final (GF-T01); null: provisional, counted in no average. Independent of `published_at`. */
  final_at: string | null
  /** The lab whose grade this manual column is (M4-T07): its title, category and date are the lab's. */
  lab_id?: string | null
  /** The column is a written exam (WE-T01): its copies' scans are on the exam's page. */
  written_exam?: boolean
  /** The column is fed by presentations (PR-T05): its cells come from their marks, on 20, with no date; only overrides are typed here. */
  presentation?: boolean
  /** The graded cells of the class, and their mean on 20. */
  graded: number
  mean: number | null
  /** The cells of the class waiting for a grade (`to_grade`). */
  to_grade?: number
  /** Left out of the averages and the final by the professor (UX11-T01s). A rattrapage follows its exam. */
  excluded: boolean
  /** The listed students' cells missing (absences counting 0) and pending (nothing yet, not due). */
  missing: number
  pending: number
  /** What publishing the column would give, first that applies: work to grade, nothing yet, only absences (check), some not due, ready. */
  readiness: Readiness
}

export type Readiness = 'to_grade' | 'empty' | 'check' | 'pending' | 'ready'

/** The class's numbers: the KPIs and the grid's filter counts (UX11-T01s). */
export interface BookSummary {
  students: number
  /** The mean of the students' exact finals; null without any final. */
  class_average: number | null
  with_final: number
  /** The students whose rounded final reaches the pass mark. */
  validated: number
  with_to_grade: number
  with_missing: number
  to_grade: number
  /** The columns not published; `ready` of them can go as they are. */
  drafts: number
  ready: number
  /** The columns not counted yet (provisional, GF-T01); `provisional_ready` of them are fully graded. */
  provisional: number
  provisional_ready: number
  /** The categories where a student has a counted cell, in the categories' order. */
  counted_categories: string[]
}

export interface BookCategory {
  id: string
  name: string
  weight: number
  position: number
  /** How many of a student's lowest counted cells the category's average leaves out. */
  drop_lowest: number
}

export interface BookStudent {
  member_id: string
  name: string
  group_ids: string[]
  /** Positional: cell i is column i. */
  cells: BookCell[]
  /** Positional by the categories; null without a counted cell. */
  averages: (number | null)[]
  final: number | null
  final_rounded: number | null
  passed: boolean | null
}

export interface Gradebook {
  rules: GradingRules
  categories: BookCategory[]
  columns: BookColumn[]
  students: BookStudent[]
  summary: BookSummary
  server_time: string
}

export interface ColumnInput {
  title: string
  category_id: string | null
  max_points: number
  closes_at: string | null
  /** At creation only: the column the new one is the rattrapage of (then no category and no date). */
  replaces_id?: string | null
}

export type OverrideInput = { value: number; excused: false; reason: string } | { value: null; excused: true; reason: string }

/** The server's limits. */
export const COLUMN_TITLE_MAX = 200
export const COLUMN_POINTS_MAX = 1000
export const REASON_MAX = 500

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/gradebook`
const column = (classId: string, id: string) => `${root(classId)}/columns/${encodeURIComponent(id)}`

export { gradebookKey }

export const gradebookQuery = (classId: string) =>
  queryOptions({
    queryKey: gradebookKey(classId),
    queryFn: ({ signal }) => api.get<Gradebook>(root(classId), { signal }),
  })

const store = (qc: QueryClient, classId: string, g: Gradebook) => {
  qc.setQueryData(gradebookKey(classId), g)
  return g
}

/** A publication changes a graded lab's badge (M4-T07): the class's labs are read again. */
const readLabs = (qc: QueryClient, classId: string) => void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'classes' && q.queryKey[1] === 'lab' && q.queryKey[2] === classId })

export const createColumn = async (qc: QueryClient, classId: string, input: ColumnInput) =>
  store(qc, classId, await api.post<Gradebook>(`${root(classId)}/columns`, input))

export const updateColumn = async (qc: QueryClient, classId: string, id: string, input: ColumnInput) =>
  store(qc, classId, await api.put<Gradebook>(column(classId, id), input))

/**
 * Publishes the given columns' grades (one action: each student with
 * something to see is told once). Answers how many columns it published and
 * how many students it told.
 */
export async function publishGrades(qc: QueryClient, classId: string, ids: string[], confirmUngraded = false) {
  let res: Gradebook & { published: number; notified: number }
  try {
    res = await api.post<Gradebook & { published: number; notified: number }>(`${root(classId)}/publish`, { assessment_ids: ids, ...(confirmUngraded ? { confirm_ungraded: true } : {}) })
  } catch (err) {
    // Work was handed in since the gradebook was read: read again, so the dialog says which columns wait.
    if (isApiError(err) && err.code === 'ungraded_work') await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
    throw err
  }
  const { published, notified, ...book } = res
  store(qc, classId, book)
  readLabs(qc, classId)
  return { published, notified }
}

/**
 * Withdraws the publication of a column's grades: a draft again, hidden from
 * students, and left alone by the automatic release until published again.
 * Nobody is emailed.
 */
export async function unpublishGrades(qc: QueryClient, classId: string, ids: string[]) {
  const res = await api.post<Gradebook & { published: number; notified: number }>(`${root(classId)}/unpublish`, { assessment_ids: ids })
  const { published, notified, ...book } = res
  store(qc, classId, book)
  readLabs(qc, classId)
  return { withdrawn: published, notified }
}

/**
 * Adds the given columns to the gradebook as final (GF-T01): their grades
 * count in the averages. Nothing is published and nobody is told: students
 * see them only once published. Answers how many columns changed.
 */
export async function finalizeGrades(qc: QueryClient, classId: string, ids: string[], confirmUngraded = false) {
  let res: Gradebook & { changed: number }
  try {
    res = await api.post<Gradebook & { changed: number }>(`${root(classId)}/finalize`, { assessment_ids: ids, ...(confirmUngraded ? { confirm_ungraded: true } : {}) })
  } catch (err) {
    if (isApiError(err) && err.code === 'ungraded_work') await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
    throw err
  }
  const { changed, ...book } = res
  store(qc, classId, book)
  readLabs(qc, classId)
  return changed
}

/** Takes columns back out of the gradebook (provisional again): their grades stay, counted in no average. Publication is left as it is. */
export async function unfinalizeGrades(qc: QueryClient, classId: string, ids: string[]) {
  const { changed, ...book } = await api.post<Gradebook & { changed: number }>(`${root(classId)}/unfinalize`, { assessment_ids: ids })
  store(qc, classId, book)
  readLabs(qc, classId)
  return changed
}

/** Leaves a column out of the averages and the final, or counts it again (a rattrapage follows its exam: refused). */
export const setExcluded = async (qc: QueryClient, classId: string, id: string, excluded: boolean) =>
  store(qc, classId, await api.put<Gradebook>(`${column(classId, id)}/excluded`, { excluded }))

export const deleteColumn = async (qc: QueryClient, classId: string, id: string) => store(qc, classId, await api.delete<Gradebook>(column(classId, id)))

interface CellAnswer {
  student: BookStudent
  column: BookColumn
  /** The columns the line's cells are positional by. */
  column_ids: string[]
  summary: BookSummary
}

/**
 * A cell's write answers the student's line and the column's numbers: both
 * replace the cached ones. A read started before the write would bring the
 * older state back: it is cancelled. When the copy lists other columns, or
 * no longer that student (changed elsewhere), nothing is placed and the
 * gradebook is read again.
 */
async function patch(qc: QueryClient, classId: string, a: CellAnswer) {
  // An assignment's column (M5-T03b): graded or not decides whether its rubric may still be replaced.
  void qc.invalidateQueries({ queryKey: assignmentKey(classId, a.column.id), exact: true })
  const key = gradebookKey(classId)
  await qc.cancelQueries({ queryKey: key })
  const g = qc.getQueryData<Gradebook>(key)
  const same = g !== undefined && g.columns.length === a.column_ids.length && g.columns.every((c, j) => c.id === a.column_ids[j]) && g.students.some((s) => s.member_id === a.student.member_id)
  if (!g || !same) {
    await qc.invalidateQueries({ queryKey: key })
    return a
  }
  qc.setQueryData<Gradebook>(key, {
    ...g,
    columns: g.columns.map((c) => (c.id === a.column.id ? a.column : c)),
    students: g.students.map((s) => (s.member_id === a.student.member_id ? a.student : s)),
    summary: a.summary,
  })
  return a
}

/** Writes a manual cell, in the column's points; null empties it. */
export const setGrade = async (qc: QueryClient, classId: string, columnId: string, memberId: string, value: number | null) =>
  patch(qc, classId, await api.put<CellAnswer>(`${column(classId, columnId)}/grades/${encodeURIComponent(memberId)}`, { value }))

export const setOverride = async (qc: QueryClient, classId: string, columnId: string, memberId: string, input: OverrideInput) =>
  patch(qc, classId, await api.put<CellAnswer>(`${column(classId, columnId)}/overrides/${encodeURIComponent(memberId)}`, input))

export const removeOverride = async (qc: QueryClient, classId: string, columnId: string, memberId: string) =>
  patch(qc, classId, await api.delete<CellAnswer>(`${column(classId, columnId)}/overrides/${encodeURIComponent(memberId)}`))

const twoDecimals = (n: number) => Math.abs(n * 100 - Math.round(n * 100)) < 1e-6

/**
 * A grade as typed in a cell over `max` points (decimal comma or point): the
 * number, null for an empty entry, undefined when it is not a grade (not a
 * number, negative, over the points, more than two decimals).
 */
export function entryOf(text: string, max: number): number | null | undefined {
  if (text.trim() === '') return null
  const n = numberOf(text)
  return n !== null && n >= 0 && n <= max && twoDecimals(n) ? n : undefined
}

/** The columns that can take a rattrapage column: a manual column or a closed quiz, not a rattrapage itself, without one yet. */
export function replaceable(columns: BookColumn[]): BookColumn[] {
  const taken = new Set(columns.map((c) => c.replaces_id))
  return columns.filter((c) => c.replaces_id === null && !taken.has(c.id) && (c.kind === 'manual' || c.state === 'closed'))
}

/** A column's points as typed: more than 0, at most COLUMN_POINTS_MAX, two decimals at most; null otherwise. */
export function pointsOf(text: string): number | null {
  const n = numberOf(text)
  return n !== null && n > 0 && n <= COLUMN_POINTS_MAX && twoDecimals(n) ? n : null
}

/** The messages for the gradebook routes' error codes. */
export const GRADEBOOK_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'gradebook.error.title',
  invalid_max_points: 'gradebook.error.points',
  invalid_category: 'gradebook.error.category',
  invalid_closes_at: 'gradebook.error.date',
  invalid_value: 'gradebook.error.value',
  invalid_reason: 'gradebook.error.reason',
  invalid_override: 'gradebook.error.value',
  grades_above_max: 'gradebook.error.gradesAboveMax',
  invalid_columns: 'gradebook.error.gone',
  ungraded_work: 'gradebook.error.ungradedWork',
  invalid_replaces: 'gradebook.error.replaces',
  invalid_rattrapage: 'gradebook.error.replaces',
  rattrapage_exists: 'gradebook.error.rattrapageExists',
  has_rattrapage: 'gradebook.error.hasRattrapage',
  lab_column: 'gradebook.error.labColumn',
  presentation_column: 'gradebook.error.presentationColumn',
  rattrapage_column: 'gradebook.error.rattrapageColumn',
  invalid_excluded: 'gradebook.error.gone',
  too_many: 'gradebook.error.tooMany',
  not_found: 'gradebook.error.gone',
  class_read_only: 'class.error.readOnly',
}

/** The gradebook as Excel or CSV (M3-T22): a plain download, labels in lang. */
export function gradebookExportUrl(classId: string, format: 'xlsx' | 'csv', lang: string): string {
  return `/app/classes/${encodeURIComponent(classId)}/gradebook/export?${new URLSearchParams({ format, lang })}`
}
