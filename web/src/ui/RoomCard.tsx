import type { ReactNode } from 'react'
import { PRESS } from './button-styles'
import { cn } from './cn'
import { Icon } from './Icon'

/** What a room cell says: handed in (`done`), being typed (`typing`), released with nothing yet (`none`), not released (`locked`). */
export type RoomTone = 'done' | 'typing' | 'none' | 'locked'

const CELL_TONES: Record<RoomTone, string> = {
  done: 'bg-success-soft text-success-fg',
  typing: 'bg-accent-subtle text-accent-fg-strong',
  none: 'bg-surface-muted text-fg-muted',
  locked: 'bg-surface-subtle text-fg-muted',
}

interface RoomCellProps {
  /** data-testid of the cell. */
  testId: string
  tone: RoomTone
  /** What a screen reader hears ("Exercice 2 : rendu"). */
  label: string
  /** Opens the answer (a button); without it the cell is not a control. */
  onClick?: () => void
  /** The answer open beside the room: the 2px accent border (aria-pressed). */
  selected?: boolean
  /** Extra text (the version and its time) kept for assistive technology and for tests. */
  children?: ReactNode
}

/**
 * One exercise of one student in the live room (LiveLab, MLiveLab): a 30px
 * r8 square, green with a check when handed in, accent with a dot while
 * typed, grey when nothing yet, dashed with a lock when the exercise is not
 * released. A button when it opens an answer (44px on a coarse pointer).
 */
export function RoomCell({ testId, tone, label, onClick, selected = false, children }: RoomCellProps) {
  const classes = cn(
    'flex h-7.5 min-w-0 items-center justify-center rounded-sm border-2',
    CELL_TONES[tone],
    selected ? 'border-accent' : tone === 'locked' ? 'border-dashed border-border-strong' : 'border-transparent',
  )
  const inner = (
    <>
      {tone === 'done' && <Icon testId={`${testId}-check`} name="check" size={14} />}
      {tone === 'typing' && <span data-testid={`${testId}-dot`} aria-hidden="true" className="size-1.5 rounded-full bg-accent" />}
      {tone === 'locked' && <Icon testId={`${testId}-lock`} name="lock" size={12} />}
      {children}
    </>
  )
  if (!onClick) {
    return (
      <span data-testid={testId} role="img" aria-label={label} className={classes}>
        {inner}
      </span>
    )
  }
  return (
    <button type="button" data-testid={testId} aria-label={label} aria-pressed={selected} onClick={onClick} className={cn(classes, 'cursor-pointer pointer-coarse:h-11', PRESS)}>
      {inner}
    </button>
  )
}

interface RoomCardProps {
  /** data-testid of the card; parts are `${testId}-head`, `-name`, `-flags`, `-cells`. */
  testId: string
  /** The student's avatar (a node: the kit's Avatar). */
  avatar: ReactNode
  name: string
  /** After the name: the help hand, the idle mark. */
  flags?: ReactNode
  /** The student is asking for help: the card takes the to-do border. */
  attention?: boolean
  /** The student's cells, one per exercise (RoomCell). */
  children: ReactNode
  /** Under the cells (the reopen link). */
  footer?: ReactNode
  className?: string
}

/**
 * A student of the live room (LiveLab): an r14 card with the avatar and the
 * name (13px 600, cut with an ellipsis) and the row of exercise cells under
 * it; phones draw the same card narrower (MLiveLab).
 */
export function RoomCard({ testId, avatar, name, flags, attention = false, children, footer, className }: RoomCardProps) {
  return (
    <div data-testid={testId} className={cn('min-w-0 rounded-xl border bg-surface p-2.5', attention ? 'border-orange' : 'border-border', className)}>
      <div data-testid={`${testId}-head`} className="flex items-center gap-2">
        {avatar}
        <span data-testid={`${testId}-name`} dir="auto" className="min-w-0 flex-1 truncate text-body-sm font-semibold">
          {name}
        </span>
        {flags && (
          <span data-testid={`${testId}-flags`} className="flex shrink-0 items-center gap-1">
            {flags}
          </span>
        )}
      </div>
      <div data-testid={`${testId}-cells`} className="mt-2 grid grid-cols-[repeat(auto-fit,minmax(1.75rem,1fr))] gap-1">
        {children}
      </div>
      {footer}
    </div>
  )
}
