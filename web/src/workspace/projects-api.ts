// Projects & internships (M12-T01b; backend: internal/projects,
// docs/specs/projects.md). Professor CRUD + student links, and student reads.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError, request } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export const PROJECT_KINDS = ['pfe', 'internship', 'project'] as const
export type ProjectKind = (typeof PROJECT_KINDS)[number]

export const PROJECT_STATES = ['active', 'completed', 'archived'] as const
export type ProjectState = (typeof PROJECT_STATES)[number]

export const MAX_PROJECT_STUDENTS = 6
export const PROJECT_STUDENT_QUERY_MIN = 2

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
  students: (q: string) => ['projects', 'students', q] as const,
}

export const myProjectKeys = {
  all: ['me', 'projects'] as const,
  list: ['me', 'projects', 'list'] as const,
  detail: (id: string) => ['me', 'projects', 'detail', id] as const,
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
