// The Presence tab's helpers: the months the past-sessions filter offers and
// the wall-clock day of an instant, all in the org's zone.
import { INTL_EXTENSION, INTL_TAG, type Locale } from '../i18n/messages'
import { intlZone, zonedDayStart } from '../i18n/format'
import { wallClock, type AttendanceSession } from '../workspace/attendance-api'

export interface MonthOption {
  /** `YYYY-MM`. */
  value: string
  label: string
  /** The month's first and next month's first instant, in the org's zone (ms). */
  startMs: number
  endMs: number
}

/** How many months back the filter reaches (older sessions are in "all months"). */
export const MONTHS_BACK = 12

const monthOf = (day: string) => day.slice(0, 7)

/** The `count` months ending with the current one in `timeZone`, newest first. */
export function recentMonths(now: number, timeZone: string, locale: Locale, count = MONTHS_BACK): MonthOption[] {
  const [year, month] = monthOf(wallClock(new Date(now), timeZone)).split('-').map(Number) as [number, number]
  const label = new Intl.DateTimeFormat(INTL_TAG[locale] + INTL_EXTENSION, { month: 'long', year: 'numeric', timeZone: 'UTC' })
  const out: MonthOption[] = []
  for (let i = 0; i < count; i++) {
    const at = new Date(Date.UTC(year, month - 1 - i, 1))
    const next = new Date(Date.UTC(year, month - i, 1))
    const day = (d: Date) => `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}-01`
    const start = zonedDayStart(day(at), timeZone)
    const end = zonedDayStart(day(next), timeZone)
    if (!start || !end) continue
    const text = label.format(at)
    out.push({ value: day(at).slice(0, 7), label: text.charAt(0).toLocaleUpperCase(INTL_TAG[locale]) + text.slice(1), startMs: start.getTime(), endMs: end.getTime() })
  }
  return out
}

/** `YYYY-MM-DD` of an instant in `timeZone`. */
export const dayOf = (at: string | Date, timeZone: string) => wallClock(at, timeZone).slice(0, 10)

/** Days from `from` to `to` (both `YYYY-MM-DD`). */
export const daysBetween = (from: string, to: string) => Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86_400_000)

/** The long weekday of an instant in `timeZone`, capitalised (`Lundi`). */
export function weekdayOf(at: string | Date, timeZone: string, locale: Locale): string {
  const ms = new Date(at).getTime()
  const text = new Intl.DateTimeFormat(INTL_TAG[locale] + INTL_EXTENSION, { weekday: 'long', timeZone: intlZone(timeZone, ms) }).format(ms)
  return text.charAt(0).toLocaleUpperCase(INTL_TAG[locale]) + text.slice(1)
}

/** Present or late out of everyone the session counted; null for a session without a record. */
export function sessionRate(s: Pick<AttendanceSession, 'present' | 'late' | 'absent' | 'excused'>): number | null {
  const total = s.present + s.late + s.absent + s.excused
  return total === 0 ? null : ((s.present + s.late) / total) * 100
}

