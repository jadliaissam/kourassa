// The student's own points in a class (M11-T01b; backend: internal/engagement,
// docs/specs/engagement.md): off (nothing) or the total and the lines of the
// events worth more than 0. Never a classmate's number. Read again on
// engagement.changed (the professor's settings), membership.changed and a
// session's close (engagement/engagement-event.ts).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { engagementKeys } from '../engagement/engagement-event'
import type { EarnedBadge, PointsLine } from '../workspace/engagement-api'

export interface MyEngagement {
  enabled: boolean
  total?: number
  breakdown?: PointsLine[]
  /** The student's own badges, earliest first (M11-T02). */
  badges?: EarnedBadge[]
}

export const myEngagementQuery = (classId: string) =>
  queryOptions({
    queryKey: engagementKeys.mine(classId),
    queryFn: async ({ signal }) => (await api.get<{ engagement: MyEngagement }>(`/app/me/classes/${encodeURIComponent(classId)}/engagement`, { signal })).engagement,
  })

export interface LeaderboardRow {
  rank: number
  name: string
  points: number
  me: boolean
}

/**
 * The leaderboard as the student may see it (M11-T02a): off (nothing); on and
 * not joined (their own points, no rank, no names); joined (the top 10 and
 * their rank).
 */
export interface Leaderboard {
  enabled: boolean
  opted_in?: boolean
  points?: number
  rank?: number
  top?: LeaderboardRow[]
}

const lbBase = (classId: string) => `/app/me/classes/${encodeURIComponent(classId)}/engagement/leaderboard`

export const leaderboardQuery = (classId: string) =>
  queryOptions({
    queryKey: engagementKeys.leaderboard(classId),
    queryFn: async ({ signal }) =>
      (await api.get<{ leaderboard: Leaderboard }>(`/app/me/classes/${encodeURIComponent(classId)}/leaderboard`, { signal })).leaderboard,
  })

/** Joins or leaves; the answer is the board after the change. */
export async function setLeaderboardOptin(qc: QueryClient, classId: string, optin: boolean) {
  const { leaderboard } = await api.put<{ leaderboard: Leaderboard }>(lbBase(classId), { optin })
  qc.setQueryData(engagementKeys.leaderboard(classId), leaderboard)
  return leaderboard
}
