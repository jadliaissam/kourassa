// A course's question bank (M3-T01): the choice types (backend:
// internal/courses/questions.go, docs/specs/questions.md).
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import type { AttachedRubric } from './rubrics-api'

export type QuestionKind = 'single' | 'multiple' | 'true_false' | 'numeric' | 'short_text' | 'word_bag' | 'essay' | 'code'
export const QUESTION_KINDS: QuestionKind[] = ['single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'essay', 'code']

/** Essay and code (M5-T01a): answered in the editor, graded by the professor (code never run). */
export const isManualKind = (k: QuestionKind) => k === 'essay' || k === 'code'

/** A code question's languages (highlighting only), with their names; plaintext is named by questions.language.plaintext. */
export const CODE_LANGUAGES = [
  ['python', 'Python'], ['java', 'Java'], ['c', 'C'], ['cpp', 'C++'], ['csharp', 'C#'], ['javascript', 'JavaScript'], ['typescript', 'TypeScript'],
  ['php', 'PHP'], ['sql', 'SQL'], ['bash', 'Bash'], ['go', 'Go'], ['rust', 'Rust'], ['kotlin', 'Kotlin'], ['r', 'R'], ['matlab', 'MATLAB'],
  ['haskell', 'Haskell'], ['ocaml', 'OCaml'], ['prolog', 'Prolog'], ['plaintext', ''],
] as const

export function isQuestionKind(v: unknown): v is QuestionKind {
  return QUESTION_KINDS.includes(v as QuestionKind)
}

/** A choice with the key. The server gives id once; it never changes. */
export interface QuestionChoice {
  id: string
  text: string
  correct: boolean
}

export interface Question {
  id: string
  kind: QuestionKind
  prompt_md: string
  /** single and multiple. */
  choices: QuestionChoice[]
  /** multiple only. */
  partial_credit: boolean
  /** true_false: the right answer. */
  value: boolean | null
  /** numeric (M3-T02): an answer within tolerance of number is right (0: exactly). */
  number: number | null
  tolerance: number
  /** short_text (M3-T02): the right answers; compared ignoring case, accents, spaces and Arabic variants. */
  accepted: string[]
  /** word_bag (M3-T03): the wrong words of the bag; the right ones are in prompt_md, each blank written [[word]]. */
  distractors: string[]
  /** essay (M5-T01a): the word limit (0: none). */
  max_words: number
  /** code: its language, for highlighting. */
  language: string
  /** essay and code: the professor's grading notes (never a student's). */
  guidance: string
  points: number
  tags: string[]
  created_at: string
  updated_at: string
  retired_at: string | null
  /** The course a copy came from (a quiz import, M3-T12), while its source question is there. */
  copied_from?: CopySource | null
  /** essay and code (M5-T03b): its rubric's snapshot; null: none. */
  rubric?: AttachedRubric | null
  /** essay and code: an answer to it is graded, so its rubric is no longer detached or replaced. */
  graded?: boolean
}

/** The course a question was copied from. */
export interface CopySource {
  course_id: string
  course_title: string
}

/** A question in the bank's list: the start of its prompt, no choices. */
export interface QuestionRow {
  id: string
  kind: QuestionKind
  excerpt: string
  points: number
  tags: string[]
  updated_at: string
  retired_at: string | null
  copied_from?: CopySource | null
}

export interface QuestionInput {
  /** On a create only: a question's kind does not change. */
  kind?: QuestionKind
  prompt_md: string
  /** A kept choice names its id; a new one has none. */
  choices?: { id?: string; text: string; correct: boolean }[]
  partial_credit?: boolean
  value?: boolean
  number?: number
  tolerance?: number
  accepted?: string[]
  distractors?: string[]
  max_words?: number
  language?: string
  guidance?: string
  points: number
  tags: string[]
}

/** The server's limits. */
export const PROMPT_MAX = 20000
export const CHOICES_MIN = 2
export const CHOICES_MAX = 10
export const CHOICE_TEXT_MAX = 500
export const TAGS_MAX = 10
export const TAG_MAX = 40
export const POINTS_MAX = 100
export const ACCEPTED_MAX = 10
export const ANSWER_TEXT_MAX = 200
export const NUMBER_MAX = 1e12
export const BLANKS_MAX = 20
export const DISTRACTORS_MAX = 20
export const WORD_MAX = 60
export const MAX_WORDS = 1500
export const GUIDANCE_MAX = 5000

const bank = (courseId: string) => `/app/courses/${encodeURIComponent(courseId)}/questions`

export interface BankFilter {
  /** The retired questions, instead of the active ones (M3-T05a). */
  retired?: boolean
  tag?: string
  kind?: QuestionKind
}

export const bankKey = (courseId: string) => ['courses', 'questions', courseId] as const
export const questionKey = (courseId: string, questionId: string) => ['courses', 'question', courseId, questionId] as const

interface BankPage {
  questions: QuestionRow[]
  tags: string[]
  next?: string
}

export const bankQuery = (courseId: string, filter: BankFilter) =>
  infiniteQueryOptions({
    queryKey: [...bankKey(courseId), filter.tag ?? '', filter.kind ?? '', Boolean(filter.retired)] as const,
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams()
      if (filter.tag) qs.set('tag', filter.tag)
      if (filter.kind) qs.set('kind', filter.kind)
      if (filter.retired) qs.set('retired', '1')
      if (pageParam) qs.set('cursor', pageParam)
      const s = qs.toString()
      return api.get<BankPage>(`${bank(courseId)}${s ? `?${s}` : ''}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const questionQuery = (courseId: string, questionId: string) =>
  queryOptions({
    queryKey: questionKey(courseId, questionId),
    queryFn: async ({ signal }) => (await api.get<{ question: Question }>(`${bank(courseId)}/${encodeURIComponent(questionId)}`, { signal })).question,
  })

export async function createQuestion(qc: QueryClient, courseId: string, input: QuestionInput) {
  const { question } = await api.post<{ question: Question }>(bank(courseId), input)
  await qc.invalidateQueries({ queryKey: bankKey(courseId) })
  return question
}

export async function updateQuestion(qc: QueryClient, courseId: string, questionId: string, input: QuestionInput) {
  const { question } = await api.put<{ question: Question }>(`${bank(courseId)}/${encodeURIComponent(questionId)}`, input)
  qc.setQueryData(questionKey(courseId, questionId), question)
  await qc.invalidateQueries({ queryKey: bankKey(courseId) })
  return question
}

/** A quiz that uses a question; opened: it keeps the question. */
export interface QuestionUse {
  quiz_id: string
  class_id: string
  org_id: string
  title: string
  class_title: string
  opened: boolean
}

export const questionUsesKey = (courseId: string, questionId: string) => ['courses', 'question-uses', courseId, questionId] as const

export const questionUsesQuery = (courseId: string, questionId: string) =>
  queryOptions({
    queryKey: questionUsesKey(courseId, questionId),
    queryFn: async ({ signal }) => (await api.get<{ uses: QuestionUse[] }>(`${bank(courseId)}/${encodeURIComponent(questionId)}/uses`, { signal })).uses,
  })

/** Retires a question (out of the bank and the quiz picker, kept by its quizzes) or restores it. */
export async function setQuestionRetired(qc: QueryClient, courseId: string, questionId: string, retire: boolean) {
  const { question } = await api.post<{ question: Question }>(`${bank(courseId)}/${encodeURIComponent(questionId)}/${retire ? 'retire' : 'restore'}`)
  qc.setQueryData(questionKey(courseId, questionId), question)
  await qc.invalidateQueries({ queryKey: bankKey(courseId) })
  return question
}

export async function deleteQuestion(qc: QueryClient, courseId: string, questionId: string) {
  await api.delete(`${bank(courseId)}/${encodeURIComponent(questionId)}`)
  qc.removeQueries({ queryKey: questionKey(courseId, questionId) })
  await qc.invalidateQueries({ queryKey: bankKey(courseId) })
}

/** The messages for the question routes' error codes. */
export const QUESTION_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_prompt: 'questions.error.prompt',
  invalid_choices: 'questions.error.choices',
  duplicate_choices: 'questions.error.duplicate',
  invalid_answer: 'questions.error.answer',
  invalid_tolerance: 'questions.error.tolerance',
  invalid_blanks: 'questions.error.blanks',
  invalid_distractors: 'questions.error.distractors',
  invalid_points: 'questions.error.points',
  invalid_max_words: 'questions.error.maxWords',
  invalid_language: 'questions.error.language',
  invalid_guidance: 'questions.error.guidance',
  invalid_tags: 'questions.error.tags',
  too_many: 'questions.error.tooMany',
  not_found: 'questions.error.gone',
  question_in_use: 'questions.error.inUse',
  quiz_locked: 'quizzes.error.locked',
  pool_too_small: 'quizzes.error.poolTooSmallTakeOut',
  no_questions: 'quizzes.error.noQuestions',
  class_read_only: 'class.error.readOnly',
}

/** "Tris, Chapitre 1" as tags: trimmed, each once (whatever the case). */
export function parseTags(text: string): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const raw of text.split(/[,،]/)) {
    const tag = raw.trim().replace(/\s+/g, ' ')
    const k = tag.toLowerCase()
    if (!tag || seen.has(k)) continue
    seen.add(k)
    out.push(tag)
  }
  return out
}

/** The first lines of a prompt as one line of text: Markdown marks and images taken out. */
export function excerptText(md: string): string {
  return md
    .replace(/\[\[\d{1,2}\]\]/g, '…')
    .replace(/!\[[^\]]*\]\([^)]*\)(?:\{width=\d{1,5} height=\d{1,5}\})?/g, ' ')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/```\w*/g, ' ')
    .replace(/[*_`#>]/g, '')
    .replace(/\s+/g, ' ')
    .trim()
}

/**
 * A number as typed, read as the server reads a student's: a decimal comma or
 * point (or the Arabic ones), Latin or Arabic-Indic digits, a leading sign,
 * spaces between thousands; null when it is not one.
 */
export function numberOf(text: string): number | null {
  const s = text
    .replace(/[\s\u066c]/g, '')
    .replace(/[٠-٩]/g, (d) => String(d.charCodeAt(0) - 0x660))
    .replace(/[۰-۹]/g, (d) => String(d.charCodeAt(0) - 0x6f0))
    .replace(/[,٫،]/g, '.')
    .replace(/^−/, '-')
  if (!/^[+-]?(\d+\.?\d*|\.\d+)$/.test(s)) return null
  const n = Number(s)
  return Number.isFinite(n) ? n : null
}

/** A word-bag prompt as written ([[word]] per blank) with its distractors, as the server will store it. */
export interface WordBagDraft {
  /** The prompt with numbered markers: [[1]] … [[n]]. */
  prompt: string
  /** The bag (right words and distractors) in the stored order: by text. */
  words: { id: string; text: string }[]
  /** The right word's id for each blank. */
  key: string[]
  /** What the server would refuse, if anything. */
  problem: 'blanks' | 'distractors' | null
}

const oneLine = (s: string) => s.trim().replace(/\s+/g, ' ')
const wordOk = (w: string) => w.length > 0 && [...w].length <= WORD_MAX && !/[[\]]/.test(w)

/** Reads a word-bag question from the form (backend: questions.BuildWordBag); ids are local to the preview. */
export function wordBagOf(authored: string, distractors: string[]): WordBagDraft {
  const right: string[] = []
  let problem: WordBagDraft['problem'] = null
  const prompt = authored.replace(/\[\[([^[\]\n]*)\]\]/g, (_m, inner: string) => {
    const w = oneLine(inner)
    if (!wordOk(w)) problem = 'blanks'
    right.push(w)
    return `[[${right.length}]]`
  })
  if (right.length === 0 || right.length > BLANKS_MAX) problem = 'blanks'
  const extra: string[] = []
  for (const d of distractors.map(oneLine).filter(Boolean)) {
    if (!wordOk(d) || right.includes(d)) problem ??= 'distractors'
    if (!extra.includes(d)) extra.push(d)
  }
  if (extra.length > DISTRACTORS_MAX) problem ??= 'distractors'
  const key = right.map((_w, i) => `r${i}`)
  const words = [...right.map((text, i) => ({ id: `r${i}`, text })), ...extra.map((text, i) => ({ id: `d${i}`, text }))].sort((a, b) =>
    a.text < b.text ? -1 : a.text > b.text ? 1 : a.id < b.id ? -1 : 1,
  )
  return { prompt, words, key, problem }
}
