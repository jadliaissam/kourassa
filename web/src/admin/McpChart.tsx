// The AI connector's load chart (MCP-T04): one thin bar per hour or per day,
// its refused calls drawn in red on top of the accepted ones. Hand-rolled
// like the kit's charts (no chart library, ROADMAP §2.7); the drawing is
// aria-hidden and ChartData reads the figures out.
import { ChartData } from '../ui/charts/ChartData'
import { useI18n } from '../i18n/i18n-context'

export interface UsageBar {
  /** Used in test ids; kebab-case. */
  key: string
  calls: number
  refused: number
  /** The label under the bar, if any (a day's first hour, every few days). */
  axis?: string
  /** The bar's tooltip and its line for assistive tech. */
  text: string
}

export function UsageBars({ testId, label, bars, height = 160 }: { testId: string; label: string; bars: UsageBar[]; height?: number }) {
  const { t } = useI18n()
  const top = Math.max(1, ...bars.map((b) => b.calls))
  const pct = (v: number) => (v <= 0 ? 0 : Math.max(1.5, (v / top) * 100))
  return (
    <div data-testid={testId} data-chart="usage" className="flex flex-col">
      <div data-testid={`${testId}-plot`} aria-hidden="true" className="flex items-end gap-px border-b border-dashed border-border" style={{ blockSize: height }}>
        {bars.map((b) => (
          <div
            key={b.key}
            data-testid={`${testId}-bar-${b.key}`}
            data-calls={b.calls}
            data-refused={b.refused}
            title={b.text}
            className="flex h-full min-w-0 flex-1 flex-col justify-end"
          >
            <div data-testid={`${testId}-bar-${b.key}-refused`} className="bg-danger" style={{ blockSize: `${pct(b.refused)}%` }} />
            <div data-testid={`${testId}-bar-${b.key}-ok`} className="bg-accent-soft-strong" style={{ blockSize: `${pct(b.calls - b.refused)}%` }} />
          </div>
        ))}
      </div>
      <div data-testid={`${testId}-axis`} aria-hidden="true" className="relative mt-1.5 h-4 overflow-hidden text-micro text-fg-muted">
        {bars.map((b, i) =>
          b.axis ? (
            <span key={b.key} data-testid={`${testId}-axis-${b.key}`} className="absolute whitespace-nowrap tabular-nums" style={{ insetInlineStart: `${(i / bars.length) * 100}%` }}>
              {b.axis}
            </span>
          ) : null,
        )}
      </div>
      <div data-testid={`${testId}-legend`} aria-hidden="true" className="mt-2 flex flex-wrap gap-4 text-xs text-fg-muted">
        <span data-testid={`${testId}-legend-calls`} className="flex items-center gap-1.5">
          <span data-testid={`${testId}-legend-calls-swatch`} className="size-2.5 rounded-xs bg-accent-soft-strong" />
          {t('mcp.usage.calls')}
        </span>
        <span data-testid={`${testId}-legend-refused`} className="flex items-center gap-1.5">
          <span data-testid={`${testId}-legend-refused-swatch`} className="size-2.5 rounded-xs bg-danger" />
          {t('mcp.usage.refused')}
        </span>
      </div>
      <ChartData testId={`${testId}-data`} label={label} lines={bars.filter((b) => b.calls > 0).map((b) => ({ key: b.key, text: b.text }))} />
    </div>
  )
}
