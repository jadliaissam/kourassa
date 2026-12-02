// PhD supervision (M13-T01b; backend: internal/phd, docs/specs/phd.md).
// Professor CRUD + co-supervisor links + comments, and student reads + comments.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError, request } from '../api/client'
import { uploadFile, type FileView, type UploadProgress } from '../api/files'
import { errorMessageKey } from '../api/messages'
import { zonedDay } from '../app/calendar-api'
import type { MessageKey } from '../i18n/messages'

export const PHD_STATES = ['active', 'defended', 'suspended', 'archived'] as const
export type PhdState = (typeof PHD_STATES)[number]

export const PHD_ROLES = ['supervisor', 'cosupervisor'] as const
export type PhdRole = (typeof PHD_ROLES)[number]

export const PHD_COMMENT_TARGETS = ['record', 'stage', 'report', 'publication'] as const
export type PhdCommentTargetKind = (typeof PHD_COMMENT_TARGETS)[number]

export const PHD_STAGE_STATUSES = ['todo', 'in_progress', 'done'] as const
export type PhdStageStatus = (typeof PHD_STAGE_STATUSES)[number]

export const MAX_PHD_COSUPERVISORS = 3
export const MAX_PHD_STAGES = 100
export const PHD_QUERY_MIN = 2
export const MAX_PHD_REPORTS = 20
export const MAX_PHD_REPORT_FILES = 5
export const MAX_PHD_REPORT_TEXT = 10000
export const MAX_PHD_DELIVERABLES = 100

export interface PhdStudentSummary {
  id: string
  display_name: string
  email?: string
  status?: string
  institutional_id?: string | null
}

export interface PhdCosupervisor {
  professor_id: string
  display_name: string
  email?: string
  status?: string
  membership_status?: string
  added_at: string
}

export interface PhdStudentOption {
  id: string
  display_name: string
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name?: string | null
  email: string
  institutional_id: string | null
}

export interface PhdProfessorOption {
  id: string
  display_name: string
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name?: string | null
  email: string
}

export interface PhdRecord {
  id: string
  org_id: string
  supervisor_id: string
  supervisor_name: string
  role?: PhdRole
  student: PhdStudentSummary
  title: string
  abstract_md: string
  laboratory: string
  specialty: string
  enrollment_year: number
  state: PhdState
  started_on: string | null
  defended_on: string | null
  read_only: boolean
  created_at: string
  updated_at: string
  cosupervisors: PhdCosupervisor[]
}

export interface PhdComment {
  id: string
  phd_id: string
  author_id: string
  author_name: string
  author_kind: string
  target_kind: PhdCommentTargetKind
  target_id: string | null
  body_md: string
  created_at: string
}

export interface PhdFilters {
  state?: PhdState
}

export interface PhdCreateInput {
  org_id?: string
  student_id: string
  title: string
  abstract_md?: string
  laboratory?: string
  specialty?: string
  enrollment_year: number
  started_on?: string | null
  defended_on?: string | null
}

export interface PhdPatchInput {
  title?: string
  abstract_md?: string
  laboratory?: string
  specialty?: string
  enrollment_year?: number
  state?: PhdState
  started_on?: string | null
  defended_on?: string | null
}

export type PhdField =
  | 'student_id'
  | 'title'
  | 'abstract_md'
  | 'laboratory'
  | 'specialty'
  | 'enrollment_year'
  | 'state'
  | 'dates'

export interface PhdCommentInput {
  body_md: string
  target_kind?: PhdCommentTargetKind
  target_id?: string | null
}

export interface PhdStage {
  id: string
  phd_id: string
  title: string
  description_md: string
  status: PhdStageStatus
  due_on: string | null
  position: number
  completed_at: string | null
  created_by: string
  created_at: string
  updated_at: string
}

export interface PhdStageCreateInput {
  title: string
  description_md?: string
  due_on?: string | null
}

export interface PhdStagePatchInput {
  title?: string
  description_md?: string
  due_on?: string | null
  status?: PhdStageStatus
}

export type PhdStageField = 'title' | 'description_md' | 'due_on' | 'status'

// Under the org: switching org drops these (switchOrg keeps only 'me' queries).
export const phdKeys = {
  all: ['phd'] as const,
  list: (filters: PhdFilters = {}) => ['phd', 'list', filters.state ?? ''] as const,
  detail: (id: string) => ['phd', 'detail', id] as const,
  stages: (id: string) => ['phd', 'stages', id] as const,
  comments: (id: string) => ['phd', 'comments', id] as const,
  reports: (id: string) => ['phd', 'reports', id] as const,
  deliverables: (id: string) => ['phd', 'deliverables', id] as const,
  timeline: (id: string) => ['phd', 'timeline', id] as const,
  students: (q: string) => ['phd', 'students', q] as const,
  professors: (q: string) => ['phd', 'professors', q] as const,
}

export const myPhdKeys = {
  all: ['me', 'phd'] as const,
  list: ['me', 'phd', 'list'] as const,
  detail: (id: string) => ['me', 'phd', 'detail', id] as const,
  stages: (id: string) => ['me', 'phd', 'stages', id] as const,
  comments: (id: string) => ['me', 'phd', 'comments', id] as const,
  reports: (id: string) => ['me', 'phd', 'reports', id] as const,
  deliverables: (id: string) => ['me', 'phd', 'deliverables', id] as const,
  timeline: (id: string) => ['me', 'phd', 'timeline', id] as const,
}

/** After the viewer's own write; not awaited, so the write does not wait for the timeline. */
function staleTimeline(qc: QueryClient, side: 'student' | 'supervisor', id: string): void {
  void qc.invalidateQueries({ queryKey: side === 'student' ? myPhdKeys.timeline(id) : phdKeys.timeline(id) })
}

function buildListQuery(filters: PhdFilters, cursor: string): string {
  const qs = new URLSearchParams()
  if (filters.state) qs.set('state', filters.state)
  if (cursor) qs.set('cursor', cursor)
  const s = qs.toString()
  return s ? `/app/phd?${s}` : '/app/phd'
}

export const phdRecordsQuery = (filters: PhdFilters = {}) =>
  infiniteQueryOptions({
    queryKey: phdKeys.list(filters),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ phds: PhdRecord[]; next: string }>(buildListQuery(filters, pageParam), { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const phdRecordQuery = (id: string) =>
  queryOptions({
    queryKey: phdKeys.detail(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ phd: PhdRecord }>(`/app/phd/${encodeURIComponent(id)}`, { signal })).phd,
  })

export const phdCommentsQuery = (id: string) =>
  infiniteQueryOptions({
    queryKey: phdKeys.comments(id),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ comments: PhdComment[]; next: string }>(
        `/app/phd/${encodeURIComponent(id)}/comments${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`,
        { signal },
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const searchPhdStudentsQuery = (q: string) => {
  const trimmed = q.trim()
  return queryOptions({
    queryKey: phdKeys.students(trimmed),
    queryFn: async ({ signal }) => {
      const path = trimmed ? `/app/phd/students?q=${encodeURIComponent(trimmed)}` : '/app/phd/students'
      return (await api.get<{ students: PhdStudentOption[] }>(path, { signal })).students
    },
  })
}

export const searchPhdProfessorsQuery = (q: string) => {
  const trimmed = q.trim()
  return queryOptions({
    queryKey: phdKeys.professors(trimmed),
    queryFn: async ({ signal }) => {
      const path = trimmed ? `/app/phd/professors?q=${encodeURIComponent(trimmed)}` : '/app/phd/professors'
      return (await api.get<{ professors: PhdProfessorOption[] }>(path, { signal })).professors
    },
  })
}

export const myPhdRecordsQuery = infiniteQueryOptions({
  queryKey: myPhdKeys.list,
  queryFn: ({ pageParam, signal }) =>
    api.get<{ phds: PhdRecord[]; next: string }>(
      `/app/me/phd${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`,
      { signal },
    ),
  initialPageParam: '',
  getNextPageParam: (last) => last.next || undefined,
})

export const myPhdRecordQuery = (id: string) =>
  queryOptions({
    queryKey: myPhdKeys.detail(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ phd: PhdRecord }>(`/app/me/phd/${encodeURIComponent(id)}`, { signal })).phd,
  })

export const myPhdCommentsQuery = (id: string) =>
  infiniteQueryOptions({
    queryKey: myPhdKeys.comments(id),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ comments: PhdComment[]; next: string }>(
        `/app/me/phd/${encodeURIComponent(id)}/comments${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`,
        { signal },
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

async function saved(qc: QueryClient, phd: PhdRecord): Promise<PhdRecord> {
  qc.setQueryData(phdKeys.detail(phd.id), phd)
  await qc.invalidateQueries({ queryKey: ['phd', 'list'] })
  return phd
}

export const createPhdRecord = async (qc: QueryClient, input: PhdCreateInput): Promise<PhdRecord> =>
  saved(qc, (await api.post<{ phd: PhdRecord }>('/app/phd', input)).phd)

export async function updatePhdRecord(qc: QueryClient, id: string, input: PhdPatchInput): Promise<PhdRecord> {
  const { phd } = await request<{ phd: PhdRecord }>('PATCH', `/app/phd/${encodeURIComponent(id)}`, { body: input })
  staleTimeline(qc, 'supervisor', id)
  return saved(qc, phd)
}

export async function deletePhdRecord(qc: QueryClient, id: string): Promise<void> {
  await api.delete(`/app/phd/${encodeURIComponent(id)}`)
  qc.removeQueries({ queryKey: phdKeys.detail(id) })
  await qc.invalidateQueries({ queryKey: ['phd', 'list'] })
}

export const addPhdCosupervisor = async (qc: QueryClient, id: string, professorId: string): Promise<PhdRecord> =>
  saved(
    qc,
    (await api.post<{ phd: PhdRecord }>(`/app/phd/${encodeURIComponent(id)}/cosupervisors`, { professor_id: professorId }))
      .phd,
  )

export async function removePhdCosupervisor(qc: QueryClient, id: string, professorId: string): Promise<void> {
  await api.delete(`/app/phd/${encodeURIComponent(id)}/cosupervisors/${encodeURIComponent(professorId)}`)
  await Promise.all([
    qc.invalidateQueries({ queryKey: phdKeys.detail(id) }),
    qc.invalidateQueries({ queryKey: ['phd', 'list'] }),
  ])
}

export async function postPhdComment(qc: QueryClient, id: string, input: PhdCommentInput): Promise<PhdComment> {
  const { comment } = await api.post<{ comment: PhdComment }>(`/app/phd/${encodeURIComponent(id)}/comments`, input)
  await qc.invalidateQueries({ queryKey: phdKeys.comments(id) })
  staleTimeline(qc, 'supervisor', id)
  return comment
}

export async function postMyPhdComment(qc: QueryClient, id: string, input: PhdCommentInput): Promise<PhdComment> {
  const { comment } = await api.post<{ comment: PhdComment }>(`/app/me/phd/${encodeURIComponent(id)}/comments`, input)
  await qc.invalidateQueries({ queryKey: myPhdKeys.comments(id) })
  staleTimeline(qc, 'student', id)
  return comment
}

const FIELD_ERRORS: Record<string, { field: PhdField; key: MessageKey }> = {
  invalid_account: { field: 'student_id', key: 'phd.error.student' },
  invalid_title: { field: 'title', key: 'phd.error.title' },
  invalid_abstract: { field: 'abstract_md', key: 'phd.error.abstract' },
  invalid_laboratory: { field: 'laboratory', key: 'phd.error.laboratory' },
  invalid_specialty: { field: 'specialty', key: 'phd.error.specialty' },
  invalid_enrollment_year: { field: 'enrollment_year', key: 'phd.error.enrollmentYear' },
  invalid_state: { field: 'state', key: 'phd.error.state' },
  invalid_dates: { field: 'dates', key: 'phd.error.dates' },
}

const GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  phd_archived: 'phd.error.archived',
  org_archived: 'phd.error.orgArchived',
  supervisor_inactive: 'phd.error.supervisorInactive',
  student_not_active: 'phd.error.studentNotActive',
  professor_not_active: 'phd.error.professorNotActive',
  too_many_cosupervisors: 'phd.error.tooManyCosupervisors',
  already_linked: 'phd.error.alreadyLinked',
  cannot_cosupervise_self: 'phd.error.cannotCosuperviseSelf',
  invalid_query: 'phd.error.invalidQuery',
}

export function phdError(err: unknown): { field: PhdField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, GENERAL_ERRORS) }
}

const COMMENT_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_body: 'phd.comments.error.body',
  invalid_target_kind: 'phd.comments.error.target',
  invalid_target_id: 'phd.comments.error.target',
  phd_archived: 'phd.error.archived',
  org_archived: 'phd.error.orgArchived',
  supervisor_inactive: 'phd.error.supervisorInactive',
}

export function phdCommentError(err: unknown): { key: MessageKey } {
  return { key: errorMessageKey(err, COMMENT_ERRORS) }
}

export const phdStagesQuery = (id: string) =>
  queryOptions({
    queryKey: phdKeys.stages(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ stages: PhdStage[] }>(`/app/phd/${encodeURIComponent(id)}/stages`, { signal })).stages,
  })

export const myPhdStagesQuery = (id: string) =>
  queryOptions({
    queryKey: myPhdKeys.stages(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ stages: PhdStage[] }>(`/app/me/phd/${encodeURIComponent(id)}/stages`, { signal })).stages,
  })

export async function createPhdStage(qc: QueryClient, phdId: string, input: PhdStageCreateInput): Promise<PhdStage> {
  const { stage } = await api.post<{ stage: PhdStage }>(`/app/phd/${encodeURIComponent(phdId)}/stages`, input)
  await qc.invalidateQueries({ queryKey: phdKeys.stages(phdId) })
  staleTimeline(qc, 'supervisor', phdId)
  return stage
}

export async function updatePhdStage(
  qc: QueryClient,
  phdId: string,
  stageId: string,
  input: PhdStagePatchInput,
): Promise<PhdStage> {
  const { stage } = await request<{ stage: PhdStage }>(
    'PATCH',
    `/app/phd/${encodeURIComponent(phdId)}/stages/${encodeURIComponent(stageId)}`,
    { body: input },
  )
  await qc.invalidateQueries({ queryKey: phdKeys.stages(phdId) })
  staleTimeline(qc, 'supervisor', phdId)
  return stage
}

export async function reorderPhdStages(qc: QueryClient, phdId: string, ids: string[]): Promise<PhdStage[]> {
  const { stages } = await request<{ stages: PhdStage[] }>(
    'PUT',
    `/app/phd/${encodeURIComponent(phdId)}/stages/reorder`,
    { body: { ids } },
  )
  qc.setQueryData(phdKeys.stages(phdId), stages)
  return stages
}

export async function deletePhdStage(qc: QueryClient, phdId: string, stageId: string): Promise<void> {
  await api.delete(`/app/phd/${encodeURIComponent(phdId)}/stages/${encodeURIComponent(stageId)}`)
  await qc.invalidateQueries({ queryKey: phdKeys.stages(phdId) })
  staleTimeline(qc, 'supervisor', phdId)
}

const STAGE_FIELD_ERRORS: Record<string, { field: PhdStageField; key: MessageKey }> = {
  invalid_title: { field: 'title', key: 'phd.stages.error.title' },
  invalid_description: { field: 'description_md', key: 'phd.stages.error.description' },
  invalid_due_on: { field: 'due_on', key: 'phd.stages.error.dueOn' },
  invalid_status: { field: 'status', key: 'phd.stages.error.status' },
}

const STAGE_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_order: 'phd.stages.error.order',
  stage_limit: 'phd.stages.error.limit',
  phd_archived: 'phd.error.archived',
  org_archived: 'phd.error.orgArchived',
  supervisor_inactive: 'phd.error.supervisorInactive',
}

export function phdStageError(err: unknown): { field: PhdStageField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = STAGE_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, STAGE_GENERAL_ERRORS) }
}

/** Past its due day in the org zone and not done; never while the zone is unknown. */
export function isPhdStageOverdue(stage: PhdStage, timeZone: string | null): boolean {
  if (!timeZone || stage.status === 'done' || !stage.due_on) return false
  return stage.due_on < zonedDay(Date.now(), timeZone)
}

// Yearly progress reports (M13-T03b; docs/specs/phd.md).
export type PhdReportState = 'submitted' | 'reviewed'

export interface PhdReportFile {
  id: string
  name: string
  mime: string
  size: number
}

export interface PhdReport {
  id: string
  phd_id: string
  year_label: string
  summary_md: string
  state: PhdReportState
  reviewer_note_md: string
  reviewed_at: string | null
  reviewed_by: string | null
  reviewer_name: string
  files: PhdReportFile[]
  created_at: string
  updated_at: string
}

export interface PhdReportCreateInput {
  year_label: string
  summary_md: string
  file_ids: string[]
}

export interface PhdReportPatchInput {
  summary_md?: string
  file_ids?: string[]
}

export type PhdReportField = 'year_label' | 'summary_md' | 'file_ids' | 'reviewer_note_md'

export const phdReportsQuery = (id: string) =>
  queryOptions({
    queryKey: phdKeys.reports(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ reports: PhdReport[] }>(`/app/phd/${encodeURIComponent(id)}/reports`, { signal })).reports,
  })

export const myPhdReportsQuery = (id: string) =>
  queryOptions({
    queryKey: myPhdKeys.reports(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ reports: PhdReport[] }>(`/app/me/phd/${encodeURIComponent(id)}/reports`, { signal })).reports,
  })

export const uploadPhdReportFile = (file: File, onProgress?: UploadProgress): Promise<FileView> =>
  uploadFile({ purpose: 'phd_report', file }, undefined, onProgress)

export const phdReportFileUrl = (phdId: string, fileId: string): string =>
  `/app/phd/${encodeURIComponent(phdId)}/reports/files/${encodeURIComponent(fileId)}/download`

export const myPhdReportFileUrl = (phdId: string, fileId: string): string =>
  `/app/me/phd/${encodeURIComponent(phdId)}/reports/files/${encodeURIComponent(fileId)}/download`

export async function submitPhdReport(qc: QueryClient, phdId: string, input: PhdReportCreateInput): Promise<PhdReport> {
  const { report } = await api.post<{ report: PhdReport }>(`/app/me/phd/${encodeURIComponent(phdId)}/reports`, input)
  await qc.invalidateQueries({ queryKey: myPhdKeys.reports(phdId) })
  staleTimeline(qc, 'student', phdId)
  return report
}

export async function updatePhdReport(
  qc: QueryClient,
  phdId: string,
  reportId: string,
  input: PhdReportPatchInput,
): Promise<PhdReport> {
  const { report } = await request<{ report: PhdReport }>(
    'PATCH',
    `/app/me/phd/${encodeURIComponent(phdId)}/reports/${encodeURIComponent(reportId)}`,
    { body: input },
  )
  await qc.invalidateQueries({ queryKey: myPhdKeys.reports(phdId) })
  staleTimeline(qc, 'student', phdId)
  return report
}

export async function reviewPhdReport(qc: QueryClient, phdId: string, reportId: string, note: string): Promise<PhdReport> {
  const { report } = await request<{ report: PhdReport }>(
    'PUT',
    `/app/phd/${encodeURIComponent(phdId)}/reports/${encodeURIComponent(reportId)}/review`,
    { body: { reviewer_note_md: note } },
  )
  await qc.invalidateQueries({ queryKey: phdKeys.reports(phdId) })
  staleTimeline(qc, 'supervisor', phdId)
  return report
}

const REPORT_FIELD_ERRORS: Record<string, { field: PhdReportField; key: MessageKey }> = {
  invalid_year_label: { field: 'year_label', key: 'phd.reports.error.yearLabel' },
  report_exists: { field: 'year_label', key: 'phd.reports.error.exists' },
  invalid_summary: { field: 'summary_md', key: 'phd.reports.error.summary' },
  invalid_files: { field: 'file_ids', key: 'phd.reports.error.files' },
  invalid_file_id: { field: 'file_ids', key: 'phd.reports.error.fileId' },
  invalid_note: { field: 'reviewer_note_md', key: 'phd.reports.error.note' },
}

const REPORT_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  report_limit: 'phd.reports.error.limit',
  report_reviewed: 'phd.reports.error.reviewed',
  phd_archived: 'phd.error.archived',
  org_archived: 'phd.error.orgArchived',
  supervisor_inactive: 'phd.error.supervisorInactive',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  file_too_large: 'files.error.file_too_large',
  files_not_configured: 'files.error.files_not_configured',
  invalid_name: 'files.error.invalid_name',
  invalid_size: 'files.error.invalid_size',
  type_not_allowed: 'files.error.type_not_allowed',
  upload_refused: 'files.error.upload_refused',
}

export function phdReportError(err: unknown): { field: PhdReportField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = REPORT_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, REPORT_GENERAL_ERRORS) }
}

// Publications and conferences (M13-T04b; docs/specs/phd.md).
export const PHD_DELIVERABLE_KINDS = ['journal', 'conference', 'book_chapter', 'patent'] as const
export type PhdDeliverableKind = (typeof PHD_DELIVERABLE_KINDS)[number]

export const PHD_DELIVERABLE_STATUSES = ['draft', 'submitted', 'accepted', 'published'] as const
export type PhdDeliverableStatus = (typeof PHD_DELIVERABLE_STATUSES)[number]

/** The party that added an entry, and the only one that may delete it. */
export type PhdParty = 'supervisor' | 'student'

export interface PhdDeliverable {
  id: string
  phd_id: string
  kind: PhdDeliverableKind
  title: string
  venue: string
  year: number | null
  status: PhdDeliverableStatus
  doi_or_url: string
  authors_text: string
  notes_md: string
  created_by_role: PhdParty
  created_at: string
  updated_at: string
}

export type PhdDeliverableInput = Pick<
  PhdDeliverable,
  'kind' | 'title' | 'venue' | 'year' | 'status' | 'doi_or_url' | 'authors_text' | 'notes_md'
>

export type PhdDeliverableField = keyof PhdDeliverableInput

/**
 * The only hrefs an entry may produce: doi.org for a stored DOI, or the stored
 * value when it is an http(s) URL. Anything else is shown as plain text.
 */
export function phdDeliverableHref(value: string): string | null {
  if (/^10\.\d{4,9}\/\S+$/.test(value)) return `https://doi.org/${encodeURI(value).replace(/#/g, '%23').replace(/\?/g, '%3F')}`
  return /^https?:\/\//i.test(value) ? value : null
}

const deliverablesPath = (side: PhdParty, phdId: string): string =>
  `/app${side === 'student' ? '/me' : ''}/phd/${encodeURIComponent(phdId)}/deliverables`

const deliverablesKey = (side: PhdParty, phdId: string) =>
  side === 'student' ? myPhdKeys.deliverables(phdId) : phdKeys.deliverables(phdId)

export const phdDeliverablesQuery = (side: PhdParty, phdId: string) =>
  queryOptions({
    queryKey: deliverablesKey(side, phdId),
    queryFn: async ({ signal }) =>
      (await api.get<{ deliverables: PhdDeliverable[] }>(deliverablesPath(side, phdId), { signal })).deliverables,
  })

export async function createPhdDeliverable(
  qc: QueryClient,
  side: PhdParty,
  phdId: string,
  input: PhdDeliverableInput,
): Promise<void> {
  await api.post(deliverablesPath(side, phdId), input)
  await qc.invalidateQueries({ queryKey: deliverablesKey(side, phdId) })
  staleTimeline(qc, side, phdId)
}

export async function updatePhdDeliverable(
  qc: QueryClient,
  side: PhdParty,
  phdId: string,
  id: string,
  input: Partial<PhdDeliverableInput>,
): Promise<void> {
  await request('PATCH', `${deliverablesPath(side, phdId)}/${encodeURIComponent(id)}`, { body: input })
  await qc.invalidateQueries({ queryKey: deliverablesKey(side, phdId) })
  staleTimeline(qc, side, phdId)
}

export async function deletePhdDeliverable(qc: QueryClient, side: PhdParty, phdId: string, id: string): Promise<void> {
  await api.delete(`${deliverablesPath(side, phdId)}/${encodeURIComponent(id)}`)
  await qc.invalidateQueries({ queryKey: deliverablesKey(side, phdId) })
  staleTimeline(qc, side, phdId)
}

const DELIVERABLE_FIELD_ERRORS: Record<string, { field: PhdDeliverableField; key: MessageKey }> = {
  invalid_kind: { field: 'kind', key: 'phd.deliverables.error.kind' },
  invalid_title: { field: 'title', key: 'phd.deliverables.error.title' },
  invalid_venue: { field: 'venue', key: 'phd.deliverables.error.venue' },
  invalid_year: { field: 'year', key: 'phd.deliverables.error.year' },
  invalid_status: { field: 'status', key: 'phd.deliverables.error.status' },
  invalid_doi_or_url: { field: 'doi_or_url', key: 'phd.deliverables.error.link' },
  invalid_authors: { field: 'authors_text', key: 'phd.deliverables.error.authors' },
  invalid_notes: { field: 'notes_md', key: 'phd.deliverables.error.notes' },
}

const DELIVERABLE_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  not_author: 'phd.deliverables.error.notAuthor',
  deliverable_limit: 'phd.deliverables.error.limit',
  phd_archived: 'phd.error.archived',
  org_archived: 'phd.error.orgArchived',
  supervisor_inactive: 'phd.error.supervisorInactive',
}

export function phdDeliverableError(err: unknown): { field: PhdDeliverableField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = DELIVERABLE_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, DELIVERABLE_GENERAL_ERRORS) }
}
