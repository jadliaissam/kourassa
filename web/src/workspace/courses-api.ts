// Professor workspace: the professor's own courses (backend: internal/courses).
// Courses belong to the professor, not to an org: the same list in every org.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export type CourseLanguage = 'fr' | 'ar' | 'en'
export const COURSE_LANGUAGES: CourseLanguage[] = ['fr', 'ar', 'en']

/** What the caller may do with a course: the owner's, or a share's role (M10-T04a). */
export type CourseAccess = 'owner' | 'read' | 'copy' | 'edit'
export type ShareRole = 'read' | 'copy' | 'edit'
export const SHARE_ROLES: ShareRole[] = ['read', 'copy', 'edit']

export interface Course {
  id: string
  title: string
  description: string
  language: CourseLanguage
  created_at: string
  updated_at: string
  /** The caller's access; absent only in older fixtures (read as the owner's). */
  access?: CourseAccess
  /** Present on a shared course: whose it is. */
  owner?: { id: string; display_name: string }
  /** The syllabus (M2-T01), Markdown: on one course's answers, not in the list. */
  syllabus_md?: string
  /** The course's logo and banner (MD-T01s), presigned; null: none. */
  logo_url?: string | null
  banner_url?: string | null
  /** On one course's answer only (UX6-T04): the bank's active questions, and (owner only) the owner's classes that use the course. */
  question_count?: number
  class_count?: number
}

/** A class that uses a course, in any of the owner's orgs (UX6-T04). */
export interface LinkedClass {
  id: string
  org_id: string
  org_name: string
  title: string
  semester_label: string
  students: number
  archived: boolean
}

/** The longest syllabus, in characters (the server's limit). */
export const SYLLABUS_MAX = 50000

export type CourseInput = Pick<Course, 'title' | 'description' | 'language'>

export const courseKeys = {
  all: ['courses'] as const,
  list: ['courses', 'list'] as const,
  shared: ['courses', 'shared'] as const,
  detail: (id: string) => ['courses', 'detail', id] as const,
}

/** The caller's own courses, or (`shared`) the courses shared with them (M10-T04a: `?shared=1`, each with `access` and `owner`). */
export const coursesListQuery = (shared: boolean) =>
  infiniteQueryOptions({
    queryKey: (shared ? courseKeys.shared : courseKeys.list) as readonly string[],
    queryFn: ({ pageParam, signal }) => {
      const params = new URLSearchParams()
      if (shared) params.set('shared', '1')
      if (pageParam) params.set('cursor', pageParam)
      const q = params.toString()
      return api.get<{ courses: Course[]; next: string }>(`/app/courses${q ? `?${q}` : ''}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const coursesQuery = coursesListQuery(false)

/** True unless the course is a colleague's (an absent `access` is the owner's). */
export const isOwner = (c: Pick<Course, 'access'>): boolean => (c.access ?? 'owner') === 'owner'

/** May the caller change the course's content (syllabus, outline, items, bank)? */
export const canEditContent = (c: Pick<Course, 'access'>): boolean => c.access === undefined || c.access === 'owner' || c.access === 'edit'

export const courseQuery = (id: string) =>
  queryOptions({
    queryKey: courseKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ course: Course }>(`/app/courses/${encodeURIComponent(id)}`, { signal })).course,
  })

export const courseClassesQuery = (id: string) =>
  queryOptions({
    queryKey: [...courseKeys.detail(id), 'classes'] as const,
    queryFn: async ({ signal }) => (await api.get<{ classes: LinkedClass[] }>(`/app/courses/${encodeURIComponent(id)}/classes`, { signal })).classes,
  })

export async function createCourse(qc: QueryClient, input: CourseInput): Promise<Course> {
  const { course } = await api.post<{ course: Course }>('/app/courses', input)
  await qc.invalidateQueries({ queryKey: courseKeys.list })
  return course
}

export async function updateCourse(qc: QueryClient, id: string, input: CourseInput): Promise<Course> {
  const { course } = await api.put<{ course: Course }>(`/app/courses/${encodeURIComponent(id)}`, input)
  qc.setQueryData(courseKeys.detail(id), course)
  await qc.invalidateQueries({ queryKey: courseKeys.list })
  return course
}

/** Saves the syllabus (M2-T01); the course page shows the answer. */
export async function saveSyllabus(qc: QueryClient, id: string, syllabus: string): Promise<Course> {
  const { course } = await api.put<{ course: Course }>(`/app/courses/${encodeURIComponent(id)}/syllabus`, { syllabus_md: syllabus })
  qc.setQueryData(courseKeys.detail(id), course)
  return course
}

const FIELD_ERRORS: Record<string, { key: MessageKey; field: keyof CourseInput }> = {
  invalid_title: { key: 'course.error.title', field: 'title' },
  invalid_description: { key: 'course.error.description', field: 'description' },
  invalid_language: { key: 'course.error.language', field: 'language' },
}

/** The message for a failed save, with the field it belongs to (null: the whole form). */
export function courseError(err: unknown): { key: MessageKey; field: keyof CourseInput | null } | null {
  if (!err) return null
  const known = isApiError(err) ? FIELD_ERRORS[err.code] : undefined
  return known ?? { key: errorMessageKey(err), field: null }
}

// --- Sharing with named professors (M10-T04: docs/specs/courses.md) ---

export interface Colleague {
  id: string
  display_name: string
  email: string
}

export interface Collaborator {
  professor: Colleague
  role: ShareRole
  /** False while the professor no longer shares an active org with the owner: the share gives no access then. */
  active: boolean
  created_at: string
  updated_at: string
}

export const collaboratorsKey = (courseId: string) => ['courses', 'collaborators', courseId] as const

export const collaboratorsQuery = (courseId: string) =>
  queryOptions({
    queryKey: collaboratorsKey(courseId),
    queryFn: async ({ signal }) =>
      (await api.get<{ collaborators: Collaborator[] }>(`/app/courses/${encodeURIComponent(courseId)}/collaborators`, { signal })).collaborators,
  })

/** The colleague with this address, or null: the same answer for anyone the owner cannot share with. */
export async function lookupColleague(courseId: string, email: string): Promise<Colleague | null> {
  const { professor } = await api.post<{ professor: Colleague | null }>(`/app/courses/${encodeURIComponent(courseId)}/collaborators/lookup`, { email })
  return professor
}

/** Shares the course with the professor at the role, or changes the role. */
export async function shareCourse(qc: QueryClient, courseId: string, professorId: string, role: ShareRole): Promise<Collaborator> {
  const { collaborator } = await api.put<{ collaborator: Collaborator }>(
    `/app/courses/${encodeURIComponent(courseId)}/collaborators/${encodeURIComponent(professorId)}`,
    { role },
  )
  await qc.invalidateQueries({ queryKey: collaboratorsKey(courseId) })
  return collaborator
}

export async function unshareCourse(qc: QueryClient, courseId: string, professorId: string): Promise<void> {
  await api.delete(`/app/courses/${encodeURIComponent(courseId)}/collaborators/${encodeURIComponent(professorId)}`)
  await qc.invalidateQueries({ queryKey: collaboratorsKey(courseId) })
}
