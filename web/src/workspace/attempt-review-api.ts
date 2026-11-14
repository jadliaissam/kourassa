// A professor's reading of one attempt and the grading of its essay and
// code answers (M5-T01c; backend: internal/attempts/grade.go,
// docs/specs/attempts.md "Grading essay and code answers").
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { gradebookKey } from './grading-api'
import { progressKey } from './quiz-progress-api'
import type { QuestionKind } from './questions-api'
import type { AttachedRubric, RubricScores } from './rubrics-api'

export interface AnswerGrade {
  points: number
  comment: string
  /** Made with the question's rubric (M5-T04a); null: plain points. */
  rubric_scores: RubricScores | null
  graded_at: string
}

/** The grading queue of a quiz's essay or code question (M5-T04a; GET …/quizzes/{qid}/questions/{questionId}/grading): every submitted attempt holding it, by name then attempt. */
export interface QuestionQueue {
  question: { id: string; kind: QuestionKind; prompt_md: string; data: ReviewQuestion['data']; key: ReviewQuestion['key'] }
  rubric: AttachedRubric | null
  answers: {
    attempt_id: string
    member_id: string
    name: string
    attempt_no: number
    /** The student's latest attempt. */
    latest: boolean
    state: 'grading' | 'scored'
    submitted_at: string | null
    /** The question's points in that attempt (the grade's most). */
    points: number
    answer: string | null
    grade: AnswerGrade | null
  }[]
  ungraded: number
}

/** One question of the attempt as it froze it: data in the attempt's order, the key, the student's answer (null: none), the points earned (manual: its grade's, null while ungraded). */
export interface ReviewQuestion {
  question_id: string
  position: number
  kind: QuestionKind
  prompt_md: string
  points: number
  data: { choices?: { id: string; text: string }[]; partial_credit?: boolean; blanks?: number; words?: { id: string; text: string }[]; max_words?: number; language?: string }
  key: { correct?: string[]; value?: boolean; number?: number; tolerance?: number; accepted?: string[]; blanks?: string[]; guidance?: string }
  answer: string | string[] | null
  earned: number | null
  grade: AnswerGrade | null
}

export interface Review {
  id: string
  member_id: string
  name: string
  attempt_no: number
  state: 'in_progress' | 'submitted' | 'grading' | 'scored'
  started_at: string
  submitted_at: string | null
  score: number
  max_points: number
  /** Essay and code answers not graded yet. */
  ungraded: number
  questions: ReviewQuestion[]
}

const one = (classId: string, quizId: string, attemptId: string) =>
  `/app/classes/${encodeURIComponent(classId)}/quizzes/${encodeURIComponent(quizId)}/attempts/${encodeURIComponent(attemptId)}`

export const reviewKey = (classId: string, attemptId: string) => ['classes', 'attempt-review', classId, attemptId] as const

export const reviewQuery = (classId: string, quizId: string, attemptId: string) =>
  queryOptions({
    queryKey: reviewKey(classId, attemptId),
    queryFn: async ({ signal }) => (await api.get<{ attempt: Review }>(one(classId, quizId, attemptId), { signal })).attempt,
  })

/** Grades an essay or a code answer: the attempt as it is after (scored once each is graded); the progress and the gradebook follow. */
export async function setAnswerGrade(qc: QueryClient, classId: string, quizId: string, attemptId: string, questionId: string, input: { points?: number; comment: string; rubric_scores?: RubricScores }) {
  const r = (await api.put<{ attempt: Review }>(`${one(classId, quizId, attemptId)}/grades/${encodeURIComponent(questionId)}`, input)).attempt
  qc.setQueryData(reviewKey(classId, attemptId), r)
  void qc.invalidateQueries({ queryKey: progressKey(quizId) })
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return r
}

export const GRADE_POINTS_DECIMALS = 2
export const GRADE_COMMENT_MAX = 2000

export const REVIEW_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_points: 'review.error.points',
  invalid_comment: 'review.error.comment',
  attempt_open: 'review.error.open',
  not_manual: 'review.error.notManual',
  not_found: 'review.error.gone',
  class_read_only: 'class.error.readOnly',
}
