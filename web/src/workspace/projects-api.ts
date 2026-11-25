// Projects & internships (M12-T01b; backend: internal/projects,
// docs/specs/projects.md). Professor CRUD + student links, and student reads.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError, request } from '../api/client'
import { uploadFile, type FileView, type UploadProgress } from '../api/files'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export const PROJECT_KINDS = ['pfe', 'internship', 'project'] as const
export type ProjectKind = (typeof PROJECT_KINDS)[number]

export const PROJECT_STATES = ['active', 'completed', 'archived'] as const
export type ProjectState = (typeof PROJECT_STATES)[number]

export const MAX_PROJECT_STUDENTS = 6
export const PROJECT_STUDENT_QUERY_MIN = 2
export const MAX_PROJECT_MILESTONES = 100
export const MAX_PROJECT_MEETINGS = 200
export const MAX_PROJECT_REPORTS = 50
export const MAX_PROJECT_REPORT_FILES = 5
export const MAX_PROJECT_REPORT_NOTE = 10000
export const MAX_REPORT_FEEDBACK = 50
export const MAX_REPORT_FEEDBACK_COMMENT = 10000

export const FEEDBACK_STATUSES = ['approved', 'needs_revision', 'commented'] as const
export type ReportFeedbackStatus = (typeof FEEDBACK_STATUSES)[number]

export const REPORT_FEEDBACK_TONES: Record<ReportFeedbackStatus, 'success' | 'warning' | 'neutral'> = {
  approved: 'success',
  needs_revision: 'warning',
  commented: 'neutral',
}

export const MILESTONE_STATUSES = ['todo', 'in_progress', 'done'] as const
export type MilestoneStatus = (typeof MILESTONE_STATUSES)[number]

export const MEETING_STATES = ['scheduled', 'held', 'cancelled'] as const
export type MeetingState = (typeof MEETING_STATES)[number]

export interface ProjectMeeting {
  id: string
  org_id: string
  project_id: string
  title: string
  scheduled_at: string
  location: string
  agenda_md: string
  minutes_md: string
  state: MeetingState
  created_by: string
  created_at: string
  updated_at: string
}

export interface MeetingCreateInput {
  title: string
  scheduled_at: string
  location?: string
  agenda_md?: string
}

export interface MeetingPatchInput {
  title?: string
  scheduled_at?: string
  location?: string
  agenda_md?: string
  minutes_md?: string
  state?: MeetingState
}

export type MeetingField = 'title' | 'scheduled_at' | 'location' | 'agenda_md' | 'minutes_md' | 'state'

export interface ProjectMilestone {
  id: string
  org_id: string
  project_id: string
  title: string
  description_md: string
  due_at: string | null
  position: number
  status: MilestoneStatus
  completed_at: string | null
  created_by: string
  created_at: string
  updated_at: string
}

export interface MilestoneCreateInput {
  title: string
  description_md?: string
  due_at?: string | null
}

export interface MilestonePatchInput {
  title?: string
  description_md?: string
  due_at?: string | null
  status?: MilestoneStatus
}

export type MilestoneField = 'title' | 'description_md' | 'due_at' | 'status'

export interface LinkedStudent {
  account_id: string
  display_name: string
  email?: string
  status?: string
  institutional_id?: string | null
  linked_at: string
}

export interface StudentOption {
  id: string
  display_name: string
  email: string
  institutional_id: string | null
}

export interface Project {
  id: string
  org_id: string
  supervisor_id: string
  supervisor_name: string
  semester_id: string | null
  semester_label: string | null
  title: string
  kind: ProjectKind
  state: ProjectState
  description_md: string
  company_name: string
  external_supervisor: string
  starts_on: string | null
  ends_on: string | null
  read_only: boolean
  archived_at: string | null
  created_at: string
  updated_at: string
  students: LinkedStudent[]
}

export interface ProjectFilters {
  state?: ProjectState
  kind?: ProjectKind
}

export interface ProjectCreateInput {
  org_id?: string
  title: string
  kind: ProjectKind
  description_md?: string
  company_name?: string
  external_supervisor?: string
  semester_id?: string | null
  starts_on?: string | null
  ends_on?: string | null
  student_ids?: string[]
}

export interface ProjectPatchInput {
  title?: string
  kind?: ProjectKind
  state?: ProjectState
  description_md?: string
  company_name?: string
  external_supervisor?: string
  semester_id?: string | null
  starts_on?: string | null
  ends_on?: string | null
}

export type ProjectField = 'title' | 'kind' | 'state' | 'description_md' | 'company_name' | 'external_supervisor' | 'semester_id' | 'dates'

// Under the org: switching org drops these (switchOrg keeps only 'me' queries).
export const projectKeys = {
  all: ['projects'] as const,
  list: (filters: ProjectFilters = {}) => ['projects', 'list', filters.state ?? '', filters.kind ?? ''] as const,
  detail: (id: string) => ['projects', 'detail', id] as const,
  milestones: (id: string) => ['projects', 'milestones', id] as const,
  meetings: (id: string) => ['projects', 'meetings', id] as const,
  reports: (id: string) => ['projects', 'reports', id] as const,
  students: (q: string) => ['projects', 'students', q] as const,
}

export const myProjectKeys = {
  all: ['me', 'projects'] as const,
  list: ['me', 'projects', 'list'] as const,
  detail: (id: string) => ['me', 'projects', 'detail', id] as const,
  milestones: (id: string) => ['me', 'projects', 'milestones', id] as const,
  meetings: (id: string) => ['me', 'projects', 'meetings', id] as const,
  reports: (id: string) => ['me', 'projects', 'reports', id] as const,
}

function buildListQuery(filters: ProjectFilters, cursor: string): string {
  const qs = new URLSearchParams()
  if (filters.state) qs.set('state', filters.state)
  if (filters.kind) qs.set('kind', filters.kind)
  if (cursor) qs.set('cursor', cursor)
  const s = qs.toString()
  return s ? `/app/projects?${s}` : '/app/projects'
}

export const projectsQuery = (filters: ProjectFilters = {}) =>
  infiniteQueryOptions({
    queryKey: projectKeys.list(filters),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ projects: Project[]; next: string }>(buildListQuery(filters, pageParam), { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const projectQuery = (id: string) =>
  queryOptions({
    queryKey: projectKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ project: Project }>(`/app/projects/${encodeURIComponent(id)}`, { signal })).project,
  })

export const searchProjectStudentsQuery = (q: string) => {
  const trimmed = q.trim()
  return queryOptions({
    queryKey: projectKeys.students(trimmed),
    queryFn: async ({ signal }) => {
      const path = trimmed ? `/app/projects/students?q=${encodeURIComponent(trimmed)}` : '/app/projects/students'
      return (await api.get<{ students: StudentOption[] }>(path, { signal })).students
    },
  })
}

export const myProjectsQuery = infiniteQueryOptions({
  queryKey: myProjectKeys.list,
  queryFn: ({ pageParam, signal }) =>
    api.get<{ projects: Project[]; next: string }>(`/app/me/projects${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`, { signal }),
  initialPageParam: '',
  getNextPageParam: (last) => last.next || undefined,
})

export const myProjectQuery = (id: string) =>
  queryOptions({
    queryKey: myProjectKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ project: Project }>(`/app/me/projects/${encodeURIComponent(id)}`, { signal })).project,
  })

async function saved(qc: QueryClient, project: Project): Promise<Project> {
  qc.setQueryData(projectKeys.detail(project.id), project)
  await qc.invalidateQueries({ queryKey: ['projects', 'list'] })
  return project
}

export const createProject = async (qc: QueryClient, input: ProjectCreateInput): Promise<Project> =>
  saved(qc, (await api.post<{ project: Project }>('/app/projects', input)).project)

export const updateProject = async (qc: QueryClient, id: string, input: ProjectPatchInput): Promise<Project> =>
  saved(qc, (await request<{ project: Project }>('PATCH', `/app/projects/${encodeURIComponent(id)}`, { body: input })).project)

export async function deleteProject(qc: QueryClient, id: string): Promise<void> {
  await api.delete(`/app/projects/${encodeURIComponent(id)}`)
  qc.removeQueries({ queryKey: projectKeys.detail(id) })
  await qc.invalidateQueries({ queryKey: ['projects', 'list'] })
}

export const linkProjectStudent = async (qc: QueryClient, id: string, accountId: string): Promise<Project> =>
  saved(qc, (await api.post<{ project: Project }>(`/app/projects/${encodeURIComponent(id)}/students`, { account_id: accountId })).project)

export async function unlinkProjectStudent(qc: QueryClient, id: string, studentId: string): Promise<void> {
  await api.delete(`/app/projects/${encodeURIComponent(id)}/students/${encodeURIComponent(studentId)}`)
  await Promise.all([
    qc.invalidateQueries({ queryKey: projectKeys.detail(id) }),
    qc.invalidateQueries({ queryKey: ['projects', 'list'] }),
  ])
}

const FIELD_ERRORS: Record<string, { field: ProjectField; key: MessageKey }> = {
  invalid_title: { field: 'title', key: 'projects.error.title' },
  invalid_kind: { field: 'kind', key: 'projects.error.kind' },
  invalid_state: { field: 'state', key: 'projects.error.state' },
  invalid_description: { field: 'description_md', key: 'projects.error.description' },
  invalid_company_name: { field: 'company_name', key: 'projects.error.companyName' },
  invalid_external_supervisor: { field: 'external_supervisor', key: 'projects.error.externalSupervisor' },
  invalid_dates: { field: 'dates', key: 'projects.error.dates' },
  invalid_semester: { field: 'semester_id', key: 'projects.error.semester' },
}

const GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  project_archived: 'projects.error.archived',
  org_archived: 'projects.error.orgArchived',
  too_many_students: 'projects.error.tooManyStudents',
  already_linked: 'projects.error.alreadyLinked',
  student_not_active: 'projects.error.studentNotActive',
  invalid_account: 'projects.error.invalidAccount',
  invalid_query: 'projects.error.invalidQuery',
}

export function projectError(err: unknown): { field: ProjectField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, GENERAL_ERRORS) }
}

export const projectMilestonesQuery = (id: string) =>
  queryOptions({
    queryKey: projectKeys.milestones(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ milestones: ProjectMilestone[] }>(`/app/projects/${encodeURIComponent(id)}/milestones`, { signal })).milestones,
  })

export const myProjectMilestonesQuery = (id: string) =>
  queryOptions({
    queryKey: myProjectKeys.milestones(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ milestones: ProjectMilestone[] }>(`/app/me/projects/${encodeURIComponent(id)}/milestones`, { signal })).milestones,
  })

export async function createProjectMilestone(qc: QueryClient, projectId: string, input: MilestoneCreateInput): Promise<ProjectMilestone> {
  const { milestone } = await api.post<{ milestone: ProjectMilestone }>(`/app/projects/${encodeURIComponent(projectId)}/milestones`, input)
  await qc.invalidateQueries({ queryKey: projectKeys.milestones(projectId) })
  return milestone
}

export async function updateProjectMilestone(
  qc: QueryClient,
  projectId: string,
  milestoneId: string,
  input: MilestonePatchInput,
): Promise<ProjectMilestone> {
  const { milestone } = await request<{ milestone: ProjectMilestone }>(
    'PATCH',
    `/app/projects/${encodeURIComponent(projectId)}/milestones/${encodeURIComponent(milestoneId)}`,
    { body: input },
  )
  await qc.invalidateQueries({ queryKey: projectKeys.milestones(projectId) })
  return milestone
}

export async function reorderProjectMilestones(qc: QueryClient, projectId: string, ids: string[]): Promise<ProjectMilestone[]> {
  const { milestones } = await request<{ milestones: ProjectMilestone[] }>(
    'PUT',
    `/app/projects/${encodeURIComponent(projectId)}/milestones/reorder`,
    { body: { ids } },
  )
  qc.setQueryData(projectKeys.milestones(projectId), milestones)
  return milestones
}

export async function deleteProjectMilestone(qc: QueryClient, projectId: string, milestoneId: string): Promise<void> {
  await api.delete(`/app/projects/${encodeURIComponent(projectId)}/milestones/${encodeURIComponent(milestoneId)}`)
  await qc.invalidateQueries({ queryKey: projectKeys.milestones(projectId) })
}

export async function updateMyProjectMilestoneStatus(
  qc: QueryClient,
  projectId: string,
  milestoneId: string,
  status: MilestoneStatus,
): Promise<ProjectMilestone> {
  const { milestone } = await request<{ milestone: ProjectMilestone }>(
    'PATCH',
    `/app/me/projects/${encodeURIComponent(projectId)}/milestones/${encodeURIComponent(milestoneId)}`,
    { body: { status } },
  )
  qc.setQueryData<ProjectMilestone[]>(myProjectKeys.milestones(projectId), (prev) =>
    prev ? prev.map((m) => (m.id === milestone.id ? milestone : m)) : prev,
  )
  await qc.invalidateQueries({ queryKey: myProjectKeys.milestones(projectId) })
  return milestone
}

const MILESTONE_FIELD_ERRORS: Record<string, { field: MilestoneField; key: MessageKey }> = {
  invalid_title: { field: 'title', key: 'projects.milestones.error.title' },
  invalid_description: { field: 'description_md', key: 'projects.milestones.error.description' },
  invalid_due_at: { field: 'due_at', key: 'projects.milestones.error.dueAt' },
  invalid_status: { field: 'status', key: 'projects.milestones.error.status' },
}

const MILESTONE_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_order: 'projects.milestones.error.order',
  milestone_limit: 'projects.milestones.error.limit',
  project_archived: 'projects.error.archived',
  org_archived: 'projects.error.orgArchived',
  supervisor_inactive: 'projects.milestones.error.supervisorInactive',
}

export function milestoneError(err: unknown): { field: MilestoneField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = MILESTONE_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, MILESTONE_GENERAL_ERRORS) }
}

export const projectMeetingsQuery = (id: string) =>
  queryOptions({
    queryKey: projectKeys.meetings(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ meetings: ProjectMeeting[] }>(`/app/projects/${encodeURIComponent(id)}/meetings`, { signal })).meetings,
  })

export const myProjectMeetingsQuery = (id: string) =>
  queryOptions({
    queryKey: myProjectKeys.meetings(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ meetings: ProjectMeeting[] }>(`/app/me/projects/${encodeURIComponent(id)}/meetings`, { signal })).meetings,
  })

export async function createProjectMeeting(qc: QueryClient, projectId: string, input: MeetingCreateInput): Promise<ProjectMeeting> {
  const { meeting } = await api.post<{ meeting: ProjectMeeting }>(`/app/projects/${encodeURIComponent(projectId)}/meetings`, input)
  await qc.invalidateQueries({ queryKey: projectKeys.meetings(projectId) })
  return meeting
}

export async function updateProjectMeeting(
  qc: QueryClient,
  projectId: string,
  meetingId: string,
  input: MeetingPatchInput,
): Promise<ProjectMeeting> {
  const { meeting } = await request<{ meeting: ProjectMeeting }>(
    'PATCH',
    `/app/projects/${encodeURIComponent(projectId)}/meetings/${encodeURIComponent(meetingId)}`,
    { body: input },
  )
  await qc.invalidateQueries({ queryKey: projectKeys.meetings(projectId) })
  return meeting
}

export async function deleteProjectMeeting(qc: QueryClient, projectId: string, meetingId: string): Promise<void> {
  await api.delete(`/app/projects/${encodeURIComponent(projectId)}/meetings/${encodeURIComponent(meetingId)}`)
  await qc.invalidateQueries({ queryKey: projectKeys.meetings(projectId) })
}

const MEETING_FIELD_ERRORS: Record<string, { field: MeetingField; key: MessageKey }> = {
  invalid_title: { field: 'title', key: 'projects.meetings.error.title' },
  invalid_scheduled_at: { field: 'scheduled_at', key: 'projects.meetings.error.scheduledAt' },
  invalid_location: { field: 'location', key: 'projects.meetings.error.location' },
  invalid_agenda: { field: 'agenda_md', key: 'projects.meetings.error.agenda' },
  invalid_minutes: { field: 'minutes_md', key: 'projects.meetings.error.minutes' },
  invalid_state: { field: 'state', key: 'projects.meetings.error.state' },
}

const MEETING_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  meeting_limit: 'projects.meetings.error.limit',
  project_archived: 'projects.error.archived',
  org_archived: 'projects.error.orgArchived',
}

export function meetingError(err: unknown): { field: MeetingField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = MEETING_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, MEETING_GENERAL_ERRORS) }
}

export interface ProjectReportFile {
  id: string
  name: string
  mime: string
  size: number
}

export interface ReportFeedback {
  id: string
  status: ReportFeedbackStatus
  comment_md: string
  author_name: string
  created_at: string
}

export interface ProjectReport {
  id: string
  project_id: string
  rev: number
  note_md: string
  submitted_by: string
  submitted_by_name: string
  files: ProjectReportFile[]
  feedback: ReportFeedback[]
  created_at: string
}

export interface ReportFeedbackInput {
  status: ReportFeedbackStatus
  comment_md?: string
}

export type ReportFeedbackField = 'status' | 'comment_md'

export interface ReportSubmitInput {
  note_md?: string
  file_ids: string[]
}

export type ReportField = 'note_md' | 'file_ids'

export const projectReportsQuery = (id: string) =>
  queryOptions({
    queryKey: projectKeys.reports(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ reports: ProjectReport[] }>(`/app/projects/${encodeURIComponent(id)}/reports`, { signal })).reports,
  })

export const myProjectReportsQuery = (id: string) =>
  queryOptions({
    queryKey: myProjectKeys.reports(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ reports: ProjectReport[] }>(`/app/me/projects/${encodeURIComponent(id)}/reports`, { signal })).reports,
  })

export const uploadProjectReportFile = (file: File, signal?: AbortSignal, onProgress?: UploadProgress): Promise<FileView> =>
  uploadFile({ purpose: 'project_report', file }, signal, onProgress)

export async function submitProjectReport(qc: QueryClient, projectId: string, input: ReportSubmitInput): Promise<ProjectReport> {
  const { report } = await api.post<{ report: ProjectReport }>(`/app/me/projects/${encodeURIComponent(projectId)}/reports`, input)
  await qc.invalidateQueries({ queryKey: myProjectKeys.reports(projectId) })
  return report
}

export const projectReportFileUrl = (projectId: string, fileId: string): string =>
  `/app/projects/${encodeURIComponent(projectId)}/reports/files/${encodeURIComponent(fileId)}/download`

export const myProjectReportFileUrl = (projectId: string, fileId: string): string =>
  `/app/me/projects/${encodeURIComponent(projectId)}/reports/files/${encodeURIComponent(fileId)}/download`

const REPORT_FIELD_ERRORS: Record<string, { field: ReportField; key: MessageKey }> = {
  invalid_note: { field: 'note_md', key: 'projects.reports.error.note' },
  invalid_files: { field: 'file_ids', key: 'projects.reports.error.files' },
  invalid_file_id: { field: 'file_ids', key: 'projects.reports.error.fileId' },
}

const REPORT_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  report_limit: 'projects.reports.error.limit',
  project_archived: 'projects.error.archived',
  org_archived: 'projects.error.orgArchived',
  supervisor_inactive: 'projects.milestones.error.supervisorInactive',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  file_too_large: 'files.error.file_too_large',
  files_not_configured: 'files.error.files_not_configured',
  invalid_name: 'files.error.invalid_name',
  invalid_size: 'files.error.invalid_size',
  type_not_allowed: 'files.error.type_not_allowed',
  upload_refused: 'files.error.upload_refused',
}

export function reportError(err: unknown): { field: ReportField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = REPORT_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, REPORT_GENERAL_ERRORS) }
}

export async function postProjectReportFeedback(
  qc: QueryClient,
  projectId: string,
  reportId: string,
  input: ReportFeedbackInput,
): Promise<ReportFeedback> {
  const { feedback } = await api.post<{ feedback: ReportFeedback }>(
    `/app/projects/${encodeURIComponent(projectId)}/reports/${encodeURIComponent(reportId)}/feedback`,
    input,
  )
  await qc.invalidateQueries({ queryKey: projectKeys.reports(projectId) })
  return feedback
}

const REPORT_FEEDBACK_FIELD_ERRORS: Record<string, { field: ReportFeedbackField; key: MessageKey }> = {
  invalid_status: { field: 'status', key: 'projects.reports.feedback.error.status' },
  invalid_comment: { field: 'comment_md', key: 'projects.reports.feedback.error.comment' },
}

const REPORT_FEEDBACK_GENERAL_ERRORS: Partial<Record<string, MessageKey>> = {
  feedback_limit: 'projects.reports.feedback.error.limit',
  project_archived: 'projects.error.archived',
  org_archived: 'projects.error.orgArchived',
}

export function reportFeedbackError(err: unknown): { field: ReportFeedbackField | null; key: MessageKey } {
  if (isApiError(err)) {
    const f = REPORT_FEEDBACK_FIELD_ERRORS[err.code]
    if (f) return f
  }
  return { field: null, key: errorMessageKey(err, REPORT_FEEDBACK_GENERAL_ERRORS) }
}
