import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { myClassQuery } from '../auth/student-classes-api'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'

/**
 * A student's class page (and its items, labs, quizzes): its dates in the
 * zone of the class's org (M7-T09), from the class read the page makes
 * anyway; none while it loads (dates wait, never shown in another zone).
 */
export function ClassTimeZone({ classId, children }: { classId: string; children: ReactNode }) {
  const cls = useQuery(myClassQuery(classId))
  return <TimeZoneProvider timeZone={cls.data?.timezone}>{children}</TimeZoneProvider>
}
