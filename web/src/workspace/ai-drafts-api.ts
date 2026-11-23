// AI question generation in a course's bank (M9-T04b; server: M9-T04a,
// docs/specs/ai.md "Question generation"). A generation is an AI request
// (202 {id}); when it settles, `ai.request_done {id}` on the professor's
// user: topic refetches the generations and the drafts (app/ai-api.ts).
// Nothing polls. Drafts live 7 days; nothing enters the bank without an
// accept, which creates one question tagged "IA".
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { Provider, AiRequestStatus } from '../app/ai-api'
import type { MessageKey } from '../i18n/messages'
import { invalidateBank, QUESTION_ERRORS, type Question, type QuestionChoice, type QuestionInput } from './questions-api'

/** The kinds a generation can ask for, in the form's order (word bags, matching and ordering are not generated). */
export const GEN_KINDS = ['single', 'multiple', 'true_false', 'numeric', 'short_text', 'cloze', 'essay', 'code'] as const
export type GenKind = (typeof GEN_KINDS)[number]

export const GEN_LANGUAGES = ['fr', 'ar', 'en'] as const
export type GenLanguage = (typeof GEN_LANGUAGES)[number]

/** The server's bounds. */
export const TOPIC_MAX = 500
export const COUNT_MAX = 10
export const TEXT_MAX = 30000
export const EXAMPLES_MAX = 3
export const GEN_TAGS_MAX = 8
export const PAGES_MAX = 20

/** The tag an accepted draft carries; the server adds it first, so the form leaves one tag less. */
export const AI_TAG = 'IA'

/** The tags without IA (whatever its case): the server adds it. */
export const withoutAiTag = (tags: string[]) => tags.filter((x) => x.toLocaleLowerCase('fr') !== AI_TAG.toLocaleLowerCase('fr'))

export const GEN_LEVELS = ['discovery', 'intermediate', 'advanced', 'mixed'] as const
export type GenLevel = (typeof GEN_LEVELS)[number]

/** Questions per kind (a zero is the same as absent); the total is 1 to COUNT_MAX. */
export type GenCounts = Partial<Record<GenKind, number>>

export interface GenerateInput {
  provider: Provider
  /** Optional when pages or a text are given. */
  topic?: string
  /** Pasted text (UX7-T04s), 30,000 characters with the pages'. */
  text?: string
  item_ids?: string[]
  /** 1 to 3 active bank questions as style examples. */
  example_ids?: string[]
  /** Per-kind counts, instead of `kinds` + `count`. */
  counts: GenCounts
  level?: GenLevel
  language: GenLanguage
  /** Extra tags (the server adds IA first). */
  tags?: string[]
  cite_source?: boolean
  avoid_duplicates?: boolean
  /** A class of this course whose org key may serve; left out: only the professor's own key. */
  class_id?: string
}

/** Where a running generation is: queued, the provider's call, or settled. No streaming: no count of drafts so far. */
export type GenStage = 'queued' | 'calling' | 'done'

export interface Generation {
  /** The AI request's id. */
  id: string
  topic: string
  kinds: GenKind[]
  count: number
  /** Per-kind counts; null for a generation made with the old shape. */
  counts: GenCounts | null
  language: GenLanguage
  level: GenLevel
  tags: string[]
  has_text: boolean
  source_words: number
  example_ids: string[]
  cite_source: boolean
  avoid_duplicates: boolean
  provider: Provider
  status: AiRequestStatus
  stage: GenStage
  error_code: string | null
  provider_code: string | null
  drafts: number
  /** Dropped in all: invalid answers and duplicates. */
  dropped: number
  dropped_invalid: number
  dropped_duplicate: number
  created_at: string
}

/** A draft's automatic review (UX7-T05s): the worst of its checks, duplicate over off_source over review over ready. */
export type AiDraftStatus = 'ready' | 'review' | 'duplicate' | 'off_source'
export const AI_DRAFT_STATUSES: readonly AiDraftStatus[] = ['ready', 'review', 'duplicate', 'off_source']

/** One automatic check; `code` names it (the UI words it), `detail` is the server's short English note. */
export interface AiDraftCheck {
  code: string
  level: 'ok' | 'warn'
  detail?: string
}

/** The live drafts per status, whatever the list's filter. */
export type AiDraftCounts = Record<AiDraftStatus, number>

export interface AiDraft {
  id: string
  request_id: string | null
  kind: GenKind
  prompt_md: string
  choices: QuestionChoice[]
  value: boolean | null
  number: number | null
  tolerance: number
  accepted: string[]
  /** cloze: the prompt with its numbered blanks is `prompt_md`; the blanks as the form reads them. */
  blanks: { kind: 'text' | 'list'; accepted?: string[]; options?: { text: string; correct: boolean }[] }[]
  partial_credit: boolean
  /** essay (0: no limit). */
  max_words: number
  /** code. */
  language: string
  /** essay and code: notes for the grader. */
  guidance: string
  points: number
  tags: string[]
  source_quote: string | null
  created_at: string
  expires_at: string
  status: AiDraftStatus
  checks: AiDraftCheck[]
  /** The course page whose Markdown holds the quote (null: pasted text, a deleted page, or no quote), with its titles. */
  source_item_id: string | null
  source_item_title: string | null
  source_section_title: string | null
  source_chapter_title: string | null
  /** A regeneration of this draft is queued or running. */
  regenerating: boolean
}

const course = (courseId: string) => `/app/courses/${encodeURIComponent(courseId)}/ai`

export const generationsKey = (courseId: string) => ['ai', 'generations', courseId] as const
export const draftsKey = (courseId: string) => ['ai', 'drafts', courseId] as const

export const generationsQuery = (courseId: string) =>
  queryOptions({
    queryKey: generationsKey(courseId),
    queryFn: async ({ signal }) => (await api.get<{ generations: Generation[] }>(`${course(courseId)}/generations`, { signal })).generations,
    retry: false,
  })

export const draftsQuery = (courseId: string) =>
  queryOptions({
    queryKey: draftsKey(courseId),
    queryFn: async ({ signal }) => (await api.get<{ drafts: AiDraft[] }>(`${course(courseId)}/drafts`, { signal })).drafts,
    retry: false,
  })

/** The drafts with the count per status; `status` narrows the list, not the counts. */
export const draftsWithCountsQuery = (courseId: string, status?: AiDraftStatus) =>
  queryOptions({
    queryKey: [...draftsKey(courseId), 'counts', status ?? 'all'] as const,
    queryFn: async ({ signal }) =>
      await api.get<{ drafts: AiDraft[]; counts: AiDraftCounts }>(`${course(courseId)}/drafts${status ? `?status=${status}` : ''}`, { signal }),
    retry: false,
  })

/** Stops a queued or running generation; the provider's call is not interrupted, its drafts are not kept. 409 not_cancelable once settled. */
export async function cancelGeneration(qc: QueryClient, courseId: string, generationId: string) {
  await api.post(`${course(courseId)}/generations/${encodeURIComponent(generationId)}/cancel`)
  await qc.invalidateQueries({ queryKey: generationsKey(courseId) })
}

export async function generateQuestions(qc: QueryClient, courseId: string, input: GenerateInput) {
  const res = await api.post<{ id: string; status: AiRequestStatus }>(`${course(courseId)}/generate`, input)
  await qc.invalidateQueries({ queryKey: generationsKey(courseId) })
  // The request counts at once in the usage card.
  void qc.invalidateQueries({ queryKey: ['ai', 'usage'] })
  return res
}

/** Accepts a draft as generated (no body) or as edited (the bank's body without kind). */
export async function acceptDraft(qc: QueryClient, courseId: string, draftId: string, edited?: QuestionInput) {
  const path = `${course(courseId)}/drafts/${encodeURIComponent(draftId)}/accept`
  const { question } = await api.post<{ question: Question }>(path, edited)
  qc.setQueryData<AiDraft[]>(draftsKey(courseId), (old) => old?.filter((d) => d.id !== draftId))
  await Promise.all([qc.invalidateQueries({ queryKey: draftsKey(courseId) }), invalidateBank(qc, courseId)])
  return question
}

export async function discardDraft(qc: QueryClient, courseId: string, draftId: string) {
  await api.delete(`${course(courseId)}/drafts/${encodeURIComponent(draftId)}`)
  qc.setQueryData<AiDraft[]>(draftsKey(courseId), (old) => old?.filter((d) => d.id !== draftId))
  await qc.invalidateQueries({ queryKey: draftsKey(courseId) })
}

/** A draft as the question form's starting point (the fields a generated kind has). */
export const questionOfDraft = (d: AiDraft): Question => ({
  id: d.id,
  kind: d.kind,
  prompt_md: d.prompt_md,
  choices: d.choices,
  partial_credit: d.partial_credit,
  blanks: d.blanks,
  value: d.value,
  number: d.number,
  tolerance: d.tolerance,
  accepted: d.accepted,
  distractors: [],
  pairs: [],
  items: [],
  max_words: d.max_words,
  language: d.language,
  guidance: d.guidance,
  points: d.points,
  tags: [],
  created_at: d.created_at,
  updated_at: d.created_at,
  retired_at: null,
})

/** The start's refusals (POST …/ai/generate). */
export const GENERATE_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_topic: 'aiGen.error.topic',
  invalid_source: 'aiGen.error.source',
  invalid_examples: 'aiGen.error.examples',
  invalid_level: 'aiGen.error.level',
  invalid_counts: 'aiGen.error.count',
  invalid_tags: 'aiGen.error.genTags',
  not_cancelable: 'aiGen.error.notCancelable',
  invalid_count: 'aiGen.error.count',
  invalid_kinds: 'aiGen.error.kinds',
  invalid_language: 'aiGen.error.language',
  invalid_provider: 'aiGen.error.provider',
  invalid_items: 'aiGen.error.items',
  materials_too_long: 'aiGen.error.materialsTooLong',
  invalid_class: 'aiGen.error.class',
  ai_no_key: 'aiGen.error.noKey',
  ai_busy: 'ai.test.busy',
  ai_rate_limited: 'ai.usage.rateLimited',
  ai_cap_reached: 'ai.usage.capReached',
  ai_budget_reached: 'ai.usage.budgetReached',
  ai_unsupported: 'aiGen.error.unsupported',
  ai_unavailable: 'ai.keys.unavailable',
  not_found: 'aiGen.error.courseGone',
}

/** Cancel errors: a 404 is a generation that is gone, not the course. */
export const CANCEL_ERRORS: Partial<Record<string, MessageKey>> = { ...GENERATE_ERRORS, not_found: 'aiGen.error.genGone' }

/** Why a generation failed (its error_code). */
export const GENERATION_FAILURES: Partial<Record<string, MessageKey>> = {
  ai_key_rejected: 'ai.test.error.keyRejected',
  ai_provider_busy: 'ai.test.error.providerBusy',
  ai_provider_error: 'ai.test.error.providerError',
  ai_bad_output: 'ai.test.error.badOutput',
  ai_address_refused: 'ai.test.error.addressRefused',
  ai_no_key: 'aiGen.failure.noKey',
  ai_key_unreadable: 'ai.test.error.keyUnreadable',
  ai_timeout: 'ai.test.error.timeout',
  ai_unsupported: 'ai.test.error.unsupported',
  ai_course_gone: 'aiGen.failure.courseGone',
}

/** An accept's or a discard's refusals. */
export const DRAFT_ERRORS: Partial<Record<string, MessageKey>> = {
  ...QUESTION_ERRORS,
  invalid_tags: 'aiGen.error.tags',
  invalid_kind: 'aiGen.error.kind',
  not_found: 'aiGen.error.draftGone',
}

/** Asks for another version of one draft; it replaces the draft when the request settles (`ai.request_done`). 202 {id, status}. */
export async function regenerateDraft(qc: QueryClient, courseId: string, draftId: string, key?: { provider: Provider; class_id?: string }) {
  const res = await api.post<{ id: string; status: AiRequestStatus }>(`${course(courseId)}/drafts/${encodeURIComponent(draftId)}/regenerate`, key)
  await qc.invalidateQueries({ queryKey: draftsKey(courseId) })
  void qc.invalidateQueries({ queryKey: ['ai', 'usage'] })
  return res
}

/** Accepts the ready drafts as generated (50 at most): the count accepted and the ids that could not be. */
export async function acceptReadyDrafts(qc: QueryClient, courseId: string) {
  const res = await api.post<{ accepted: number; failed: string[] }>(`${course(courseId)}/drafts/accept-ready`)
  await Promise.all([qc.invalidateQueries({ queryKey: draftsKey(courseId) }), invalidateBank(qc, courseId)])
  return res
}

/** Discards every live draft of the course, or of one generation. */
export async function discardAllDrafts(qc: QueryClient, courseId: string, generationId?: string) {
  const res = await api.delete<{ discarded: number }>(`${course(courseId)}/drafts${generationId ? `?generation=${encodeURIComponent(generationId)}` : ''}`)
  await qc.invalidateQueries({ queryKey: draftsKey(courseId) })
  return res
}
