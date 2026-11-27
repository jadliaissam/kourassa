// A student's classes and the join itself (M1-T05; backend:
// internal/classes/join.go, docs/specs/class-members.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
// Its attendance.session handler reads the class list again (M4-T09b): loaded with the list.
import { calendarKey } from '../app/calendar-api'
import '../attendance/session-event'
import { events } from '../realtime/registry'
import type { ClassMediaView } from '../workspace/classes-api'

export interface MyClass {
  member_id: string
  /** The class's images after the fallback to its course's (MD-T01s). */
  media?: ClassMediaView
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
  /** The labs in progress for the student (M4-T09b), the dated ones first; closes_at: when that ends for them (null: when the professor closes it). */
  open_labs?: { id: string; closes_at: string | null }[]
  /** The IANA time zone of the class's org (M7-T09): the class's dates are read and written in it. */
  timezone: string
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

// Live (M4-T09b): a lab of one of the student's classes opened or closed
// (lab.opened / lab.closed on class:{id}): the class list (its "TP en cours"
// badge) and the class's labs are read again. A session's opening or close,
// which shows or closes a live lab, refetches the class list through
// attendance.session (attendance/session-event.ts).
const offLab = ['lab.opened', 'lab.closed'].map((type) =>
  events.on(type, (event, queryClient) => {
    void queryClient.invalidateQueries({ queryKey: myClassesKey })
    const classId = event.topic.startsWith('class:') ? event.topic.slice('class:'.length) : ''
    void queryClient.invalidateQueries({ queryKey: classId ? ['me', 'labs', classId] : ['me', 'labs'] })
  }),
)
import.meta.hot?.dispose(() => offLab.forEach((o) => o()))

// Live (M4-T06, M4-T09b): the professor reopened a lab for the student (or
// removed it): a stored event on their user: topic ({class_id, lab_id,
// until}); the lab, the class's labs and the class list (its badge) are
// read again. Here, not with the lab pages: the home page shows the badge.
const offExtension = events.on('lab.extension', (event, queryClient) => {
  const e = event.data as { class_id?: string; lab_id?: string } | undefined
  void queryClient.invalidateQueries({ queryKey: e?.class_id && e.lab_id ? ['me', 'lab', e.class_id, e.lab_id] : ['me', 'lab'] })
  void queryClient.invalidateQueries({ queryKey: e?.class_id ? ['me', 'labs', e.class_id] : ['me', 'labs'] })
  void queryClient.invalidateQueries({ queryKey: myClassesKey, exact: true })
  // The calendar (M7-T05a): the lab's end for this student.
  void queryClient.invalidateQueries({ queryKey: calendarKey('student') })
})
import.meta.hot?.dispose(offExtension)
