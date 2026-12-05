// File-submission assignments, the professor's side (M5-T02a; backend:
// internal/assignments, docs/specs/assignments.md): an assignment is a
// gradebook column (title, points, category, due date) with instructions,
// an opening date and a state; the students' submissions and revisions.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { gradebookKey } from './grading-api'
import type { AttachedRubric, RubricScores } from './rubrics-api'

export type AssignmentState = 'draft' | 'open'

/** The list's figures for one assignment over the class's active students (UX9-T01s; docs/specs/assignments.md). */
export interface AssignmentStats {
  students: number
  submitted: number
  /** Of the submitted, saved last past the student's deadline. */
  late: number
  graded: number
  to_grade: number
  not_submitted: number
  not_submitted_expired: number
  extensions: number
  /** The provisional average of the graded submissions in the assignment's points; null: none. */
  average: number | null
  averaged: number
}

/** The list's filters (UX9-T01s). */
export interface AssignmentCounts {
  all: number
  to_grade: number
  open: number
  past_due: number
  published: number
  drafts: number
}

/** The class's late-penalty rule; null: none. */
export interface LatePenalty {
  unit: 'points' | 'percent'
  amount: number
  period: 'hour' | 'day'
  cap: number
}

export interface AssignmentList {
  assignments: AssignmentSummary[]
  counts: AssignmentCounts
  late_penalty: LatePenalty | null
}

export interface AssignmentSummary {
  id: string
  title: string
  state: AssignmentState
  category_id: string | null
  max_points: number
  opens_at: string | null
  closes_at: string | null
  /** When the professor closed it by hand (the due date then reads that instant); null or absent: never. */
  closed_at?: string | null
  published_at: string | null
  submissions: number
  updated_at: string
  stats?: AssignmentStats
}

export interface Assignment extends AssignmentSummary {
  body_md: string
  created_at: string
  /** Its rubric's snapshot (M5-T03b); null: none. */
  rubric: AttachedRubric | null
  /** Its column holds a grade or an override: the rubric is no longer detached or replaced. */
  graded: boolean
  /** "Montrer la grille" (M5-T05): once published, students see each criterion's level, points and comment. */
  show_rubric: boolean
}

/** What a create or an update sends: the dates in the org's wall clock (YYYY-MM-DDTHH:MM; opens_at '' none). */
export interface AssignmentInput {
  title: string
  max_points: number
  category_id: string | null
  opens_at: string
  closes_at: string
  body_md: string
}

export interface SubmittedFile {
  id: string
  name: string
  mime: string
  size: number
  url: string
}

export interface SubmissionRow {
  member_id: string
  name: string
  submission_id: string | null
  rev: number | null
  submitted_at: string | null
  /** The student's extension (M5-T02c), past or not; null: none. */
  extension_until: string | null
  /** When the professor last reminded this student of the assignment (UX9-T01s); null: never. */
  reminded_at?: string | null
}

export interface SubmissionDetail {
  id: string
  member_id: string
  name: string
  rev: number
  updated_at: string
  revisions: { rev: number; text_md: string; files: SubmittedFile[]; created_at: string }[]
}

/** A student in an assignment's grading queue (M5-T04a): the latest submission, the cell (value null: empty), the override (it wins), the feedback. */
export interface GradingRow {
  member_id: string
  name: string
  submission: { id: string; rev: number; text_md: string; files: SubmittedFile[]; updated_at: string } | null
  extension_until: string | null
  value: number | null
  graded_at: string | null
  override: { value: number | null; excused: boolean } | null
  comment: string
  rubric_scores: RubricScores | null
  feedback_at: string | null
  /** Submitted, without a value or an override. */
  ungraded: boolean
  /** The late penalty (UX9-T01s): the latest save's lateness in minutes (0: on time); what the class's rule takes now (null: no rule); the deduction applied to the cell and the professor's grade before it (null: none). */
  late_minutes?: number
  rule_penalty?: number | null
  late_penalty?: number | null
  points_before?: number | null
}

/** GET …/assignments/{aid}/grading (M5-T04a). */
export interface GradingQueue {
  assignment: { id: string; title: string; state: AssignmentState; max_points: number; closes_at: string | null }
  rubric: AttachedRubric | null
  students: GradingRow[]
  ungraded: number
}

/** PUT …/assignments/{aid}/grades/{memberId} (M5-T04a): the whole grade. rubric_scores: the cell is their total; else points; neither: the cell emptied. */
export interface AssignmentGradeInput {
  points?: number | null
  comment: string
  rubric_scores?: RubricScores | null
}

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/assignments`
export const assignmentsKey = (classId: string) => ['classes', 'assignments', classId] as const
export const assignmentKey = (classId: string, id: string) => ['classes', 'assignment', classId, id] as const

export const assignmentsQuery = (classId: string) =>
  queryOptions({
    queryKey: assignmentsKey(classId),
    queryFn: ({ signal }) => api.get<AssignmentList>(root(classId), { signal }),
  })

export const assignmentQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: assignmentKey(classId, id),
    queryFn: async ({ signal }) => (await api.get<{ assignment: Assignment }>(`${root(classId)}/${encodeURIComponent(id)}`, { signal })).assignment,
  })

export const submissionsQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: [...assignmentKey(classId, id), 'submissions'] as const,
    queryFn: async ({ signal }) => (await api.get<{ students: SubmissionRow[] }>(`${root(classId)}/${encodeURIComponent(id)}/submissions`, { signal })).students,
  })

export const submissionQuery = (classId: string, id: string, sid: string) =>
  queryOptions({
    queryKey: [...assignmentKey(classId, id), 'submission', sid] as const,
    queryFn: async ({ signal }) =>
      (await api.get<{ submission: SubmissionDetail }>(`${root(classId)}/${encodeURIComponent(id)}/submissions/${encodeURIComponent(sid)}`, { signal })).submission,
  })

async function stored(qc: QueryClient, classId: string, a: Assignment) {
  qc.setQueryData(assignmentKey(classId, a.id), a)
  void qc.invalidateQueries({ queryKey: assignmentsKey(classId) })
  // Its column is the gradebook's.
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return a
}

export const createAssignment = async (qc: QueryClient, classId: string, input: AssignmentInput) =>
  stored(qc, classId, (await api.post<{ assignment: Assignment }>(root(classId), input)).assignment)

export const updateAssignment = async (qc: QueryClient, classId: string, id: string, input: AssignmentInput) =>
  stored(qc, classId, (await api.put<{ assignment: Assignment }>(`${root(classId)}/${encodeURIComponent(id)}`, input)).assignment)

export const openAssignment = async (qc: QueryClient, classId: string, id: string) =>
  stored(qc, classId, (await api.post<{ assignment: Assignment }>(`${root(classId)}/${encodeURIComponent(id)}/open`)).assignment)

/** POST …/{aid}/close: the professor's manual close; submission ends now (running extensions kept). */
export const closeAssignment = async (qc: QueryClient, classId: string, id: string) =>
  stored(qc, classId, (await api.post<{ assignment: Assignment }>(`${root(classId)}/${encodeURIComponent(id)}/close`)).assignment)

/** PUT …/{aid}/show-rubric (M5-T05): whether students see their rubric's detail once the grades are published. */
export const setShowRubric = async (qc: QueryClient, classId: string, id: string, show: boolean) =>
  stored(qc, classId, (await api.put<{ assignment: Assignment }>(`${root(classId)}/${encodeURIComponent(id)}/show-rubric`, { show_rubric: show })).assignment)

export async function deleteAssignment(qc: QueryClient, classId: string, id: string) {
  await api.delete(`${root(classId)}/${encodeURIComponent(id)}`)
  qc.removeQueries({ queryKey: assignmentKey(classId, id) })
  void qc.invalidateQueries({ queryKey: assignmentsKey(classId) })
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
}

/**
 * Extends the assignment for one student until a date (M5-T02c: the org's
 * wall clock, YYYY-MM-DDTHH:MM; null removes it). The list says so; the
 * gradebook holds that student's empty cell back until then.
 */
export async function setAssignmentExtension(qc: QueryClient, classId: string, id: string, memberId: string, until: string | null) {
  const path = `${root(classId)}/${encodeURIComponent(id)}/extensions/${encodeURIComponent(memberId)}`
  type Answer = { extension: { member_id: string; until: string } | null }
  const { extension } = until === null ? await api.delete<Answer>(path) : await api.put<Answer>(path, { until })
  qc.setQueryData<SubmissionRow[]>(submissionsQuery(classId, id).queryKey, (rows) => rows?.map((r) => (r.member_id === memberId ? { ...r, extension_until: extension?.until ?? null } : r)))
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return extension
}

/**
 * "Relancer" (UX9-T01s): one reminder to one student who has not submitted;
 * one per student and assignment per rolling 24 hours. The row's `reminded_at`
 * follows. A refusal's `Retry-After` is the error's retryAfter.
 */
export async function remindStudent(qc: QueryClient, classId: string, id: string, memberId: string) {
  const out = await api.post<{ sent_at: string; next_at: string }>(`${root(classId)}/${encodeURIComponent(id)}/reminders/${encodeURIComponent(memberId)}`)
  qc.setQueryData<SubmissionRow[]>(submissionsQuery(classId, id).queryKey, (rows) => rows?.map((r) => (r.member_id === memberId ? { ...r, reminded_at: out.sent_at } : r)))
  return out
}

/** The reminder's refusals (docs/specs/assignments.md). */
export const REMINDER_ERRORS: Partial<Record<string, MessageKey>> = {
  assignment_draft: 'apage.remind.error.draft',
  assignment_not_open: 'apage.remind.error.notOpen',
  already_submitted: 'apage.remind.error.submitted',
  account_disabled: 'apage.remind.error.disabled',
  reminder_too_soon: 'apage.remind.error.tooSoon',
  rate_limited: 'apage.remind.error.rateLimited',
  not_found: 'assignments.error.gone',
  class_read_only: 'class.error.readOnly',
}

/** The grading queue (M5-T04a): the class's active students with their latest submission, cell, override and feedback. */
export const gradingQueueQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: [...assignmentKey(classId, id), 'grading'] as const,
    queryFn: async ({ signal }) => await api.get<GradingQueue>(`${root(classId)}/${encodeURIComponent(id)}/grading`, { signal }),
  })

/**
 * Saves one student's whole grade (M5-T04a): the answer is that student's
 * row, placed in the queue by its member id (not by who the page shows
 * now), with the ungraded count. A queue read started before the write
 * would bring the older row back: it is cancelled. The gradebook and the
 * assignment's read (graded or not, M5-T03b) are read again.
 */
export async function saveAssignmentGrade(qc: QueryClient, classId: string, id: string, memberId: string, input: AssignmentGradeInput): Promise<GradingRow> {
  const out = await api.put<{ student: GradingRow; ungraded: number }>(`${root(classId)}/${encodeURIComponent(id)}/grades/${encodeURIComponent(memberId)}`, input)
  const key = gradingQueueQuery(classId, id).queryKey
  await qc.cancelQueries({ queryKey: key, exact: true })
  qc.setQueryData<GradingQueue>(key, (q) =>
    q ? { ...q, students: q.students.map((s) => (s.member_id === out.student.member_id ? out.student : s)), ungraded: out.ungraded } : q,
  )
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  void qc.invalidateQueries({ queryKey: assignmentKey(classId, id), exact: true })
  return out.student
}

/** The server's bounds of a grade's comments (docs/specs/rubrics.md). */
export const GRADE_COMMENT_MAX = 2000
export const CRITERION_COMMENT_MAX = 1000

export const GRADER_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_points: 'grader.error.points',
  points_mismatch: 'grader.error.points',
  invalid_comment: 'grader.error.comment',
  invalid_rubric_comment: 'grader.error.criterionComment',
  invalid_rubric_points: 'grader.error.override',
  invalid_rubric_scores: 'grader.error.scores',
  no_rubric: 'grader.error.rubricChanged',
  rubric_changed: 'grader.error.rubricChanged',
  grade_overridden: 'grader.error.overridden',
  not_found: 'grader.error.studentGone',
  class_read_only: 'class.error.readOnly',
}

export const ASSIGNMENT_TITLE_MAX = 200
export const ASSIGNMENT_BODY_MAX = 100000

export const ASSIGNMENT_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'assignments.error.title',
  invalid_max_points: 'assignments.error.points',
  invalid_category: 'assignments.error.category',
  invalid_dates: 'assignments.error.dates',
  invalid_body: 'assignments.error.body',
  too_many: 'assignments.error.tooMany',
  grades_above_max: 'assignments.error.gradesAboveMax',
  has_submissions: 'assignments.error.hasSubmissions',
  invalid_state: 'assignments.error.invalidState',
  invalid_until: 'assignments.error.until',
  assignment_draft: 'assignments.error.draft',
  not_found: 'assignments.error.gone',
  class_read_only: 'class.error.readOnly',
}

/** A comment anchored on a page of a submitted PDF (UX9-T04s): fractions of the page, top-left origin; w and h 0: a point. */
export interface Annotation {
  id: string
  rev: number
  file_id: string
  page: number
  x: number
  y: number
  w: number
  h: number
  body: string
  created_at: string
  updated_at: string
}

export type AnnotationAnchor = Pick<Annotation, 'page' | 'x' | 'y' | 'w' | 'h'>

export const ANNOTATION_MAX = 2000

export const ANNOTATION_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_annotation: 'grader.annotation.error.text',
  invalid_anchor: 'grader.annotation.error.anchor',
  too_many_annotations: 'grader.annotation.error.tooMany',
  not_pdf: 'grader.annotation.error.notPdf',
  class_read_only: 'class.error.readOnly',
}

const annotationsRoot = (classId: string, id: string, sid: string) => `${root(classId)}/${encodeURIComponent(id)}/submissions/${encodeURIComponent(sid)}/annotations`
export const annotationsKey = (classId: string, id: string, sid: string) => [...assignmentKey(classId, id), 'annotations', sid] as const

/** One revision's annotations (the latest when rev is null). */
export const annotationsQuery = (classId: string, id: string, sid: string, rev: number | null) =>
  queryOptions({
    queryKey: [...annotationsKey(classId, id, sid), rev] as const,
    queryFn: ({ signal }) => api.get<{ rev: number; latest_rev: number; annotations: Annotation[] }>(`${annotationsRoot(classId, id, sid)}${rev === null ? '' : `?rev=${rev}`}`, { signal }),
  })

async function annotated<T>(qc: QueryClient, classId: string, id: string, sid: string, run: () => Promise<T>): Promise<T> {
  try {
    return await run()
  } finally {
    await qc.invalidateQueries({ queryKey: annotationsKey(classId, id, sid) })
  }
}

export const createAnnotation = (qc: QueryClient, classId: string, id: string, sid: string, input: AnnotationAnchor & { rev: number; file_id: string; body: string }) =>
  annotated(qc, classId, id, sid, async () => (await api.post<{ annotation: Annotation }>(annotationsRoot(classId, id, sid), input)).annotation)

export const updateAnnotation = (qc: QueryClient, classId: string, id: string, sid: string, nid: string, input: AnnotationAnchor & { body: string }) =>
  annotated(qc, classId, id, sid, async () => (await api.put<{ annotation: Annotation }>(`${annotationsRoot(classId, id, sid)}/${encodeURIComponent(nid)}`, input)).annotation)

export const deleteAnnotation = (qc: QueryClient, classId: string, id: string, sid: string, nid: string) =>
  annotated(qc, classId, id, sid, () => api.delete<unknown>(`${annotationsRoot(classId, id, sid)}/${encodeURIComponent(nid)}`))
