import type { ReactNode } from 'react'
import { PRESS } from './button-styles'
import { cn } from './cn'
import { Icon } from './Icon'

/** What a progress cell says: an answer handed in (`done`), one being typed (`typing`), nothing yet (`none`). */
export type AnswerTone = 'done' | 'typing' | 'none'

const TILE_TONES: Record<AnswerTone, string> = {
  done: 'bg-success-soft text-success-fg',
  typing: 'bg-accent-subtle text-accent-fg-strong',
  none: 'bg-surface-muted text-fg-muted',
}

const CHIP_TONES: Record<AnswerTone, string> = {
  done: 'bg-success text-inverse-fg',
  typing: 'bg-accent text-inverse-fg',
  none: 'bg-neutral-subtle text-fg-muted',
}

interface AnswerTileProps {
  /** data-testid of the tile; the check is `${testId}-check`, the typing dot `${testId}-dot`. */
  testId: string
  tone: AnswerTone
  /** Opens the answer (a button); without it the tile is plain text (an empty cell, a read-only view). */
  onClick?: () => void
  /** The answer open beside the grid: the 2px accent border (aria-pressed). */
  selected?: boolean
  /** Accessible name of the button (the cell says its student, exercise, version and date). */
  label?: string
  /** An answer being edited again on top of a handed-in one: the dot shows before the text. */
  typing?: boolean
  className?: string
  children: ReactNode
}

/**
 * A cell of the labs' progress grid (Lab): a r8 tile, 13px, the version
 * and date at the start and a check at the end when an answer is handed in
 * (green soft), a dot and "en cours d'écriture" while one is typed (accent
 * subtle), a muted dash for nothing. The selected tile gets the 2px accent
 * border. A button when it opens something (min 32px high, 44px on a coarse pointer).
 */
export function AnswerTile({ testId, tone, onClick, selected = false, label, typing = false, className, children }: AnswerTileProps) {
  const classes = cn(
    'flex min-h-9 w-full min-w-24 items-center justify-between gap-2 rounded-sm px-3 text-body-sm',
    'border-2',
    selected ? 'border-accent' : 'border-transparent',
    TILE_TONES[tone],
    className,
  )
  const inner = (
    <>
      <span data-testid={`${testId}-text`} className="inline-flex min-w-0 items-center gap-1.5 truncate tabular-nums">
        {(tone === 'typing' || typing) && <span data-testid={`${testId}-dot`} aria-hidden="true" className="size-1.5 shrink-0 rounded-full bg-accent" />}
        {children}
      </span>
      {tone === 'done' && <Icon testId={`${testId}-check`} name="check" size={14} />}
    </>
  )
  if (!onClick) {
    return (
      <span data-testid={testId} className={classes}>
        {inner}
      </span>
    )
  }
  return (
    <button type="button" data-testid={testId} aria-pressed={selected} aria-label={label} onClick={onClick} className={cn(classes, 'cursor-pointer pointer-coarse:min-h-11', PRESS)}>
      {inner}
    </button>
  )
}

interface AnswerChipProps {
  /** data-testid of the chip. */
  testId: string
  tone: AnswerTone
  /** The exercise's number. */
  children: ReactNode
  /** What the chip says to a screen reader ("Exercice 2 : rendu"). */
  label: string
  className?: string
}

/**
 * The phone's progress chip (MLab): a 24px r6 square holding the exercise
 * number, solid green when handed in, accent while typed, grey when
 * nothing. Not a control: the row it sits in opens the student's answers.
 */
export function AnswerChip({ testId, tone, children, label, className }: AnswerChipProps) {
  return (
    <span
      data-testid={testId}
      role="img"
      aria-label={label}
      className={cn('inline-flex size-6 items-center justify-center rounded-xs text-caption font-semibold tabular-nums', CHIP_TONES[tone], tone === 'none' && 'opacity-70', className)}
    >
      {children}
    </span>
  )
}
