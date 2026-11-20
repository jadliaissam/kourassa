// The professor's side of a class's points (M11-T01b; backend:
// internal/engagement, docs/specs/engagement.md): the settings (switch and
// the rules over the fixed catalogue of events) and every member's total and
// breakdown. Points never count in grades.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { engagementKeys } from '../engagement/engagement-event'

/** The events of the catalogue in screen order (the server's `kinds`). */
export const ENGAGEMENT_KINDS = [
  'attendance_present',
  'attendance_late',
  'quiz_submitted',
  'quiz_pass',
  'lab_on_time',
  'assignment_on_time',
  'material_done',
  'participation_plus',
  'participation_minus',
] as const
export type EngagementKind = (typeof ENGAGEMENT_KINDS)[number]

/** An event's points, 0 (not counted) to 100. */
export type EngagementRules = Record<EngagementKind, number>

/** An event's name as it reads in a test id (kebab-case). */
export const kindId = (k: EngagementKind) => k.replaceAll('_', '-')

export const POINTS_MIN = 0
export const POINTS_MAX = 100

/** What enabling offers (as the server's preset); the professor edits it before saving. */
export const ENGAGEMENT_PRESET: EngagementRules = {
  attendance_present: 2,
  attendance_late: 1,
  quiz_submitted: 3,
  quiz_pass: 2,
  lab_on_time: 3,
  assignment_on_time: 3,
  material_done: 1,
  participation_plus: 1,
  participation_minus: 0,
}

export interface EngagementSettings {
  enabled: boolean
  /** The leaderboard switch (M11-T02): students may opt in while it is on. */
  leaderboard: boolean
  rules: EngagementRules
  updated_at: string | null
}

/** One event of a member's points: how many times, the rule's points each, and the product (negative for participation_minus). */
export interface PointsLine {
  kind: EngagementKind
  count: number
  each: number
  points: number
}

/** The fixed catalogue of badges, in display order (the server's `badge_kinds`). */
export const BADGES = ['first_checkin', 'steady_5', 'quiz_ace', 'on_time_3', 'reader', 'participant'] as const
export type BadgeKind = (typeof BADGES)[number]

export interface EarnedBadge {
  badge: BadgeKind
  earned_at: string
}

export interface MemberPoints {
  member_id: string
  total: number
  breakdown: PointsLine[]
  /** The member's badges and leaderboard opt-in (M11-T02; the professor sees both whatever the opt-in). */
  badges?: EarnedBadge[]
  leaderboard_optin?: boolean
}

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/engagement`

export const engagementQuery = (classId: string) =>
  queryOptions({
    queryKey: engagementKeys.settings(classId),
    queryFn: async ({ signal }) => (await api.get<{ engagement: EngagementSettings; preset: EngagementRules }>(base(classId), { signal })).engagement,
  })

/** Every active member's points (by member id); read once, refreshed with the settings (engagement.changed) and a session's close. */
export const classPointsQuery = (classId: string, enabled = true) =>
  queryOptions({
    queryKey: engagementKeys.points(classId),
    queryFn: async ({ signal }) => (await api.get<{ enabled: boolean; members: MemberPoints[] }>(`${base(classId)}/points`, { signal })).members,
    enabled,
  })

/**
 * Saves some of the settings (an absent one is kept; the rules are sent whole);
 * the answer replaces the cached settings and every points read is refreshed.
 */
export async function saveEngagement(qc: QueryClient, classId: string, change: { enabled?: boolean; leaderboard?: boolean; rules?: EngagementRules }) {
  const { engagement } = await api.put<{ engagement: EngagementSettings }>(base(classId), change)
  qc.setQueryData(engagementKeys.settings(classId), engagement)
  await qc.invalidateQueries({ queryKey: engagementKeys.all(classId) })
  return engagement
}

/** Arabic-Indic (٠–٩) and Eastern Arabic-Indic (۰–۹) digits as Latin ones. */
const latinDigits = (v: string) => v.replace(/[٠-٩۰-۹]/g, (d) => String(d.charCodeAt(0) & 0xf))

/** A typed rule: its whole number from 0 to 100, or NaN (empty, a fraction, a sign, out of range). */
export function parsePoints(draft: string): number {
  const v = latinDigits(draft.trim())
  if (!/^\d+$/.test(v)) return Number.NaN
  const n = Number(v)
  return n >= POINTS_MIN && n <= POINTS_MAX ? n : Number.NaN
}

/**
 * Removes a member's badge (the owner; audited). The next sweep awards it
 * again when its condition still holds. The points read, which carries the
 * badges, is read again.
 */
export async function removeBadge(qc: QueryClient, classId: string, memberId: string, badge: BadgeKind) {
  await api.delete(`/app/classes/${encodeURIComponent(classId)}/members/${encodeURIComponent(memberId)}/badges/${badge}`)
  await qc.invalidateQueries({ queryKey: engagementKeys.points(classId) })
}
