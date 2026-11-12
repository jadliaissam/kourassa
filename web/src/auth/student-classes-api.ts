// A student's classes and the join itself (M1-T05; backend:
// internal/classes/join.go, docs/specs/class-members.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'

export interface MyClass {
  member_id: string
  class_id: string
  title: string
  professor_name: string
  status: 'pending' | 'active'
  joined_at: string
  /** The student's groups in the class (M1-T06). */
  groups: { id: string; kind: 'cours' | 'td' | 'tp'; name: string }[]
  /** Archived, its org archived or its professor deactivated (M1-T22): read only. */
  read_only: boolean
  /** The quizzes open now for the student (M3-T10), by closing (their extension included). */
  open_quizzes?: { id: string; closes_at: string }[]
}

export const myClassesKey = ['me', 'classes'] as const

export const myClassesQuery = queryOptions({
  queryKey: myClassesKey,
  queryFn: async ({ signal }) => (await api.get<{ classes: MyClass[] }>('/app/me/classes', { signal })).classes,
})

/** One of the student's classes (the class page, M1-T06); 404 when it is not theirs. */
export const myClassQuery = (classId: string) =>
  queryOptions({
    queryKey: [...myClassesKey, classId],
    queryFn: async ({ signal }) => (await api.get<{ class: MyClass }>(`/app/me/classes/${encodeURIComponent(classId)}`, { signal })).class,
  })

/** The class's course syllabus (M2-T01), for an active member: always visible. */
export interface Syllabus {
  course_title: string
  syllabus_md: string
  updated_at: string
}

export const mySyllabusQuery = (classId: string) =>
  queryOptions({
    queryKey: [...myClassesKey, classId, 'syllabus'],
    queryFn: async ({ signal }) => (await api.get<{ syllabus: Syllabus }>(`/app/me/classes/${encodeURIComponent(classId)}/syllabus`, { signal })).syllabus,
  })

/** Asks to join the class the code opens: pending, or active when the class approves automatically. */
export async function joinClass(qc: QueryClient, code: string): Promise<MyClass> {
  const { class: cls } = await api.post<{ class: MyClass }>('/app/join', { code })
  await qc.invalidateQueries({ queryKey: myClassesKey })
  return cls
}

// Live: the professor approved, rejected or removed the student, or an
// auto-approved join landed (membership.changed on the student's user: topic).
// The prefix also refetches an open class page.
const off = events.on('membership.changed', (_event, queryClient) => {
  void queryClient.invalidateQueries({ queryKey: myClassesKey })
})
import.meta.hot?.dispose(off)

// Live (M3-T10): a quiz of one of the student's classes opened or closed
// (quiz.opened / quiz.closed on class:{id}): the class list (its badges) and
// the class page's quizzes are read again.
const offQuiz = ['quiz.opened', 'quiz.closed'].map((type) =>
  events.on(type, (_event, queryClient) => {
    void queryClient.invalidateQueries({ queryKey: myClassesKey })
  }),
)
import.meta.hot?.dispose(() => offQuiz.forEach((o) => o()))
