// A class's quizzes (M3-T05; backend: internal/quizzes, docs/specs/quizzes.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import type { QuestionKind } from './questions-api'

export type QuizState = 'draft' | 'scheduled' | 'open' | 'closed'
export type ScoringPolicy = 'best' | 'last' | 'average'
export type Navigation = 'free' | 'sequential'
export const SCORING_POLICIES: ScoringPolicy[] = ['best', 'last', 'average']
/** What students see of their attempts once the review is open (M5-T06). */
export type ReviewMode = 'score' | 'answers' | 'key'
export const REVIEW_MODES: ReviewMode[] = ['score', 'answers', 'key']
export const NAVIGATIONS: Navigation[] = ['free', 'sequential']
/** The badge tone of each state. */
export const STATE_TONE: Record<QuizState, 'neutral' | 'brand' | 'success' | 'warning'> = { draft: 'neutral', scheduled: 'brand', open: 'success', closed: 'warning' }

export interface QuizSummary {
  id: string
  title: string
  /** The state that counts now (a published quiz is scheduled, open or closed by its window). */
  state: QuizState
  category_id: string | null
  opens_at: string | null
  closes_at: string | null
  time_limit_minutes: number | null
  max_attempts: number
  questions: number
  max_points: number
  updated_at: string
  /** UX8-T01s: the list's per-quiz figures (absent from an older server). */
  stats?: QuizStats
}

/** One quiz's figures in the list: submissions, answers to grade, the average on 20 (null: none) and whether its grades are published. */
export interface QuizStats {
  submitted: number
  /** The class's active students. */
  total: number
  to_grade: number
  average: number | null
  published: boolean
}

export interface QuizCounts {
  total: number
  draft: number
  scheduled: number
  open: number
  closed: number
  to_grade: number
}

export interface QuizKpis {
  /** A ratio from 0 to 1 over the closed quizzes; null without one. */
  participation_avg: number | null
  class_average: number | null
  to_grade: number
  next_quiz: { id: string; title: string; opens_at: string } | null
}

/** The list's read: the quizzes newest first with the class's counts and KPIs. */
export interface QuizList {
  quizzes: QuizSummary[]
  counts?: QuizCounts
  kpis?: QuizKpis
}

export interface QuizItem {
  question_id: string
  kind: QuestionKind
  excerpt: string
  tags: string[]
  points: number
  /** Its place in the layout, in one sequence with the draws' (M10-T01c). */
  position: number
  /** An essay or code question with a rubric attached (M5-T06: "Montrer la grille" applies). */
  has_rubric: boolean
}

/** A draw ("tirage", M10-T01): a set of candidates, how many each attempt picks and the points of each drawn question. */
export interface QuizPool {
  id: string
  title: string
  pick_count: number
  points: number
  position: number
  questions: QuizItem[]
}

/** One entry of the layout the server takes: a question or a draw, in order. */
export type LayoutEntry = { question_id: string; points: number } | { pool: { title: string; pick_count: number; points: number; question_ids: string[] } }

export interface QuizExtension {
  member_id: string
  name: string
  minutes: number
}

export interface Quiz extends QuizSummary {
  scoring_policy: ScoringPolicy
  navigation: Navigation
  shuffle_questions: boolean
  shuffle_choices: boolean
  /** How the score is rounded (ROUNDINGS): 0 is two decimals, the default. */
  score_rounding: number
  published_at: string | null
  /** M5-T06: what students see once the quiz is closed for everyone and its grades are published. */
  review_mode: ReviewMode
  /** The rubric's detail of their essay and code answers (M5-T05's setting). */
  show_rubric: boolean
  items: QuizItem[]
  pools: QuizPool[]
  extensions: QuizExtension[]
}

/** The settings as the server takes them: the window in the org's wall clock (YYYY-MM-DDTHH:MM), '' when not set. */
export interface QuizSettings {
  title: string
  category_id: string | null
  opens_at: string
  closes_at: string
  time_limit_minutes: number | null
  max_attempts: number
  scoring_policy: ScoringPolicy
  navigation: Navigation
  shuffle_questions: boolean
  shuffle_choices: boolean
  score_rounding: number
}

/** The server's limits. */
export const QUIZ_ITEMS_MAX = 100
export const POOLS_MAX = 20
export const POOL_QUESTIONS_MAX = 200
export const POOL_TITLE_MAX = 60
export const ATTEMPTS_MAX = 10
export const LIMIT_MAX = 480
export const EXTENSION_MAX = 480

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/quizzes`
const one = (classId: string, quizId: string) => `${root(classId)}/${encodeURIComponent(quizId)}`

export const quizzesKey = (classId: string) => ['classes', 'quizzes', classId] as const
export const quizKey = (classId: string, quizId: string) => ['classes', 'quiz', classId, quizId] as const

export const quizzesQuery = (classId: string) =>
  queryOptions({
    queryKey: quizzesKey(classId),
    queryFn: ({ signal }) => api.get<QuizList>(root(classId), { signal }),
  })

export const quizQuery = (classId: string, quizId: string) =>
  queryOptions({
    queryKey: quizKey(classId, quizId),
    queryFn: async ({ signal }) => (await api.get<{ quiz: Quiz }>(one(classId, quizId), { signal })).quiz,
  })

async function stored(qc: QueryClient, classId: string, quiz: Quiz) {
  qc.setQueryData(quizKey(classId, quiz.id), quiz)
  await qc.invalidateQueries({ queryKey: quizzesKey(classId) })
  return quiz
}

export async function createQuiz(qc: QueryClient, classId: string, title: string) {
  return stored(qc, classId, (await api.post<{ quiz: Quiz }>(root(classId), { title })).quiz)
}

export const saveSettings = async (qc: QueryClient, classId: string, quizId: string, s: QuizSettings) =>
  stored(qc, classId, (await api.put<{ quiz: Quiz }>(one(classId, quizId), s)).quiz)

export const saveItems = async (qc: QueryClient, classId: string, quizId: string, items: LayoutEntry[]) =>
  stored(qc, classId, (await api.put<{ quiz: Quiz }>(`${one(classId, quizId)}/items`, { items })).quiz)

/** Takes one question out of a quiz that has not opened (M3-T05a). */
export const removeQuizItem = async (qc: QueryClient, classId: string, quizId: string, questionId: string) =>
  stored(qc, classId, (await api.delete<{ quiz: Quiz }>(`${one(classId, quizId)}/items/${encodeURIComponent(questionId)}`)).quiz)

export const transition = async (qc: QueryClient, classId: string, quizId: string, action: 'publish' | 'unpublish' | 'close') =>
  stored(qc, classId, (await api.post<{ quiz: Quiz }>(`${one(classId, quizId)}/${action}`)).quiz)

export const setExtension = async (qc: QueryClient, classId: string, quizId: string, memberId: string, minutes: number) =>
  stored(qc, classId, (await api.put<{ quiz: Quiz }>(`${one(classId, quizId)}/extensions/${encodeURIComponent(memberId)}`, { minutes })).quiz)

/** PUT …/{qid}/review (M5-T06): the review mode and "Montrer la grille", in any state. */
export const setReview = async (qc: QueryClient, classId: string, quizId: string, body: { review_mode?: ReviewMode; show_rubric?: boolean }) =>
  stored(qc, classId, (await api.put<{ quiz: Quiz }>(`${one(classId, quizId)}/review`, body)).quiz)

export async function deleteQuiz(qc: QueryClient, classId: string, quizId: string) {
  await api.delete(one(classId, quizId))
  qc.removeQueries({ queryKey: quizKey(classId, quizId) })
  await qc.invalidateQueries({ queryKey: quizzesKey(classId) })
}

/** What an import did (M3-T12). */
export interface ImportCounts {
  quizzes: number
  /** Questions copied into the class's course bank (from another course). */
  questions_copied: number
  /** Questions of the bank used as they are (the same course, or a copy made before). */
  questions_reused: number
  /** Items left out: their question is retired. */
  items_left_out: number
  /** Draws copied (M10-T01b). */
  pools: number
  /** Copied draws left with fewer candidates than they pick: the copy cannot be published until fixed. */
  pools_short: number
}

/** The most quizzes one import takes (the server's MaxImport). */
export const IMPORT_MAX = 50

/** Imports quizzes of another of the professor's classes as drafts of this one (M3-T12). */
export async function importQuizzes(qc: QueryClient, classId: string, sourceClassId: string, quizIds: string[]) {
  const r = await api.post<{ quizzes: QuizSummary[]; copied: ImportCounts }>(`${root(classId)}/import`, { source_class_id: sourceClassId, quiz_ids: quizIds })
  // Copied questions land in the course's bank.
  void qc.invalidateQueries({ queryKey: ['courses', 'questions'] })
  await qc.invalidateQueries({ queryKey: quizzesKey(classId) })
  return r
}

/** The messages for the quiz routes' error codes. */
export const QUIZ_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'quizzes.error.title',
  invalid_window: 'quizzes.error.window',
  invalid_time_limit: 'quizzes.error.timeLimit',
  invalid_attempts: 'quizzes.error.attempts',
  invalid_category: 'quizzes.error.category',
  invalid_items: 'quizzes.error.items',
  invalid_points: 'quizzes.error.points',
  invalid_pool: 'quizzes.error.pool',
  pool_too_small: 'quizzes.error.poolTooSmall',
  too_many_items: 'quizzes.error.tooManyItems',
  too_many: 'quizzes.error.tooMany',
  no_questions: 'quizzes.error.noQuestions',
  quiz_locked: 'quizzes.error.locked',
  already_published: 'quizzes.error.locked',
  not_open: 'quizzes.error.locked',
  invalid_extension: 'quizzes.error.extension',
  invalid_review_mode: 'quizzes.error.reviewMode',
  not_found: 'quizzes.error.gone',
  class_read_only: 'class.error.readOnly',
}
