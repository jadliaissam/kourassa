import { cn } from '../cn'
import { ChartData } from './ChartData'
import { share } from './chart-math'

export interface BarDatum {
  /** Used in test ids; kebab-case. */
  key: string
  /** Under the bar ("S1"). */
  label: string
  value: number
  /** Above the bar; defaults to the value ("92"). */
  display?: string
  /** The line a screen reader reads for this bar ("S1 — 92 %"); defaults to the label, a dash and `display`. */
  srText?: string
  /** The last or current item: an accent bar, its figures in fg (Main's S8). */
  current?: boolean
}

interface BarChartProps {
  /** data-testid of the chart; parts are `-plot`, `-bar-${key}`, `-value-${key}`, `-labels`, `-label-${key}`, `-data`. */
  testId: string
  /** The chart's title for assistive tech ("Présence par séance"); the heading on screen is the caller's. */
  label: string
  data: BarDatum[]
  /** Height of the plot box in px (default 150, Main). */
  height?: number
  /** The value of a full bar (default: the largest value). */
  max?: number
  /** The value of an empty bar (default 0). Main draws its bars from 32 % (2px a point); the kit starts at 0. */
  min?: number
  className?: string
}

// The value line above a bar (11px and a 6px gap) and the 8px under the bars.
const CHROME = 30

/**
 * Vertical bars (UX0-T07; Main's attendance per session): bars r6 in
 * accent-soft-strong, the current one in the accent, values 11px muted above
 * (700 fg for the current), labels 11px muted under, a dashed baseline; gap
 * 10, plot 150px. Hand-rolled HTML (no chart library, ROADMAP §2.7).
 */
export function BarChart({ testId, label, data, height = 150, max, min = 0, className }: BarChartProps) {
  const top = max ?? Math.max(min + 1, ...data.map((d) => d.value))
  const plot = height - CHROME
  return (
    <div data-testid={testId} data-chart="bar" className={cn('flex flex-col', className)}>
      <div
        data-testid={`${testId}-plot`}
        aria-hidden="true"
        className="flex items-end gap-2.5 border-b border-dashed border-border pb-2"
        style={{ blockSize: height }}
      >
        {data.map((d) => (
          <div key={d.key} data-testid={`${testId}-column-${d.key}`} className="flex min-w-0 flex-1 flex-col items-center gap-1.5">
            <span data-testid={`${testId}-value-${d.key}`} className={cn('text-micro tabular-nums', d.current ? 'font-bold text-fg' : 'text-fg-muted')}>
              {d.display ?? String(d.value)}
            </span>
            <div
              data-testid={`${testId}-bar-${d.key}`}
              className={cn('w-full rounded-xs transition-[block-size] duration-200 ease-out motion-reduce:transition-none', d.current ? 'bg-accent' : 'bg-accent-soft-strong')}
              style={{ blockSize: (share(d.value, min, top) / 100) * plot }}
            />
          </div>
        ))}
      </div>
      <div data-testid={`${testId}-labels`} aria-hidden="true" className="mt-2 flex gap-2.5 text-micro text-fg-muted">
        {data.map((d) => (
          <span key={d.key} data-testid={`${testId}-label-${d.key}`} className={cn('min-w-0 flex-1 truncate text-center', d.current && 'font-semibold text-fg')}>
            {d.label}
          </span>
        ))}
      </div>
      <ChartData testId={`${testId}-data`} label={label} lines={data.map((d) => ({ key: d.key, text: d.srText ?? `${d.label} — ${d.display ?? d.value}` }))} />
    </div>
  )
}
