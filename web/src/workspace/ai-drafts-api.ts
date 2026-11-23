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

/** The kinds a generation can ask for (word bags, essays and code are not generated). */
export const GEN_KINDS = ['single', 'multiple', 'true_false', 'numeric', 'short_text'] as const
export type GenKind = (typeof GEN_KINDS)[number]

export const GEN_LANGUAGES = ['fr', 'ar', 'en'] as const
export type GenLanguage = (typeof GEN_LANGUAGES)[number]

/** The server's bounds. */
export const TOPIC_MAX = 500
export const COUNT_MAX = 10
export const PAGES_MAX = 20

/** The tag an accepted draft carries; the server adds it first, so the form leaves one tag less. */
export const AI_TAG = 'IA'

/** The tags without IA (whatever its case): the server adds it. */
export const withoutAiTag = (tags: string[]) => tags.filter((x) => x.toLocaleLowerCase('fr') !== AI_TAG.toLocaleLowerCase('fr'))

export interface GenerateInput {
  provider: Provider
  topic: string
  item_ids: string[]
  kinds: GenKind[]
  count: number
  language: GenLanguage
  /** A class of this course whose org key may serve; left out: only the professor's own key. */
  class_id?: string
}

export interface Generation {
  /** The AI request's id. */
  id: string
  topic: string
  kinds: GenKind[]
  count: number
  language: GenLanguage
  provider: Provider
  status: AiRequestStatus
  error_code: string | null
  provider_code: string | null
  drafts: number
  dropped: number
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
  partial_credit: false,
  value: d.value,
  number: d.number,
  tolerance: d.tolerance,
  accepted: d.accepted,
  distractors: [],
  pairs: [],
  items: [],
  max_words: 0,
  language: '',
  guidance: '',
  points: d.points,
  tags: [],
  created_at: d.created_at,
  updated_at: d.created_at,
  retired_at: null,
})

/** The start's refusals (POST …/ai/generate). */
export const GENERATE_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_topic: 'aiGen.error.topic',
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
