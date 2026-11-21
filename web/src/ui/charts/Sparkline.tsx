import { cn } from '../cn'

interface SparklineProps {
  /** data-testid of the chart; parts are `-line`, `-dot`. */
  testId: string
  /** What a screen reader reads ("Tendance de présence sur 8 séances"); the drawing is one image. */
  label: string
  /** Chronological values; a missing one (null) is skipped, the line goes on. */
  values: (number | null)[]
  className?: string
}

// Main's KPI sparkline: 72x28, a 2px line with round joins, a 2.6px dot on the last point.
const W = 72
const H = 28
const PAD = 2
const DOT = 2.6
// A flat or nearly flat series stays flat: the scale never spans less than this many units.
const MIN_SPAN = 10

/**
 * The attendance trend in the KPI card (UX0-T07 style, UX2-T03; Main): the
 * accent polyline over the values scaled to their own range, the last point
 * marked with a dot. Hand-rolled SVG (no chart library, ROADMAP §2.7). Draws
 * nothing without a value. Mirrored in RTL, like the bar chart beside it:
 * the series reads from the start side.
 */
export function Sparkline({ testId, label, values, className }: SparklineProps) {
  const known = values.flatMap((v, i) => (v !== null && Number.isFinite(v) ? [{ v, i }] : []))
  if (known.length === 0) return null
  const lo = Math.min(...known.map((k) => k.v))
  const hi = Math.max(...known.map((k) => k.v))
  const span = Math.max(hi - lo, MIN_SPAN)
  const mid = (hi + lo) / 2
  const last = values.length - 1
  const points = known.map(({ v, i }) => {
    const x = last > 0 ? PAD + (i / last) * (W - 2 * PAD) : W / 2
    const y = H / 2 - ((v - mid) / span) * (H - 2 * PAD - 2 * DOT)
    return [x, y] as const
  })
  const tail = points[points.length - 1]!
  return (
    <svg data-testid={testId} data-chart="sparkline" role="img" aria-label={label} viewBox={`0 0 ${W} ${H}`} className={cn('h-7 w-18 shrink-0 rtl:-scale-x-100', className)}>
      {points.length > 1 && (
        <polyline
          data-testid={`${testId}-line`}
          points={points.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(' ')}
          fill="none"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          className="stroke-accent"
        />
      )}
      <circle data-testid={`${testId}-dot`} cx={tail[0]} cy={tail[1]} r={DOT} className="fill-accent" />
    </svg>
  )
}
