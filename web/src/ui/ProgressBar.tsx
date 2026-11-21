import { cn } from './cn'

/** The fills the artboards draw: accent (in progress), success (done), danger (below threshold), warning (D97706) and warning-bright (F59E0B), accent-muted (A5B4FC, Labs' "in progress"). */
export type ProgressTone = 'accent' | 'success' | 'danger' | 'warning' | 'warning-bright' | 'accent-muted'

const FILLS: Record<ProgressTone, string> = {
  accent: 'bg-brand',
  success: 'bg-success',
  danger: 'bg-danger',
  warning: 'bg-warning',
  'warning-bright': 'bg-warning-bright',
  'accent-muted': 'bg-accent-muted',
}

const clamp = (n: number) => (Number.isFinite(n) ? Math.min(100, Math.max(0, n)) : 0)

interface BarProps {
  /** Accessible name ("Rendus", "Progression de Salma Tazi"). */
  label: string
  /** What a screen reader reads for the value ("11 sur 38 rendus"); defaults to the percentage. */
  valueText?: string
  /** `md` 6px (default, 41 of the 54 drawn), `lg` 8px (QuizResults' success per question). */
  size?: 'md' | 'lg'
  /** The width comes from the caller (`w-20` inline, as Assignments draws it, or `flex-1`); full width by default. */
  className?: string
}

interface ProgressBarProps extends BarProps {
  /** data-testid of the track; the fill is `${testId}-fill`. */
  testId: string
  /** 0 to 100. */
  value: number
  tone?: ProgressTone
}

/**
 * The artboards' progress bar (UX0-T05; Supports, Students, LiveLab, Main,
 * Quizzes…): a 6px pill track in `divider`, a rounded fill. role=progressbar
 * with its value; the figure is always written next to it on screen (the
 * drawn fills are under 3:1 on white, design-spec §1.6).
 */
export function ProgressBar({ testId, value, tone = 'accent', label, valueText, size = 'md', className }: ProgressBarProps) {
  const pct = clamp(value)
  return (
    <div
      data-testid={testId}
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(pct)}
      aria-valuetext={valueText}
      className={cn('w-full overflow-hidden rounded-pill bg-divider', size === 'lg' ? 'h-2' : 'h-1.5', className)}
    >
      <div
        data-testid={`${testId}-fill`}
        className={cn('h-full rounded-pill transition-[inline-size] duration-200 ease-out motion-reduce:transition-none', FILLS[tone])}
        style={{ inlineSize: `${pct}%` }}
      />
    </div>
  )
}

interface StackedProgressBarProps extends BarProps {
  /** data-testid of the track; each segment is `${testId}-segment-${i}`. */
  testId: string
  /** Percentages from the start (done, then in progress); their sum is capped at 100. */
  segments: { value: number; tone: ProgressTone }[]
}

/**
 * The stacked bar (Assignments: graded in green then handed in in accent;
 * Labs: done then in progress): square segments side by side in the
 * rounded track. aria-valuenow is the total.
 */
export function StackedProgressBar({ testId, segments, label, valueText, size = 'md', className }: StackedProgressBarProps) {
  // Each segment is capped by what the earlier ones left.
  const parts = segments.reduce<{ value: number; tone: ProgressTone }[]>((acc, s) => {
    const used = acc.reduce((sum, p) => sum + p.value, 0)
    return [...acc, { tone: s.tone, value: Math.min(clamp(s.value), 100 - used) }]
  }, [])
  const total = parts.reduce((sum, p) => sum + p.value, 0)
  return (
    <div
      data-testid={testId}
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(total)}
      aria-valuetext={valueText}
      className={cn('flex w-full overflow-hidden rounded-pill bg-divider', size === 'lg' ? 'h-2' : 'h-1.5', className)}
    >
      {parts.map((p, i) => (
        <div
          key={i}
          data-testid={`${testId}-segment-${i}`}
          className={cn('h-full shrink-0 transition-[inline-size] duration-200 ease-out motion-reduce:transition-none', FILLS[p.tone])}
          style={{ inlineSize: `${p.value}%` }}
        />
      ))}
    </div>
  )
}
