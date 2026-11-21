import type { ReactNode } from 'react'
import { cn } from './cn'

interface StickyActionBarProps {
  testId: string
  /** One or two `size="lg"` Buttons (full width, they share the row). */
  children: ReactNode
  /** Names the group for screen readers when the actions need a context. */
  label?: string
  className?: string
}

/**
 * The phone page's main actions (UX0-T06; 11 phone artboards: MAssignment,
 * MGrading, MQuizDetail…): sticks to the bottom of the page, white with a
 * top border, padding `10px 16px 22px` (the bottom grows with the device's
 * safe area), gap 8. With a bottom nav on the page (`--bottom-bar-height`),
 * it sits just above it.
 */
export function StickyActionBar({ testId, children, label, className }: StickyActionBarProps) {
  return (
    <div
      data-testid={testId}
      role={label ? 'group' : undefined}
      aria-label={label}
      className={cn(
        'sticky bottom-[var(--bottom-bar-height,0px)] z-20 flex gap-2 border-t border-border bg-surface px-4 pt-2.5 pb-[max(1.375rem,env(safe-area-inset-bottom))]',
        className,
      )}
    >
      {children}
    </div>
  )
}
