// The bell's data (M7-T01b; backend: internal/notify/routes.go,
// docs/specs/notifications.md). Every request runs in the session's active
// org: switchOrg drops these queries (their key is not under ['me']), so the
// bell refetches after an org switch, and switchIdentity after a login or an
// impersonation.
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'

export interface Notification {
  id: string
  /** Dotted lowercase (`grades.published`); the web knows some, any other renders generically. */
  kind: string
  class_id: string | null
  /** Ids and short labels taken at write time (`class`, `class_title`…). */
  payload: Record<string, unknown>
  created_at: string
  read_at: string | null
}

export interface NotificationPage {
  notifications: Notification[]
  /** The next page's `before`; `''` at the end. */
  next: string
}

export const notificationsKey = ['notifications'] as const

/** The latest page size, as the plan says (decision 5). */
export const NOTIFICATIONS_PAGE = 20

/** Exact up to 100; 100 means "100 or more" (the badge shows 99+). */
export const unreadCountQuery = queryOptions({
  queryKey: [...notificationsKey, 'unread'],
  queryFn: async ({ signal }) => (await api.get<{ unread: number }>('/app/notifications/unread-count', { signal })).unread,
})

export const notificationsQuery = infiniteQueryOptions({
  queryKey: [...notificationsKey, 'list'],
  initialPageParam: '',
  queryFn: async ({ pageParam, signal }) => {
    const q = new URLSearchParams({ limit: String(NOTIFICATIONS_PAGE) })
    if (pageParam) q.set('before', pageParam)
    return api.get<NotificationPage>(`/app/notifications?${q}`, { signal })
  },
  getNextPageParam: (last) => last.next || undefined,
})

/** Marks one read (never under impersonation: the server answers 403). */
export async function markRead(qc: QueryClient, id: string): Promise<void> {
  await api.post(`/app/notifications/${encodeURIComponent(id)}/read`)
  await qc.invalidateQueries({ queryKey: notificationsKey })
}

export async function markAllRead(qc: QueryClient): Promise<void> {
  await api.post('/app/notifications/read-all')
  await qc.invalidateQueries({ queryKey: notificationsKey })
}

// Live: a new notification (notification.created) or one read in another tab
// (notification.read), both on the account's user: topic, read the count and
// the list again. A closed panel's list is only marked stale.
const off = ['notification.created', 'notification.read'].map((type) =>
  events.on(type, (event, queryClient) => {
    void queryClient.invalidateQueries({ queryKey: notificationsKey })
    // An absence alert (M7-T07): the student's count against the limit
    // (session-event's attendanceKeys.mine, ['me', 'classes', id,
    // 'attendance']) is read again; the event names the kind, not the class.
    const kind = (event.data as { kind?: unknown } | undefined)?.kind
    if (type === 'notification.created' && typeof kind === 'string' && kind.startsWith('absence.')) {
      void queryClient.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'me' && q.queryKey[1] === 'classes' && q.queryKey[3] === 'attendance' })
    }
    // A student's first project or PhD record (PX-T07): the lists behind the
    // navigation's tabs (projects-api's and phd-api's own list keys) are read again.
    if (type === 'notification.created' && typeof kind === 'string' && kind.startsWith('project.')) void queryClient.invalidateQueries({ queryKey: ['me', 'projects', 'list'] })
    if (type === 'notification.created' && typeof kind === 'string' && kind.startsWith('phd.')) void queryClient.invalidateQueries({ queryKey: ['me', 'phd', 'list'] })
    // A data request decided (DR-T02): the professor's requests (data-requests-api's dataRequestsKey) are read again.
    if (type === 'notification.created' && kind === 'data_request.decided') void queryClient.invalidateQueries({ queryKey: ['data-requests'] })
    // A new report (M8-T04b): the owner's reports lists (chat-api's chatReportsKey) are read again.
    if (type === 'notification.created' && kind === 'chat.reported') void queryClient.invalidateQueries({ queryKey: ['classes', 'chat-reports'] })
  }),
)
import.meta.hot?.dispose(() => off.forEach((o) => o()))

// Email preferences (M7-T01d2; backend: internal/notify/prefs.go). Per
// account, not per org: the key is outside notificationsKey's org-bound list
// on purpose, but the bell's invalidations cannot reach it either way.
export type PrefCategory = 'announcements' | 'grades' | 'absence' | 'activity' | 'join_decisions' | 'join_requests'

export interface EmailPref {
  category: PrefCategory
  email: boolean
  /** The switch when never changed. */
  default: boolean
}

export const emailPrefsKey = ['notification-prefs'] as const

/** The account's categories in display order; `[]` for the platform admin. */
export const emailPrefsQuery = queryOptions({
  queryKey: emailPrefsKey,
  queryFn: async ({ signal }) => (await api.get<{ prefs: EmailPref[] }>('/app/notifications/prefs', { signal })).prefs,
})

/** Sets one category's switch; the answer is every switch, as the GET. */
export async function setEmailPref(category: PrefCategory, email: boolean): Promise<EmailPref[]> {
  return (await api.put<{ prefs: EmailPref[] }>('/app/notifications/prefs', { category, email })).prefs
}
