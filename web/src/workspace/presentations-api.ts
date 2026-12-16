// A class's student presentations, the professor's side (PR-T02; server:
// PR-T01s, docs/specs/presentations.md): the list, the writes (the details,
// the group, the mark categories, the marks and their publication, the
// status, the uploads' reopening, the resources). Every write answers the
// whole presentation, which replaces its row in the list.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import type { MessageKey } from '../i18n/messages'
import { gradebookKey } from './grading-api'

export const PRESENTATION_STATUSES = ['in_progress', 'ready_to_present', 'done', 'cancelled', 'excused'] as const
export type PresentationStatus = (typeof PRESENTATION_STATUSES)[number]

/** The statuses that need a motif (the server refuses one on the others). */
export const MOTIF_STATUSES: readonly PresentationStatus[] = ['cancelled', 'excused']

export interface PresentationAssignee {
  member_id: string
  name: string
  /** Set on a member who has since left the class (the professor sees them all). */
  status?: string
  /** Set on the student's own entry (the student's answers only). */
  me?: boolean
}

export interface PresentationCategory {
  id: string
  name: string
  max_points: number
}

export interface PresentationMark {
  member_id: string
  category_id: string
  value: number
}

export interface PresentationTotal {
  member_id: string
  total: number | null
  marked: number
}

export interface PresentationResource {
  id: string
  name: string
  mime: string
  size: number
  uploaded_by: string
  by_professor: boolean
  mine: boolean
  created_at: string
  /** The download route: a redirect to a signed URL. */
  url: string
}

export interface Presentation {
  id: string
  class_id: string
  title: string
  description: string
  /** An instant; the form reads it in the org's wall clock. */
  scheduled_at: string | null
  duration_minutes: number | null
  room: string | null
  timezone: string
  status: PresentationStatus
  motif: string | null
  status_changed_at: string
  uploads_open: boolean
  uploads_reopened: boolean
  marks_published_at: string | null
  assignees: PresentationAssignee[]
  categories: PresentationCategory[]
  max_total: number
  marks: PresentationMark[]
  totals: PresentationTotal[]
  resources: PresentationResource[]
  /** The gradebook column the presentation feeds (PR-T05; the professor's answers only): null, none. */
  gradebook?: PresentationGradeLink | null
  created_at: string
  updated_at: string
}

/** A presentation's gradebook column: its marks, on 20, are each assigned student's cell. */
export interface PresentationGradeLink {
  column_id: string
  title: string
  category_id: string | null
  /** Counted in the averages since then (the gradebook's final switch); null: provisional. */
  final_at: string | null
  /** Published to the students since then; null: a draft. Apart from the marks' own publication. */
  published_at: string | null
  /** How many presentations feed the column, this one included. */
  presentations: number
}

/** The server's limits (docs/specs/presentations.md, §3). */
export const PRESENTATION_TITLE_MAX = 200
export const PRESENTATION_DESCRIPTION_MAX = 5000
export const PRESENTATION_ROOM_MAX = 120
export const PRESENTATION_DURATION_MAX = 600
export const PRESENTATION_MOTIF_MAX = 500
export const PRESENTATION_CATEGORY_NAME_MAX = 100
export const PRESENTATION_CATEGORY_POINTS_MAX = 1000
export const PRESENTATION_CATEGORIES_MAX = 20
export const PRESENTATION_ASSIGNEES_MAX = 20
export const PRESENTATION_RESOURCES_MAX = 20

/** What the form sends: the date is the org's wall clock (YYYY-MM-DDTHH:MM) or null. */
export interface PresentationInput {
  title: string
  description: string
  scheduled_at: string | null
  duration_minutes: number | null
  room: string | null
}

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/presentations`
const one = (classId: string, id: string) => `${root(classId)}/${encodeURIComponent(id)}`

export const presentationsKey = (classId: string) => ['classes', 'presentations', classId] as const

export const presentationsQuery = (classId: string) =>
  queryOptions({
    queryKey: presentationsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ presentations: Presentation[] }>(root(classId), { signal })).presentations,
  })

/** Puts a write's answer in the list (a new one first among the undated, until the next read). */
function stored(qc: QueryClient, classId: string, p: Presentation): Presentation {
  qc.setQueryData<Presentation[]>(presentationsKey(classId), (old) => {
    if (!old) return old
    return old.some((x) => x.id === p.id) ? old.map((x) => (x.id === p.id ? p : x)) : [...old, p]
  })
  // The order is the server's (by date): read it again.
  void qc.invalidateQueries({ queryKey: presentationsKey(classId) })
  return p
}

const answered = async (qc: QueryClient, classId: string, req: Promise<{ presentation: Presentation }>) => stored(qc, classId, (await req).presentation)

export const createPresentation = (qc: QueryClient, classId: string, input: PresentationInput) => answered(qc, classId, api.post(root(classId), input))

export const updatePresentation = (qc: QueryClient, classId: string, id: string, input: PresentationInput) => answered(qc, classId, api.put(one(classId, id), input))

export async function deletePresentation(qc: QueryClient, classId: string, id: string) {
  await api.delete(one(classId, id))
  qc.setQueryData<Presentation[]>(presentationsKey(classId), (old) => old?.filter((x) => x.id !== id))
  await qc.invalidateQueries({ queryKey: presentationsKey(classId) })
}

export const setAssignees = (qc: QueryClient, classId: string, id: string, memberIds: string[]) =>
  answered(qc, classId, api.put(`${one(classId, id)}/assignees`, { member_ids: memberIds }))

/** A category as sent: a null id is a new one; the list's order is the order kept. */
export interface CategoryInput {
  id: string | null
  name: string
  max_points: number
}

export const setCategories = (qc: QueryClient, classId: string, id: string, categories: CategoryInput[]) =>
  answered(qc, classId, api.put(`${one(classId, id)}/categories`, { categories }))

/** A cell as sent: a null value clears it. */
export interface MarkInput {
  member_id: string
  category_id: string
  value: number | null
}

export const setMarks = (qc: QueryClient, classId: string, id: string, marks: MarkInput[]) => answered(qc, classId, api.put(`${one(classId, id)}/marks`, { marks }))

export const publishMarks = (qc: QueryClient, classId: string, id: string, publish: boolean) =>
  answered(qc, classId, publish ? api.post(`${one(classId, id)}/marks/publish`) : api.delete(`${one(classId, id)}/marks/publish`))

export const setStatus = (qc: QueryClient, classId: string, id: string, status: PresentationStatus, motif: string | null) =>
  answered(qc, classId, api.put(`${one(classId, id)}/status`, { status, motif }))

export const setUploadsReopened = (qc: QueryClient, classId: string, id: string, reopened: boolean) =>
  answered(qc, classId, api.put(`${one(classId, id)}/uploads`, { reopened }))

/** Either an existing presentation column of the class, or a new column (title: the presentation's by default). */
export type GradebookInput = { column_id: string } | { title?: string; category_id: string | null }

/** Makes the presentation feed a gradebook column; the gradebook is read again. */
export async function setPresentationGradebook(qc: QueryClient, classId: string, id: string, input: GradebookInput) {
  const p = await answered(qc, classId, api.put(`${one(classId, id)}/gradebook`, input))
  await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return p
}

/** Takes the presentation out of the gradebook (its column goes when nothing else feeds it). */
export async function removePresentationGradebook(qc: QueryClient, classId: string, id: string) {
  const p = await answered(qc, classId, api.delete(`${one(classId, id)}/gradebook`))
  await qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return p
}

/** Signs, uploads and attaches a file (the professor's own upload: the closing status does not apply). */
export async function addResource(qc: QueryClient, classId: string, id: string, file: File) {
  const f = await uploadFile({ purpose: 'presentation_resource', file })
  return answered(qc, classId, api.post(`${one(classId, id)}/resources`, { file_id: f.id }))
}

export async function removeResource(qc: QueryClient, classId: string, id: string, resourceId: string) {
  await api.delete(`${one(classId, id)}/resources/${encodeURIComponent(resourceId)}`)
  await qc.invalidateQueries({ queryKey: presentationsKey(classId) })
}

/** The messages of the codes the server answers (docs/specs/presentations.md, §2). */
export const PRESENTATION_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_presentation: 'presentations.error.invalid',
  too_many_presentations: 'presentations.error.tooMany',
  invalid_assignees: 'presentations.error.assignees',
  unknown_member: 'presentations.error.assignees',
  invalid_categories: 'presentations.error.categories',
  marks_above_max: 'presentations.error.marksAboveMax',
  invalid_marks: 'presentations.error.marks',
  invalid_status: 'presentations.error.status',
  invalid_file_id: 'presentations.error.file',
  upload_missing: 'presentations.error.file',
  upload_mismatch: 'presentations.error.file',
  too_many_resources: 'presentations.error.tooManyResources',
  class_read_only: 'presentations.error.readOnly',
  file_too_large: 'items.error.fileTooLarge',
  type_not_allowed: 'items.error.fileType',
  not_found: 'presentations.error.gone',
  invalid_column: 'presentations.error.invalidColumn',
  invalid_title: 'presentations.error.columnTitle',
  invalid_category: 'presentations.error.category',
  has_grades: 'presentations.error.hasGrades',
  has_rattrapage: 'presentations.error.hasRattrapage',
  too_many: 'presentations.error.tooManyColumns',
}

/** A total or mark as text with at most two decimals (the server keeps two). */
export const points = (v: number) => (Math.round(v * 100) / 100).toString()
