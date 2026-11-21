import { cn } from '../cn'
import { ChartData } from './ChartData'
import { share } from './chart-math'

export interface HistogramBin {
  /** Used in test ids; kebab-case. */
  key: string
  /** Under the bar: the bin's lower bound ("0", "2", …, "18"). */
  label: string
  count: number
  /** A bin under the threshold (notes under 10/20): drawn in chart-low. */
  low?: boolean
  /** The line a screen reader reads ("De 8 à 10 : 3 étudiants"); defaults to the label, a dash and the count. */
  srText?: string
}

interface HistogramProps {
  /** data-testid of the chart; parts are `-plot`, `-bar-${key}`, `-count-${key}`, `-labels`, `-label-${key}`, `-note`, `-data`. */
  testId: string
  /** The chart's title for assistive tech ("Répartition des notes"). */
  label: string
  bins: HistogramBin[]
  /** Height of the plot box in px (default 150, QuizResults). */
  height?: number
  /** The legend line under the axis, 12px muted ("Nombre d’étudiants par tranche de 2 points · en rouge : sous 10"). */
  note?: string
  className?: string
}

// The count above a bar (10px and a 4px gap) and the room the tallest bar leaves.
const CHROME = 30

/**
 * Counts per bin (UX0-T07; QuizResults' notes per 2-point bin): bars with
 * 5px top and 2px bottom corners, the accent for the bins at or above the
 * threshold and chart-low (FCA5A5) under it, a 2px sliver for an empty bin,
 * counts 10px muted above (none for 0), the bins' lower bounds 11px under,
 * a solid baseline; gap 6, plot 150px. Hand-rolled HTML.
 */
export function Histogram({ testId, label, bins, height = 150, note, className }: HistogramProps) {
  const top = Math.max(1, ...bins.map((b) => b.count))
  const plot = height - CHROME
  return (
    <div data-testid={testId} data-chart="histogram" className={cn('flex flex-col', className)}>
      <div data-testid={`${testId}-plot`} aria-hidden="true" className="flex items-end gap-1.5 border-b border-border" style={{ blockSize: height }}>
        {bins.map((b) => (
          <div key={b.key} data-testid={`${testId}-column-${b.key}`} className="flex min-w-0 flex-1 flex-col items-center gap-1">
            <span data-testid={`${testId}-count-${b.key}`} className="min-h-3.5 text-overline font-normal tracking-normal text-fg-muted tabular-nums">
              {b.count > 0 ? b.count : ''}
            </span>
            <div
              data-testid={`${testId}-bar-${b.key}`}
              className={cn('w-full rounded-t-code rounded-b-4xs transition-[block-size] duration-200 ease-out motion-reduce:transition-none', b.low ? 'bg-chart-low' : 'bg-accent')}
              style={{ blockSize: Math.max(2, (share(b.count, 0, top) / 100) * plot) }}
            />
          </div>
        ))}
      </div>
      <div data-testid={`${testId}-labels`} aria-hidden="true" className="mt-1.5 flex gap-1.5 text-micro text-fg-muted">
        {bins.map((b) => (
          <span key={b.key} data-testid={`${testId}-label-${b.key}`} className="min-w-0 flex-1 truncate text-center tabular-nums">
            {b.label}
          </span>
        ))}
      </div>
      {note && (
        <p data-testid={`${testId}-note`} className="mt-2 text-caption text-fg-muted">
          {note}
        </p>
      )}
      <ChartData testId={`${testId}-data`} label={label} lines={bins.map((b) => ({ key: b.key, text: b.srText ?? `${b.label} — ${b.count}` }))} />
    </div>
  )
}
