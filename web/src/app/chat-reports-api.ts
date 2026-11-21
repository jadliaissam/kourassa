// The reports review (UX3-T06): one report in context, the recent decisions
// and the decision itself. Server: docs/specs/chat.md "Moderation v2 (UX3-T04s)".
// Types live in chat-api.ts.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { zonedDayStart } from '../i18n/format'
import { chatMessagesKey, type ChatReport, type RecentDecision, type ReportDecision, type ReportDecisionInput, type ReportKind, type ReportReview } from './chat-api'

const enc = encodeURIComponent

export const REPORT_KINDS: ReportKind[] = ['disrespectful', 'spam', 'cheating', 'personal_data', 'other']

/** A report without a kind reads as "other" (reports made before the enum). */
export const kindOf = (r: Pick<ChatReport, 'kind'>): ReportKind => r.kind ?? 'other'

/** The details the reporter wrote, whichever field carries them. */
export const detailsOf = (r: Pick<ChatReport, 'details' | 'reason'>): string => (r.details ?? r.reason ?? '').trim()

/** Context messages shown on each side of the reported one. */
export const REVIEW_CONTEXT = 2

export const chatReportReviewKey = (classId: string, reportId: string) => ['classes', 'chat-reports', classId, 'review', reportId] as const

/** `GET .../chat/reports/{reportId}`: the report in context with the author's history and the semester's stats. */
export const chatReportReviewQuery = (classId: string, reportId: string) =>
  queryOptions({
    queryKey: chatReportReviewKey(classId, reportId),
    queryFn: ({ signal }) => api.get<ReportReview>(`/app/classes/${enc(classId)}/chat/reports/${enc(reportId)}?limit=${REVIEW_CONTEXT}`, { signal }),
    retry: false,
  })

export const DECISIONS_PAGE = 10

export const chatDecisionsKey = (classId: string) => ['classes', 'chat-reports', classId, 'decisions'] as const

/** The query string of a page of recent decisions; the cursor is URL-encoded (a timestamp holds `+` and `:`). */
export function decisionsPath(classId: string, cursor?: { before_at: string; before: string }, limit = DECISIONS_PAGE): string {
  const q = new URLSearchParams({ limit: String(limit) })
  if (cursor) {
    q.set('before_at', cursor.before_at)
    q.set('before', cursor.before)
  }
  return `/app/classes/${enc(classId)}/chat/decisions?${q}`
}

export interface DecisionsPage {
  decisions: RecentDecision[]
  more: boolean
}

/** Recent decisions, newest first, keyset on the last row's decision time and report id ("Voir plus"). */
export const chatDecisionsQuery = (classId: string) =>
  infiniteQueryOptions({
    queryKey: chatDecisionsKey(classId),
    queryFn: ({ pageParam, signal }) => api.get<DecisionsPage>(decisionsPath(classId, pageParam || undefined), { signal }),
    initialPageParam: null as { before_at: string; before: string } | null,
    getNextPageParam: (last) => {
      const row = last.decisions.at(-1)
      return last.more && row ? { before_at: row.decision.at, before: row.report_id } : undefined
    },
  })

export interface DecisionResult {
  id: string
  handled_at: string
  decision: ReportDecision
}

/** What a decision touches besides the report: the reported message's channel and the author's DM (the warning), when its id is known. */
export interface DecisionTarget {
  id: string
  channelId: string
  dmChannelId?: string
}

/** `POST .../chat/reports/{reportId}/decision`: once per report; the lists, the review, the members and the channels it changed are read again. */
export async function decideReport(qc: QueryClient, classId: string, target: DecisionTarget, input: ReportDecisionInput): Promise<DecisionResult> {
  const { report } = await api.post<{ report: DecisionResult }>(`/app/classes/${enc(classId)}/chat/reports/${enc(target.id)}/decision`, input)
  await qc.invalidateQueries({ queryKey: ['classes', 'chat-reports', classId] })
  void qc.invalidateQueries({ queryKey: ['classes', 'chat-dms'] })
  void qc.invalidateQueries({ queryKey: ['classes', 'members', classId] })
  void qc.invalidateQueries({ queryKey: ['classes', 'member', classId] })
  void qc.invalidateQueries({ queryKey: chatMessagesKey(target.channelId) })
  if (target.dmChannelId) void qc.invalidateQueries({ queryKey: chatMessagesKey(target.dmChannelId) })
  return report
}

/** The refusals of a decision, told in the review; a code not listed reads as the shared message. */
export const DECISION_ERRORS: Partial<Record<string, MessageKey>> = {
  already_handled: 'chat.review.error.alreadyHandled',
  chat_disabled: 'chat.review.error.chatDisabled',
  author_unavailable: 'chat.review.error.authorUnavailable',
  invalid_decision: 'chat.review.error.invalidDecision',
  invalid_until: 'chat.review.error.invalidUntil',
  invalid_body: 'chat.error.body',
  class_read_only: 'chat.error.readOnly',
  read_only_impersonation: 'errors.readOnlyImpersonation',
  not_found: 'chat.error.notFound',
}

/** A mute's end the server takes: in the future, at most 366 days away. */
export function muteEndOk(end: string | null, now: Date): boolean {
  if (end === null) return false
  const t = Date.parse(end)
  return t > now.getTime() && t <= now.getTime() + 366 * 86_400_000
}

export type MuteChoice = 'h24' | 'd7' | 'date'

/** The end of a mute asked for: 24 h or 7 days from `now`, or the start of the day after a chosen day (the org's zone). */
export function muteUntil(choice: MuteChoice, now: Date, day: string, timeZone: string): string | null {
  if (choice === 'h24') return new Date(now.getTime() + 24 * 3600_000).toISOString()
  if (choice === 'd7') return new Date(now.getTime() + 7 * 24 * 3600_000).toISOString()
  // A chosen day is the last day of the mute: it ends when that day does.
  return zonedDayStart(day, timeZone, 1)?.toISOString() ?? null
}

/** "Salma Bennani" as "Salma B." (the artboard's short name). */
export function shortName(name: string): string {
  const parts = name.trim().split(/\s+/)
  const last = parts.length > 1 ? parts.at(-1) : undefined
  return last ? `${parts[0]} ${[...last][0]}.` : (parts[0] ?? '')
}

