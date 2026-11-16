import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { myClassQuery } from '../auth/student-classes-api'
import { useTimeZone } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'

/**
 * A student's class page (and its items, labs, quiz review): its dates in
 * the zone of the class's org (M7-T09), from the class read the page makes
 * anyway. Until it answers, or when it fails (a class no longer theirs), the
 * account's zone: a student account belongs to one org, the class's.
 */
export function ClassTimeZone({ classId, children }: { classId: string; children: ReactNode }) {
  const cls = useQuery(myClassQuery(classId))
  const account = useTimeZone()
  return <TimeZoneProvider timeZone={cls.data?.timezone ?? account}>{children}</TimeZoneProvider>
}
