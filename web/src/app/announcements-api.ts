// A class's announcements (M7-T02b; backend: internal/announcements,
// docs/specs/announcements.md): the professor's side (the class's owner:
// list, create now or scheduled, edit, delete) and the student's read
// (published ones to the whole class or one of their groups). One module for
// both, so the class events refetch whichever list is open.
import { infiniteQueryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { events } from '../realtime/registry'

export type AnnouncementGroup = { id: string; kind: 'cours' | 'td' | 'tp'; name: string }
export type AnnouncementState = 'scheduled' | 'published'

/** The professor's row: scheduled or published (the deleted are left out). */
export interface Announcement {
  id: string
  /** null: the whole class. */
  group: AnnouncementGroup | null
  title: string
  body_md: string
  state: AnnouncementState
  publish_at: string
  published_at: string | null
  /** The last edit after publication; null: never edited. */
  edited_at: string | null
  created_at: string
}

/** The student's row: published, their group's or the whole class's. */
export interface MyAnnouncement {
  id: string
  group: AnnouncementGroup | null
  title: string
  body_md: string
  published_at: string
  edited_at: string | null
}

/** What a create or an update sends. publish_at: the org's wall clock (YYYY-MM-DDTHH:MM), '' now. */
export interface AnnouncementInput {
  title: string
  body_md: string
  group_id: string | null
  publish_at: string
}

/** "TD · G1", or "Toute la classe". */
export function groupLabel(t: TranslateFn, g: AnnouncementGroup | null): string {
  return g ? `${t(`students.kind.${g.kind}`)} · ${g.name}` : t('attendance.wholeClass')
}

export const ANNOUNCEMENT_TITLE_MAX = 200
export const ANNOUNCEMENT_BODY_MAX = 20_000
export const ANNOUNCEMENTS_PAGE = 20

export const ANNOUNCEMENT_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'announcements.error.title',
  invalid_body: 'announcements.error.body',
  invalid_group: 'announcements.error.group',
  invalid_publish_at: 'announcements.error.date',
  publish_at_past: 'announcements.error.past',
  announcement_published: 'announcements.error.published',
  not_found: 'announcements.error.notFound',
  class_read_only: 'class.error.readOnly',
  read_only_impersonation: 'errors.readOnlyImpersonation',
}

interface Page<T> {
  announcements: T[]
  /** The next page's `before`; '' at the end. */
  next: string
}

const enc = encodeURIComponent
const root = (classId: string) => `/app/classes/${enc(classId)}/announcements`

// Under 'classes' (the professor's: an org switch drops them) and under the
// student's class (membership.changed refetches it with the class page).
export const announcementsKey = (classId: string) => ['classes', 'announcements', classId] as const
export const myAnnouncementsKey = (classId: string) => ['me', 'classes', classId, 'announcements'] as const

const page = (q: URLSearchParams, before: string) => {
  q.set('limit', String(ANNOUNCEMENTS_PAGE))
  if (before) q.set('before', before)
  return q
}

export const announcementsQuery = (classId: string) =>
  infiniteQueryOptions({
    queryKey: announcementsKey(classId),
    initialPageParam: '',
    queryFn: ({ pageParam, signal }) => api.get<Page<Announcement>>(`${root(classId)}?${page(new URLSearchParams(), pageParam)}`, { signal }),
    getNextPageParam: (last) => last.next || undefined,
  })

export const myAnnouncementsQuery = (classId: string) =>
  infiniteQueryOptions({
    queryKey: myAnnouncementsKey(classId),
    initialPageParam: '',
    queryFn: ({ pageParam, signal }) =>
      api.get<Page<MyAnnouncement>>(`/app/me/classes/${enc(classId)}/announcements?${page(new URLSearchParams(), pageParam)}`, { signal }),
    getNextPageParam: (last) => last.next || undefined,
  })

async function written(qc: QueryClient, classId: string) {
  await qc.invalidateQueries({ queryKey: announcementsKey(classId) })
}

export async function createAnnouncement(qc: QueryClient, classId: string, input: AnnouncementInput): Promise<Announcement> {
  const { announcement } = await api.post<{ announcement: Announcement }>(root(classId), input)
  await written(qc, classId)
  return announcement
}

export async function updateAnnouncement(qc: QueryClient, classId: string, id: string, input: AnnouncementInput): Promise<Announcement> {
  const { announcement } = await api.put<{ announcement: Announcement }>(`${root(classId)}/${enc(id)}`, input)
  await written(qc, classId)
  return announcement
}

export async function deleteAnnouncement(qc: QueryClient, classId: string, id: string): Promise<void> {
  await api.delete(`${root(classId)}/${enc(id)}`)
  await written(qc, classId)
}

// Live: an announcement of the class was published (now or by the sweeper),
// edited after publication or deleted (announcement.* on class:{id}, the
// payload {announcement} only): the professor's and the student's lists of
// that class are read again.
const off = ['announcement.published', 'announcement.updated', 'announcement.deleted'].map((type) =>
  events.on(type, (event, queryClient) => {
    if (!event.topic.startsWith('class:')) return
    const classId = event.topic.slice('class:'.length)
    void queryClient.invalidateQueries({ queryKey: announcementsKey(classId) })
    void queryClient.invalidateQueries({ queryKey: myAnnouncementsKey(classId) })
  }),
)
import.meta.hot?.dispose(() => off.forEach((o) => o()))
