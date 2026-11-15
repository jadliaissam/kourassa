// Date, time and number formatting. Dates are shown in the ORG time zone (a
// class at 08:00 in Casablanca reads 08:00 for a student travelling), never
// the browser's: every Intl call gets an explicit `timeZone`. Digits are Latin
// and the calendar Gregorian in fr and ar (see INTL_EXTENSION).
//
// Inputs are INSTANTS: a Date, epoch milliseconds, or an ISO 8601 string with an
// offset (`2026-10-30T13:05:00Z`, as the API sends). A bare calendar date
// (`2026-10-30`, such as a semester start) is not an instant: it renders as
// that calendar date in every zone, and has no time of day. Anything that is
// not a valid date renders as PLACEHOLDER instead of throwing, so one bad
// value cannot crash a screen.
import { INTL_EXTENSION, INTL_TAG, type Locale } from './messages'

/**
 * The zone of signed-out pages and of the platform admin's console (no org);
 * also `orgs.timezone`'s column default. A signed-in user's data never falls
 * back to it (ROADMAP 2.9 rule 13, M7-T09): their org's zone, or none yet.
 */
export const DEFAULT_TIME_ZONE = 'Africa/Casablanca'

/** Shown in place of a date or time that is missing or invalid. */
export const PLACEHOLDER = '–'

export type DateInput = Date | number | string
export type DateStyle = 'short' | 'medium' | 'long'

export interface Formatters {
  locale: Locale
  /** null: the org's zone is not known yet; every instant then renders as PLACEHOLDER (bare calendar dates still render). */
  timeZone: string | null
  /** `30/10/2026`, `30 oct. 2026`, `30 octobre 2026`. */
  date: (d: DateInput, style?: DateStyle) => string
  /** Day and month only, for narrow columns: `15/11`. */
  dayMonth: (d: DateInput) => string
  /** 24-hour clock: `14:05`. A bare calendar date has no time: placeholder. */
  time: (d: DateInput) => string
  /** Date and time: `30 oct. 2026, 14:05`. A bare calendar date renders as a date only. */
  dateTime: (d: DateInput, style?: DateStyle) => string
  /**
   * Relative to `now`: "à l'instant", "il y a 5 minutes", "dans 3 heures",
   * "hier", "dans 2 jours" (days counted on the org-zone calendar); beyond
   * six days, the short date.
   */
  relative: (d: DateInput, now?: DateInput) => string
  number: (n: number, options?: Intl.NumberFormatOptions) => string
  /** Fixed decimals, for grades: `14,50`. */
  decimal: (n: number, digits: number) => string
  /** From a ratio: `0.875` gives `87,5 %` with one digit. */
  percent: (ratio: number, digits?: number) => string
}

// Morocco's clocks stay at UTC+0 for good from 2026-09-20 02:00 local
// (01:00 UTC; tz 2026c). A browser or phone with older time zone data still
// applies UTC+1 (and Ramadan switches) after that, so every time would read
// an hour late, and a date-time field pre-filled from it would move an event
// by an hour when saved. On such an engine, Casablanca instants from the
// switch on are formatted in UTC; earlier ones keep the zone (old data is
// right about the past).
const CASABLANCA = 'Africa/Casablanca'
export const CASABLANCA_UTC_FROM = Date.UTC(2026, 8, 20, 1)
let casablancaStale: boolean | undefined

/** Whether this engine's time zone data predates Morocco's permanent UTC+0. */
export function staleCasablancaData(): boolean {
  if (casablancaStale === undefined) {
    try {
      const h = new Intl.DateTimeFormat('en-US', { timeZone: CASABLANCA, hour: '2-digit', hourCycle: 'h23' }).format(Date.UTC(2026, 10, 13, 12))
      casablancaStale = h !== '12'
    } catch {
      casablancaStale = false
    }
  }
  return casablancaStale
}

/** The zone to hand Intl for the instant ms in timeZone (see CASABLANCA_UTC_FROM). */
export function intlZone(timeZone: string, ms: number): string {
  return timeZone === CASABLANCA && ms >= CASABLANCA_UTC_FROM && staleCasablancaData() ? 'UTC' : timeZone
}

export function isValidTimeZone(tz: string): boolean {
  try {
    new Intl.DateTimeFormat('en', { timeZone: tz })
    return true
  } catch {
    return false
  }
}

/** The instant a YYYY-MM-DD day starts in a time zone (`plusDays` shifts the day first); undefined if malformed. */
export function zonedDayStart(day: string, timeZone: string, plusDays = 0): Date | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day)
  if (!m) return undefined
  const [y, mo, d] = m.slice(1).map(Number) as [number, number, number]
  const wall = Date.UTC(y, mo - 1, d + plusDays)
  const offset = (at: number) => {
    const parts: Record<string, number> = Object.fromEntries(
      new Intl.DateTimeFormat('en-US', { timeZone: intlZone(timeZone, at), hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' })
        .formatToParts(at)
        .map((p) => [p.type, +p.value]),
    )
    const n = (k: string) => parts[k] ?? NaN
    return Date.UTC(n('year'), n('month') - 1, n('day'), n('hour'), n('minute'), n('second')) - at
  }
  // Twice: the offset at the first guess may differ across a DST change.
  let at = wall - offset(wall)
  at = wall - offset(at)
  return Number.isNaN(at) ? undefined : new Date(at)
}

const dateTimeFormats = new Map<string, Intl.DateTimeFormat>()
const numberFormats = new Map<string, Intl.NumberFormat>()
const relativeFormats = new Map<string, Intl.RelativeTimeFormat>()

function cached<T>(cache: Map<string, T>, options: object, make: () => T): T {
  const key = JSON.stringify(options)
  let v = cache.get(key)
  if (!v) cache.set(key, (v = make()))
  return v
}

/** A parsed input: `ms` is NaN when invalid; `dateOnly` marks a bare calendar date (`ms` is its UTC midnight). */
interface Parsed {
  ms: number
  dateOnly: boolean
}

const DATE_ONLY = /^(\d{4})-(\d{2})-(\d{2})$/

function parse(d: DateInput | null | undefined): Parsed {
  if (d === null || d === undefined) return { ms: NaN, dateOnly: false }
  if (typeof d === 'string') {
    const m = DATE_ONLY.exec(d.trim())
    if (m) {
      const [y, mo, day] = [Number(m[1]), Number(m[2]), Number(m[3])]
      const ms = Date.UTC(y, mo - 1, day)
      // Date.UTC rolls 2026-02-30 over to March: reject it.
      return new Date(ms).getUTCDate() === day ? { ms, dateOnly: true } : { ms: NaN, dateOnly: false }
    }
    return { ms: new Date(d).getTime(), dateOnly: false }
  }
  return { ms: d instanceof Date ? d.getTime() : d, dateOnly: false }
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

/** Calendar day number of `ms` in `timeZone`, for whole-day differences across DST changes. */
function dayNumber(ms: number, tag: string, zone: string): number {
  const timeZone = intlZone(zone, ms)
  const parts = cached(
    dateTimeFormats,
    { tag, timeZone, p: 'ymd' },
    () => new Intl.DateTimeFormat(tag, { timeZone, year: 'numeric', month: 'numeric', day: 'numeric' }),
  ).formatToParts(ms)
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value)
  return Math.round(Date.UTC(get('year'), get('month') - 1, get('day')) / DAY)
}

/**
 * Formatters for locale in timeZone. null: the org's zone is not known yet,
 * and an instant renders as PLACEHOLDER rather than in some other zone.
 */
export function createFormatters(locale: Locale, timeZone: string | null = DEFAULT_TIME_ZONE): Formatters {
  const tag = INTL_TAG[locale] + INTL_EXTENSION
  // ms picks the zone Intl gets (intlZone: stale Casablanca data).
  const dtf = (options: Intl.DateTimeFormatOptions, ms: number, zone: string) => {
    const z = intlZone(zone, ms)
    return cached(dateTimeFormats, { tag, z, ...options }, () => new Intl.DateTimeFormat(tag, { timeZone: z, ...options }))
  }
  const nf = (options: Intl.NumberFormatOptions = {}) =>
    cached(numberFormats, { tag, ...options }, () => new Intl.NumberFormat(tag, options))

  // Beyond +-8.64e15 ms Intl throws; a bare calendar date is formatted in UTC, where its midnight is that very date.
  // An instant needs the org's zone: none yet, no rendering.
  const valid = (p: Parsed) => Math.abs(p.ms) <= 8.64e15 && (p.dateOnly || timeZone !== null)
  const zoneOf = (p: Parsed) => (p.dateOnly ? 'UTC' : timeZone!)

  const date: Formatters['date'] = (d, style = 'medium') => {
    const p = parse(d)
    return valid(p) ? dtf({ dateStyle: style }, p.ms, zoneOf(p)).format(p.ms) : PLACEHOLDER
  }
  const dayMonth: Formatters['dayMonth'] = (d) => {
    const p = parse(d)
    return valid(p) ? dtf({ day: '2-digit', month: '2-digit' }, p.ms, zoneOf(p)).format(p.ms) : PLACEHOLDER
  }
  const time: Formatters['time'] = (d) => {
    const p = parse(d)
    return valid(p) && !p.dateOnly
      ? dtf({ hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }, p.ms, zoneOf(p)).format(p.ms)
      : PLACEHOLDER
  }
  const dateTime: Formatters['dateTime'] = (d, style = 'medium') => {
    const p = parse(d)
    if (!valid(p)) return PLACEHOLDER
    return p.dateOnly ? date(d, style) : dtf({ dateStyle: style, timeStyle: 'short', hourCycle: 'h23' }, p.ms, zoneOf(p)).format(p.ms)
  }

  const relative: Formatters['relative'] = (d, now = Date.now()) => {
    const p = parse(d)
    const n = parse(now)
    // Days are counted on the org's calendar: none yet, no rendering.
    if (!valid(p) || !valid(n) || timeZone === null) return PLACEHOLDER
    const rtf = cached(relativeFormats, { tag }, () => new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }))
    if (!p.dateOnly) {
      const diff = p.ms - n.ms
      const abs = Math.abs(diff)
      if (abs < MINUTE) return rtf.format(0, 'second')
      if (abs < HOUR) return rtf.format(Math.trunc(diff / MINUTE), 'minute')
      if (abs < DAY) return rtf.format(Math.trunc(diff / HOUR), 'hour')
    }
    const days = dayNumber(p.ms, tag, zoneOf(p)) - dayNumber(n.ms, tag, timeZone)
    return Math.abs(days) <= 6 ? rtf.format(days, 'day') : date(d, 'medium')
  }

  return {
    locale,
    timeZone,
    date,
    dayMonth,
    time,
    dateTime,
    relative,
    number: (n, options) => nf(options).format(n),
    decimal: (n, digits) => nf({ minimumFractionDigits: digits, maximumFractionDigits: digits }).format(n),
    percent: (ratio, digits = 0) =>
      nf({ style: 'percent', minimumFractionDigits: digits, maximumFractionDigits: digits }).format(ratio),
  }
}

/** A size in bytes in the locale's units (kB, MB, GB; one decimal at most). */
export function formatBytes(fmt: Formatters, n: number): string {
  const units = [
    ['gigabyte', 1024 ** 3],
    ['megabyte', 1024 ** 2],
    ['kilobyte', 1024],
  ] as const
  const [unit, size] = units.find(([, s]) => n >= s) ?? units[2]
  return fmt.number(n / size, { style: 'unit', unit, maximumFractionDigits: 1 })
}

