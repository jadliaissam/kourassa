// Pure helpers of the Discussion search (UX3-T06): highlights from the
// server's spans (UTF-16 offsets), the thread's own highlight of a query,
// the "Période" filter's instants in the org's time zone, and how coverage
// and counts are told.
import { intlZone, zonedDayStart } from '../i18n/format'
import type { ChatHighlight, ChatSearchChannel, ChatSearchTotals } from '../app/chat-search-api'

export interface TextPart {
  text: string
  mark: boolean
}

/** Cuts a text into plain and marked parts; ranges are clamped, sorted and merged (a bad span never throws). */
export function partsOf(text: string, ranges: { start: number; end: number }[]): TextPart[] {
  const sorted = ranges
    .map((r) => ({ start: Math.max(0, Math.min(text.length, r.start)), end: Math.max(0, Math.min(text.length, r.end)) }))
    .filter((r) => r.end > r.start)
    .sort((a, b) => a.start - b.start)
  const parts: TextPart[] = []
  let at = 0
  for (const r of sorted) {
    const start = Math.max(r.start, at)
    if (r.end <= start) continue
    if (start > at) parts.push({ text: text.slice(at, start), mark: false })
    parts.push({ text: text.slice(start, r.end), mark: true })
    at = r.end
  }
  if (at < text.length) parts.push({ text: text.slice(at), mark: false })
  return parts
}

/** A server highlight as parts (the ellipses of a cut text are drawn by the caller from `cut_start` / `cut_end`). */
export const highlightParts = (h: ChatHighlight): TextPart[] => partsOf(h.text, h.matches)

// What the server's app_fold (00120) drops before it matches: Arabic marks, tatweel, zero-width characters.
const DROPPED = /^[\u064B-\u065F\u0670\u0640\u200B-\u200F\u2060\uFEFF]$/
// Letters unaccent expands or flattens that NFKD leaves alone.
const EXPAND: Record<string, string> = { œ: 'oe', Œ: 'OE', æ: 'ae', Æ: 'AE', ß: 'ss', ø: 'o', Ø: 'O', đ: 'd', Đ: 'D', ł: 'l', Ł: 'L', ı: 'i' }

/**
 * The text as app_fold folds it (unaccent, then lower case; Arabic marks
 * dropped; runs of white space made one), with the original range of each
 * folded unit, so a match maps back to the text shown.
 */
function foldWithMap(text: string): { folded: string; from: number[]; to: number[] } {
  let folded = ''
  const from: number[] = []
  const to: number[] = []
  let i = 0
  for (const ch of text) {
    const next = i + ch.length
    if (/^\s$/u.test(ch)) {
      if (folded.endsWith(' ') && to.length > 0) to[to.length - 1] = next
      else {
        folded += ' '
        from.push(i)
        to.push(next)
      }
    } else if (!DROPPED.test(ch)) {
      const f = (EXPAND[ch] ?? ch).normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase()
      for (const u of f) {
        for (let k = 0; k < u.length; k++) {
          folded += u[k]
          from.push(i)
          to.push(next)
        }
      }
    }
    i = next
  }
  return { folded, from, to }
}

/** Where a query occurs in a text, folded like the server does, in UTF-16 offsets of the original text; the thread's highlight. */
export function findMatches(text: string, query: string): { start: number; end: number }[] {
  const q = foldWithMap(query).folded.trim()
  if (q === '') return []
  const { folded, from, to } = foldWithMap(text)
  const found: { start: number; end: number }[] = []
  for (let at = folded.indexOf(q); at !== -1; at = folded.indexOf(q, at + q.length)) {
    let end = to[at + q.length - 1] ?? text.length
    // The marks that fold away right after the match are part of it (as the server counts them).
    while (end < text.length) {
      const c = String.fromCodePoint(text.codePointAt(end) ?? 0)
      if (!/^\p{M}$/u.test(c) && !DROPPED.test(c)) break
      end += c.length
    }
    found.push({ start: from[at] ?? 0, end })
  }
  return found
}

export type Period = 'all' | 'today' | 'week' | 'month' | 'custom'
export const PERIODS: Period[] = ['all', 'today', 'week', 'month', 'custom']

/** Today's date (YYYY-MM-DD) in a time zone; the zone as the project's formatters read it (Morocco's permanent UTC+0 from 20 Sep 2026, even on a stale engine). */
export function zonedToday(now: Date, timeZone: string): string {
  const p = new Intl.DateTimeFormat('en-CA', { timeZone: intlZone(timeZone, now.getTime()), year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(now)
  const get = (t: string) => p.find((x) => x.type === t)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')}`
}

export interface PeriodRange {
  since?: string
  until?: string
}

/**
 * The instants of a "Période" in the org's zone (rule 2.9.13): days start at
 * the zone's midnight, `since` inclusive and `until` exclusive. "Aujourd'hui"
 * is today from midnight, "7 jours" the last 7 days with today, "30 jours" the
 * last 30; a custom range takes its two days whole (either may be empty).
 * Undefined when a custom day is malformed or the end precedes the start.
 */
export function periodRange(period: Period, timeZone: string, now: Date, custom: { from: string; to: string } = { from: '', to: '' }): PeriodRange | undefined {
  if (period === 'all') return {}
  const today = zonedToday(now, timeZone)
  if (period !== 'custom') {
    const back = period === 'today' ? 0 : period === 'week' ? -6 : -29
    const since = zonedDayStart(today, timeZone, back)
    return since ? { since: since.toISOString() } : undefined
  }
  const since = custom.from ? zonedDayStart(custom.from, timeZone) : undefined
  const until = custom.to ? zonedDayStart(custom.to, timeZone, 1) : undefined
  if ((custom.from && !since) || (custom.to && !until)) return undefined
  if (since && until && since >= until) return undefined
  return { ...(since && { since: since.toISOString() }), ...(until && { until: until.toISOString() }) }
}

/** A count as shown: "1000+" when the server's cap cut the list. */
export const countText = (n: number, capped: boolean) => (capped && n >= 1000 ? '1000+' : String(n))

/** The scope's count among the totals. */
export const scopeTotal = (totals: ChatSearchTotals, scope: 'all' | 'messages' | 'people' | 'files') => totals[scope]

/** The oldest `searched_from` among the channels that are only partly searched; null when every channel is complete. */
export function partialSince(channels: ChatSearchChannel[]): string | null {
  const dates = channels.filter((c) => c.partial && c.searched_from).map((c) => c.searched_from as string)
  if (dates.length === 0) return channels.some((c) => c.partial) ? '' : null
  // The latest of the starts: before it, at least one conversation was not searched.
  return dates.reduce((a, b) => (a > b ? a : b))
}
