import { useQuery } from '@tanstack/react-query'
import { meQuery } from '../auth/session'
import { overviewQuery } from '../workspace/overview-api'
import type { SchoolClass } from '../workspace/classes-api'

/**
 * Whether the professor's writes on the class's attendance are refused: an
 * impersonation, an archived class, or a class the server reports read-only
 * (archived org, deactivated owner). The server refuses them too; the screen
 * does not offer them.
 */
export function useAttendanceReadOnly(cls: SchoolClass): boolean {
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const overview = useQuery(overviewQuery(cls.id)).data
  return impersonating || cls.archived_at !== null || Boolean(overview?.read_only)
}
