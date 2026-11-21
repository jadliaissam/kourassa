import type { ReactNode } from 'react'
import { cn } from '../cn'
import { ProgressBar, type ProgressTone } from '../ProgressBar'
import { hbarTone, type HBarTone } from './chart-math'

export interface HBarItem {
  /** Used in test ids; kebab-case. */
  key: string
  label: string
  /** 0 to 100. */
  value: number
  /** The figure written after the bar ("42 %"). */
  display: string
  /** A leading number ("1."). */
  index?: string
  /** A 26px tile before the label (the question type). */
  icon?: ReactNode
  /** Overrides the tone the thresholds give. */
  tone?: HBarTone
}

interface HBarListProps {
  /** data-testid of the list; each row is `${testId}-row-${key}` with `-index`, `-icon`, `-label`, `-bar`, `-value`. */
  testId: string
  /** The list's accessible name ("Réussite par question"). */
  label: string
  items: HBarItem[]
  /** Under `danger` the bar is red, under `warning` amber, green from there (default 40 and 60: QuizResults). */
  thresholds?: { danger: number; warning: number }
  className?: string
}

const FILL: Record<HBarTone, ProgressTone> = { success: 'success', warning: 'warning-bright', danger: 'danger' }

/**
 * One horizontal bar per item (UX0-T07; QuizResults' success per question,
 * the hardest in red): rows min-h 46, a divider above each, the 13/600 muted
 * index, an optional 26px tile, the 13px label (ellipsis), then a 190px
 * group: the 8px bar (red under 40, amber F59E0B under 60, else green) and
 * the 13px bold figure, red for a red bar. A list, the figures written: it
 * is its own text alternative; each bar is a labelled progressbar.
 */
export function HBarList({ testId, label, items, thresholds, className }: HBarListProps) {
  return (
    <ol data-testid={testId} data-chart="hbar" aria-label={label} className={cn('flex flex-col', className)}>
      {items.map((it) => {
        const tone = it.tone ?? hbarTone(it.value, thresholds)
        const p = `${testId}-row-${it.key}`
        return (
          <li key={it.key} data-testid={p} className="flex min-h-11.5 items-center gap-2.5 border-t border-divider py-1.5">
            {it.index && (
              <span data-testid={`${p}-index`} className="w-7 shrink-0 text-body-sm font-semibold text-fg-muted tabular-nums">
                {it.index}
              </span>
            )}
            {it.icon && (
              <span data-testid={`${p}-icon`} aria-hidden="true" className="flex w-7.5 shrink-0">
                {it.icon}
              </span>
            )}
            <span data-testid={`${p}-label`} className="min-w-0 flex-1 truncate text-body-sm text-fg">
              {it.label}
            </span>
            <span data-testid={`${p}-group`} className="flex w-32 shrink-0 items-center gap-2 md:w-47.5">
              <ProgressBar testId={`${p}-bar`} label={it.label} valueText={it.display} value={it.value} tone={FILL[tone]} size="lg" className="flex-1" />
              <strong data-testid={`${p}-value`} className={cn('w-9.5 shrink-0 text-end text-body-sm font-bold tabular-nums', tone === 'danger' ? 'text-danger-fg' : 'text-fg')}>
                {it.display}
              </strong>
            </span>
          </li>
        )
      })}
    </ol>
  )
}
