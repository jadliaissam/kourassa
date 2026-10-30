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

/** Org time zone until orgs carry their own (M0-T10); also `orgs.timezone`'s column default. */
export const DEFAULT_TIME_ZONE = 'Africa/Casablanca'

/** Shown in place of a date or time that is missing or invalid. */
export const PLACEHOLDER = '–'

export type DateInput = Date | number | string
export type DateStyle = 'short' | 'medium' | 'long'

export interface Formatters {
  locale: Locale
  timeZone: string
  /** `30/10/2026`, `30 oct. 2026`, `30 octobre 2026`. */
  date: (d: DateInput, style?: DateStyle) => string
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

export function isValidTimeZone(tz: string): boolean {
  try {
    new Intl.DateTimeFormat('en', { timeZone: tz })
    return true
  } catch {
    return false
  }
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
function dayNumber(ms: number, tag: string, timeZone: string): number {
  const parts = cached(
    dateTimeFormats,
    { tag, timeZone, p: 'ymd' },
    () => new Intl.DateTimeFormat(tag, { timeZone, year: 'numeric', month: 'numeric', day: 'numeric' }),
  ).formatToParts(ms)
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value)
  return Math.round(Date.UTC(get('year'), get('month') - 1, get('day')) / DAY)
}

export function createFormatters(locale: Locale, timeZone: string = DEFAULT_TIME_ZONE): Formatters {
  const tag = INTL_TAG[locale] + INTL_EXTENSION
  const dtf = (options: Intl.DateTimeFormatOptions, zone = timeZone) =>
    cached(dateTimeFormats, { tag, zone, ...options }, () => new Intl.DateTimeFormat(tag, { timeZone: zone, ...options }))
  const nf = (options: Intl.NumberFormatOptions = {}) =>
    cached(numberFormats, { tag, ...options }, () => new Intl.NumberFormat(tag, options))

  // Beyond +-8.64e15 ms Intl throws; a bare calendar date is formatted in UTC, where its midnight is that very date.
  const valid = (p: Parsed) => Math.abs(p.ms) <= 8.64e15

  const date: Formatters['date'] = (d, style = 'medium') => {
    const p = parse(d)
    return valid(p) ? dtf({ dateStyle: style }, p.dateOnly ? 'UTC' : timeZone).format(p.ms) : PLACEHOLDER
  }
  const time: Formatters['time'] = (d) => {
    const p = parse(d)
    return valid(p) && !p.dateOnly
      ? dtf({ hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(p.ms)
      : PLACEHOLDER
  }
  const dateTime: Formatters['dateTime'] = (d, style = 'medium') => {
    const p = parse(d)
    if (!valid(p)) return PLACEHOLDER
    return p.dateOnly ? date(d, style) : dtf({ dateStyle: style, timeStyle: 'short', hourCycle: 'h23' }).format(p.ms)
  }

  const relative: Formatters['relative'] = (d, now = Date.now()) => {
    const p = parse(d)
    const n = parse(now)
    if (!valid(p) || !valid(n)) return PLACEHOLDER
    const rtf = cached(relativeFormats, { tag }, () => new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }))
    if (!p.dateOnly) {
      const diff = p.ms - n.ms
      const abs = Math.abs(diff)
      if (abs < MINUTE) return rtf.format(0, 'second')
      if (abs < HOUR) return rtf.format(Math.trunc(diff / MINUTE), 'minute')
      if (abs < DAY) return rtf.format(Math.trunc(diff / HOUR), 'hour')
    }
    const days = dayNumber(p.ms, tag, p.dateOnly ? 'UTC' : timeZone) - dayNumber(n.ms, tag, timeZone)
    return Math.abs(days) <= 6 ? rtf.format(days, 'day') : date(d, 'medium')
  }

  return {
    locale,
    timeZone,
    date,
    time,
    dateTime,
    relative,
    number: (n, options) => nf(options).format(n),
    decimal: (n, digits) => nf({ minimumFractionDigits: digits, maximumFractionDigits: digits }).format(n),
    percent: (ratio, digits = 0) =>
      nf({ style: 'percent', minimumFractionDigits: digits, maximumFractionDigits: digits }).format(ratio),
  }
}
