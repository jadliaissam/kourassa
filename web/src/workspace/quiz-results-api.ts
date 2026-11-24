// One quiz's results for its professor (UX8-T01s read, UX8-T04 screen;
// docs/specs/quizzes.md, Results): the KPIs, the notes in 2-point bins, the
// success per question and one row per student. An excusal ("Dispenser") is
// the gradebook's override of the quiz's column; the export is built here from
// the loaded rows.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { removeOverride, setOverride } from './gradebook-api'
import { quizzesKey, type QuizState } from './quizzes-api'
import type { QuestionKind } from './questions-api'

export type ResultStatus = 'submitted' | 'timed_out' | 'absent' | 'excused'

export interface ResultsKpis {
  submitted: number
  absent: number
  excused: number
  /** The class's active students: submitted + absent + excused. */
  total: number
  average: number | null
  median: number | null
  under_10: number
  median_duration_s: number | null
}

/** One 2-point bin of the notes: `[from, to)`, the last one closed at 20. */
export interface ResultsBin {
  from: number
  to: number
  count: number
}

export interface ResultsQuestion {
  question_id: string
  position: number
  kind: QuestionKind
  answered: number
  /** 0 to 1; null for an essay or a code question (graded by hand) and when nobody answered. */
  correct_rate: number | null
}

export interface ResultsStudent {
  member_id: string
  name: string
  /** On 20; null while no attempt is scored, and for an excused student without an attempt. */
  score: number | null
  submitted_at: string | null
  duration_s: number | null
  status: ResultStatus
  excused: boolean
  /** The gradebook's grade on 20 set in place of the result (null: none). */
  override: number | null
  attempt_id: string | null
  attempts: number
  /** An attempt waits for its grade. */
  grading: boolean
}

export interface QuizResults {
  quiz: { id: string; title: string; state: QuizState; scoring_policy: string }
  kpis: ResultsKpis
  histogram: ResultsBin[]
  questions: ResultsQuestion[]
  students: ResultsStudent[]
}

export const resultsKey = (classId: string, quizId: string) => ['classes', 'quiz-results', classId, quizId] as const

export const resultsQuery = (classId: string, quizId: string) =>
  queryOptions({
    queryKey: resultsKey(classId, quizId),
    queryFn: ({ signal }) => api.get<QuizResults>(`/app/classes/${encodeURIComponent(classId)}/quizzes/${encodeURIComponent(quizId)}/results`, { signal }),
  })

/** The reason's limit (the gradebook's). */
export { REASON_MAX } from './gradebook-api'

async function changed(qc: QueryClient, classId: string, quizId: string) {
  await Promise.all([qc.invalidateQueries({ queryKey: resultsKey(classId, quizId) }), qc.invalidateQueries({ queryKey: quizzesKey(classId) })])
}

/** Excuses a student from the quiz ("Dispenser"): the quiz leaves their average. The reason is required and audited. */
export async function excuseStudent(qc: QueryClient, classId: string, quizId: string, memberId: string, reason: string) {
  await setOverride(qc, classId, quizId, memberId, { value: null, excused: true, reason })
  await changed(qc, classId, quizId)
}

/** Takes the excusal back: the student's result counts again. */
export async function unexcuseStudent(qc: QueryClient, classId: string, quizId: string, memberId: string) {
  await removeOverride(qc, classId, quizId, memberId)
  await changed(qc, classId, quizId)
}

/** Reads the results again after a grade, a publication or an extension. */
export const refreshResults = changed

/** A CSV cell: quoted when it holds a separator, a quote or a line break; formulas are defused. */
function cell(value: string | number | null): string {
  if (value === null) return ''
  let s = String(value)
  if (/^[=+\-@\t\r]/.test(s) && typeof value === 'string') s = `'${s}`
  return /[",;\n\r]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s
}

/**
 * The students' rows as a CSV (semicolons, a byte-order mark: opens in Excel in
 * the Moroccan and French locales). `head` is the translated header row, `text` formats the cells
 * in the screen's language.
 */
export function resultsCsv(rows: ResultsStudent[], head: string[], text: { status: (r: ResultsStudent) => string; grade: (n: number | null) => string; minutes: (seconds: number | null) => string; date: (iso: string | null) => string }): string {
  const lines = [head.map(cell).join(';')]
  for (const r of rows) {
    lines.push([r.name, text.grade(r.override ?? r.score), text.status(r), text.date(r.submitted_at), text.minutes(r.duration_s)].map(cell).join(';'))
  }
  return `\uFEFF${lines.join('\r\n')}\r\n`
}
