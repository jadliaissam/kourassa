// The student's own points in a class (M11-T01b; backend: internal/engagement,
// docs/specs/engagement.md): off (nothing) or the total and the lines of the
// events worth more than 0. Never a classmate's number. Read again on
// engagement.changed (the professor's settings), membership.changed and a
// session's close (engagement/engagement-event.ts).
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { engagementKeys } from '../engagement/engagement-event'
import type { PointsLine } from '../workspace/engagement-api'

export interface MyEngagement {
  enabled: boolean
  total?: number
  breakdown?: PointsLine[]
}

export const myEngagementQuery = (classId: string) =>
  queryOptions({
    queryKey: engagementKeys.mine(classId),
    queryFn: async ({ signal }) => (await api.get<{ engagement: MyEngagement }>(`/app/me/classes/${encodeURIComponent(classId)}/engagement`, { signal })).engagement,
  })
