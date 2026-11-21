// The class overview read (UX2-T01s; docs/specs/class-overview.md): the tab
// counts and the room for the class header. The dashboard (UX2-T03) reads
// the rest of the same answer.
import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api } from '../api/client'

export interface ClassOverviewCounts {
  /** The Discussion tab's count (the owner's unread messages, summed and capped at 100). */
  unread: number
  /** Active members (the Étudiants tab). */
  students: number
  pending_requests: number
  /** Copies waiting for a grade (the Devoirs tab's alert pill). */
  to_grade: number
  materials: number
  quizzes: number
  assignments: number
  labs: number
  drafts: number
}

export interface ClassOverview {
  server_time: string
  /** Why the class is read-only: `class_archived`, `org_archived`, or empty. */
  read_only: string
  /** The class's usual room (the timetable's), or null. */
  room: string | null
  counts: ClassOverviewCounts
}

// Under the class: switching org drops it with the rest of 'classes'.
export const overviewKey = (classId: string) => ['classes', 'overview', classId] as const

export const overviewQuery = (classId: string) =>
  queryOptions({
    queryKey: overviewKey(classId),
    queryFn: ({ signal }) => api.get<ClassOverview>(`/app/classes/${encodeURIComponent(classId)}/overview`, { signal }),
  })

/** How long the overview waits for more invalidations before it is read again (a burst is one read). */
export const OVERVIEW_COALESCE_MS = 300

/**
 * Keeps the overview's counts right: whenever another query of this class is
 * invalidated (a member approved, an assignment graded, a session closed…)
 * or the chat's totals are (a message arrives, a channel is read), the
 * overview is read again, once for a burst. Every mutation and realtime event
 * already invalidates the lists it changes, so none of them needs to know
 * about the counts. A window focus refetches it too (the query default).
 */
export function useRefreshOverviewOnChange(classId: string) {
  const qc = useQueryClient()
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const off = qc.getQueryCache().subscribe((event) => {
      if (event.type !== 'updated' || event.action.type !== 'invalidate') return
      const key = event.query.queryKey
      const ofClass = key[0] === 'classes' && key[1] !== 'overview' && key.includes(classId)
      const chatTotals = key[0] === 'chat' && key[1] === 'unread'
      if (!ofClass && !chatTotals) return
      clearTimeout(timer)
      timer = setTimeout(() => void qc.invalidateQueries({ queryKey: overviewKey(classId) }), OVERVIEW_COALESCE_MS)
    })
    return () => {
      off()
      clearTimeout(timer)
    }
  }, [qc, classId])
}
