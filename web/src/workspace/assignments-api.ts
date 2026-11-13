// File-submission assignments, the professor's side (M5-T02a; backend:
// internal/assignments, docs/specs/assignments.md): an assignment is a
// gradebook column (title, points, category, due date) with instructions,
// an opening date and a state; the students' submissions and revisions.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { gradebookKey } from './grading-api'

export type AssignmentState = 'draft' | 'open'

export interface AssignmentSummary {
  id: string
  title: string
  state: AssignmentState
  category_id: string | null
  max_points: number
  opens_at: string | null
  closes_at: string | null
  published_at: string | null
  submissions: number
  updated_at: string
}

export interface Assignment extends AssignmentSummary {
  body_md: string
  created_at: string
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
}

export interface SubmissionDetail {
  id: string
  member_id: string
  name: string
  rev: number
  updated_at: string
  revisions: { rev: number; text_md: string; files: SubmittedFile[]; created_at: string }[]
}

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/assignments`
export const assignmentsKey = (classId: string) => ['classes', 'assignments', classId] as const
export const assignmentKey = (classId: string, id: string) => ['classes', 'assignment', classId, id] as const

export const assignmentsQuery = (classId: string) =>
  queryOptions({
    queryKey: assignmentsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ assignments: AssignmentSummary[] }>(root(classId), { signal })).assignments,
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

export async function deleteAssignment(qc: QueryClient, classId: string, id: string) {
  await api.delete(`${root(classId)}/${encodeURIComponent(id)}`)
  qc.removeQueries({ queryKey: assignmentKey(classId, id) })
  void qc.invalidateQueries({ queryKey: assignmentsKey(classId) })
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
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
  not_found: 'assignments.error.gone',
  class_read_only: 'class.error.readOnly',
}
