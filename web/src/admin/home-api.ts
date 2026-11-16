// Admin console: the home page. Server side: backend/internal/adminhome.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'
import type { AuditEntry } from './professors-api'

export interface AdminHome {
  generated_at: string
  system: {
    revision: string
    ws_connections: number
    /** null until backups exist (M0-T22). */
    backup: { at: string; bytes: number } | null
    /** Measured at most once a minute. */
    storage: {
      measured_at: string
      db_bytes: number
      files: number
      file_bytes: number
      top_orgs: { org_id: string; org_name: string; files: number; bytes: number }[]
      top_professors: { account_id: string; display_name: string; files: number; bytes: number }[]
    }
  }
  onboarding: {
    pending: number
    expired: number
    /** Expired first, then pending; at most 10. */
    invites: { id: string; org_id: string; org_name: string; email: string; status: 'pending' | 'expired'; expires_at: string; created_at: string; org_timezone: string }[]
  }
  activity: {
    orgs: number
    professors: number
    professors_seen_this_week: number
    invites_accepted_this_week: number
    /** M1-T26: classes in use, active students, sessions opened in 7 days, professors without a class. */
    classes: number
    students: number
    sessions_this_week: number
    professors_without_class: number
    /** M3-T21: quizzes open now, quiz attempts and grade publications in 7 days. */
    quizzes_open: number
    attempts_this_week: number
    grade_publications_this_week: number
  }
  audit: AuditEntry[]
}

export const adminHomeKey = ['admin', 'home'] as const

export const adminHomeQuery = queryOptions({
  queryKey: adminHomeKey,
  queryFn: ({ signal }) => api.get<AdminHome>('/app/admin/home', { signal }),
})

// Live: the server emits admin.home_changed on the admin's user: topic when
// what the page counts changes (an invite created, resent, revoked or
// accepted; a professor deactivated or reactivated).
const off = events.on('admin.home_changed', (_event, queryClient) => {
  void queryClient.invalidateQueries({ queryKey: adminHomeKey })
})
import.meta.hot?.dispose(off)
