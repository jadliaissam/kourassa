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

export type QueueAnswer = QuestionQueue['answers'][number]

/** One question of the attempt as it froze it: data in the attempt's order, the key, the student's answer (null: none), the points earned (manual: its grade's, null while ungraded). */
export interface ReviewQuestion {
  question_id: string
  position: number
  kind: QuestionKind
  prompt_md: string
  points: number
  data: { choices?: { id: string; text: string }[]; partial_credit?: boolean; blanks?: number; words?: { id: string; text: string }[]; max_words?: number; language?: string; premises?: { id: string; text: string }[]; responses?: { id: string; text: string }[]; items?: { id: string; text: string }[]; cloze?: { kind: 'text' | 'list'; options?: { id: string; text: string }[] }[] }
  key: { cloze?: { accepted?: string[]; correct?: string }[]; pairs?: Record<string, string>; order?: string[]; correct?: string[]; value?: boolean; number?: number; tolerance?: number; accepted?: string[]; blanks?: string[]; guidance?: string }
  answer: string | string[] | Record<string, string> | null
  earned: number | null
  grade: AnswerGrade | null
  /** The draw this question was drawn from (M10-T01c); null: hand-picked; '' a draw without a title. */
  pool_title: string | null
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
  // The quiz's grading queues are read again when next opened (the one being graded from is patched by saveQueueGrade, not read again).
  void qc.invalidateQueries({ queryKey: ['classes', 'question-grading', classId, quizId], refetchType: 'none' })
  return r
}

const queueKey = (classId: string, quizId: string, questionId: string) => ['classes', 'question-grading', classId, quizId, questionId] as const

/** A question's grading queue (M5-T04a), for its speed grader (M5-T04c). */
export const questionQueueQuery = (classId: string, quizId: string, questionId: string) =>
  queryOptions({
    queryKey: queueKey(classId, quizId, questionId),
    queryFn: async ({ signal }) =>
      await api.get<QuestionQueue>(`/app/classes/${encodeURIComponent(classId)}/quizzes/${encodeURIComponent(quizId)}/questions/${encodeURIComponent(questionId)}/grading`, { signal }),
  })

/**
 * Grades one answer from the question's queue (M5-T04c): the attempt's
 * answer is placed in the queue by its attempt id (not by what the page
 * shows now), with the count of answers left. A queue read started before
 * the write would bring the older answer back: it is cancelled.
 */
export async function saveQueueGrade(qc: QueryClient, classId: string, quizId: string, questionId: string, attemptId: string, input: { points?: number; comment: string; rubric_scores?: RubricScores }) {
  const r = await setAnswerGrade(qc, classId, quizId, attemptId, questionId, input)
  const key = queueKey(classId, quizId, questionId)
  await qc.cancelQueries({ queryKey: key, exact: true })
  const grade = r.questions.find((q) => q.question_id === questionId)?.grade ?? null
  qc.setQueryData<QuestionQueue>(key, (q) => {
    if (!q) return q
    const answers = q.answers.map((a) => (a.attempt_id === attemptId ? { ...a, grade, state: r.state === 'scored' ? ('scored' as const) : ('grading' as const) } : a))
    return { ...q, answers, ungraded: answers.filter((a) => a.grade === null).length }
  })
  return r
}

/** The refusals of an answer's grade, as the question's grader says them. */
export const QUESTION_GRADER_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_points: 'review.error.points',
  points_mismatch: 'review.error.points',
  invalid_comment: 'grader.error.comment',
  invalid_rubric_comment: 'grader.error.criterionComment',
  invalid_rubric_points: 'grader.error.override',
  invalid_rubric_scores: 'grader.error.scores',
  no_rubric: 'qgrader.error.rubricChanged',
  rubric_changed: 'qgrader.error.rubricChanged',
  attempt_open: 'review.error.open',
  not_manual: 'review.error.notManual',
  not_found: 'review.error.gone',
  class_read_only: 'class.error.readOnly',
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
