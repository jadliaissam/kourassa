// A student's quizzes (M3-T07; backend: internal/attempts,
// docs/specs/attempts.md): the class's open and coming quizzes, starting or
// resuming an attempt, and reading it.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { QUIZ_DEVICE_KEY } from '../device-storage'
import type { MessageKey } from '../i18n/messages'
import { events } from '../realtime/registry'
import { myClassesKey } from './student-classes-api'
import type { GradeFeedback } from './student-grades-api'

export interface MyQuiz {
  id: string
  title: string
  state: 'scheduled' | 'open'
  opens_at: string
  closes_at: string
  /** The student's own extra time: the last start is the close plus it. */
  extension_minutes: number
  time_limit_minutes: number | null
  max_attempts: number
  attempts_used: number
  questions: number
  /** The attempt in progress, to resume. */
  attempt_id: string | null
  attempt_deadline_at: string | null
}

/** What a refused start means, for the student. */
export const TAKE_ERRORS: Partial<Record<string, MessageKey>> = {
  quiz_not_open: 'take.error.notOpen',
  quiz_closed: 'take.error.closed',
  no_attempts_left: 'take.error.noAttemptsLeft',
  no_questions: 'take.error.noQuestions',
  class_read_only: 'take.error.readOnly',
  not_found: 'take.error.notFound',
}

export type QuestionKind = 'single' | 'multiple' | 'true_false' | 'numeric' | 'short_text' | 'word_bag' | 'matching' | 'ordering' | 'cloze' | 'essay' | 'code'

export interface AttemptQuestion {
  question_id: string
  position: number
  kind: QuestionKind
  prompt_md: string
  points: number
  choices?: { id: string; text: string }[]
  blanks?: number
  words?: { id: string; text: string }[]
  /** matching (M10-T02a): the premises and the responses, in this attempt's order and ids. */
  premises?: { id: string; text: string }[]
  responses?: { id: string; text: string }[]
  /** ordering: the items, shuffled, never in the right order. */
  items?: { id: string; text: string }[]
  /** cloze (M10-T03a): one entry per blank, in the order of the prompt's {{1}} … {{n}} markers; a list's options carry this attempt's ids. */
  cloze?: { kind: 'text' | 'list'; options?: { id: string; text: string }[] }[]
  /** essay (M5-T01b): its word limit (left out: none). */
  max_words?: number
  /** code: its language, for the highlighted preview (never run). */
  language?: string
}

/** The longest essay or code answer the server keeps, in characters (room for 1,500 words). */
export const LONG_ANSWER_MAX = 15000

/** An essay's words at most when its question sets no lower limit (the bank's highest limit). */
export const ESSAY_WORDS_MAX = 1500

/** The spaces Go's unicode.IsSpace knows (the server counts words with strings.Fields): not JS's \s, which adds U+FEFF and misses none of these but NEL. */
const SPACES = /[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/u

/** An essay's words as the server counts them: runs of non-space characters. */
export const wordCount = (text: string) => text.split(SPACES).filter(Boolean).length

export interface Attempt {
  id: string
  quiz_id: string
  class_id: string
  title: string
  attempt_no: number
  max_attempts: number
  /** grading (M5-T01b): submitted, waiting for the professor to grade its essay and code answers. */
  state: 'in_progress' | 'submitted' | 'grading' | 'scored'
  navigation: 'free' | 'sequential'
  started_at: string
  deadline_at: string
  submitted_at: string | null
  /** The server's clock when it answered: the timer follows it, not the phone's. */
  server_time: string
  questions: AttemptQuestion[]
  /** The saved answers (M3-T08), while in progress: a resume starts from them. */
  answers: { question_id: string; rev: number; answer: Answer | null }[]
}

/**
 * An answer as the screen holds it: a choice id (single, true/false as
 * 'true' | 'false'), choice ids (multiple), text (numeric, short text), or
 * the word id in each blank (word bag), the response id of each premise id
 * (matching), every item id in the student's order (ordering), or the text
 * typed or the option id in each blank (cloze).
 */
export type Answer = string | string[] | Record<string, string>

export const myQuizzesQuery = (classId: string) =>
  queryOptions({
    queryKey: [...myClassesKey, classId, 'quizzes'],
    queryFn: async ({ signal }) =>
      await api.get<{ quizzes: MyQuiz[]; server_time: string }>(`/app/me/classes/${encodeURIComponent(classId)}/quizzes`, { signal }),
    // A coming quiz turns open on its own (M3-T10 pushes it live later).
    refetchInterval: (query) => (query.state.data?.quizzes.some((q) => q.state === 'scheduled') ? 30_000 : false),
  })

export const attemptKey = (id: string) => ['me', 'attempts', id] as const

const DEVICE_KEY = QUIZ_DEVICE_KEY

/** The device's own random id (with the user agent, it tells devices apart in the attempt's log); '' without storage. */
export function deviceId(): string {
  try {
    let id = localStorage.getItem(DEVICE_KEY)
    if (!id) {
      id = crypto.randomUUID()
      localStorage.setItem(DEVICE_KEY, id)
    }
    return id
  } catch {
    return ''
  }
}

const deviceHeaders = (): Record<string, string> => {
  const id = deviceId()
  return id ? { 'X-Kourassa-Device': id } : {}
}

export const attemptQuery = (id: string) =>
  queryOptions({
    queryKey: attemptKey(id),
    queryFn: async ({ signal }) => (await api.get<{ attempt: Attempt }>(`/app/attempts/${encodeURIComponent(id)}`, { signal, headers: deviceHeaders() })).attempt,
    // The questions never change; the deadline may (a moved close, an extension): read again on focus.
    staleTime: 0,
  })

/** Starts an attempt, or resumes the one in progress. */
export async function startAttempt(qc: QueryClient, classId: string, quizId: string): Promise<Attempt> {
  const { attempt } = await api.post<{ attempt: Attempt }>(
    `/app/me/classes/${encodeURIComponent(classId)}/quizzes/${encodeURIComponent(quizId)}/attempts`,
    undefined,
    { headers: deviceHeaders() },
  )
  qc.setQueryData(attemptKey(attempt.id), attempt)
  await qc.invalidateQueries({ queryKey: [...myClassesKey, classId, 'quizzes'] })
  return attempt
}

/** The saved order of an ordering when it is a permutation of the items (every id once); otherwise null. */
export function validOrder(items: { id: string }[], value: string[] | undefined): string[] | null {
  if (!value || value.length !== items.length) return null
  const ids = new Set(items.map((i) => i.id))
  return value.every((v) => ids.has(v)) && new Set(value).size === value.length ? value : null
}

/** Whether a question is answered: a word bag or a cloze only once every blank is filled. */
export function answered(a: Answer | undefined, q: Pick<AttemptQuestion, 'kind' | 'blanks' | 'premises' | 'items' | 'cloze'>): boolean {
  if (a === undefined || a === null) return false
  if (q.kind === 'matching') {
    if (typeof a !== 'object' || Array.isArray(a)) return false
    return (q.premises ?? []).length > 0 && (q.premises ?? []).every((p) => Boolean(a[p.id]))
  }
  if (q.kind === 'ordering') return Array.isArray(a) && validOrder(q.items ?? [], a) !== null
  if (typeof a === 'object' && !Array.isArray(a)) return false
  if (q.kind === 'cloze') return Array.isArray(a) && (q.cloze ?? []).length > 0 && (q.cloze ?? []).every((_b, i) => typeof a[i] === 'string' && a[i]!.trim() !== '')
  if (q.kind === 'word_bag') return Array.isArray(a) && a.length >= (q.blanks ?? 0) && a.slice(0, q.blanks ?? 0).every((v) => v !== '')
  if (Array.isArray(a)) return a.length > 0
  return a.trim() !== ''
}

/** Submits the attempt with the revision of each answer (the server checks they are all saved). */
export async function submitAttempt(attemptId: string, revs: Record<string, number>): Promise<Attempt> {
  return (await api.post<{ attempt: Attempt }>(`/app/attempts/${encodeURIComponent(attemptId)}/submit`, { revs }, { headers: deviceHeaders() })).attempt
}

/** A quiz's result (M3-T09): on 20, once the class releases grades; the score only. */
export interface QuizResult {
  quiz_id: string
  title: string
  attempts: number
  /** Attempts waiting for the professor's grading of their essay and code answers (M5-T01b); not in score. */
  grading: number
  released: boolean
  /** The student's own result, from their attempts; null until published, or without an attempt. */
  score: number | null
  /** On a published quiz: the grade the professor set in place of the result (on 20), or an excusal. */
  override: number | null
  excused: boolean
  scale: number
  scoring_policy: 'best' | 'last' | 'average'
  submitted_at: string | null
  /** M5-T06: the quiz's review is open (closed for everyone, published, a mode other than the score) and the student has an attempt to review. */
  review: boolean
}

export const myResultsQuery = (classId: string) =>
  queryOptions({
    queryKey: [...myClassesKey, classId, 'quiz-results'],
    queryFn: async ({ signal }) =>
      (await api.get<{ results: QuizResult[] }>(`/app/me/classes/${encodeURIComponent(classId)}/quiz-results`, { signal })).results,
  })

/** The right answer of a question, in the review's "key" mode only (M5-T06): never the professor's grading notes. */
export interface ReviewKey {
  /** single, multiple: the right choices' ids (this attempt's). */
  correct?: string[]
  /** true/false. */
  value?: boolean
  /** numeric: the answer and its tolerance. */
  number?: number
  tolerance?: number
  /** short text: the accepted answers. */
  accepted?: string[]
  /** word bag: the right word's id per blank. */
  blanks?: string[]
  /** matching: the right response's id per premise id. */
  pairs?: Record<string, string>
  /** ordering: the item ids in the right order. */
  order?: string[]
  /** cloze: per blank, the accepted answers of a typed one or the right option's id of a list. */
  cloze?: { accepted?: string[]; correct?: string }[]
}

/** One question of an attempt as its student reviews it (M5-T06). */
export interface ReviewQuestion extends AttemptQuestion {
  /** The saved answer (null: none). */
  answer: Answer | null
  /** Points earned; null while an essay or code answer waits for its grade. */
  earned: number | null
  /** The professor's comment on an essay or code answer. */
  comment?: string
  /** The rubric's detail, when the professor shows it ("Montrer la grille"). */
  rubric?: GradeFeedback['rubric']
  /** Only in the "key" mode. */
  key?: ReviewKey
}

export interface ReviewAttempt {
  id: string
  attempt_no: number
  state: 'submitted' | 'grading' | 'scored'
  submitted_at: string | null
  /** On 20, once scored. */
  score: number | null
  questions: ReviewQuestion[]
}

export interface QuizReview {
  quiz_id: string
  title: string
  mode: 'answers' | 'key'
  /** The latest first. */
  attempts: ReviewAttempt[]
}

/** GET /app/me/classes/{id}/quizzes/{qid}/review (M5-T06): 404 while the review is not open. */
export const myReviewQuery = (classId: string, quizId: string) =>
  queryOptions({
    queryKey: [...myClassesKey, classId, quizId, 'quiz-review'],
    queryFn: async ({ signal }) =>
      (await api.get<{ review: QuizReview }>(`/app/me/classes/${encodeURIComponent(classId)}/quizzes/${encodeURIComponent(quizId)}/review`, { signal })).review,
  })

// Live: one of the student's attempts was scored (the sweeper at its
// deadline, or a submit from another device): the class pages read their
// quizzes and results again.
const off = events.on('attempt.scored', (_event, queryClient) => {
  // The quiz lists and results only: 300 students scored at one deadline must not each reload their whole class page.
  void queryClient.invalidateQueries({
    queryKey: myClassesKey,
    predicate: (q) => ['quizzes', 'quiz-results', 'quiz-review', 'engagement'].includes(String(q.queryKey.at(-1))),
  })
})
import.meta.hot?.dispose(off)

// Live (M3-T16): grades of one of the student's classes were published
// ({class}): that class's results are read again, so "Note pas encore
// publiée" becomes the score at once.
// A publication withdrawn by the professor (grade.unpublished) does the
// same: the score goes back to "Note pas encore publiée". The class's
// grades (M3-T17, student-grades-api) follow the same two events, and so
// does an open quiz review (M5-T06: a withdrawal closes it).
for (const type of ['grade.published', 'grade.unpublished']) {
  const offPublication = events.on(type, (event, queryClient) => {
    const classId = (event.data as { class?: string } | undefined)?.class
    void queryClient.invalidateQueries({
      queryKey: classId ? [...myClassesKey, classId] : myClassesKey,
      predicate: (q) => ['quiz-results', 'grades', 'quiz-review', 'engagement'].includes(String(q.queryKey.at(-1))),
    })
  })
  import.meta.hot?.dispose(offPublication)
}

// Live (M3-T11): one of the student's attempts changed (its deadline: an
// extension, a moved close, a close by hand): the quiz screen reads it again,
// so its timer follows at once.
const offUpdated = events.on('attempt.updated', (_event, queryClient) => {
  void queryClient.invalidateQueries({ queryKey: ['me', 'attempts'] })
})
import.meta.hot?.dispose(offUpdated)
