// Teaching hours (H-T04): the server keeps whole minutes, the professor types
// and reads hours.
import { formatDuration, type Formatters } from '../i18n/format'
import type { Locale } from '../i18n/messages'

export const HOURS_FIELDS = ['allocated_cours_minutes', 'allocated_td_minutes', 'allocated_tp_minutes'] as const
export type HoursField = (typeof HOURS_FIELDS)[number]

/** The server's bound: 1000 hours. */
const MAX_MINUTES = 60_000

/** Typed hours ("30", "1,5", "1.25") as minutes; null: empty (no allocation); undefined: not 0 to 1000 h in whole minutes. */
export function parseHours(text: string): number | null | undefined {
  const value = text.trim()
  if (value === '') return null
  const match = /^(\d+)(?:[.,](\d{1,6}))?$/.exec(value)
  if (!match) return undefined
  const [, whole, fraction = ''] = match
  const scale = 10 ** fraction.length
  const parts = Number(fraction) * 60
  if (parts % scale !== 0) return undefined
  const minutes = Number(whole) * 60 + parts / scale
  return minutes <= MAX_MINUTES ? minutes : undefined
}

/** A stored allocation as the field's text, with the language's decimal mark. */
export function hoursText(minutes: number | null | undefined, locale: Locale): string {
  if (minutes === null || minutes === undefined) return ''
  const text = String(Math.round((minutes / 60) * 10_000) / 10_000)
  return locale === 'fr' ? text.replace('.', ',') : text
}

/** "30 h", "1 h 30 min", "45 min", "0 h". */
export function formatHours(fmt: Formatters, minutes: number): string {
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  const parts: string[] = []
  if (hours > 0 || rest === 0) parts.push(fmt.number(hours, { style: 'unit', unit: 'hour', unitDisplay: 'short' }))
  if (rest > 0) parts.push(formatDuration(fmt, rest * 60))
  return parts.join(' ')
}
