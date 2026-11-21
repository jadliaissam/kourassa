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
  /**
   * The mockups' short dates: `weekday` `jeu. 19 nov.`, `numeric` `19/11`,
   * `full` `19/11/2026 · 10:00` (a bare calendar date has no time part).
   */
  shortDate: (d: DateInput, style?: ShortDateStyle) => string
  /**
   * Compact, for lists: `il y a 4 s`, `il y a 2 h`, `Hier`, `Mar.` (two to six
   * days back), `dans 3 h`, `dans 1 j 4 h`; a week or more away, the short date.
   */
  relativeCompact: (d: DateInput, now?: DateInput) => string
}

export type ShortDateStyle = 'weekday' | 'numeric' | 'full'

// The wording around a compact relative time: the number and its unit come
// from Intl (fr `2 h`, ar `2 س`).
const COMPACT_WORDS: Record<Locale, { past: string; future: string }> = {
  fr: { past: 'il y a', future: 'dans' },
  ar: { past: 'قبل', future: 'خلال' },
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
export function createFormatters(locale: Locale, timeZone: string | null): Formatters {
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

  const shortDate: Formatters['shortDate'] = (d, style = 'weekday') => {
    const p = parse(d)
    if (!valid(p)) return PLACEHOLDER
    if (style === 'numeric') return dayMonth(d)
    if (style === 'full') return p.dateOnly ? date(d, 'short') : `${date(d, 'short')} · ${time(d)}`
    return dtf({ weekday: 'short', day: 'numeric', month: 'short' }, p.ms, zoneOf(p)).format(p.ms)
  }

  const relativeCompact: Formatters['relativeCompact'] = (d, now = Date.now()) => {
    const p = parse(d)
    const n = parse(now)
    if (!valid(p) || !valid(n) || timeZone === null) return PLACEHOLDER
    const words = COMPACT_WORDS[locale]
    const unit = (value: number, u: 'second' | 'minute' | 'hour' | 'day') => nf({ style: 'unit', unit: u, unitDisplay: 'short' }).format(value)
    const rtf = cached(relativeFormats, { tag }, () => new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }))
    const upper = (s: string) => s.charAt(0).toLocaleUpperCase(tag) + s.slice(1)
    if (!p.dateOnly) {
      const diff = p.ms - n.ms
      const abs = Math.abs(diff)
      const lead = diff < 0 ? words.past : words.future
      if (abs < 1000) return upper(rtf.format(0, 'second'))
      if (abs < MINUTE) return `${lead} ${unit(Math.floor(abs / 1000), 'second')}`
      if (abs < HOUR) return `${lead} ${unit(Math.floor(abs / MINUTE), 'minute')}`
      if (abs < DAY) return `${lead} ${unit(Math.floor(abs / HOUR), 'hour')}`
      if (diff > 0 && abs < 7 * DAY) {
        const days = Math.floor(abs / DAY)
        const hours = Math.floor((abs % DAY) / HOUR)
        return `${lead} ${unit(days, 'day')}${hours > 0 ? ` ${unit(hours, 'hour')}` : ''}`
      }
    }
    const days = dayNumber(p.ms, tag, zoneOf(p)) - dayNumber(n.ms, tag, timeZone)
    if (days === -1) return upper(rtf.format(-1, 'day'))
    if (days < -1 && days >= -6) return upper(dtf({ weekday: 'short' }, p.ms, zoneOf(p)).format(p.ms))
    if (days === 0 || days === 1) return upper(rtf.format(days, 'day'))
    if (days > 1 && days <= 6) return `${words.future} ${unit(days, 'day')}`
    return date(d, 'short')
  }

  return {
    locale,
    timeZone,
    shortDate,
    relativeCompact,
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

/** A size in bytes: `1,2 Mo`, `4 Ko` in French (Ko, Mo, Go as the mockups print them), the locale's own units in Arabic; one decimal at most. */
export function formatBytes(fmt: Formatters, n: number): string {
  const units = [
    ['gigabyte', 1024 ** 3, 'Go'],
    ['megabyte', 1024 ** 2, 'Mo'],
    ['kilobyte', 1024, 'Ko'],
  ] as const
  const [unit, size, fr] = units.find(([, s]) => n >= s) ?? units[2]
  if (!Number.isFinite(n)) return PLACEHOLDER
  return fmt.locale === 'fr'
    ? `${fmt.number(n / size, { maximumFractionDigits: 1 })}\u00a0${fr}`
    : fmt.number(n / size, { style: 'unit', unit, maximumFractionDigits: 1 })
}

/** A number with up to `maxDigits` decimals and no trailing zeros: `14,6`, `13`, `17,75`. */
export function formatNumber(fmt: Formatters, n: number | null | undefined, maxDigits = 2): string {
  if (n === null || n === undefined || !Number.isFinite(n)) return PLACEHOLDER
  return fmt.number(n, { minimumFractionDigits: 0, maximumFractionDigits: maxDigits })
}

/** A percentage from a 0–100 value: `87 %` (a no-break space in French, so the sign never wraps alone), `87%` in Arabic. */
export function formatPercent(fmt: Formatters, value: number | null | undefined, maxDigits = 1): string {
  const n = formatNumber(fmt, value, maxDigits)
  return n === PLACEHOLDER ? n : fmt.locale === 'fr' ? `${n}\u00a0%` : `${n}%`
}

/** The two parts of a grade, for a value shown big and its `/20` small: `14,6` and `/20`. */
export function gradeParts(fmt: Formatters, value: number | null | undefined, max = 20): { value: string; suffix: string } {
  return { value: formatNumber(fmt, value), suffix: `/${formatNumber(fmt, max)}` }
}

/** A grade out of `max`: `14,6/20`; a missing grade is the placeholder alone. */
export function formatGrade(fmt: Formatters, value: number | null | undefined, max = 20): string {
  const parts = gradeParts(fmt, value, max)
  return parts.value === PLACEHOLDER ? PLACEHOLDER : `${parts.value}${parts.suffix}`
}

/** `jeu. 19 nov.`, `19/11` or `19/11/2026 · 10:00`, in the org's zone. */
export function formatShortDate(fmt: Formatters, d: DateInput | null | undefined, style: ShortDateStyle = 'weekday'): string {
  return fmt.shortDate(d ?? Number.NaN, style)
}

/** `il y a 2 h`, `Hier`, `Mar.`, `dans 3 h`, `dans 1 j 4 h`, in the org's zone. */
export function formatRelative(fmt: Formatters, d: DateInput | null | undefined, now?: DateInput): string {
  return fmt.relativeCompact(d ?? Number.NaN, now)
}

export interface DayParts {
  /** `JEU`: the short weekday in capitals, without its period. */
  weekday: string
  /** `20`. */
  day: string
  /** `NOV`. */
  month: string
  /** The full date for assistive tech: `jeudi 20 novembre`. */
  label: string
}

/** The three lines of a date tile (DayBadge) in the org's zone; null for a missing or invalid date, or while the zone is not known. */
export function formatDayParts(fmt: Formatters, d: DateInput | null | undefined): DayParts | null {
  const p = parse(d ?? Number.NaN)
  if (Number.isNaN(p.ms) || Math.abs(p.ms) > 8.64e15 || (fmt.timeZone === null && !p.dateOnly)) return null
  const tag = INTL_TAG[fmt.locale] + INTL_EXTENSION
  const timeZone = p.dateOnly ? 'UTC' : intlZone(fmt.timeZone!, p.ms)
  const part = (options: Intl.DateTimeFormatOptions) =>
    cached(dateTimeFormats, { tag, timeZone, ...options }, () => new Intl.DateTimeFormat(tag, { timeZone, ...options })).format(p.ms)
  const capitals = (s: string) => s.replace(/\.$/, '').toLocaleUpperCase(tag)
  return {
    weekday: capitals(part({ weekday: 'short' })),
    day: part({ day: 'numeric' }),
    month: capitals(part({ month: 'short' })),
    label: part({ weekday: 'long', day: 'numeric', month: 'long' }),
  }
}

/**
 * A length of time from seconds: `45 s`, `64 min` (rounded to the minute), or
 * with `clock` the timer form `12:40` (`1:04:05` from an hour).
 */
export function formatDuration(fmt: Formatters, seconds: number | null | undefined, options: { clock?: boolean } = {}): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return PLACEHOLDER
  const total = Math.floor(seconds)
  if (options.clock) {
    const h = Math.floor(total / 3600)
    const m = Math.floor((total % 3600) / 60)
    const s = total % 60
    const two = (v: number) => String(v).padStart(2, '0')
    return h > 0 ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`
  }
  const unit = (value: number, u: 'second' | 'minute') => fmt.number(value, { style: 'unit', unit: u, unitDisplay: 'short' })
  return total < 60 ? unit(total, 'second') : unit(Math.round(total / 60), 'minute')
}
