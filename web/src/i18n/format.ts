// Date, time and number formatting. Dates are shown in the ORG time zone (a
// class at 08:00 in Casablanca reads 08:00 for a student travelling), never
// the browser's: every Intl call gets an explicit `timeZone`. Digits are Latin
// and the calendar Gregorian in fr and ar (see INTL_EXTENSION).
import { INTL_EXTENSION, INTL_TAG, type Locale } from './messages'

/** Org time zone until orgs carry their own (M0-T10); also `orgs.timezone`'s column default. */
export const DEFAULT_TIME_ZONE = 'Africa/Casablanca'

export type DateInput = Date | number | string
export type DateStyle = 'short' | 'medium' | 'long'

export interface Formatters {
  locale: Locale
  timeZone: string
  /** `30/10/2026`, `30 oct. 2026`, `30 octobre 2026`. */
  date: (d: DateInput, style?: DateStyle) => string
  /** 24-hour clock: `14:05`. */
  time: (d: DateInput) => string
  /** Date and time: `30 oct. 2026, 14:05`. */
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

const toMs = (d: DateInput) => (d instanceof Date ? d.getTime() : new Date(d).getTime())

const MINUTE = 60_000
const HOUR = 60 * MINUTE

/** Calendar day number of `ms` in `timeZone`, for whole-day differences across DST changes. */
function dayNumber(ms: number, tag: string, timeZone: string): number {
  const parts = cached(
    dateTimeFormats,
    { tag, timeZone, p: 'ymd' },
    () => new Intl.DateTimeFormat(tag, { timeZone, year: 'numeric', month: 'numeric', day: 'numeric' }),
  ).formatToParts(ms)
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value)
  return Math.round(Date.UTC(get('year'), get('month') - 1, get('day')) / 86_400_000)
}

export function createFormatters(locale: Locale, timeZone: string = DEFAULT_TIME_ZONE): Formatters {
  const tag = INTL_TAG[locale] + INTL_EXTENSION
  const dtf = (options: Intl.DateTimeFormatOptions) =>
    cached(dateTimeFormats, { tag, timeZone, ...options }, () => new Intl.DateTimeFormat(tag, { timeZone, ...options }))
  const nf = (options: Intl.NumberFormatOptions = {}) =>
    cached(numberFormats, { tag, ...options }, () => new Intl.NumberFormat(tag, options))

  const date: Formatters['date'] = (d, style = 'medium') => dtf({ dateStyle: style }).format(toMs(d))
  const time: Formatters['time'] = (d) => dtf({ hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(toMs(d))
  const dateTime: Formatters['dateTime'] = (d, style = 'medium') =>
    dtf({ dateStyle: style, timeStyle: 'short', hourCycle: 'h23' }).format(toMs(d))

  const relative: Formatters['relative'] = (d, now = Date.now()) => {
    const ms = toMs(d)
    const diff = ms - toMs(now)
    const rtf = cached(relativeFormats, { tag }, () => new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }))
    const abs = Math.abs(diff)
    if (abs < MINUTE) return rtf.format(0, 'second')
    if (abs < HOUR) return rtf.format(Math.trunc(diff / MINUTE), 'minute')
    if (abs < 24 * HOUR) return rtf.format(Math.trunc(diff / HOUR), 'hour')
    const days = dayNumber(ms, tag, timeZone) - dayNumber(toMs(now), tag, timeZone)
    return Math.abs(days) <= 6 ? rtf.format(days, 'day') : date(ms, 'medium')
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
