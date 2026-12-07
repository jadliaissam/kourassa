// The calendar (M7-T05a; backend: internal/calendar, docs/specs/calendar.md):
// a person's dates over a window of at most 62 days, the student's
// (`/app/me/calendar`: their own extensions, their own groups' sessions) or
// the professor's (`/app/calendar`: the classes they own in the active org).
// Also the month arithmetic of the view: every day is a calendar day in the
// org's zone (ROADMAP 2.9 rule 13), never the browser's.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { intlZone, zonedDayStart } from '../i18n/format'

export type CalendarKind = 'quiz' | 'assignment' | 'lab' | 'session'
export type CalendarGroup = { id: string; kind: 'cours' | 'td' | 'tp'; name: string }

export interface CalendarItem {
  kind: CalendarKind
  id: string
  class_id: string
  class_title: string
  /** '' for a session. */
  title: string
  /** Instants (UTC). end null: a point (an assignment's due date, a lab with one date). */
  start: string
  end: string | null
  /** A session's group; null: the whole class (and every other kind). */
  group: CalendarGroup | null
  /** A session's: planned or open; '' otherwise. */
  status: '' | 'planned' | 'open'
  /** The student's own extension moved the end (always false for a professor). */
  extended: boolean
  /** The class's org's zone. */
  timezone: string
}

/**
 * A professor's office hour (UX12-T02s), one item per occurrence (the same
 * `id` for every week of a series: an occurrence is told by its `start`).
 * No class of its own: `classes` are those it is shown to (a student's own
 * among them). Not drawn yet: the read keeps only CalendarItem until the
 * calendar screens take it.
 */
export interface OfficeHourItem {
  kind: 'office_hour'
  id: string
  class_id: null
  class_title: ''
  title: ''
  start: string
  end: string
  group: null
  status: ''
  extended: false
  timezone: string
  office_hour: { room: string; weekly: boolean; classes: { id: string; title: string }[] }
}

/**
 * A student presentation (PR-T01s, docs/specs/presentations.md): dated, not
 * cancelled or excused; `end` null without a duration. Not drawn yet: the
 * read keeps only CalendarItem until the calendar screens take it.
 */
export interface PresentationItem {
  kind: 'presentation'
  id: string
  class_id: string
  class_title: string
  title: string
  start: string
  end: string | null
  group: null
  status: 'in_progress' | 'ready_to_present' | 'done'
  extended: false
  timezone: string
  presentation: { room: string }
}

/** An item of the read's answer. */
export type CalendarAnswerItem = CalendarItem | OfficeHourItem | PresentationItem

export const isOfficeHour = (x: CalendarAnswerItem): x is OfficeHourItem => x.kind === 'office_hour'
export const isPresentation = (x: CalendarAnswerItem): x is PresentationItem => x.kind === 'presentation'

/** A professor's office hour as `/app/office-hours` lists it (times in the org's zone). */
export interface OfficeHour {
  id: string
  room: string
  /** YYYY-MM-DD: a one-off's day, a weekly series' first day (its weekday). */
  date: string
  /** HH:MM, wall-clock in the org's zone. */
  start_time: string
  end_time: string
  weekly: boolean
  /** A weekly series' last day (YYYY-MM-DD), null: no end. */
  until: string | null
  class_ids: string[]
  created_at: string
  updated_at: string
}

export type CalendarRole = 'student' | 'professor'

/** The longest window the server answers (days). */
export const MAX_WINDOW_DAYS = 62

// Under the student's classes (membership.changed refetches it) and under
// the professor's 'classes' (an org switch drops it).
export const calendarKey = (role: CalendarRole) => (role === 'student' ? (['me', 'classes', 'calendar'] as const) : (['classes', 'calendar'] as const))

export const calendarQuery = (role: CalendarRole, from: string, to: string) =>
  queryOptions({
    queryKey: [...calendarKey(role), from, to],
    queryFn: ({ signal }) =>
      api
        .get<{ items: CalendarAnswerItem[] }>(`${role === 'student' ? '/app/me/calendar' : '/app/calendar'}?${new URLSearchParams({ from, to })}`, { signal })
        .then((r) => r.items.filter((x): x is CalendarItem => !isOfficeHour(x) && !isPresentation(x))),
  })

// Live: the calendar's keys sit under the student's classes and the
// professor's 'classes', so the events that refetch those (membership,
// quiz and lab opened or closed) refetch it; the registry takes one handler
// per type, so the others name it where they live: attendance.session
// (attendance/session-event.ts), lab.extension (student-classes-api.ts) and
// assignment.extension (student-assignments-api.ts).

// ---- Days in a zone ----

const pad = (n: number) => String(n).padStart(2, '0')
const ymd = (ms: number) => {
  const d = new Date(ms)
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
}
const DAY = 86_400_000

/** The calendar day (YYYY-MM-DD) of an instant in a zone. */
export function zonedDay(instant: string | number, timeZone: string): string {
  const ms = typeof instant === 'number' ? instant : new Date(instant).getTime()
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', { timeZone: intlZone(timeZone, ms), year: 'numeric', month: '2-digit', day: '2-digit' })
      .formatToParts(ms)
      .map((p) => [p.type, p.value]),
  )
  return `${parts.year}-${parts.month}-${parts.day}`
}

/** A YYYY-MM month, or undefined. */
export function parseMonth(s: unknown): string | undefined {
  if (typeof s !== 'string' || !/^\d{4}-(0[1-9]|1[0-2])$/.test(s)) return undefined
  return s
}

/** The month n months after month (YYYY-MM). */
export function addMonths(month: string, n: number): string {
  const [y, m] = month.split('-').map(Number) as [number, number]
  return ymd(Date.UTC(y, m - 1 + n, 1)).slice(0, 7)
}

/** The days of month (YYYY-MM), in order. */
export function monthDays(month: string): string[] {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const out: string[] = []
  for (let ms = Date.UTC(y, m - 1, 1); new Date(ms).getUTCMonth() === m - 1; ms += DAY) out.push(ymd(ms))
  return out
}

/** The month grid's days: whole weeks from Monday, covering month (28 to 42 days). */
export function gridDays(month: string): string[] {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const first = Date.UTC(y, m - 1, 1)
  const last = Date.UTC(y, m, 0)
  const start = first - ((new Date(first).getUTCDay() + 6) % 7) * DAY
  const end = last + ((7 - new Date(last).getUTCDay()) % 7) * DAY
  const out: string[] = []
  for (let ms = start; ms <= end; ms += DAY) out.push(ymd(ms))
  return out
}

/** The window [from, to) of days in a zone, as instants for the read. */
export function windowOf(days: string[], timeZone: string): { from: string; to: string } {
  return { from: zonedDayStart(days[0]!, timeZone)!.toISOString(), to: zonedDayStart(days[days.length - 1]!, timeZone, 1)!.toISOString() }
}

/** How an item shows on a day: whole (start and end that day, or a point), its start, its end, or under way all along. */
export type EntryPart = 'single' | 'start' | 'end' | 'ongoing'

export interface Entry {
  item: CalendarItem
  part: EntryPart
}

/**
 * The entries of each day among days (in order): an item on its start's day
 * and its end's day (once when the same, or a point), each read in zone(item).
 * An item under way across all the days shows once, on the first.
 */
export function entriesByDay(items: CalendarItem[], days: string[], zone: (item: CalendarItem) => string): Map<string, Entry[]> {
  const out = new Map<string, Entry[]>(days.map((d) => [d, []]))
  const first = days[0]!
  const last = days[days.length - 1]!
  for (const item of items) {
    const tz = zone(item)
    const s = zonedDay(item.start, tz)
    const e = item.end ? zonedDay(item.end, tz) : s
    if (s === e) {
      out.get(s)?.push({ item, part: 'single' })
      continue
    }
    out.get(s)?.push({ item, part: 'start' })
    out.get(e)?.push({ item, part: 'end' })
    if (s < first && e > last) out.get(first)!.push({ item, part: 'ongoing' })
  }
  // Each day by the time it shows (an end at its end's time).
  const at = (x: Entry) => new Date(x.part === 'end' ? x.item.end! : x.item.start).getTime()
  for (const list of out.values()) list.sort((a, b) => at(a) - at(b))
  return out
}

/** The instant an entry shows: its end's for the end, else its start's. */
export function entryTime(x: Entry): string {
  return x.part === 'end' ? x.item.end! : x.item.start
}

// The iCal feed (M7-T05b; backend: internal/calendar/feed.go). Per account,
// not per org. Only the hash of the token is stored: the URL comes back once,
// from createCalendarFeed (create or regenerate), never from the status.
export interface CalendarFeedState {
  created_at: string
}

export const calendarFeedKey = ['calendar-feed'] as const

/** The account's feed: null when it has none. */
export const calendarFeedQuery = queryOptions({
  queryKey: calendarFeedKey,
  queryFn: async ({ signal }) => (await api.get<{ feed: CalendarFeedState | null }>('/app/me/calendar/feed', { signal })).feed,
})

/** A new feed URL (the old one, if any, stops at once); shown once. */
export async function createCalendarFeed(): Promise<{ feed: CalendarFeedState; url: string; replaced: boolean }> {
  return api.post('/app/me/calendar/feed')
}

/** Turns the feed off (its URL stops at once). */
export async function deleteCalendarFeed(): Promise<void> {
  await api.delete('/app/me/calendar/feed')
}

/** The day n days after day (YYYY-MM-DD). */
export function addDays(day: string, n: number): string {
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  return ymd(Date.UTC(y, m - 1, d + n))
}

/** The seven days (Monday to Sunday) of the week holding day. */
export function weekDays(day: string): string[] {
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  const monday = addDays(day, -((new Date(Date.UTC(y, m - 1, d)).getUTCDay() + 6) % 7))
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i))
}

/** An item standing for the same assessment given to several classes. */
export type MergedItem = CalendarItem & { merged?: CalendarItem[] }

/**
 * The same quiz, assignment or lab (same kind, title and dates) of several
 * classes as one item carrying them all in `merged`; sessions never merge.
 */
export function mergeSameAssessments(items: CalendarItem[]): MergedItem[] {
  const out: MergedItem[] = []
  const seen = new Map<string, MergedItem>()
  for (const item of items) {
    if (item.kind === 'session') {
      out.push(item)
      continue
    }
    const key = `${item.kind}\u0000${item.title}\u0000${item.start}\u0000${item.end ?? ''}`
    const first = seen.get(key)
    if (!first) {
      const one: MergedItem = { ...item }
      seen.set(key, one)
      out.push(one)
    } else {
      first.merged = [...(first.merged ?? [{ ...first } as CalendarItem]), item]
    }
  }
  return out
}
