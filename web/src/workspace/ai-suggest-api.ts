// AI grading suggestions in the speed graders (M9-T05b; server: M9-T05a,
// docs/specs/ai.md "Grading suggestions"). "Suggérer" starts an AI request
// (202 {id}) on one student's assignment or one attempt's answer; when it
// settles, `ai.request_done {id}` on the professor's user: topic refetches
// the lists (app/ai-api.ts). Nothing polls. A suggestion is a draft for the
// professor only (kept 7 days): "Appliquer" fills the grading form, and the
// grader's usual save follows; nothing here writes a grade.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { AiRequestStatus, Provider } from '../app/ai-api'
import type { MessageKey } from '../i18n/messages'
import type { GradeDraft } from './grader'
import type { AttachedRubric } from './rubrics-api'

export interface SuggestedCriterion {
  criterion_id: string
  level_id: string
  comment: string
}

export interface Suggestion {
  /** The AI request's id. */
  id: string
  member_id: string
  /** An answer's (a quiz question's suggestion); null for an assignment's. */
  attempt_id: string | null
  question_id: string | null
  provider: Provider
  status: AiRequestStatus
  error_code: string | null
  provider_code: string | null
  language: string
  created_at: string
  finished_at: string | null
  expires_at: string
  /** The submission's revision it was made with (an assignment's). */
  submission_rev: number | null
  /** The item's points it was made with. */
  max_points: number | null
  /** The rubric snapshot it was made with; null: plain points. */
  rubric: { source_id: string; attached_at: string } | null
  /** Null until done, and with a rubric until every criterion has a level. */
  points: number | null
  criteria: SuggestedCriterion[] | null
  dropped: number
  comment: string | null
}

/** Where a grader's suggestions live: an assignment's students, or a quiz question's answers. */
export type SuggestTarget = { kind: 'assignment'; classId: string; assignmentId: string } | { kind: 'question'; classId: string; quizId: string; questionId: string }

const cls = (classId: string) => `/app/classes/${encodeURIComponent(classId)}`

export const suggestionsKey = (t: SuggestTarget) =>
  t.kind === 'assignment' ? (['ai', 'suggestions', t.classId, 'assignment', t.assignmentId] as const) : (['ai', 'suggestions', t.classId, 'question', t.quizId, t.questionId] as const)

const listPath = (t: SuggestTarget) =>
  t.kind === 'assignment'
    ? `${cls(t.classId)}/assignments/${encodeURIComponent(t.assignmentId)}/ai/suggestions`
    : `${cls(t.classId)}/quizzes/${encodeURIComponent(t.quizId)}/questions/${encodeURIComponent(t.questionId)}/ai/suggestions`

/** A row's id in the grader (a member for an assignment, an attempt for a question). */
export const startPath = (t: SuggestTarget, rowId: string) =>
  t.kind === 'assignment'
    ? `${cls(t.classId)}/assignments/${encodeURIComponent(t.assignmentId)}/grades/${encodeURIComponent(rowId)}/ai/suggest`
    : `${cls(t.classId)}/quizzes/${encodeURIComponent(t.quizId)}/attempts/${encodeURIComponent(rowId)}/grades/${encodeURIComponent(t.questionId)}/ai/suggest`

export const suggestionsQuery = (t: SuggestTarget) =>
  queryOptions({
    queryKey: suggestionsKey(t),
    queryFn: async ({ signal }) => (await api.get<{ suggestions: Suggestion[] }>(listPath(t), { signal })).suggestions,
    retry: false,
  })

/** The grader row a suggestion belongs to (its member, or its attempt). */
export const rowIdOf = (t: SuggestTarget, s: Suggestion) => (t.kind === 'assignment' ? s.member_id : (s.attempt_id ?? ''))

export async function startSuggestion(qc: QueryClient, t: SuggestTarget, rowId: string, provider: Provider) {
  const res = await api.post<{ id: string; status: AiRequestStatus }>(startPath(t, rowId), { provider })
  await qc.invalidateQueries({ queryKey: suggestionsKey(t) })
  // The request counts at once in the usage card.
  void qc.invalidateQueries({ queryKey: ['ai', 'usage'] })
  return res
}

/** Why a suggestion cannot be applied to the form as it stands now (null: it can). */
export type Staleness = 'rubric' | 'points' | null

/** The suggestion was made with another rubric snapshot (or none) or other points than the grader's now. */
export function staleness(s: Suggestion, rubric: AttachedRubric | null, max: number): Staleness {
  if ((s.rubric === null) !== (rubric === null)) return 'rubric'
  // The snapshot's identity: compared as instants (the two answers may not print them alike).
  if (s.rubric && rubric && (s.rubric.source_id !== rubric.source_id || Date.parse(s.rubric.attached_at) !== Date.parse(rubric.attached_at))) return 'rubric'
  if (s.max_points !== null && Math.abs(s.max_points - max) > 0.001) return 'points'
  return null
}

/**
 * The form filled with a done suggestion: with a rubric, each suggested level
 * and its comment over what the form holds (a criterion the AI left out
 * keeps the professor's level and note; criteria the rubric no longer holds,
 * or a level not its own, are left out), the suggested criteria's overrides
 * cleared; else the points; and the overall comment when the AI wrote one.
 * Touched: the grader's usual save sends it (never this function).
 */
export function appliedDraft(d: GradeDraft, s: Suggestion, rubric: AttachedRubric | null, num: (n: number) => string): GradeDraft {
  // An empty comment from the AI never blanks the professor's.
  const comment = s.comment?.trim() ? s.comment : d.comment
  if (s.rubric && rubric) {
    const levels = { ...d.levels }
    const notes = { ...d.notes }
    for (const c of s.criteria ?? []) {
      const crit = rubric.criteria.find((x) => x.id === c.criterion_id)
      if (!crit || !crit.levels.some((l) => l.id === c.level_id)) continue
      levels[crit.id] = c.level_id
      if (c.comment.trim()) notes[crit.id] = c.comment
    }
    // A suggested criterion takes its level's points (no override); the others keep theirs.
    const overrides = Object.fromEntries(Object.entries(d.overrides).filter(([id]) => !(s.criteria ?? []).some((c) => c.criterion_id === id && levels[id] === c.level_id)))
    return { ...d, mode: 'rubric', levels, notes, overrides, comment, touched: true }
  }
  return { ...d, mode: 'points', points: s.points === null ? d.points : num(s.points), comment, touched: true }
}

/** The start's refusals (POST …/ai/suggest). */
export const SUGGEST_ERRORS: Partial<Record<string, MessageKey>> = {
  no_text: 'aiSuggest.noText',
  not_manual: 'aiSuggest.error.notManual',
  attempt_open: 'aiSuggest.error.attemptOpen',
  class_read_only: 'aiSuggest.error.readOnly',
  invalid_provider: 'aiGen.error.provider',
  ai_no_key: 'aiSuggest.error.noKey',
  ai_busy: 'ai.test.busy',
  ai_rate_limited: 'ai.usage.rateLimited',
  ai_cap_reached: 'ai.usage.capReached',
  ai_budget_reached: 'ai.usage.budgetReached',
  ai_unsupported: 'aiSuggest.error.unsupported',
  ai_unavailable: 'ai.keys.unavailable',
  read_only_impersonation: 'aiSuggest.error.impersonation',
  not_found: 'aiSuggest.error.gone',
}

/** Why a suggestion failed (its error_code). */
export const SUGGESTION_FAILURES: Partial<Record<string, MessageKey>> = {
  ai_key_rejected: 'ai.test.error.keyRejected',
  ai_provider_busy: 'ai.test.error.providerBusy',
  ai_provider_error: 'ai.test.error.providerError',
  ai_bad_output: 'ai.test.error.badOutput',
  ai_address_refused: 'ai.test.error.addressRefused',
  ai_no_key: 'aiSuggest.failure.noKey',
  ai_key_unreadable: 'ai.test.error.keyUnreadable',
  ai_timeout: 'ai.test.error.timeout',
  ai_unsupported: 'aiSuggest.failure.unsupported',
  ai_target_gone: 'aiSuggest.failure.targetGone',
  ai_no_text: 'aiSuggest.failure.noText',
  class_read_only: 'aiSuggest.failure.readOnly',
}
