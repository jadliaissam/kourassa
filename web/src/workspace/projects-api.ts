// Projects & internships (M12-T01b; backend: internal/projects,
// docs/specs/projects.md). Professor CRUD + student links, and student reads.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError, request } from '../api/client'
import { uploadFile, type FileView, type UploadProgress } from '../api/files'
import { errorMessageKey } from '../api/messages'
import { CHAT_PAGE, onChannelEvent, type ChatMessage } from '../app/chat-api'
import type { MessageKey } from '../i18n/messages'

export const PROJECT_KINDS = ['pfe', 'internship', 'project'] as const
export type ProjectKind = (typeof PROJECT_KINDS)[number]

export const PROJECT_STATES = ['active', 'completed', 'archived'] as const
export type ProjectState = (typeof PROJECT_STATES)[number]

/** The tabs of a project's page, kept in the URL. */
export const PROJECT_TABS = ['overview', 'plan', 'meetings', 'reports', 'discussion', 'details'] as const
export type ProjectTab = (typeof PROJECT_TABS)[number]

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
  /** The name version not shown, or null (NAMES.md decision 9). */
  alt_name?: string | null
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

/** What a project of the professor's list asks of her (PX-T05s; spec "List attention and search"). */
export interface ProfessorAttention {
  overdue_milestones: number
  report_awaiting_feedback: boolean
  past_scheduled_meetings: number
  needs_action: boolean
  next_due_at: string | null
  next_meeting_at: string | null
  unread: number
}

/** What a project of the student's list asks of her (PX-T05s). */
export interface StudentAttention {
  overdue_milestones: number
  revision_requested: boolean
  no_report: boolean
  needs_action: boolean
  next_due_at: string | null
  next_meeting_at: string | null
  unread: number
}

export interface ProjectListItem extends Project {
  attention: ProfessorAttention
}

export interface MyProjectListItem extends Project {
  attention: StudentAttention
}

export interface ProjectFilters {
  state?: ProjectState
  kind?: ProjectKind
  /** Title or linked student's name; 2 to 100 characters after trimming. */
  q?: string
}

/** The professor list's state filter; none in the URL means the active projects. */
export type ProjectListState = ProjectState | 'all'

export const PROJECT_SEARCH_MAX = 100

/** The text as the list searches it: trimmed, and nothing under two characters. */
export function projectSearchTerm(text: string): string | undefined {
  const q = text.trim().slice(0, PROJECT_SEARCH_MAX).trim()
  return [...q].length >= 2 ? q : undefined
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
  list: (filters: ProjectFilters = {}) => ['projects', 'list', filters.state ?? '', filters.kind ?? '', filters.q?.trim() ?? ''] as const,
  detail: (id: string) => ['projects', 'detail', id] as const,
  milestones: (id: string) => ['projects', 'milestones', id] as const,
  meetings: (id: string) => ['projects', 'meetings', id] as const,
  reports: (id: string) => ['projects', 'reports', id] as const,
  chat: (id: string) => ['projects', 'chat', id] as const,
  students: (q: string) => ['projects', 'students', q] as const,
}

export const myProjectKeys = {
  all: ['me', 'projects'] as const,
  list: ['me', 'projects', 'list'] as const,
  detail: (id: string) => ['me', 'projects', 'detail', id] as const,
  milestones: (id: string) => ['me', 'projects', 'milestones', id] as const,
  meetings: (id: string) => ['me', 'projects', 'meetings', id] as const,
  reports: (id: string) => ['me', 'projects', 'reports', id] as const,
  chat: (id: string) => ['me', 'projects', 'chat', id] as const,
}

function buildListQuery(filters: ProjectFilters, cursor: string): string {
  const qs = new URLSearchParams()
  if (filters.state) qs.set('state', filters.state)
  if (filters.kind) qs.set('kind', filters.kind)
  const q = filters.q?.trim()
  if (q) qs.set('q', q)
  if (cursor) qs.set('cursor', cursor)
  const s = qs.toString()
  return s ? `/app/projects?${s}` : '/app/projects'
}

export const projectsQuery = (filters: ProjectFilters = {}) =>
  infiniteQueryOptions({
    queryKey: projectKeys.list(filters),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ projects: ProjectListItem[]; next: string }>(buildListQuery(filters, pageParam), { signal }),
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

/**
 * Meetings as the screens show them: "upcoming" is scheduled and still ahead,
 * soonest first; "past" is everything else (held, cancelled, or a scheduled
 * time that has gone by), latest first. The input is in the API's order
 * (latest first).
 */
export function splitMeetings(meetings: ProjectMeeting[], now: number): { upcoming: ProjectMeeting[]; past: ProjectMeeting[] } {
  const ahead = (m: ProjectMeeting) => m.state === 'scheduled' && Date.parse(m.scheduled_at) > now
  return { upcoming: meetings.filter(ahead).reverse(), past: meetings.filter((m) => !ahead(m)) }
}

export const myProjectsQuery = infiniteQueryOptions({
  queryKey: myProjectKeys.list,
  queryFn: ({ pageParam, signal }) =>
    api.get<{ projects: MyProjectListItem[]; next: string }>(`/app/me/projects${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`, { signal }),
  initialPageParam: '',
  getNextPageParam: (last) => last.next || undefined,
})

export const myProjectQuery = (id: string) =>
  queryOptions({
    queryKey: myProjectKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ project: Project }>(`/app/me/projects/${encodeURIComponent(id)}`, { signal })).project,
  })

// The lists carry attention flags (PX-T05s): what is done on a project makes them stale.
const staleProjectLists = (qc: QueryClient) => qc.invalidateQueries({ queryKey: ['projects', 'list'] })
const staleMyProjectLists = (qc: QueryClient) => qc.invalidateQueries({ queryKey: myProjectKeys.list })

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
  await staleProjectLists(qc)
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
  await staleProjectLists(qc)
  return milestone
}

export async function reorderProjectMilestones(qc: QueryClient, projectId: string, ids: string[]): Promise<ProjectMilestone[]> {
  const { milestones } = await request<{ milestones: ProjectMilestone[] }>(
    'PUT',
    `/app/projects/${encodeURIComponent(projectId)}/milestones/reorder`,
    { body: { ids } },
  )
  qc.setQueryData(projectKeys.milestones(projectId), milestones)
  await staleProjectLists(qc)
  return milestones
}

export async function deleteProjectMilestone(qc: QueryClient, projectId: string, milestoneId: string): Promise<void> {
  await api.delete(`/app/projects/${encodeURIComponent(projectId)}/milestones/${encodeURIComponent(milestoneId)}`)
  await qc.invalidateQueries({ queryKey: projectKeys.milestones(projectId) })
  await staleProjectLists(qc)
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
  await staleMyProjectLists(qc)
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
  await staleProjectLists(qc)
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
  await staleProjectLists(qc)
  return meeting
}

export async function deleteProjectMeeting(qc: QueryClient, projectId: string, meetingId: string): Promise<void> {
  await api.delete(`/app/projects/${encodeURIComponent(projectId)}/meetings/${encodeURIComponent(meetingId)}`)
  await qc.invalidateQueries({ queryKey: projectKeys.meetings(projectId) })
  await staleProjectLists(qc)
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
  await staleMyProjectLists(qc)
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
  await staleProjectLists(qc)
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

// Project messaging (M12-T06b; backend: internal/projects/chat.go, docs/specs/projects.md).

export interface ProjectChatChannel {
  id: string
  kind: 'project'
  project_id: string
  enabled: boolean
  can_send: boolean
  read_only: string
  unread: number
  last_read_id: string | null
}

export interface ProjectChatResponse {
  channel: ProjectChatChannel
  messages: ChatMessage[]
  more: boolean
}

export interface ProjectChatSendInput {
  client_id: string
  body: string
  file_id?: string
}

export const projectChatQuery = (id: string) =>
  queryOptions({
    queryKey: projectKeys.chat(id),
    queryFn: ({ signal }) => api.get<ProjectChatResponse>(`/app/projects/${encodeURIComponent(id)}/chat`, { signal }),
  })

export const myProjectChatQuery = (id: string) =>
  queryOptions({
    queryKey: myProjectKeys.chat(id),
    queryFn: ({ signal }) => api.get<ProjectChatResponse>(`/app/me/projects/${encodeURIComponent(id)}/chat`, { signal }),
  })

const projectChatKey = (role: 'professor' | 'student', projectId: string) =>
  role === 'professor' ? projectKeys.chat(projectId) : myProjectKeys.chat(projectId)

const projectChatPath = (role: 'professor' | 'student', projectId: string) =>
  role === 'professor' ? `/app/projects/${encodeURIComponent(projectId)}/chat` : `/app/me/projects/${encodeURIComponent(projectId)}/chat`

function mergeProjectMessages(existing: ChatMessage[], incoming: ChatMessage[], prepend: boolean): ChatMessage[] {
  const byId = new Map<string, ChatMessage>()
  const ordered = prepend ? [...incoming, ...existing] : [...existing, ...incoming]
  for (const m of ordered) byId.set(m.id, m)
  return [...byId.values()]
}

export async function loadOlderProjectChat(qc: QueryClient, projectId: string, role: 'professor' | 'student'): Promise<void> {
  const key = projectChatKey(role, projectId)
  const cur = qc.getQueryData<ProjectChatResponse>(key)
  const oldest = cur?.messages[0]?.id
  if (!cur || !cur.more || !oldest) return
  const qs = new URLSearchParams({ before: oldest, limit: String(CHAT_PAGE) })
  const page = await api.get<ProjectChatResponse>(`${projectChatPath(role, projectId)}?${qs.toString()}`)
  qc.setQueryData<ProjectChatResponse>(key, (old) =>
    old
      ? {
          ...old,
          channel: page.channel,
          messages: mergeProjectMessages(old.messages, page.messages, true),
          more: page.more,
        }
      : page,
  )
}

async function sendProjectMessage(
  qc: QueryClient,
  role: 'professor' | 'student',
  projectId: string,
  input: ProjectChatSendInput,
): Promise<ChatMessage> {
  const { message } = await api.post<{ message: ChatMessage }>(`${projectChatPath(role, projectId)}/messages`, input)
  const key = projectChatKey(role, projectId)
  qc.setQueryData<ProjectChatResponse>(key, (old) =>
    old ? { ...old, messages: mergeProjectMessages(old.messages, [message], false) } : old,
  )
  // Sending moves the sender's read mark.
  void (role === 'professor' ? staleProjectLists(qc) : staleMyProjectLists(qc))
  return message
}

export const sendProjectChatMessage = (qc: QueryClient, projectId: string, input: ProjectChatSendInput): Promise<ChatMessage> =>
  sendProjectMessage(qc, 'professor', projectId, input)

export const sendMyProjectChatMessage = (qc: QueryClient, projectId: string, input: ProjectChatSendInput): Promise<ChatMessage> =>
  sendProjectMessage(qc, 'student', projectId, input)

export async function deleteProjectChatMessage(
  qc: QueryClient,
  projectId: string,
  role: 'professor' | 'student',
  messageId: string,
): Promise<void> {
  await api.delete(`/app/chat/messages/${encodeURIComponent(messageId)}`)
  const key = projectChatKey(role, projectId)
  qc.setQueryData<ProjectChatResponse>(key, (old) =>
    old
      ? {
          ...old,
          messages: old.messages.map((m) =>
            m.id === messageId && !m.deleted
              ? { ...m, body: '', file: null, deleted: { at: new Date().toISOString(), by: m.mine ? 'author' : 'professor' } }
              : m,
          ),
        }
      : old,
  )
  void (role === 'professor' ? staleProjectLists(qc) : staleMyProjectLists(qc))
}

export const uploadProjectChatAttachment = (
  channelId: string,
  file: File,
  signal?: AbortSignal,
  onProgress?: UploadProgress,
): Promise<FileView> => uploadFile({ purpose: 'chat_attachment', channel_id: channelId, file }, signal, onProgress)

const PROJECT_CHAT_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_body: 'chat.error.body',
  not_found: 'chat.error.notFound',
  not_author: 'chat.error.notAuthor',
  invalid_file: 'chat.error.file',
  message_deleted: 'chat.error.messageDeleted',
  project_archived: 'projects.error.archived',
  org_archived: 'projects.error.orgArchived',
  supervisor_inactive: 'projects.milestones.error.supervisorInactive',
  read_only_impersonation: 'projects.chat.readOnly.impersonation',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  file_too_large: 'files.error.file_too_large',
  files_not_configured: 'files.error.files_not_configured',
  invalid_name: 'files.error.invalid_name',
  invalid_size: 'files.error.invalid_size',
  type_not_allowed: 'files.error.type_not_allowed',
  upload_refused: 'files.error.upload_refused',
}

export function projectChatError(err: unknown): MessageKey {
  return errorMessageKey(err, PROJECT_CHAT_ERRORS)
}

const offProjectChat = onChannelEvent((_type, channelId, _messageId, qc) => {
  for (const prefix of [['projects', 'chat'], ['me', 'projects', 'chat']] as const) {
    for (const q of qc.getQueryCache().findAll({ queryKey: [...prefix] })) {
      const data = q.state.data as ProjectChatResponse | undefined
      if (data?.channel.id === channelId) {
        void qc.invalidateQueries({ queryKey: q.queryKey })
      }
    }
  }
})
import.meta.hot?.dispose(() => offProjectChat())
