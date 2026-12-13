// Chart bars and the quota's colours for the AI connector's admin screens (MCP-T04).
import type { Formatters } from '../i18n/format'
import type { TranslateFn } from '../i18n/translate'
import type { ProgressTone } from '../ui/ProgressBar'
import type { UsageBar } from './McpChart'
import { MCP_TIME_ZONE, type DayPoint, type HourPoint, type QuotaTone } from './mcp-api'

const hourIn = new Intl.DateTimeFormat('en-GB', { timeZone: MCP_TIME_ZONE, hour: '2-digit', hourCycle: 'h23' })

export const QUOTA_BAR: Record<QuotaTone, ProgressTone> = { ok: 'accent', warning: 'warning', danger: 'danger' }

/** One bar per hour, each Casablanca day's first hour labelled with the day. */
export function hourlyBars(points: HourPoint[], fmt: Formatters, t: TranslateFn): UsageBar[] {
  return points.map((p, i) => ({
    key: `h${i}`,
    calls: p.calls,
    refused: p.refused,
    axis: hourIn.format(new Date(p.hour)) === '00' ? fmt.dayMonth(p.hour) : undefined,
    text: t('mcp.usage.barText', { when: fmt.dateTime(p.hour), calls: fmt.number(p.calls), refused: fmt.number(p.refused) }),
  }))
}

/** One bar per day, about eight of them labelled. */
export function dailyBars(points: DayPoint[], fmt: Formatters, t: TranslateFn): UsageBar[] {
  const every = Math.max(1, Math.ceil(points.length / 8))
  return points.map((p, i) => ({
    key: `d${p.day}`,
    calls: p.calls,
    refused: p.refused,
    axis: i % every === 0 ? fmt.dayMonth(p.day) : undefined,
    text: t('mcp.usage.barText', { when: fmt.date(p.day), calls: fmt.number(p.calls), refused: fmt.number(p.refused) }),
  }))
}

const casaHour = new Intl.DateTimeFormat('en-CA', {
  timeZone: 'Africa/Casablanca',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  hourCycle: 'h23',
})

// Whether the hourly rows start at or before the first hour of the range's
// first day (Casablanca), so an hourly chart shows the whole range.
export function hourlyCoversFrom(hourlyFrom: string | null, from: string): boolean {
  if (!hourlyFrom) return false
  const d = new Date(hourlyFrom)
  if (Number.isNaN(d.getTime())) return false
  const p = Object.fromEntries(casaHour.formatToParts(d).map((x) => [x.type, x.value]))
  return `${p.year}-${p.month}-${p.day}T${p.hour}` <= `${from}T00`
}
