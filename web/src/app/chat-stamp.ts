// The time shown on a conversation row (UX3-T05), by calendar day in the
// org's zone: today the clock, yesterday "Hier", else the weekday (within a
// week) or the date. A message from 23:00 yesterday is "Hier" even when it is
// less than 24 hours old.
import { wallClock } from '../workspace/attendance-api'
import { INTL_TAG, type Locale } from '../i18n/messages'
import type { Formatters } from '../i18n/format'

export function conversationStamp(fmt: Formatters, locale: Locale, timeZone: string | null, at: string | null, now: number = Date.now()): string {
  if (!at || timeZone === null) return ''
  const day = (t: string | number) => wallClock(new Date(t), timeZone).slice(0, 10)
  const d = day(at)
  const today = day(now)
  if (d === today) return fmt.time(at)
  const yesterday = new Date(Date.parse(`${today}T00:00:00Z`) - 86_400_000).toISOString().slice(0, 10)
  if (d === yesterday) {
    const word = new Intl.RelativeTimeFormat(INTL_TAG[locale], { numeric: 'auto' }).format(-1, 'day')
    return word.charAt(0).toLocaleUpperCase(INTL_TAG[locale]) + word.slice(1)
  }
  return fmt.relativeCompact(at, now)
}
