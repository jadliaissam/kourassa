// What a student of a class has left to do now (docs/specs/web-app.md,
// "Student class page tabs"): the tabs' badges and the overview's list. The
// lists are the server's; these only drop what is done or over.
import { endsAt, type MyAssignment } from './student-assignments-api'
import type { MySession } from './student-attendance-api'
import type { MyLabSummary } from './student-labs-api'
import type { MyQuiz } from './student-quizzes-api'

export interface ClassTodo {
  /** Open attendance sessions without the student's record. */
  attendance: MySession[]
  /** Open quizzes with an attempt in progress, or none made yet. */
  quizzes: MyQuiz[]
  /** Assignments without a submission, before the student's due date. */
  assignments: MyAssignment[]
  /** Open labs, and those reopened for the student. */
  labs: MyLabSummary[]
}

export const NOTHING_TO_DO: ClassTodo = { attendance: [], quizzes: [], assignments: [], labs: [] }

export function classTodo(
  data: { sessions?: MySession[]; quizzes?: MyQuiz[]; assignments?: MyAssignment[]; labs?: MyLabSummary[] },
  now: number,
): ClassTodo {
  return {
    attendance: (data.sessions ?? []).filter((s) => !s.check_in),
    quizzes: (data.quizzes ?? []).filter((q) => q.state === 'open' && (q.attempt_id !== null || q.attempts_used === 0)),
    assignments: (data.assignments ?? []).filter((a) => {
      const end = endsAt(a)
      return !a.submission && (end === null || Date.parse(end) > now)
    }),
    labs: (data.labs ?? []).filter((l) => l.state === 'open' || Boolean(l.extension_until && Date.parse(l.extension_until) > now)),
  }
}
