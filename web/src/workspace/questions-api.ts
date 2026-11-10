// A course's question bank (M3-T01): the choice types (backend:
// internal/courses/questions.go, docs/specs/questions.md).
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'

export type QuestionKind = 'single' | 'multiple' | 'true_false' | 'numeric' | 'short_text'
export const QUESTION_KINDS: QuestionKind[] = ['single', 'multiple', 'true_false', 'numeric', 'short_text']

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
  points: number
  tags: string[]
  created_at: string
  updated_at: string
}

/** A question in the bank's list: the start of its prompt, no choices. */
export interface QuestionRow {
  id: string
  kind: QuestionKind
  excerpt: string
  points: number
  tags: string[]
  updated_at: string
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

const bank = (courseId: string) => `/app/courses/${encodeURIComponent(courseId)}/questions`

export interface BankFilter {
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
    queryKey: [...bankKey(courseId), filter.tag ?? '', filter.kind ?? ''] as const,
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams()
      if (filter.tag) qs.set('tag', filter.tag)
      if (filter.kind) qs.set('kind', filter.kind)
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
  invalid_points: 'questions.error.points',
  invalid_tags: 'questions.error.tags',
  too_many: 'questions.error.tooMany',
  not_found: 'questions.error.gone',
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
    .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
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
