import { cn } from './cn'
import { IconButton } from './IconButton'

interface StepperProps {
  /** data-testid of the group; parts are `${testId}-decrement`, `-value`, `-increment`. */
  testId: string
  /** Accessible name of the group ("Choix unique", "Points de participation"). */
  label: string
  value: number
  onChange: (value: number) => void
  min?: number
  max?: number
  step?: number
  /** Names of the two buttons ("Moins" / "Plus", "Retirer un point à Achraf Naciri"). */
  decrementLabel: string
  incrementLabel: string
  /** How the value reads (signed points "+3", a locale number); the number itself by default. */
  format?: (value: number) => string
  /**
   * `sm` 28px r8 buttons (QuestionGenerate's counts), `md` 30px r8 (Session's
   * participation points), `lg` 40px r11 (the phone, MQuestionGenerate).
   */
  size?: 'sm' | 'md' | 'lg'
  /** `points`: the minus in red and the plus in green (Session, StudentProfile). */
  tone?: 'neutral' | 'points'
  /** The value in Space Grotesk (QuestionGenerate's counts). */
  display?: boolean
  disabled?: boolean
  className?: string
}

const BUTTON: Record<NonNullable<StepperProps['size']>, string> = {
  sm: 'size-7 rounded-sm',
  md: 'size-7.5 rounded-sm',
  lg: 'size-10 rounded-control',
}

/**
 * − value + (UX0-T05): two bordered white icon buttons around the value
 * (600, centered, 18-28px wide). The value is announced as it changes; a
 * button is disabled at its bound.
 */
export function Stepper({ testId, label, value, onChange, min = -Infinity, max = Infinity, step = 1, decrementLabel, incrementLabel, format, size = 'md', tone = 'neutral', display = false, disabled = false, className }: StepperProps) {
  const set = (v: number) => onChange(Math.min(max, Math.max(min, v)))
  const iconSize = size === 'lg' ? 16 : size === 'md' ? 13 : 14
  return (
    <div data-testid={testId} role="group" aria-label={label} className={cn('inline-flex items-center gap-1 pointer-coarse:gap-2', className)}>
      <IconButton
        testId={`${testId}-decrement`}
        label={decrementLabel}
        icon="minus"
        variant="secondary"
        tone={tone === 'points' ? 'danger' : 'secondary'}
        iconSize={iconSize}
        className={BUTTON[size]}
        disabled={disabled || value - step < min}
        onClick={() => set(value - step)}
      />
      <output
        data-testid={`${testId}-value`}
        aria-live="polite"
        className={cn(
          'text-center font-semibold text-fg tabular-nums',
          size === 'lg' ? 'min-w-5.5 text-body' : size === 'md' ? 'min-w-7 text-body-sm font-bold' : 'min-w-4.5 text-body',
          display && 'font-display',
        )}
      >
        {format ? format(value) : value}
      </output>
      <IconButton
        testId={`${testId}-increment`}
        label={incrementLabel}
        icon="plus"
        variant="secondary"
        tone={tone === 'points' ? 'success' : 'secondary'}
        iconSize={iconSize}
        className={BUTTON[size]}
        disabled={disabled || value + step > max}
        onClick={() => set(value + step)}
      />
    </div>
  )
}
