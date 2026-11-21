import type { ReactNode } from 'react'
import { cn } from './cn'
import { IconButton } from './IconButton'

interface SelectionBarProps {
  /** data-testid of the bar; parts are `${testId}-count`, `-actions`, `-clear`. */
  testId: string
  /** "2 sélectionnés" (the caller pluralizes); announced politely as it changes. */
  countText: string
  /** Accessible name of the clear button ("Annuler la sélection"). */
  clearLabel: string
  onClear: () => void
  /** Buttons with `variant="on-dark"` (or `on-dark-danger`), `size="sm"`. */
  children: ReactNode
  className?: string
}

/**
 * The bulk-action bar (UX0-T05; Students, StudentsImport): inside the table
 * card, margin 8, r12, the ink fill with white text, padding 6 6 6 14, gap 8,
 * wrapping; the count 13/600, the on-dark actions, the clear icon pushed to
 * the end. A labelled group (not a toolbar: its buttons keep their own tab
 * stops, no arrow-key roving).
 */
export function SelectionBar({ testId, countText, clearLabel, onClear, children, className }: SelectionBarProps) {
  return (
    <div
      data-testid={testId}
      role="group"
      aria-label={countText}
      className={cn('m-2 flex flex-wrap items-center gap-2 rounded-lg bg-inverse py-1.5 ps-3.5 pe-1.5 text-inverse-fg', className)}
    >
      <span data-testid={`${testId}-count`} aria-live="polite" className="me-1.5 text-body-sm font-semibold">
        {countText}
      </span>
      <div data-testid={`${testId}-actions`} className="contents">
        {children}
      </div>
      <IconButton testId={`${testId}-clear`} label={clearLabel} icon="close" variant="on-dark" size="sm" className="ms-auto rounded-control-sm" onClick={onClear} />
    </div>
  )
}
