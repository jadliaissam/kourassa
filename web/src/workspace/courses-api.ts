// Professor workspace: the professor's own courses (backend: internal/courses).
// Courses belong to the professor, not to an org: the same list in every org.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export type CourseLanguage = 'fr' | 'ar' | 'en'
export const COURSE_LANGUAGES: CourseLanguage[] = ['fr', 'ar', 'en']

export interface Course {
  id: string
  title: string
  description: string
  language: CourseLanguage
  created_at: string
  updated_at: string
  /** The syllabus (M2-T01), Markdown: on one course's answers, not in the list. */
  syllabus_md?: string
}

/** The longest syllabus, in characters (the server's limit). */
export const SYLLABUS_MAX = 50000

export type CourseInput = Pick<Course, 'title' | 'description' | 'language'>

export const courseKeys = {
  all: ['courses'] as const,
  list: ['courses', 'list'] as const,
  detail: (id: string) => ['courses', 'detail', id] as const,
}

export const coursesQuery = infiniteQueryOptions({
  queryKey: courseKeys.list,
  queryFn: ({ pageParam, signal }) =>
    api.get<{ courses: Course[]; next: string }>(`/app/courses${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`, { signal }),
  initialPageParam: '',
  getNextPageParam: (last) => last.next || undefined,
})

export const courseQuery = (id: string) =>
  queryOptions({
    queryKey: courseKeys.detail(id),
    queryFn: async ({ signal }) => (await api.get<{ course: Course }>(`/app/courses/${encodeURIComponent(id)}`, { signal })).course,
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
